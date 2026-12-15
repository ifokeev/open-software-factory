package status

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/bootstrap"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/robfig/cron/v3"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// runTitlePattern parses factory-dispatch.yml run-name strings:
// "<automationId> · <repo>[ #<itemNumber>] (<triggerType>)"
var runTitlePattern = regexp.MustCompile(`^([^\s·]+)\s+·\s+([^\s(]+?)(?:\s+#(\d+))?\s+\((webhook|cron|manual)\)$`)

// Options configures `osf status`.
type Options struct {
	ControlRepo      string
	Window           time.Duration
	Limit            int
	CheckRuntimes    bool
	GitHubAPIBaseURL string
	GitHubToken      string
	NoGitHub         bool
	HTTPClient       *http.Client
	Now              func() time.Time
	TransportFactory func(runtimeName string, rt spec.Runtime) (bootstrap.Transport, error)
}

// Report is the JSON and terminal-serializable output of `osf status`.
type Report struct {
	GeneratedAt   time.Time           `json:"generatedAt"`
	FactoryName   string              `json:"factoryName"`
	ControlRepo   string              `json:"controlRepo,omitempty"`
	Window        string              `json:"window"`
	Automations   []AutomationSummary `json:"automations"`
	ScheduledRuns []ScheduledRun      `json:"scheduledRuns"`
	RecentRuns    []WorkflowRun       `json:"recentRuns"`
	ActiveRuns    int                 `json:"activeRuns"`
	WaitingRuns   int                 `json:"waitingRuns"`
	Runtimes      []RuntimeHealth     `json:"runtimes,omitempty"`
	GitHubError   string              `json:"githubError,omitempty"`
}

// AutomationSummary describes one declared automation and its latest matching run.
type AutomationSummary struct {
	ID                  string         `json:"id"`
	Enabled             bool           `json:"enabled"`
	Project             string         `json:"project"`
	Repo                string         `json:"repo"`
	Runtime             string         `json:"runtime"`
	Harness             string         `json:"harness"`
	Concurrency         string         `json:"concurrency"`
	Timeout             string         `json:"timeout"`
	ApprovalEnvironment string         `json:"approvalEnvironment,omitempty"`
	Triggers            []spec.Trigger `json:"triggers"`
	NextScheduledAt     *time.Time     `json:"nextScheduledAt,omitempty"`
	LastRun             *WorkflowRun   `json:"lastRun,omitempty"`
}

// ScheduledRun is a single upcoming UTC cron trigger within the requested window.
type ScheduledRun struct {
	AutomationID string    `json:"automationId"`
	Project      string    `json:"project"`
	Repo         string    `json:"repo"`
	Runtime      string    `json:"runtime"`
	Cron         string    `json:"cron"`
	ScheduledAt  time.Time `json:"scheduledAt"`
}

