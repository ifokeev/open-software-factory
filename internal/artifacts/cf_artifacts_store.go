package artifacts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

// CloudflareArtifactsStore implements state.Store and state.ProbeStore backed by Cloudflare Artifacts
// Git-compatible versioned repositories with collision-proof `<prefix>__<automation>__<project>` scoping
// and short-lived per-repo read/write tokens.
type CloudflareArtifactsStore struct {
	StoreID    string
	AccountID  string
	Namespace  string
	Prefix     string
	Branch     string
	APIToken   string
	APIBaseURL string
	TTL        time.Duration
	HTTPClient *http.Client
	ExtraEnv   []string
	OnSecret   func(label, value string)
}

func (c *CloudflareArtifactsStore) apiBase() string {
	if strings.TrimSpace(c.APIBaseURL) != "" {
		return strings.TrimRight(c.APIBaseURL, "/")
	}
	return DefaultCloudflareAPIBaseURL
}

func (c *CloudflareArtifactsStore) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *CloudflareArtifactsStore) scopedRepoName(automationID, project string) (string, error) {
	prefix := strings.Trim(strings.TrimSpace(c.Prefix), "/_")
	for _, seg := range []string{prefix, automationID, project} {
		if strings.Contains(seg, "__") {
			return "", fmt.Errorf("cloudflare-artifacts identifier %q cannot contain '__'", seg)
		}
	}
	if prefix == "" {
		return fmt.Sprintf("%s__%s", automationID, project), nil
	}
	return fmt.Sprintf("%s__%s__%s", prefix, automationID, project), nil
}

