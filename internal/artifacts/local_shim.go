package artifacts

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

// LocalS3Shim is an in-process loopback S3-compatible HTTP server for zero-cloud SigV4 dry-runs.
type LocalS3Shim struct {
	Server          *httptest.Server
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	Now             func() time.Time

	mu      sync.Mutex
	objects map[string][]byte
}

// StartLocalS3Shim launches a loopback-only S3-compatible HTTP shim with SigV4 presigned GET verification.
func StartLocalS3Shim(bucket, accessKeyID, secretAccessKey string) *LocalS3Shim {
	shim := &LocalS3Shim{
		Bucket:          bucket,
		Region:          "us-east-1",
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
		Now:             time.Now,
		objects:         make(map[string][]byte),
	}
	shim.Server = httptest.NewServer(http.HandlerFunc(shim.serveHTTP))
	return shim
}

// Close shuts down the loopback server.
func (s *LocalS3Shim) Close() {
	if s.Server != nil {
		s.Server.Close()
	}
}

// ObjectCount returns the number of stored objects (for assertions).
func (s *LocalS3Shim) ObjectCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.objects)
}

func (s *LocalS3Shim) serveHTTP(w http.ResponseWriter, r *http.Request) {
	// Require either Authorization SigV4 header or valid SigV4 presigned query parameters.
	authHdr := r.Header.Get("Authorization")
	if authHdr == "" {
		if !VerifyPresignedGetV4(r, s.SecretAccessKey, s.Region, "s3", s.Now()) {
			http.Error(w, "invalid presigned signature", http.StatusForbidden)
			return
		}
	} else if !strings.Contains(authHdr, "Credential="+s.AccessKeyID+"/") {
		http.Error(w, "invalid access key", http.StatusForbidden)
		return
	}

	prefix := "/" + s.Bucket + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix)

	if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
		wantPrefix := r.URL.Query().Get("prefix")
		s.mu.Lock()
		var keys []string
		for k := range s.objects {
			if strings.HasPrefix(k, wantPrefix) {
				keys = append(keys, k)
			}
		}
		s.mu.Unlock()
		sort.Strings(keys)

		type item struct {
			Key string `xml:"Key"`
		}
		type respXML struct {
			XMLName  xml.Name `xml:"ListBucketResult"`
			Contents []item   `xml:"Contents"`
		}
		out := respXML{}
		for _, k := range keys {
			out.Contents = append(out.Contents, item{Key: k})
		}
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(out)
		return
	}

	switch r.Method {
	case http.MethodPut:
		data, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.objects[key] = data
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		s.mu.Lock()
		data, ok := s.objects[key]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	case http.MethodDelete:
		s.mu.Lock()
		delete(s.objects, key)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// RunLocalShimSmokeTest executes a zero-cloud Save -> Load -> StageArtifacts -> PresignReadURLs -> GET -> Reset
// verification cycle against an in-process SigV4 S3 shim.
func RunLocalShimSmokeTest(ctx context.Context) error {
	shim := StartLocalS3Shim("osf-smoke-bucket", "OSF_SHIM_KEY", "osf_shim_secret_value")
	defer shim.Close()

	store := &S3Store{
		StoreID:        "local-shim",
		StoreType:      "s3",
		Bucket:         shim.Bucket,
		Region:         shim.Region,
		Endpoint:       shim.Server.URL,
		ForcePathStyle: true,
		Prefix:         "smoke/",
		Creds: func(context.Context, string, bool) (*AWSCredentials, error) {
			return &AWSCredentials{
				AccessKeyID:     shim.AccessKeyID,
				SecretAccessKey: shim.SecretAccessKey,
			}, nil
		},
	}

	tmpDir, err := os.MkdirTemp("", "osf-shim-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	artOut := filepath.Join(tmpDir, "out")
	_ = os.MkdirAll(artOut, 0o755)
	_ = os.WriteFile(filepath.Join(artOut, "report.txt"), []byte("shim-ok\n"), 0o644)

	st, paths, err := state.ValidateAndMerge(nil, []byte(`{"cursor":{"step":1}}`), state.MergeOptions{
		AutomationID:     "smoke",
		Project:          "app",
		PersistArtifacts: true,
		ArtifactsOutDir:  artOut,
		Now:              time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	if _, err := store.Save(ctx, st, artOut, paths); err != nil {
		return fmt.Errorf("shim save failed: %w", err)
	}
	loaded, err := store.Load(ctx, "smoke", "app")
	if err != nil || loaded == nil || loaded.RunCount != 1 {
		return fmt.Errorf("shim load mismatch: %+v err=%v", loaded, err)
	}

	stageIn := filepath.Join(tmpDir, "in")
	staged, err := store.StageArtifacts(ctx, "smoke", "app", stageIn)
	if err != nil || len(staged) != 1 {
		return fmt.Errorf("shim stage artifacts failed: %v err=%v", staged, err)
	}

	presigned, err := store.PresignReadURLs(ctx, "smoke", "app", loaded.Artifacts, 5*time.Minute)
	if err != nil || len(presigned) == 0 || presigned[0].DownloadURL == "" {
		return fmt.Errorf("shim presign failed: %v", err)
	}
	resp, err := http.Get(presigned[0].DownloadURL)
	if err != nil {
		return fmt.Errorf("shim presigned GET failed: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "shim-ok\n" {
		return fmt.Errorf("shim presigned GET status=%d body=%q", resp.StatusCode, string(body))
	}

	if err := store.Reset(ctx, "smoke", "app"); err != nil {
		return fmt.Errorf("shim reset failed: %w", err)
	}
	return nil
}
