package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/scaffold"
)

func TestValidateListenAddrLoopbackSafety(t *testing.T) {
	addr, err := ValidateListenAddr(Options{})
	if err != nil || addr != "127.0.0.1:8787" {
		t.Fatalf("unexpected default addr=%q err=%v", addr, err)
	}
	if _, err := ValidateListenAddr(Options{Host: "0.0.0.0"}); err == nil {
		t.Fatal("expected non-loopback host without AllowRemote to fail")
	}
	addr, err = ValidateListenAddr(Options{Host: "0.0.0.0", Port: 9090, AllowRemote: true})
	if err != nil || addr != "0.0.0.0:9090" {
		t.Fatalf("expected AllowRemote bind, got %q err=%v", addr, err)
	}
}

func TestDashboardHandlerServesHTMLAndZeroSecretSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "factory")
	if _, err := scaffold.InitWithOptions(context.Background(), dir, scaffold.InitOptions{SkipDetect: true}); err != nil {
		t.Fatalf("scaffold init: %v", err)
	}
	// Configure an env secret ref so we verify snapshot never exposes resolved secret values.
	secretVal := "super_secret_env_value_never_in_dashboard"
	t.Setenv("OSF_DEV_API_TOKEN", secretVal)
	fy := filepath.Join(dir, "factory.yaml")
	rawFY, _ := os.ReadFile(fy)
	_ = os.WriteFile(fy, []byte(strings.Replace(string(rawFY), "secrets: {}", "secrets:\n      API_TOKEN: \"local-env://API_TOKEN\"", 1)), 0o644)

	h := NewHandler(Options{FactoryDir: dir, NoGitHub: true})

	reqHTML := httptest.NewRequest(http.MethodGet, "/", nil)
	recHTML := httptest.NewRecorder()
	h.ServeHTTP(recHTML, reqHTML)
	if recHTML.Code != http.StatusOK || !strings.Contains(recHTML.Body.String(), "Open Software Factory") {
		t.Fatalf("unexpected HTML response code=%d", recHTML.Code)
	}

	reqJSON := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	recJSON := httptest.NewRecorder()
	h.ServeHTTP(recJSON, reqJSON)
	if recJSON.Code != http.StatusOK {
		t.Fatalf("expected 200 JSON snapshot, got %d: %s", recJSON.Code, recJSON.Body.String())
	}
	body := recJSON.Body.String()
	if strings.Contains(body, secretVal) {
		t.Fatal("snapshot leaked resolved secret value")
	}
	var snap Snapshot
	if err := json.Unmarshal([]byte(body), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.Manifest == nil || snap.Status == nil || snap.Doctor == nil {
		t.Fatalf("expected manifest, status, and doctor in snapshot: %+v", snap)
	}
}