func (c *CloudflareArtifactsStore) doJSON(ctx context.Context, method, pathStr string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiBase()+pathStr, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("cloudflare-artifacts %s %s HTTP %d: %s", method, pathStr, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (c *CloudflareArtifactsStore) ensureRepoAndMintToken(ctx context.Context, repoName string, write bool) (remoteURL, token string, err error) {
	if c.OnSecret != nil && c.APIToken != "" {
		c.OnSecret("OSF_CF_ARTIFACTS_API_TOKEN", c.APIToken)
	}
	nsBase := fmt.Sprintf("/client/v4/accounts/%s/artifacts/namespaces/%s/repos",
		url.PathEscape(c.AccountID), url.PathEscape(c.Namespace))

	var repoResp struct {
		Result struct {
			Remote string `json:"remote"`
		} `json:"result"`
	}
	status, err := c.doJSON(ctx, http.MethodGet, nsBase+"/"+url.PathEscape(repoName), nil, &repoResp)
	if err != nil {
		return "", "", err
	}
	if status == http.StatusNotFound {
		if !write {
			return "", "", nil
		}
		if _, err := c.doJSON(ctx, http.MethodPost, nsBase, map[string]any{
			"name":          repoName,
			"defaultBranch": c.Branch,
		}, &repoResp); err != nil {
			return "", "", err
		}
	}

	ttlSecs := int(c.TTL.Seconds())
	if ttlSecs < 60 {
		ttlSecs = 900
	}
	scope := "read"
	if write {
		scope = "write"
	}
	var tokResp struct {
		Result struct {
			Token string `json:"token"`
		} `json:"result"`
	}
	if _, err := c.doJSON(ctx, http.MethodPost, nsBase+"/"+url.PathEscape(repoName)+"/tokens", map[string]any{
		"scope":      scope,
		"ttlSeconds": ttlSecs,
	}, &tokResp); err != nil {
		return "", "", err
	}
	if c.OnSecret != nil && tokResp.Result.Token != "" {
		c.OnSecret("OSF_CF_ARTIFACTS_GIT_TOKEN", tokResp.Result.Token)
	}
	return repoResp.Result.Remote, tokResp.Result.Token, nil
}

func (c *CloudflareArtifactsStore) gitBackend(repoName string) *GitRepoStore {
	return &GitRepoStore{
		StoreID:  c.StoreID,
		Branch:   c.Branch,
		ExtraEnv: c.ExtraEnv,
		OnSecret: c.OnSecret,
		TokenFn: func(ctx context.Context, write bool) (string, error) {
			_, tok, err := c.ensureRepoAndMintToken(ctx, repoName, write)
			return tok, err
		},
	}
}

func (c *CloudflareArtifactsStore) Probe(ctx context.Context, automationID, project string) error {
	if c.OnSecret != nil && c.APIToken != "" {
		c.OnSecret("OSF_CF_ARTIFACTS_API_TOKEN", c.APIToken)
	}
	nsBase := fmt.Sprintf("/client/v4/accounts/%s/artifacts/namespaces/%s/repos",
		url.PathEscape(c.AccountID), url.PathEscape(c.Namespace))
	_, err := c.doJSON(ctx, http.MethodGet, nsBase, nil, nil)
	return err
}

func (c *CloudflareArtifactsStore) Load(ctx context.Context, automationID, project string) (*state.AutomationState, error) {
	repoName, err := c.scopedRepoName(automationID, project)
	if err != nil {
		return nil, err
	}
	remote, tok, err := c.ensureRepoAndMintToken(ctx, repoName, false)
	if err != nil || remote == "" {
		return nil, err
	}
	gr := c.gitBackend(repoName)
	gr.RepoURL = remote
	gr.TokenFn = func(context.Context, bool) (string, error) { return tok, nil }
	return gr.Load(ctx, automationID, project)
}

func (c *CloudflareArtifactsStore) StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error) {
	repoName, err := c.scopedRepoName(automationID, project)
	if err != nil {
		return nil, err
	}
	remote, tok, err := c.ensureRepoAndMintToken(ctx, repoName, false)
	if err != nil || remote == "" {
		return nil, err
	}
	gr := c.gitBackend(repoName)
	gr.RepoURL = remote
	gr.TokenFn = func(context.Context, bool) (string, error) { return tok, nil }
	return gr.StageArtifacts(ctx, automationID, project, destDir)
}

func (c *CloudflareArtifactsStore) Save(ctx context.Context, st *state.AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	repoName, err := c.scopedRepoName(st.AutomationID, st.Project)
	if err != nil {
		return "", err
	}
	remote, tok, err := c.ensureRepoAndMintToken(ctx, repoName, true)
	if err != nil {
		return "", err
	}
	gr := c.gitBackend(repoName)
	gr.RepoURL = remote
	gr.TokenFn = func(context.Context, bool) (string, error) { return tok, nil }
	return gr.Save(ctx, st, artifactsOutDir, artifactPaths)
}

func (c *CloudflareArtifactsStore) Reset(ctx context.Context, automationID, project string) error {
	repoName, err := c.scopedRepoName(automationID, project)
	if err != nil {
		return err
	}
	remote, tok, err := c.ensureRepoAndMintToken(ctx, repoName, true)
	if err != nil || remote == "" {
		return err
	}
	gr := c.gitBackend(repoName)
	gr.RepoURL = remote
	gr.TokenFn = func(context.Context, bool) (string, error) { return tok, nil }
	return gr.Reset(ctx, automationID, project)
}

func (c *CloudflareArtifactsStore) List(ctx context.Context) ([]state.StateSummary, error) {
	nsBase := fmt.Sprintf("/client/v4/accounts/%s/artifacts/namespaces/%s/repos",
		url.PathEscape(c.AccountID), url.PathEscape(c.Namespace))
	var resp struct {
		Result []struct {
			Name string `json:"name"`
		} `json:"result"`
	}
	if _, err := c.doJSON(ctx, http.MethodGet, nsBase, nil, &resp); err != nil {
		return nil, err
	}
	prefix := strings.Trim(strings.TrimSpace(c.Prefix), "/_")
	var out []state.StateSummary
	for _, item := range resp.Result {
		parts := strings.Split(item.Name, "__")
		var autoID, proj string
		if prefix != "" && len(parts) == 3 && parts[0] == prefix {
			autoID, proj = parts[1], parts[2]
		} else if prefix == "" && len(parts) == 2 {
			autoID, proj = parts[0], parts[1]
		} else {
			continue
		}
		st, err := c.Load(ctx, autoID, proj)
		if err != nil || st == nil {
			continue
		}
		out = append(out, state.StateSummary{
			AutomationID:      st.AutomationID,
			Project:           st.Project,
			RunCount:          st.RunCount,
			UpdatedAt:         st.UpdatedAt,
			ArtifactCount:     len(st.Artifacts),
			LastReceiptSHA256: st.LastReceiptSHA256,
		})
	}
	return out, nil
}
