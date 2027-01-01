package artifacts

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

const DefaultGCSAPIBaseURL = "https://storage.googleapis.com"

// GCSTokenFunc mints a short-lived read-only or read-write OAuth2 token scoped to keyPrefix.
type GCSTokenFunc func(ctx context.Context, keyPrefix string, write bool) (string, error)

// GCSStore implements state.Store, state.PresignStore, and state.ProbeStore over the GCS JSON API.
type GCSStore struct {
	StoreID        string
	Bucket         string
	Prefix         string
	APIBaseURL     string
	HTTPClient     *http.Client
	Now            func() time.Time
	Token          GCSTokenFunc
	ServiceAccount *ServiceAccountKey
	RSAKey         *rsa.PrivateKey
	OnSecret       func(label, value string)
}

func (g *GCSStore) now() time.Time {
	if g.Now != nil {
		return g.Now().UTC()
	}
	return time.Now().UTC()
}

func (g *GCSStore) apiBase() string {
	if strings.TrimSpace(g.APIBaseURL) != "" {
		return strings.TrimRight(g.APIBaseURL, "/")
	}
	return DefaultGCSAPIBaseURL
}

func (g *GCSStore) client() *http.Client {
	if g.HTTPClient != nil {
		return g.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (g *GCSStore) basePrefix() string {
	clean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(g.Prefix), "\\", "/"), "/")
	if clean == "" {
		return ""
	}
	return clean + "/"
}

func (g *GCSStore) scopePrefix(automationID, project string) string {
	return g.basePrefix() + automationID + "/" + project + "/"
}

func (g *GCSStore) bearerToken(ctx context.Context, keyPrefix string, write bool) (string, error) {
	if g.Token == nil {
		return "", fmt.Errorf("missing token provider for gcs store %q", g.StoreID)
	}
	tok, err := g.Token(ctx, keyPrefix, write)
	if err != nil {
		return "", err
	}
	if g.OnSecret != nil && tok != "" {
		g.OnSecret("OSF_ARTIFACT_GCS_TOKEN", tok)
	}
	return tok, nil
}

