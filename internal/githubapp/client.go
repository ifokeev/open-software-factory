package githubapp

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

const DefaultAPIBaseURL = "https://api.github.com"

// Client talks to the GitHub REST API for App token minting, event re-verification, and Draft PR creation.
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	UserAgent  string
	Now        func() time.Time
}

// ScopedToken holds a single-repository 1-hour GitHub App installation token.
type ScopedToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Repo      string    `json:"-"`
}

// EventVerifyRequest describes the parameters passed to VerifyEvent.
type EventVerifyRequest struct {
	TriggerType     string
	WebhookSource   string
	WebhookProvider string
	Automation      spec.Automation
	Repo            string
	Event           string
	Label           string
	ExternalID      string
	ItemNumber      int
	ClaimedActorID  int64
	AllowedActorIds []int64
}

// VerifiedEvent holds authoritative event metadata re-fetched directly from GitHub.
type VerifiedEvent struct {
	Repo            string
	DefaultBranch   string
	ItemNumber      int
	Title           string
	Body            string
	URL             string
	IsPR            bool
	BaseRef         string
	HeadRef         string
	VerifiedActorID int64
	Labels          []string
}

// DraftPRRequest configures EnsureDraftPR.
type DraftPRRequest struct {
	Repo               string
	HeadBranch         string
	BaseBranch         string
	Title              string
	Body               string
	DraftPROnly        bool
	UpdateExistingBody bool
}

// PullRequestResult summarizes the created or existing Draft PR.
type PullRequestResult struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	Draft   bool   `json:"draft"`
	Body    string `json:"body,omitempty"`
	Reused  bool   `json:"-"`
}

func (c *Client) baseURL() string {
	if strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return DefaultAPIBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) doJSON(ctx context.Context, method, path, bearer string, reqBody, respBody any) (int, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return 0, err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, bodyReader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "open-software-factory/0.1"
	}
	req.Header.Set("User-Agent", ua)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("GitHub API %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	if respBody != nil && len(rawResp) > 0 {
		if err := json.Unmarshal(rawResp, respBody); err != nil {
			return resp.StatusCode, fmt.Errorf("decode GitHub response for %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func splitRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("invalid repo %q: expected owner/name", repo)
	}
	return owner, name, nil
}

// MintRepoToken mints a 1-hour installation token scoped strictly to ONE repository
// with contents/pull_requests/issues write only (never workflows, actions, or administration).
func (c *Client) MintRepoToken(ctx context.Context, appID string, key *rsa.PrivateKey, repo string) (*ScopedToken, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	jwtTok, err := SignAppJWT(appID, key, c.now())
	if err != nil {
		return nil, err
	}

	var inst struct {
		ID int64 `json:"id"`
	}
	if _, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s/installation", url.PathEscape(owner), url.PathEscape(name)), jwtTok, nil, &inst); err != nil {
		return nil, fmt.Errorf("lookup installation for %s: %w", repo, err)
	}
	if inst.ID <= 0 {
		return nil, fmt.Errorf("invalid installation ID %d for %s", inst.ID, repo)
	}

	payload := map[string]any{
		"repositories": []string{name},
		"permissions": map[string]string{
			"contents":      "write",
			"pull_requests": "write",
			"issues":        "write",
			"metadata":      "read",
		},
	}
	var tok ScopedToken
	if _, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", inst.ID), jwtTok, payload, &tok); err != nil {
		return nil, fmt.Errorf("mint scoped installation token for %s: %w", repo, err)
	}
	if strings.TrimSpace(tok.Token) == "" {
		return nil, fmt.Errorf("GitHub returned empty installation token for %s", repo)
	}
	tok.Repo = repo
	return &tok, nil
}