// WorkflowRun summarizes one run of factory-dispatch.yml from GitHub Actions.
type WorkflowRun struct {
	ID           int64     `json:"id"`
	RunNumber    int64     `json:"runNumber"`
	Title        string    `json:"title"`
	AutomationID string    `json:"automationId,omitempty"`
	Repo         string    `json:"repo,omitempty"`
	ItemNumber   int       `json:"itemNumber,omitempty"`
	TriggerType  string    `json:"triggerType,omitempty"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	DurationSec  int64     `json:"durationSec"`
	HTMLURL      string    `json:"htmlUrl"`
}

// RuntimeHealth captures live VM runner status when `--check-runtimes` is passed.
type RuntimeHealth struct {
	RuntimeName   string            `json:"runtimeName"`
	Location      string            `json:"location"`
	Target        string            `json:"target"`
	PolicyInSync  bool              `json:"policyInSync"`
	RunnerService string            `json:"runnerService"`
	CodexAuth     string            `json:"codexAuth"`
	HarnessAuth   map[string]string `json:"harnessAuth,omitempty"`
	Error         string            `json:"error,omitempty"`
}

// ParsedRunTitle holds fields extracted from factory-dispatch.yml's run-name.
type ParsedRunTitle struct {
	AutomationID string
	Repo         string
	ItemNumber   int
	TriggerType  string
}

// ParseRunTitle extracts structured dispatch metadata from a GitHub Actions display_title/name.
func ParseRunTitle(title string) (ParsedRunTitle, bool) {
	m := runTitlePattern.FindStringSubmatch(strings.TrimSpace(title))
	if len(m) != 5 {
		return ParsedRunTitle{}, false
	}
	var itemNum int
	if m[3] != "" {
		itemNum, _ = strconv.Atoi(m[3])
	}
	return ParsedRunTitle{
		AutomationID: m[1],
		Repo:         m[2],
		ItemNumber:   itemNum,
		TriggerType:  m[4],
	}, true
}

// ComputeUpcomingRuns expands all enabled cron triggers across tree within [now, now+window] in UTC.
func ComputeUpcomingRuns(tree *spec.FactoryTree, now time.Time, window time.Duration) ([]ScheduledRun, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}
	if window <= 0 {
		window = 24 * time.Hour
	}

	utcNow := now.UTC()
	end := utcNow.Add(window)
	const maxOccurrencesPerTrigger = 500
	var out []ScheduledRun

	for _, autoID := range spec.SortedKeys(tree.Automations) {
		auto := tree.Automations[autoID]
		if !auto.IsEnabled() {
			continue
		}
		proj := tree.Factory.Projects[auto.Project]
		rtName := auto.Runtime
		if rtName == "" {
			rtName = proj.DefaultRuntime
		}

		for _, trig := range auto.Triggers {
			if trig.Type != "cron" {
				continue
			}
			if trig.Name != "" {
				if td, ok := tree.Triggers[trig.Name]; ok && !td.IsEnabled() {
					continue
				}
			}
			sched, err := cronParser.Parse(trig.Cron)
			if err != nil {
				return nil, fmt.Errorf("automation %q invalid cron %q: %w", autoID, trig.Cron, err)
			}

			cursor := utcNow
			for count := 0; count < maxOccurrencesPerTrigger; count++ {
				next := sched.Next(cursor).UTC()
				if next.After(end) {
					break
				}
				out = append(out, ScheduledRun{
					AutomationID: autoID,
					Project:      auto.Project,
					Repo:         proj.Repo,
					Runtime:      rtName,
					Cron:         trig.Cron,
					ScheduledAt:  next,
				})
				cursor = next
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].ScheduledAt.Equal(out[j].ScheduledAt) {
			return out[i].ScheduledAt.Before(out[j].ScheduledAt)
		}
		return out[i].AutomationID < out[j].AutomationID
	})
	return out, nil
}

// FetchRecentRuns retrieves recent runs of factory-dispatch.yml from GitHub Actions.
func FetchRecentRuns(ctx context.Context, client *http.Client, apiBaseURL, controlRepo, token string, limit int) ([]WorkflowRun, error) {
	owner, repo, ok := strings.Cut(strings.TrimSpace(controlRepo), "/")
	if !ok || owner == "" || repo == "" {
		return nil, fmt.Errorf("invalid control repo %q (expected owner/name)", controlRepo)
	}
	if limit <= 0 {
		limit = 15
	}
	if apiBaseURL == "" {
		apiBaseURL = "https://api.github.com"
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/actions/workflows/factory-dispatch.yml/runs?per_page=%d",
		strings.TrimRight(apiBaseURL, "/"), owner, repo, limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub Actions API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		WorkflowRuns []struct {
			ID           int64     `json:"id"`
			RunNumber    int64     `json:"run_number"`
			Name         string    `json:"name"`
			DisplayTitle string    `json:"display_title"`
			Status       string    `json:"status"`
			Conclusion   string    `json:"conclusion"`
			CreatedAt    time.Time `json:"created_at"`
			UpdatedAt    time.Time `json:"updated_at"`
			RunStartedAt time.Time `json:"run_started_at"`
			HTMLURL      string    `json:"html_url"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode workflow runs: %w", err)
	}

	runs := make([]WorkflowRun, 0, len(parsed.WorkflowRuns))
	for _, r := range parsed.WorkflowRuns {
		title := strings.TrimSpace(r.DisplayTitle)
		if title == "" {
			title = strings.TrimSpace(r.Name)
		}
		meta, _ := ParseRunTitle(title)
		start := r.RunStartedAt
		if start.IsZero() {
			start = r.CreatedAt
		}
		var durSec int64
		if !start.IsZero() && !r.UpdatedAt.IsZero() && r.UpdatedAt.After(start) {
			durSec = int64(r.UpdatedAt.Sub(start).Seconds())
		}
		runs = append(runs, WorkflowRun{
			ID:           r.ID,
			RunNumber:    r.RunNumber,
			Title:        title,
			AutomationID: meta.AutomationID,
			Repo:         meta.Repo,
			ItemNumber:   meta.ItemNumber,
			TriggerType:  meta.TriggerType,
			Status:       r.Status,
			Conclusion:   r.Conclusion,
			CreatedAt:    r.CreatedAt,
			UpdatedAt:    r.UpdatedAt,
			DurationSec:  durSec,
			HTMLURL:      r.HTMLURL,
		})
	}
	return runs, nil
}