func (g *GCSStore) listObjects(ctx context.Context, prefix, token string) ([]string, error) {
	u := fmt.Sprintf("%s/storage/v1/b/%s/o?prefix=%s", g.apiBase(), url.PathEscape(g.Bucket), url.QueryEscape(prefix))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GCS list HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(parsed.Items))
	for _, it := range parsed.Items {
		if it.Name != "" {
			names = append(names, it.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

func (g *GCSStore) getObject(ctx context.Context, objectName, token string) ([]byte, bool, error) {
	u := fmt.Sprintf("%s/storage/v1/b/%s/o/%s?alt=media", g.apiBase(), url.PathEscape(g.Bucket), url.PathEscape(objectName))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("GCS get %q HTTP %d", objectName, resp.StatusCode)
	}
	return raw, true, nil
}

func (g *GCSStore) putObject(ctx context.Context, objectName string, data []byte, contentType, token string) error {
	u := fmt.Sprintf("%s/upload/storage/v1/b/%s/o?uploadType=media&name=%s",
		g.apiBase(), url.PathEscape(g.Bucket), url.QueryEscape(objectName))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GCS upload %q HTTP %d: %s", objectName, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (g *GCSStore) Probe(ctx context.Context, automationID, project string) error {
	prefix := g.basePrefix()
	if automationID != "" && project != "" {
		prefix = g.scopePrefix(automationID, project)
	}
	tok, err := g.bearerToken(ctx, prefix, false)
	if err != nil {
		return err
	}
	_, err = g.listObjects(ctx, prefix, tok)
	return err
}

func (g *GCSStore) Load(ctx context.Context, automationID, project string) (*state.AutomationState, error) {
	scope := g.scopePrefix(automationID, project)
	tok, err := g.bearerToken(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	raw, found, err := g.getObject(ctx, scope+"state.json", tok)
	if err != nil || !found {
		return nil, err
	}
	var st state.AutomationState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (g *GCSStore) StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error) {
	scope := g.scopePrefix(automationID, project)
	artPrefix := scope + "artifacts/"
	tok, err := g.bearerToken(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	names, err := g.listObjects(ctx, artPrefix, tok)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	var staged []string
	for _, name := range names {
		if !strings.HasPrefix(name, artPrefix) {
			continue
		}
		cleanRel, err := state.ValidateRelativePath(strings.TrimPrefix(name, artPrefix))
		if err != nil {
			return nil, err
		}
		data, found, err := g.getObject(ctx, name, tok)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		dst := filepath.Join(destDir, filepath.FromSlash(cleanRel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, data, 0o444); err != nil {
			return nil, err
		}
		staged = append(staged, cleanRel)
	}
	sort.Strings(staged)
	return staged, nil
}

func (g *GCSStore) PresignReadURLs(_ context.Context, automationID, project string, refs []state.ArtifactRef, ttl time.Duration) ([]state.ArtifactRef, error) {
	if len(refs) == 0 {
		return refs, nil
	}
	if g.ServiceAccount == nil || g.RSAKey == nil {
		return nil, fmt.Errorf("gcs presigned-read requires serviceAccountKeyRef JSON key")
	}
	artPrefix := g.scopePrefix(automationID, project) + "artifacts/"
	out := make([]state.ArtifactRef, len(refs))
	copy(out, refs)
	for i := range out {
		if out[i].Scope == "repo" {
			continue
		}
		cleanRel, err := state.ValidateRelativePath(out[i].Path)
		if err != nil {
			return nil, err
		}
		signed, err := PresignGCSGetV4(*g.ServiceAccount, g.RSAKey, g.Bucket, artPrefix+cleanRel, ttl, g.now())
		if err != nil {
			return nil, err
		}
		out[i].DownloadURL = signed
	}
	return out, nil
}

func (g *GCSStore) Save(ctx context.Context, st *state.AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	if st == nil {
		return "", fmt.Errorf("nil state")
	}
	scope := g.scopePrefix(st.AutomationID, st.Project)
	tok, err := g.bearerToken(ctx, scope, true)
	if err != nil {
		return "", err
	}
	artPrefix := scope + "artifacts/"
	for _, rel := range artifactPaths {
		cleanRel, err := state.ValidateRelativePath(rel)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(filepath.Join(artifactsOutDir, filepath.FromSlash(cleanRel)))
		if err != nil {
			return "", err
		}
		if err := g.putObject(ctx, artPrefix+cleanRel, data, http.DetectContentType(data), tok); err != nil {
			return "", err
		}
	}

	sanitized := *st
	if len(st.Artifacts) > 0 {
		sanitized.Artifacts = make([]state.ArtifactRef, len(st.Artifacts))
		for i, a := range st.Artifacts {
			a.DownloadURL = ""
			sanitized.Artifacts[i] = a
		}
	}
	raw, err := json.MarshalIndent(&sanitized, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')
	stateObj := scope + "state.json"
	if err := g.putObject(ctx, stateObj, raw, "application/json", tok); err != nil {
		return "", err
	}
	return stateObj, nil
}

func (g *GCSStore) Reset(ctx context.Context, automationID, project string) error {
	scope := g.scopePrefix(automationID, project)
	tok, err := g.bearerToken(ctx, scope, true)
	if err != nil {
		return err
	}
	names, err := g.listObjects(ctx, scope, tok)
	if err != nil {
		return err
	}
	for _, name := range names {
		u := fmt.Sprintf("%s/storage/v1/b/%s/o/%s", g.apiBase(), url.PathEscape(g.Bucket), url.PathEscape(name))
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := g.client().Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
			return fmt.Errorf("GCS delete %q HTTP %d", name, resp.StatusCode)
		}
	}
	return nil
}

func (g *GCSStore) List(ctx context.Context) ([]state.StateSummary, error) {
	base := g.basePrefix()
	tok, err := g.bearerToken(ctx, base, false)
	if err != nil {
		return nil, err
	}
	names, err := g.listObjects(ctx, base, tok)
	if err != nil {
		return nil, err
	}
	var out []state.StateSummary
	for _, name := range names {
		if !strings.HasSuffix(name, "/state.json") {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(name, base), "/")
		if len(parts) != 3 {
			continue
		}
		st, err := g.Load(ctx, parts[0], parts[1])
		if err != nil || st == nil {
			continue
		}
		keys := make([]string, 0, len(st.Cursor))
		for k := range st.Cursor {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out = append(out, state.StateSummary{
			AutomationID:      st.AutomationID,
			Project:           st.Project,
			RunCount:          st.RunCount,
			UpdatedAt:         st.UpdatedAt,
			ArtifactCount:     len(st.Artifacts),
			CursorKeys:        keys,
			LastReceiptSHA256: st.LastReceiptSHA256,
		})
	}
	return out, nil
}