// VerifyEvent re-fetches authoritative GitHub state to prevent spoofed workflow_dispatch payloads,
// unallowlisted actors, or external-fork PR execution.
func (c *Client) VerifyEvent(ctx context.Context, token string, req EventVerifyRequest) (*VerifiedEvent, error) {
	owner, name, err := splitRepo(req.Repo)
	if err != nil {
		return nil, err
	}

	var repoMeta struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
	}
	if _, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(name)), token, nil, &repoMeta); err != nil {
		return nil, fmt.Errorf("fetch repository metadata: %w", err)
	}
	if repoMeta.DefaultBranch == "" {
		repoMeta.DefaultBranch = "main"
	}

	out := &VerifiedEvent{
		Repo:          req.Repo,
		DefaultBranch: repoMeta.DefaultBranch,
		ItemNumber:    req.ItemNumber,
	}

	switch req.TriggerType {
	case "cron":
		hasCron := false
		for _, t := range req.Automation.Triggers {
			if t.Type == "cron" {
				hasCron = true
				break
			}
		}
		if !hasCron {
			return nil, fmt.Errorf("event verification failed: automation %q has no cron trigger", req.Automation.ID)
		}
		if !slices.Contains(req.AllowedActorIds, req.ClaimedActorID) {
			return nil, fmt.Errorf("event verification failed: actorId %d not in allowedActorIds", req.ClaimedActorID)
		}
		out.VerifiedActorID = req.ClaimedActorID
		out.BaseRef = repoMeta.DefaultBranch
		return out, nil

	case "manual":
		if !slices.Contains(req.AllowedActorIds, req.ClaimedActorID) {
			return nil, fmt.Errorf("event verification failed: manual actorId %d not in allowedActorIds", req.ClaimedActorID)
		}
		out.VerifiedActorID = req.ClaimedActorID
		out.BaseRef = repoMeta.DefaultBranch
		if req.ItemNumber > 0 {
			if err := c.populateAndCheckItem(ctx, token, owner, name, req.ItemNumber, out); err != nil {
				return nil, err
			}
		}
		return out, nil

	case "webhook":
		provider := req.WebhookProvider
		if provider == "" {
			// Fallback inference when caller omits WebhookProvider on GitHub events.
			if req.Event == "issue_labeled" || req.Event == "issue_comment_created" ||
				req.Event == "pr_review_submitted" || req.Event == "push" {
				provider = "github"
			} else {
				provider = "generic"
			}
		}
		if !hasWebhookTrigger(req.Automation, req.WebhookSource, provider, req.Event, req.Label) {
			return nil, fmt.Errorf("event verification failed: automation %q does not allow webhook source %q (event=%q)", req.Automation.ID, req.WebhookSource, req.Event)
		}

		if provider == "generic" {
			if req.Automation.ApprovalEnvironment == "" && !req.Automation.TrustCloudflareHMAC {
				return nil, fmt.Errorf("event verification failed: generic webhook automation %q requires approvalEnvironment or trustCloudflareHmac", req.Automation.ID)
			}
			if !slices.Contains(req.AllowedActorIds, req.ClaimedActorID) {
				return nil, fmt.Errorf("event verification failed: actorId %d not in allowedActorIds", req.ClaimedActorID)
			}
			out.VerifiedActorID = req.ClaimedActorID
			out.BaseRef = repoMeta.DefaultBranch
			return out, nil
		}

		if req.Event == "push" {
			if !slices.Contains(req.AllowedActorIds, req.ClaimedActorID) {
				return nil, fmt.Errorf("event verification failed: push actorId %d not in allowedActorIds", req.ClaimedActorID)
			}
			out.VerifiedActorID = req.ClaimedActorID
			out.BaseRef = repoMeta.DefaultBranch
			return out, nil
		}
		if req.ItemNumber <= 0 {
			return nil, fmt.Errorf("event verification failed: itemNumber is required for github event %q", req.Event)
		}
		if err := c.populateAndCheckItem(ctx, token, owner, name, req.ItemNumber, out); err != nil {
			return nil, err
		}

		switch req.Event {
		case "issue_labeled":
			if req.Label != "" && !slices.Contains(out.Labels, req.Label) {
				return nil, fmt.Errorf("event verification failed: label %q is not present on %s#%d", req.Label, req.Repo, req.ItemNumber)
			}
			actorID, err := c.verifyLatestLabelActor(ctx, token, owner, name, req.ItemNumber, req.Label, req.AllowedActorIds)
			if err != nil {
				return nil, err
			}
			out.VerifiedActorID = actorID
		case "issue_comment_created":
			actorID, err := c.verifyLatestCommentActor(ctx, token, owner, name, req.ItemNumber, req.AllowedActorIds)
			if err != nil {
				return nil, err
			}
			out.VerifiedActorID = actorID
		case "pr_review_submitted":
			if !out.IsPR {
				return nil, fmt.Errorf("event verification failed: %s#%d is not a pull request", req.Repo, req.ItemNumber)
			}
			actorID, err := c.verifyLatestReviewActor(ctx, token, owner, name, req.ItemNumber, req.AllowedActorIds)
			if err != nil {
				return nil, err
			}
			out.VerifiedActorID = actorID
		default:
			return nil, fmt.Errorf("unsupported github event %q", req.Event)
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported triggerType %q", req.TriggerType)
	}
}