// Collect compiles a high-level factory status report from local specs, scheduled UTC crons,
// optional GitHub Actions runs, and optional runtime VM checks.
func Collect(ctx context.Context, tree *spec.FactoryTree, opts Options) (*Report, error) {
	if tree == nil {
		return nil, fmt.Errorf("nil factory tree")
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	window := opts.Window
	if window <= 0 {
		window = 24 * time.Hour
	}

	scheduled, err := ComputeUpcomingRuns(tree, now, window)
	if err != nil {
		return nil, err
	}

	controlRepo := strings.TrimSpace(opts.ControlRepo)
	if controlRepo == "" {
		controlRepo = detectControlRepo(tree.RootDir)
	}

	rep := &Report{
		GeneratedAt:   now,
		FactoryName:   tree.Factory.Name,
		ControlRepo:   controlRepo,
		Window:        window.String(),
		Automations:   make([]AutomationSummary, 0, len(tree.Automations)),
		ScheduledRuns: scheduled,
		RecentRuns:    make([]WorkflowRun, 0),
	}

	if !opts.NoGitHub {
		if controlRepo == "" {
			rep.GitHubError = "control repo unknown (pass --control-repo owner/name or add git origin remote)"
		} else {
			tok := resolveGitHubToken(opts.GitHubToken)
			runs, fetchErr := FetchRecentRuns(ctx, opts.HTTPClient, opts.GitHubAPIBaseURL, controlRepo, tok, opts.Limit)
			if fetchErr != nil {
				rep.GitHubError = fetchErr.Error()
			} else {
				rep.RecentRuns = runs
			}
		}
	}

	nextByAuto := make(map[string]time.Time)
	for _, s := range scheduled {
		if _, exists := nextByAuto[s.AutomationID]; !exists {
			nextByAuto[s.AutomationID] = s.ScheduledAt
		}
	}

	lastByAuto := make(map[string]WorkflowRun)
	for _, r := range rep.RecentRuns {
		switch r.Status {
		case "in_progress", "queued", "requested":
			rep.ActiveRuns++
		case "waiting":
			rep.WaitingRuns++
		}
		if r.AutomationID != "" {
			if _, exists := lastByAuto[r.AutomationID]; !exists {
				lastByAuto[r.AutomationID] = r
			}
		}
	}

	for _, autoID := range spec.SortedKeys(tree.Automations) {
		auto := tree.Automations[autoID]
		proj := tree.Factory.Projects[auto.Project]
		rtName := auto.Runtime
		if rtName == "" {
			rtName = proj.DefaultRuntime
		}
		harnessName := auto.Harness
		if harnessName == "" {
			harnessName = tree.Factory.Defaults.Harness
		}
		timeoutStr := auto.Timeout
		if timeoutStr == "" {
			timeoutStr = tree.Factory.Defaults.Timeout
		}

		summary := AutomationSummary{
			ID:                  autoID,
			Enabled:             auto.IsEnabled(),
			Project:             auto.Project,
			Repo:                proj.Repo,
			Runtime:             rtName,
			Harness:             harnessName,
			Concurrency:         auto.Concurrency,
			Timeout:             timeoutStr,
			ApprovalEnvironment: auto.ApprovalEnvironment,
			Triggers:            append([]spec.Trigger(nil), auto.Triggers...),
		}
		if nextAt, ok := nextByAuto[autoID]; ok {
			tCopy := nextAt
			summary.NextScheduledAt = &tCopy
		}
		if lastRun, ok := lastByAuto[autoID]; ok {
			rCopy := lastRun
			summary.LastRun = &rCopy
		}
		rep.Automations = append(rep.Automations, summary)
	}

	if opts.CheckRuntimes {
		rep.Runtimes = collectRuntimeHealth(ctx, tree, opts.TransportFactory)
	}

	return rep, nil
}

func collectRuntimeHealth(ctx context.Context, tree *spec.FactoryTree, tfFactory func(string, spec.Runtime) (bootstrap.Transport, error)) []RuntimeHealth {
	out := make([]RuntimeHealth, 0, len(tree.Runtimes))
	for _, rtName := range spec.SortedKeys(tree.Runtimes) {
		rt := tree.Runtimes[rtName]
		var tr bootstrap.Transport
		var err error
		if tfFactory != nil {
			tr, err = tfFactory(rtName, rt)
		} else {
			target, kind := bootstrap.ResolveTarget(rtName, rt, "", "", nil, bootstrap.TofuOutputHost)
			user := "osf-admin"
			if rt.SSH != nil && rt.SSH.User != "" {
				user = rt.SSH.User
			}
			tr, err = bootstrap.NewTransport(kind, target, user)
		}
		if err != nil {
			out = append(out, RuntimeHealth{RuntimeName: rtName, Location: rt.Location, Error: err.Error()})
			continue
		}

		statusCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err := bootstrap.Status(statusCtx, tree, tr, rtName)
		cancel()
		if err != nil {
			out = append(out, RuntimeHealth{
				RuntimeName: rtName,
				Location:    rt.Location,
				Target:      tr.Target(),
				Error:       err.Error(),
			})
			continue
		}
		out = append(out, RuntimeHealth{
			RuntimeName:   rtName,
			Location:      rt.Location,
			Target:        st.Target,
			PolicyInSync:  st.PolicyInSync,
			RunnerService: st.RunnerService,
			CodexAuth:     st.CodexAuth,
			HarnessAuth:   st.HarnessAuth,
		})
	}
	return out
}

func resolveGitHubToken(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return strings.TrimSpace(explicit)
	}
	for _, envName := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v
		}
	}
	if _, err := exec.LookPath("gh"); err == nil {
		out, err := exec.Command("gh", "auth", "token").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func detectControlRepo(dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return ""
	}
	return parseGitHubSlug(strings.TrimSpace(string(out)))
}

