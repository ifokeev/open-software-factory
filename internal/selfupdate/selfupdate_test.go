package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestSelfUpdateVerifiesSHA256AndReplacesBinary(t *testing.T) {
	newOSF := []byte("#!/bin/sh\necho osf-v0.2.0\n")
	newRun := []byte("#!/bin/sh\necho osf-run-v0.2.0\n")
	checksums := fmt.Sprintf("%s  osf-linux-amd64\n%s  osf-run-linux-amd64\n", sha256Hex(newOSF), sha256Hex(newRun))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/ifokeev/open-software-factory/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0",
				"assets": []map[string]string{
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
					{"name": "osf-linux-amd64", "browser_download_url": srv.URL + "/dl/osf-linux-amd64"},
					{"name": "osf-run-linux-amd64", "browser_download_url": srv.URL + "/dl/osf-run-linux-amd64"},
				},
			})
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case "/dl/osf-linux-amd64":
			_, _ = w.Write(newOSF)
		case "/dl/osf-run-linux-amd64":
			_, _ = w.Write(newRun)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	binDir := t.TempDir()
	exePath := filepath.Join(binDir, "osf")
	runPath := filepath.Join(binDir, "osf-run")
	_ = os.WriteFile(exePath, []byte("old-osf"), 0o755)
	_ = os.WriteFile(runPath, []byte("old-run"), 0o755)

	// Already up-to-date check skips download.
	upToDateRes, err := Run(Options{
		CurrentVersion: "v0.2.0",
		APIBaseURL:     srv.URL,
		ExecutablePath: exePath,
		GOOS:           "linux",
		GOARCH:         "amd64",
	})
	if err != nil || !upToDateRes.UpToDate {
		t.Fatalf("expected UpToDate=true, got res=%+v err=%v", upToDateRes, err)
	}

	res, err := Run(Options{
		CurrentVersion: "v0.1.0",
		APIBaseURL:     srv.URL,
		ExecutablePath: exePath,
		IncludeRunner:  true,
		GOOS:           "linux",
		GOARCH:         "amd64",
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.LatestVersion != "v0.2.0" || len(res.Updated) != 2 {
		t.Fatalf("unexpected update result: %+v", res)
	}
	gotOSF, _ := os.ReadFile(exePath)
	gotRun, _ := os.ReadFile(runPath)
	if string(gotOSF) != string(newOSF) || string(gotRun) != string(newRun) {
		t.Fatalf("binaries not updated cleanly")
	}
}

func TestSelfUpdateRejectsChecksumMismatchWithoutMutatingBinary(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/ifokeev/open-software-factory/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0",
				"assets": []map[string]string{
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
					{"name": "osf-linux-amd64", "browser_download_url": srv.URL + "/dl/osf-linux-amd64"},
				},
			})
		case "/dl/checksums.txt":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  osf-linux-amd64\n"))
		case "/dl/osf-linux-amd64":
			_, _ = w.Write([]byte("tampered binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	exePath := filepath.Join(t.TempDir(), "osf")
	_ = os.WriteFile(exePath, []byte("original-binary"), 0o755)

	_, err := Run(Options{
		CurrentVersion: "v0.1.0",
		APIBaseURL:     srv.URL,
		ExecutablePath: exePath,
		GOOS:           "linux",
		GOARCH:         "amd64",
	})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 verification failed") {
		t.Fatalf("expected SHA-256 mismatch error, got: %v", err)
	}
	after, _ := os.ReadFile(exePath)
	if string(after) != "original-binary" {
		t.Fatalf("existing binary was modified on checksum failure: %q", string(after))
	}
}
