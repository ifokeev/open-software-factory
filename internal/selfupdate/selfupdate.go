package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultRepo      = "ifokeev/open-software-factory"
	DefaultAPIBase   = "https://api.github.com"
	maxChecksumBytes = 1024 * 1024
	maxBinaryBytes   = 128 * 1024 * 1024
)

// Options configures `osf update`.
type Options struct {
	CurrentVersion string
	TargetVersion  string // empty or "latest" uses releases/latest
	Repo           string
	APIBaseURL     string
	ExecutablePath string // defaults to os.Executable()
	IncludeRunner  bool   // also update sibling osf-run if present in same dir
	GOOS           string
	GOARCH         string
	CheckOnly      bool
	HTTPClient     *http.Client
	Token          string
}

// Result describes the outcome of checking or applying a self-update.
type Result struct {
	CurrentVersion string   `json:"currentVersion"`
	LatestVersion  string   `json:"latestVersion"`
	UpToDate       bool     `json:"upToDate"`
	CheckOnly      bool     `json:"checkOnly"`
	Updated        []string `json:"updated,omitempty"`
	OS             string   `json:"os"`
	Arch           string   `json:"arch"`
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// Run checks for a newer GitHub Release, verifies checksums.txt SHA-256, and atomically replaces
// `osf` (and optional sibling `osf-run` when IncludeRunner is true and already present).
func Run(opts Options) (*Result, error) {
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	apiBase := strings.TrimRight(strings.TrimSpace(opts.APIBaseURL), "/")
	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}

	rel, err := fetchRelease(client, apiBase, repo, opts.TargetVersion, opts.Token)
	if err != nil {
		return nil, err
	}

	res := &Result{
		CurrentVersion: opts.CurrentVersion,
		LatestVersion:  rel.TagName,
		CheckOnly:      opts.CheckOnly,
		OS:             goos,
		Arch:           goarch,
	}

	if opts.CurrentVersion != "" && opts.CurrentVersion != "dev" &&
		strings.TrimPrefix(opts.CurrentVersion, "v") == strings.TrimPrefix(rel.TagName, "v") {
		res.UpToDate = true
		return res, nil
	}
	if opts.CheckOnly {
		return res, nil
	}

	assetURLs := make(map[string]string, len(rel.Assets))
	for _, a := range rel.Assets {
		assetURLs[a.Name] = a.BrowserDownloadURL
	}
	checksumURL, ok := assetURLs["checksums.txt"]
	if !ok {
		return nil, fmt.Errorf("release %s does not include checksums.txt", rel.TagName)
	}
	checksumBytes, err := downloadBytes(client, checksumURL, opts.Token, maxChecksumBytes)
	if err != nil {
		return nil, fmt.Errorf("download checksums.txt: %w", err)
	}
	checksums := parseChecksums(string(checksumBytes))

	exePath := opts.ExecutablePath
	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return nil, fmt.Errorf("locate executable: %w", err)
		}
	}
	if resolved, linkErr := filepath.EvalSymlinks(exePath); linkErr == nil {
		exePath = resolved
	}

	osfAsset := fmt.Sprintf("osf-%s-%s", goos, goarch)
	if err := installVerifiedAsset(client, assetURLs, checksums, osfAsset, exePath, opts.Token); err != nil {
		return nil, err
	}
	res.Updated = append(res.Updated, exePath)

	if opts.IncludeRunner {
		sibling := filepath.Join(filepath.Dir(exePath), "osf-run")
		if info, statErr := os.Stat(sibling); statErr == nil && !info.IsDir() {
			runAsset := fmt.Sprintf("osf-run-%s-%s", goos, goarch)
			if err := installVerifiedAsset(client, assetURLs, checksums, runAsset, sibling, opts.Token); err != nil {
				return nil, err
			}
			res.Updated = append(res.Updated, sibling)
		}
	}

	return res, nil
}

func fetchRelease(client *http.Client, apiBase, repo, targetVersion, token string) (*ghRelease, error) {
	url := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo)
	if targetVersion != "" && targetVersion != "latest" {
		url = fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiBase, repo, targetVersion)
	}
	raw, err := downloadBytes(client, url, token, maxChecksumBytes)
	if err != nil {
		return nil, fmt.Errorf("fetch release metadata: %w", err)
	}
	var rel ghRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, fmt.Errorf("decode release metadata: %w", err)
	}
	if rel.TagName == "" {
		return nil, fmt.Errorf("release metadata missing tag_name")
	}
	return &rel, nil
}

func downloadBytes(client *http.Client, url, token string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "open-software-factory-cli")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, url, strings.TrimSpace(string(msg)))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response from %s exceeded size limit (%d bytes)", url, limit)
	}
	return data, nil
}

func parseChecksums(text string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			name := filepath.Base(fields[len(fields)-1])
			out[name] = strings.ToLower(fields[0])
		}
	}
	return out
}

func installVerifiedAsset(
	client *http.Client,
	assetURLs, checksums map[string]string,
	assetName, dstPath, token string,
) error {
	assetURL, ok := assetURLs[assetName]
	if !ok {
		return fmt.Errorf("release missing binary asset %q", assetName)
	}
	expectedSHA, ok := checksums[assetName]
	if !ok || expectedSHA == "" {
		return fmt.Errorf("checksums.txt missing SHA-256 entry for %q", assetName)
	}

	binBytes, err := downloadBytes(client, assetURL, token, maxBinaryBytes)
	if err != nil {
		return fmt.Errorf("download %s: %w", assetName, err)
	}
	sum := sha256.Sum256(binBytes)
	actualSHA := hex.EncodeToString(sum[:])
	if actualSHA != expectedSHA {
		return fmt.Errorf("SHA-256 verification failed for %s: expected %s, got %s", assetName, expectedSHA, actualSHA)
	}

	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, ".osf-update-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(binBytes); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("replace executable %s: %w", dstPath, err)
	}
	cleanup = false
	return nil
}