func parseGitHubSlug(remote string) string {
	remote = strings.TrimSuffix(strings.TrimSpace(remote), ".git")
	if strings.HasPrefix(remote, "https://github.com/") {
		return strings.TrimPrefix(remote, "https://github.com/")
	}
	if strings.HasPrefix(remote, "git@github.com:") {
		return strings.TrimPrefix(remote, "git@github.com:")
	}
	return ""
}

// FormatTable prints a clean, plain-text operational status overview.
func FormatTable(w io.Writer, rep *Report, now time.Time) {
	if now.IsZero() {
		now = rep.GeneratedAt
	}
	nowUTC := now.UTC()

	repoLabel := rep.ControlRepo
	if repoLabel == "" {
		repoLabel = "(not set)"
	}
	fmt.Fprintf(w, "Open Software Factory: %s  |  Control Repo: %s  |  UTC: %s\n",
		rep.FactoryName, repoLabel, nowUTC.Format("2006-01-02 15:04Z"))
	fmt.Fprintf(w, "Automations: %d  |  Scheduled (%s): %d  |  Active: %d  |  Waiting Approval: %d\n\n",
		len(rep.Automations), rep.Window, len(rep.ScheduledRuns), rep.ActiveRuns, rep.WaitingRuns)

	fmt.Fprintln(w, "AUTOMATIONS")
	if len(rep.Automations) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		fmt.Fprintf(w, "  %-20s %-9s %-22s %-18s %-14s %s\n",
			"ID", "STATE", "TRIGGERS", "RUNTIME/HARNESS", "GATE", "LAST RUN")
		for _, a := range rep.Automations {
			state := "enabled"
			if !a.Enabled {
				state = "disabled"
			}
			gate := "-"
			if a.ApprovalEnvironment != "" {
				gate = a.ApprovalEnvironment
			}
			last := "-"
			if a.LastRun != nil {
				last = formatRunStatus(a.LastRun.Status, a.LastRun.Conclusion) + " (" + formatRelTime(a.LastRun.CreatedAt, nowUTC) + ")"
			}
			fmt.Fprintf(w, "  %-20s %-9s %-22s %-18s %-14s %s\n",
				truncate(a.ID, 20),
				state,
				truncate(summarizeTriggers(a.Triggers), 22),
				truncate(a.Runtime+"/"+a.Harness, 18),
				truncate(gate, 14),
				last,
			)
		}
	}

	fmt.Fprintf(w, "\nSCHEDULED RUNS (NEXT %s UTC)\n", strings.ToUpper(rep.Window))
	if len(rep.ScheduledRuns) == 0 {
		fmt.Fprintln(w, "  (no cron runs scheduled in window)")
	} else {
		fmt.Fprintf(w, "  %-17s %-10s %-20s %-14s %s\n",
			"TIME (UTC)", "IN", "AUTOMATION", "CRON", "RUNTIME")
		for _, s := range rep.ScheduledRuns {
			fmt.Fprintf(w, "  %-17s %-10s %-20s %-14s %s\n",
				s.ScheduledAt.UTC().Format("2006-01-02 15:04"),
				formatDurationUntil(s.ScheduledAt.Sub(nowUTC)),
				truncate(s.AutomationID, 20),
				truncate(s.Cron, 14),
				s.Runtime,
			)
		}
	}

	fmt.Fprintln(w, "\nRECENT RUNS")
	if rep.GitHubError != "" {
		fmt.Fprintf(w, "  (unavailable: %s)\n", rep.GitHubError)
	} else if len(rep.RecentRuns) == 0 {
		fmt.Fprintln(w, "  (no workflow runs found)")
	} else {
		fmt.Fprintf(w, "  %-7s %-18s %-36s %-10s %s\n",
			"RUN", "STATUS", "TARGET", "AGE", "URL")
		for _, r := range rep.RecentRuns {
			target := r.Title
			if r.AutomationID != "" {
				target = r.AutomationID + " · " + r.Repo
				if r.ItemNumber > 0 {
					target += fmt.Sprintf(" #%d", r.ItemNumber)
				}
			}
			fmt.Fprintf(w, "  #%-6d %-18s %-36s %-10s %s\n",
				r.RunNumber,
				truncate(formatRunStatus(r.Status, r.Conclusion), 18),
				truncate(target, 36),
				formatRelTime(r.CreatedAt, nowUTC),
				r.HTMLURL,
			)
		}
	}

	if len(rep.Runtimes) > 0 {
		fmt.Fprintln(w, "\nRUNTIMES")
		fmt.Fprintf(w, "  %-18s %-10s %-14s %-18s %s\n",
			"NAME", "POLICY", "RUNNER", "HARNESS AUTH", "DETAIL")
		for _, rt := range rep.Runtimes {
			if rt.Error != "" {
				fmt.Fprintf(w, "  %-18s %-10s %-14s %-18s %s\n",
					truncate(rt.RuntimeName, 18), "error", "-", "-", rt.Error)
				continue
			}
			policyStr := "drift"
			if rt.PolicyInSync {
				policyStr = "in-sync"
			}
			authSummary := formatHarnessAuth(rt)
			fmt.Fprintf(w, "  %-18s %-10s %-14s %-18s %s\n",
				truncate(rt.RuntimeName, 18),
				policyStr,
				rt.RunnerService,
				truncate(authSummary, 18),
				rt.Target,
			)
		}
	}
}

