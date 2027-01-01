package artifacts

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ifokeev/open-software-factory/internal/state"
)

func TestPrivateShareKeyAndLocalShimSmoke(t *testing.T) {
	k1, err := state.GeneratePrivateShareKey("prod/", "dir/report.pdf")
	if err != nil {
		t.Fatalf("GeneratePrivateShareKey: %v", err)
	}
	k2, err := state.GeneratePrivateShareKey("prod/", "dir/report.pdf")
	if err != nil {
		t.Fatalf("GeneratePrivateShareKey 2: %v", err)
	}
	if k1 == k2 || !strings.HasPrefix(k1, "prod/") || !strings.HasSuffix(k1, "/report.pdf") || strings.Contains(k1, "dir/") {
		t.Fatalf("unexpected share keys: k1=%q k2=%q", k1, k2)
	}

	if err := RunLocalShimSmokeTest(context.Background()); err != nil {
		t.Fatalf("RunLocalShimSmokeTest failed: %v", err)
	}
}

func TestR2TempCredentialsAndS3STSSessionPolicy(t *testing.T) {
	var gotPerm string
	var gotPrefixes []string
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Permission string   `json:"permission"`
			Prefixes   []string `json:"prefixes"`
			TTLSeconds int      `json:"ttlSeconds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotPerm = body.Permission
		gotPrefixes = body.Prefixes
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"result": map[string]string{
				"accessKeyId":     "R2_TEMP_AK",
				"secretAccessKey": "R2_TEMP_SK",
				"sessionToken":    "R2_TEMP_TOK",
			},
		})
	}))
	defer cfSrv.Close()

	creds, err := MintR2TempCredentials(context.Background(), cfSrv.Client(), cfSrv.URL, "acct1", "cf_tok", "parent_ak", "bucket1", "object-read-only", []string{"prod/auto/app/"}, 15*time.Minute)
	if err != nil || creds.AccessKeyID != "R2_TEMP_AK" || gotPerm != "object-read-only" || len(gotPrefixes) != 1 || gotPrefixes[0] != "prod/auto/app/" {
		t.Fatalf("MintR2TempCredentials mismatch: creds=%+v perm=%q prefixes=%v err=%v", creds, gotPerm, gotPrefixes, err)
	}

	policyStr, err := BuildPrefixSessionPolicy("my-bucket", "osf/nightly/app/", false)
	if err != nil || strings.Contains(policyStr, "PutObject") || !strings.Contains(policyStr, "arn:aws:s3:::my-bucket/osf/nightly/app/*") {
		t.Fatalf("unexpected read-only STS session policy: %s err=%v", policyStr, err)
	}
	writePol, err := BuildPrefixSessionPolicy("my-bucket", "osf/nightly/app/", true)
	if err != nil || !strings.Contains(writePol, "PutObject") {
		t.Fatalf("expected write STS session policy to allow PutObject: %s err=%v", writePol, err)
	}

	var gotSTSBody string
	stsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotSTSBody = string(raw)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>STS_AK</AccessKeyId><SecretAccessKey>STS_SK</SecretAccessKey><SessionToken>STS_TOK</SessionToken></Credentials></AssumeRoleResult></AssumeRoleResponse>`))
	}))
	defer stsSrv.Close()

	stsCreds, err := AssumeRoleS3(context.Background(), stsSrv.Client(), stsSrv.URL, "eu-central-1", AWSCredentials{AccessKeyID: "AK", SecretAccessKey: "SK"}, "arn:aws:iam::123:role/r", "osf-test", policyStr, 15*time.Minute, time.Now().UTC())
	if err != nil || stsCreds.SessionToken != "STS_TOK" || !strings.Contains(gotSTSBody, "Action=AssumeRole") {
		t.Fatalf("AssumeRoleS3 mismatch: creds=%+v err=%v", stsCreds, err)
	}
}

