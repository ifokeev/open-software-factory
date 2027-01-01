package artifacts

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

// S3CredFunc mints or supplies read-only (`write=false`) or read-write (`write=true`) credentials
// scoped to keyPrefix.
type S3CredFunc func(ctx context.Context, keyPrefix string, write bool) (*AWSCredentials, error)

// S3Store implements state.Store, state.PresignStore, and state.ProbeStore for AWS S3,
// S3-compatible object stores, and Cloudflare R2 using pure Go SigV4.
type S3Store struct {
	StoreID        string
	StoreType      string // "s3" | "r2"
	Bucket         string
	Region         string
	Endpoint       string // e.g. https://<account>.r2.cloudflarestorage.com or http://127.0.0.1:PORT
	ForcePathStyle bool
	Prefix         string
	HTTPClient     *http.Client
	Now            func() time.Time
	Creds          S3CredFunc
	OnSecret       func(label, value string)
}

func (s *S3Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *S3Store) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (s *S3Store) region() string {
	if strings.TrimSpace(s.Region) != "" {
		return s.Region
	}
	if s.StoreType == "r2" {
		return "auto"
	}
	return "us-east-1"
}

func (s *S3Store) basePrefix() string {
	clean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(s.Prefix), "\\", "/"), "/")
	if clean == "" {
		return ""
	}
	return clean + "/"
}

func (s *S3Store) scopePrefix(automationID, project string) string {
	return s.basePrefix() + automationID + "/" + project + "/"
}

func (s *S3Store) stateObjectKey(automationID, project string) string {
	return s.scopePrefix(automationID, project) + "state.json"
}

func (s *S3Store) artifactObjectPrefix(automationID, project string) string {
	return s.scopePrefix(automationID, project) + "artifacts/"
}

func (s *S3Store) objectURL(key string) (string, error) {
	key = strings.TrimLeft(key, "/")
	if strings.TrimSpace(s.Endpoint) == "" {
		return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", s.Bucket, s.region(), awsURIEncode(key, false)), nil
	}
	u, err := url.Parse(strings.TrimRight(s.Endpoint, "/"))
	if err != nil {
		return "", err
	}
	if s.ForcePathStyle {
		return fmt.Sprintf("%s/%s/%s", strings.TrimRight(s.Endpoint, "/"), awsURIEncode(s.Bucket, true), awsURIEncode(key, false)), nil
	}
	u.Host = s.Bucket + "." + u.Host
	u.Path = "/" + key
	return u.String(), nil
}

func (s *S3Store) listURL(prefix string) (string, error) {
	q := url.Values{}
	q.Set("list-type", "2")
	q.Set("prefix", prefix)
	if strings.TrimSpace(s.Endpoint) == "" {
		return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/?%s", s.Bucket, s.region(), q.Encode()), nil
	}
	u, err := url.Parse(strings.TrimRight(s.Endpoint, "/"))
	if err != nil {
		return "", err
	}
	if s.ForcePathStyle {
		return fmt.Sprintf("%s/%s/?%s", strings.TrimRight(s.Endpoint, "/"), awsURIEncode(s.Bucket, true), q.Encode()), nil
	}
	u.Host = s.Bucket + "." + u.Host
	u.Path = "/"
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *S3Store) creds(ctx context.Context, keyPrefix string, write bool) (*AWSCredentials, error) {
	if s.Creds == nil {
		return nil, fmt.Errorf("missing credential provider for %s store %q", s.StoreType, s.StoreID)
	}
	c, err := s.Creds(ctx, keyPrefix, write)
	if err != nil {
		return nil, err
	}
	if s.OnSecret != nil {
		if c.SecretAccessKey != "" {
			s.OnSecret("OSF_ARTIFACT_SECRET_KEY", c.SecretAccessKey)
		}
		if c.SessionToken != "" {
			s.OnSecret("OSF_ARTIFACT_SESSION_TOKEN", c.SessionToken)
		}
	}
	return c, nil
}

func (s *S3Store) doSigned(ctx context.Context, method, rawURL string, body []byte, contentType string, creds *AWSCredentials) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	SignRequestV4(req, *creds, s.region(), "s3", sha256HexBytes(body), s.now())
	return s.client().Do(req)
}

type listBucketResultXML struct {
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
}