func formatHarnessAuth(rt RuntimeHealth) string {
	if len(rt.HarnessAuth) == 0 {
		return rt.CodexAuth
	}
	parts := make([]string, 0, len(rt.HarnessAuth))
	for _, k := range spec.SortedKeys(rt.HarnessAuth) {
		parts = append(parts, k+"="+rt.HarnessAuth[k])
	}
	return strings.Join(parts, ",")
}

func summarizeTriggers(triggers []spec.Trigger) string {
	parts := make([]string, 0, len(triggers))
	for _, t := range triggers {
		switch t.Type {
		case "cron":
			if t.Name != "" {
				parts = append(parts, "cron:"+t.Name)
			} else {
				parts = append(parts, "cron("+t.Cron+")")
			}
		case "webhook":
			src := t.Name
			if src == "" {
				src = t.Source
			}
			label := "webhook:" + src
			if t.Event != "" {
				label += ":" + t.Event
			}
			if t.Label != "" {
				label += "[" + t.Label + "]"
			}
			parts = append(parts, label)
		default:
			parts = append(parts, t.Type)
		}
	}
	return strings.Join(parts, ", ")
}

func formatRunStatus(status, conclusion string) string {
	if status == "completed" && conclusion != "" {
		return conclusion
	}
	if status == "waiting" {
		return "waiting_approval"
	}
	return status
}

func formatRelTime(ts, now time.Time) string {
	if ts.IsZero() {
		return "-"
	}
	d := now.Sub(ts)
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func formatDurationUntil(d time.Duration) string {
	if d <= 0 {
		return "now"
	}
	if d < time.Hour {
		return fmt.Sprintf("in %dm", int(d.Minutes())+1)
	}
	hours := int(d.Hours())
	mins := int(d.Minutes()) % 60
	if mins == 0 {
		return fmt.Sprintf("in %dh", hours)
	}
	return fmt.Sprintf("in %dh%dm", hours, mins)
}

func truncate(s string, max int) string {
	if max <= 3 || len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