func hasWebhookTrigger(auto spec.Automation, source, provider, event, label string) bool {
	for _, t := range auto.Triggers {
		if t.Type != "" && t.Type != "webhook" {
			continue
		}
		trigSource := t.Name
		if trigSource == "" {
			trigSource = t.Source
		}
		if source != "" && trigSource != source {
			continue
		}
		if provider == "github" {
			if t.Event != event {
				continue
			}
			if t.Label != "" && label != "" && t.Label != label {
				continue
			}
			return true
		}
		if t.Event != "" && t.Event != event {
			continue
		}
		return true
	}
	return false
}

func (c *Client) populateAndCheckItem(ctx context.Context, token, owner, name string, itemNumber int, out *VerifiedEvent) error {
	var issue struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PullRequest *struct {
			URL string `json:"url"`
		} `json:"pull_request"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(owner), url.PathEscape(name), itemNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, path, token, nil, &issue); err != nil {
		return fmt.Errorf("fetch issue %s#%d: %w", out.Repo, itemNumber, err)
	}
	out.Title = issue.Title
	out.Body = issue.Body
	out.URL = issue.HTMLURL
	for _, l := range issue.Labels {
		out.Labels = append(out.Labels, l.Name)
	}

	if issue.PullRequest != nil {
		out.IsPR = true
		var pr struct {
			Base struct {
				Ref string `json:"ref"`
			} `json:"base"`
			Head struct {
				Ref  string `json:"ref"`
				Repo struct {
					FullName string `json:"full_name"`
					Fork     bool   `json:"fork"`
				} `json:"repo"`
			} `json:"head"`
		}
		prPath := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(name), itemNumber)
		if _, err := c.doJSON(ctx, http.MethodGet, prPath, token, nil, &pr); err != nil {
			return fmt.Errorf("fetch PR %s#%d: %w", out.Repo, itemNumber, err)
		}
		if pr.Head.Repo.Fork || !strings.EqualFold(pr.Head.Repo.FullName, out.Repo) {
			return fmt.Errorf("security policy denied: PR %s#%d originates from external fork %q", out.Repo, itemNumber, pr.Head.Repo.FullName)
		}
		out.BaseRef = pr.Base.Ref
		out.HeadRef = pr.Head.Ref
	} else {
		out.BaseRef = out.DefaultBranch
	}
	return nil
}

func (c *Client) verifyLatestLabelActor(ctx context.Context, token, owner, name string, itemNumber int, label string, allowed []int64) (int64, error) {
	var events []struct {
		Event string `json:"event"`
		Actor struct {
			ID int64 `json:"id"`
		} `json:"actor"`
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/events?per_page=100", url.PathEscape(owner), url.PathEscape(name), itemNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, path, token, nil, &events); err != nil {
		return 0, fmt.Errorf("fetch issue events for %s/%s#%d: %w", owner, name, itemNumber, err)
	}
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Event != "labeled" {
			continue
		}
		if label != "" && ev.Label.Name != label {
			continue
		}
		if !slices.Contains(allowed, ev.Actor.ID) {
			return 0, fmt.Errorf("event verification failed: label %q was added by unallowlisted actor %d", ev.Label.Name, ev.Actor.ID)
		}
		return ev.Actor.ID, nil
	}
	return 0, fmt.Errorf("event verification failed: no matching labeled event found on %s/%s#%d", owner, name, itemNumber)
}

func (c *Client) verifyLatestCommentActor(ctx context.Context, token, owner, name string, itemNumber int, allowed []int64) (int64, error) {
	var comments []struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=100", url.PathEscape(owner), url.PathEscape(name), itemNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, path, token, nil, &comments); err != nil {
		return 0, fmt.Errorf("fetch comments for %s/%s#%d: %w", owner, name, itemNumber, err)
	}
	if len(comments) == 0 {
		return 0, fmt.Errorf("event verification failed: no comments found on %s/%s#%d", owner, name, itemNumber)
	}
	lastActor := comments[len(comments)-1].User.ID
	if !slices.Contains(allowed, lastActor) {
		return 0, fmt.Errorf("event verification failed: comment author %d not in allowedActorIds", lastActor)
	}
	return lastActor, nil
}

func (c *Client) verifyLatestReviewActor(ctx context.Context, token, owner, name string, itemNumber int, allowed []int64) (int64, error) {
	var reviews []struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/reviews?per_page=100", url.PathEscape(owner), url.PathEscape(name), itemNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, path, token, nil, &reviews); err != nil {
		return 0, fmt.Errorf("fetch reviews for %s/%s#%d: %w", owner, name, itemNumber, err)
	}
	if len(reviews) == 0 {
		return 0, fmt.Errorf("event verification failed: no reviews found on %s/%s#%d", owner, name, itemNumber)
	}
	lastActor := reviews[len(reviews)-1].User.ID
	if !slices.Contains(allowed, lastActor) {
		return 0, fmt.Errorf("event verification failed: reviewer %d not in allowedActorIds", lastActor)
	}
	return lastActor, nil
}

// FindOpenPRByHead returns any open PR for headBranch (owner:headBranch), or nil when none exists.
func (c *Client) FindOpenPRByHead(ctx context.Context, token, repo, headBranch string) (*PullRequestResult, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	headQuery := url.QueryEscape(owner + ":" + headBranch)
	var existing []PullRequestResult
	listPath := fmt.Sprintf("/repos/%s/%s/pulls?state=open&head=%s", url.PathEscape(owner), url.PathEscape(name), headQuery)
	if _, err := c.doJSON(ctx, http.MethodGet, listPath, token, nil, &existing); err != nil {
		return nil, fmt.Errorf("check existing PRs for %s: %w", headBranch, err)
	}
	if len(existing) == 0 {
		return nil, nil
	}
	pr := existing[0]
	pr.Reused = true
	return &pr, nil
}

// UpdatePRBody updates the body text on an existing Pull Request.
func (c *Client) UpdatePRBody(ctx context.Context, token, repo string, number int, body string) (*PullRequestResult, error) {
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}
	var updated PullRequestResult
	patchPath := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(name), number)
	if _, err := c.doJSON(ctx, http.MethodPatch, patchPath, token, map[string]any{"body": body}, &updated); err != nil {
		return nil, fmt.Errorf("update PR #%d body: %w", number, err)
	}
	return &updated, nil
}

// FetchRecentReviewFeedback returns up to 3 recent non-empty review or issue comments authored
// strictly by actors present in allowedActorIds. Unallowlisted authors are silently ignored.
func (c *Client) FetchRecentReviewFeedback(ctx context.Context, token, repo string, prNumber int, allowedActorIds []int64) ([]string, error) {
	if prNumber <= 0 || len(allowedActorIds) == 0 {
		return nil, nil
	}
	owner, name, err := splitRepo(repo)
	if err != nil {
		return nil, err
	}

	var out []string
	var reviews []struct {
		State string `json:"state"`
		Body  string `json:"body"`
		User  struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	revPath := fmt.Sprintf("/repos/%s/%s/pulls/%d/reviews?per_page=20", url.PathEscape(owner), url.PathEscape(name), prNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, revPath, token, nil, &reviews); err == nil {
		for _, rv := range reviews {
			if !slices.Contains(allowedActorIds, rv.User.ID) {
				continue
			}
			body := strings.TrimSpace(rv.Body)
			if body == "" {
				continue
			}
			out = append(out, fmt.Sprintf("Review (%s): %s", rv.State, truncateFeedback(body, 1000)))
		}
	}

	var comments []struct {
		Body string `json:"body"`
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	cmtPath := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=20", url.PathEscape(owner), url.PathEscape(name), prNumber)
	if _, err := c.doJSON(ctx, http.MethodGet, cmtPath, token, nil, &comments); err == nil {
		for _, cm := range comments {
			if !slices.Contains(allowedActorIds, cm.User.ID) {
				continue
			}
			body := strings.TrimSpace(cm.Body)
			if body == "" {
				continue
			}
			out = append(out, fmt.Sprintf("Comment: %s", truncateFeedback(body, 1000)))
		}
	}

	if len(out) > 3 {
		out = out[len(out)-3:]
	}
	return out, nil
}

func truncateFeedback(s string, maxLen int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " ")
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// EnsureDraftPR reuses an existing open PR for HeadBranch or creates a new Draft PR.
func (c *Client) EnsureDraftPR(ctx context.Context, token string, req DraftPRRequest) (*PullRequestResult, error) {
	existing, err := c.FindOpenPRByHead(ctx, token, req.Repo, req.HeadBranch)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if req.UpdateExistingBody && strings.TrimSpace(req.Body) != "" {
			updated, patchErr := c.UpdatePRBody(ctx, token, req.Repo, existing.Number, req.Body)
			if patchErr == nil {
				updated.Reused = true
				return updated, nil
			}
		}
		return existing, nil
	}

	owner, name, err := splitRepo(req.Repo)
	if err != nil {
		return nil, err
	}
	draft := true
	if !req.DraftPROnly {
		draft = true // safe default in v1
	}
	payload := map[string]any{
		"title": req.Title,
		"head":  req.HeadBranch,
		"base":  req.BaseBranch,
		"body":  req.Body,
		"draft": draft,
	}
	var created PullRequestResult
	createPath := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(name))
	if _, err := c.doJSON(ctx, http.MethodPost, createPath, token, payload, &created); err != nil {
		return nil, fmt.Errorf("create draft PR: %w", err)
	}
	return &created, nil
}