func TestGCSDownscopedTokenAndStore(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(key)
	saPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}))
	saJSON, _ := json.Marshal(ServiceAccountKey{
		ClientEmail: "osf@example.iam.gserviceaccount.com",
		PrivateKey:  saPEM,
	})
	sa, rsaKey, err := ParseServiceAccountJSON(saJSON)
	if err != nil {
		t.Fatalf("ParseServiceAccountJSON: %v", err)
	}

	var gotOptions string
	objects := make(map[string][]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "raw_oauth_tok"})
		case r.URL.Path == "/sts/token":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotOptions = body["options"]
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "cab_scoped_tok"})
		case strings.HasPrefix(r.URL.Path, "/upload/storage/v1/b/test-bucket/o"):
			name := r.URL.Query().Get("name")
			data, _ := io.ReadAll(r.Body)
			objects[name] = data
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, "/storage/v1/b/test-bucket/o/"):
			name := strings.TrimPrefix(r.URL.Path, "/storage/v1/b/test-bucket/o/")
			if data, ok := objects[name]; ok {
				_, _ = w.Write(data)
			} else {
				http.NotFound(w, r)
			}
		case r.URL.Path == "/storage/v1/b/test-bucket/o":
			pref := r.URL.Query().Get("prefix")
			var items []map[string]string
			for k := range objects {
				if strings.HasPrefix(k, pref) {
					items = append(items, map[string]string{"name": k})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tok, err := ExchangeGCSDownscopedToken(context.Background(), srv.Client(), srv.URL+"/oauth/token", srv.URL+"/sts/token", sa, rsaKey, "test-bucket", "osf/job/app/", false, time.Now().UTC())
	if err != nil || tok != "cab_scoped_tok" || !strings.Contains(gotOptions, "projects/_/buckets/test-bucket/objects/osf/job/app/") {
		t.Fatalf("ExchangeGCSDownscopedToken mismatch: tok=%q opts=%s err=%v", tok, gotOptions, err)
	}

	gs := &GCSStore{
		StoreID:        "gcs-test",
		Bucket:         "test-bucket",
		Prefix:         "osf/",
		APIBaseURL:     srv.URL,
		HTTPClient:     srv.Client(),
		ServiceAccount: &sa,
		RSAKey:         rsaKey,
		Token: func(c context.Context, kp string, w bool) (string, error) {
			return ExchangeGCSDownscopedToken(c, srv.Client(), srv.URL+"/oauth/token", srv.URL+"/sts/token", sa, rsaKey, "test-bucket", kp, w, time.Now().UTC())
		},
	}
	st, _, err := state.ValidateAndMerge(nil, []byte(`{"cursor":{"g":1},"artifacts":[{"path":"a.txt","scope":"artifact"}]}`), state.MergeOptions{
		AutomationID: "job", Project: "app",
	})
	if err != nil {
		t.Fatalf("ValidateAndMerge: %v", err)
	}
	if _, err := gs.Save(context.Background(), st, "", nil); err != nil {
		t.Fatalf("GCSStore.Save: %v", err)
	}
	loaded, err := gs.Load(context.Background(), "job", "app")
	if err != nil || loaded == nil || loaded.RunCount != 1 {
		t.Fatalf("GCSStore.Load: %+v err=%v", loaded, err)
	}
	presigned, err := gs.PresignReadURLs(context.Background(), "job", "app", loaded.Artifacts, 10*time.Minute)
	if err != nil || !strings.Contains(presigned[0].DownloadURL, "GOOG4-RSA-SHA256") {
		t.Fatalf("PresignGCSGetV4 unexpected URL: %+v err=%v", presigned, err)
	}
}

func TestCloudflareArtifactsScopedRepoAndGitRepoRoundTrip(t *testing.T) {
	cf := &CloudflareArtifactsStore{Prefix: "prod"}
	repoName, err := cf.scopedRepoName("nightly", "app")
	if err != nil || repoName != "prod__nightly__app" {
		t.Fatalf("unexpected scopedRepoName: %q err=%v", repoName, err)
	}
	if _, err := cf.scopedRepoName("bad__name", "app"); err == nil {
		t.Fatal("expected '__' in automation ID to be rejected")
	}

	tmp := t.TempDir()
	bare := filepath.Join(tmp, "artifacts.git")
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_TERMINAL_PROMPT=0")
	cmd := exec.Command("git", "init", "--bare", "--initial-branch=main", bare)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	gr := &GitRepoStore{
		StoreID:  "team-repo",
		RepoURL:  bare,
		Branch:   "main",
		ExtraEnv: env,
		TokenFn:  func(context.Context, bool) (string, error) { return "ephemeral_tok", nil },
	}
	if err := gr.Probe(context.Background(), "a", "p"); err != nil {
		t.Fatalf("GitRepoStore.Probe: %v", err)
	}
	st, _, err := state.ValidateAndMerge(nil, []byte(`{"cursor":{"seq":7}}`), state.MergeOptions{
		AutomationID: "audit", Project: "app",
	})
	if err != nil {
		t.Fatalf("ValidateAndMerge: %v", err)
	}
	if _, err := gr.Save(context.Background(), st, "", nil); err != nil {
		t.Fatalf("GitRepoStore.Save: %v", err)
	}
	loaded, err := gr.Load(context.Background(), "audit", "app")
	if err != nil || loaded == nil || loaded.RunCount != 1 {
		t.Fatalf("GitRepoStore.Load: %+v err=%v", loaded, err)
	}
}