func (s *S3Store) listKeys(ctx context.Context, scopePrefix, listPrefix string, creds *AWSCredentials) ([]string, error) {
	u, err := s.listURL(listPrefix)
	if err != nil {
		return nil, err
	}
	resp, err := s.doSigned(ctx, http.MethodGet, u, nil, "", creds)
	if err != nil {
		return nil, fmt.Errorf("list %s prefix %q: %w", s.StoreType, scopePrefix, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("list %s HTTP %d: %s", s.StoreType, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var res listBucketResultXML
	if err := xml.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("parse list response XML: %w", err)
	}
	keys := make([]string, 0, len(res.Contents))
	for _, c := range res.Contents {
		if c.Key != "" {
			keys = append(keys, c.Key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// Probe performs a read-only temporary credential mint and single prefix list check without writing.
func (s *S3Store) Probe(ctx context.Context, automationID, project string) error {
	prefix := s.basePrefix()
	if automationID != "" && project != "" {
		prefix = s.scopePrefix(automationID, project)
	}
	creds, err := s.creds(ctx, prefix, false)
	if err != nil {
		return err
	}
	_, err = s.listKeys(ctx, prefix, prefix, creds)
	return err
}

func (s *S3Store) Load(ctx context.Context, automationID, project string) (*state.AutomationState, error) {
	scope := s.scopePrefix(automationID, project)
	creds, err := s.creds(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	u, err := s.objectURL(s.stateObjectKey(automationID, project))
	if err != nil {
		return nil, err
	}
	resp, err := s.doSigned(ctx, http.MethodGet, u, nil, "", creds)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("load state HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var st state.AutomationState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse state JSON from %s: %w", s.StoreID, err)
	}
	return &st, nil
}

func (s *S3Store) StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error) {
	scope := s.scopePrefix(automationID, project)
	artPrefix := s.artifactObjectPrefix(automationID, project)
	creds, err := s.creds(ctx, scope, false)
	if err != nil {
		return nil, err
	}
	keys, err := s.listKeys(ctx, scope, artPrefix, creds)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}

	var staged []string
	for _, key := range keys {
		if !strings.HasPrefix(key, artPrefix) {
			continue
		}
		rel := strings.TrimPrefix(key, artPrefix)
		cleanRel, err := state.ValidateRelativePath(rel)
		if err != nil {
			return nil, err
		}
		u, err := s.objectURL(key)
		if err != nil {
			return nil, err
		}
		resp, err := s.doSigned(ctx, http.MethodGet, u, nil, "", creds)
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("download artifact %q HTTP %d", cleanRel, resp.StatusCode)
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

// PresignReadURLs mints short-lived read-only GET URLs for stored artifact refs without embedding cloud keys.
func (s *S3Store) PresignReadURLs(ctx context.Context, automationID, project string, refs []state.ArtifactRef, ttl time.Duration) ([]state.ArtifactRef, error) {
	if len(refs) == 0 {
		return refs, nil
	}
	scope := s.scopePrefix(automationID, project)
	artPrefix := s.artifactObjectPrefix(automationID, project)
	creds, err := s.creds(ctx, scope, false)
	if err != nil {
		return nil, err
	}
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
		u, err := s.objectURL(artPrefix + cleanRel)
		if err != nil {
			return nil, err
		}
		signed, err := PresignGetV4(u, *creds, s.region(), "s3", ttl, s.now())
		if err != nil {
			return nil, err
		}
		out[i].DownloadURL = signed
	}
	return out, nil
}

func (s *S3Store) Save(ctx context.Context, st *state.AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	if st == nil {
		return "", fmt.Errorf("nil state")
	}
	scope := s.scopePrefix(st.AutomationID, st.Project)
	creds, err := s.creds(ctx, scope, true)
	if err != nil {
		return "", err
	}

	artPrefix := s.artifactObjectPrefix(st.AutomationID, st.Project)
	for _, rel := range artifactPaths {
		cleanRel, err := state.ValidateRelativePath(rel)
		if err != nil {
			return "", err
		}
		src := filepath.Join(artifactsOutDir, filepath.FromSlash(cleanRel))
		data, err := os.ReadFile(src)
		if err != nil {
			return "", err
		}
		u, err := s.objectURL(artPrefix + cleanRel)
		if err != nil {
			return "", err
		}
		resp, err := s.doSigned(ctx, http.MethodPut, u, data, http.DetectContentType(data), creds)
		if err != nil {
			return "", err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("upload artifact %q HTTP %d: %s", cleanRel, resp.StatusCode, strings.TrimSpace(string(body)))
		}
	}

	// Ensure ephemeral DownloadURL values never persist.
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

	stateKey := s.stateObjectKey(st.AutomationID, st.Project)
	u, err := s.objectURL(stateKey)
	if err != nil {
		return "", err
	}
	resp, err := s.doSigned(ctx, http.MethodPut, u, raw, "application/json", creds)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("upload state HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return stateKey, nil
}

func (s *S3Store) Reset(ctx context.Context, automationID, project string) error {
	scope := s.scopePrefix(automationID, project)
	creds, err := s.creds(ctx, scope, true)
	if err != nil {
		return err
	}
	keys, err := s.listKeys(ctx, scope, scope, creds)
	if err != nil {
		return err
	}
	for _, key := range keys {
		u, err := s.objectURL(key)
		if err != nil {
			return err
		}
		resp, err := s.doSigned(ctx, http.MethodDelete, u, nil, "", creds)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
			return fmt.Errorf("delete object %q HTTP %d", key, resp.StatusCode)
		}
	}
	return nil
}

func (s *S3Store) List(ctx context.Context) ([]state.StateSummary, error) {
	base := s.basePrefix()
	creds, err := s.creds(ctx, base, false)
	if err != nil {
		return nil, err
	}
	keys, err := s.listKeys(ctx, base, base, creds)
	if err != nil {
		return nil, err
	}
	var out []state.StateSummary
	for _, key := range keys {
		if !strings.HasSuffix(key, "/state.json") {
			continue
		}
		rel := strings.TrimPrefix(key, base)
		parts := strings.Split(rel, "/")
		if len(parts) != 3 || path.Base(rel) != "state.json" {
			continue
		}
		st, err := s.Load(ctx, parts[0], parts[1])
		if err != nil || st == nil {
			continue
		}
		cursorKeys := make([]string, 0, len(st.Cursor))
		for k := range st.Cursor {
			cursorKeys = append(cursorKeys, k)
		}
		sort.Strings(cursorKeys)
		out = append(out, state.StateSummary{
			AutomationID:      st.AutomationID,
			Project:           st.Project,
			RunCount:          st.RunCount,
			UpdatedAt:         st.UpdatedAt,
			ArtifactCount:     len(st.Artifacts),
			CursorKeys:        cursorKeys,
			LastReceiptSHA256: st.LastReceiptSHA256,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AutomationID != out[j].AutomationID {
			return out[i].AutomationID < out[j].AutomationID
		}
		return out[i].Project < out[j].Project
	})
	return out, nil
}
