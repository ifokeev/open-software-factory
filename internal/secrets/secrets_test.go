package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

type mockCmdRunner struct {
	calls []string
	reply map[string]string
}

func (m *mockCmdRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	cmdLine := name + " " + strings.Join(args, " ")
	m.calls = append(m.calls, cmdLine)
	if val, ok := m.reply[cmdLine]; ok {
		return val, nil
	}
	return "mock-secret-value", nil
}

func TestResolveProjectSecretsAndCleanup(t *testing.T) {
	t.Setenv("OSF_DEV_API_TOKEN", "env-secret-123")

	runner := &mockCmdRunner{
		reply: map[string]string{
			"op read --no-newline op://factory-payments-dev/test-db/url":                                                "postgres://app:supersecret@db/prod",
			`sops -d --extract ["certs"]["dev-pem"] ./secrets/dev.enc.yaml`:                                             "-----BEGIN TEST-----\nABC\n-----END TEST-----\n",
			"security find-generic-password -s osf-dev-key1 -a acct1 -w":                                                "keychain-secret-xyz\n",
			"aws secretsmanager get-secret-value --region us-east-1 --secret-id p/k --query SecretString --output text": "aws-secret-999\n",
		},
	}

	reg := NewDefaultRegistry(runner)
	// Override darwin OS on keychain provider for deterministic cross-platform testing.
	reg.Register(&OSKeychainProvider{Runner: runner, OS: "darwin"})

	factory := spec.Factory{
		SecretProviders: map[string]spec.SecretProvider{
			"op-pay": {Type: "1password", Vault: "factory-payments-dev"},
			"sops":   {Type: "sops", File: "./secrets/dev.enc.yaml"},
			"kc":     {Type: "os-keychain", ServicePrefix: "osf-dev"},
			"envp":   {Type: "env", Prefix: "OSF_DEV_"},
			"awsp":   {Type: "aws-secrets-manager", Region: "us-east-1", Prefix: "p/"},
		},
		Projects: map[string]spec.Project{
			"payments": {
				Repo:           "org/payments",
				DefaultRuntime: "vm",
				Secrets: map[string]spec.SecretSpec{
					"DB_URL":    {Ref: "op-pay://test-db/url", Inject: "env"},
					"TLS_CERT":  {Ref: "sops://certs/dev-pem", Inject: "file"},
					"KC_TOKEN":  {Ref: "kc://key1/acct1", Inject: "env"},
					"API_TOKEN": {Ref: "envp://api-token", Inject: "env"},
					"AWS_KEY":   {Ref: "awsp://k", Inject: "env"},
				},
			},
		},
	}

	tmpDir := t.TempDir()
	resolved, err := reg.ResolveProjectSecrets(context.Background(), factory, "payments", tmpDir)
	if err != nil {
		t.Fatalf("ResolveProjectSecrets failed: %v", err)
	}

	if resolved.Env["DB_URL"] != "postgres://app:supersecret@db/prod" {
		t.Fatalf("unexpected DB_URL: %q", resolved.Env["DB_URL"])
	}
	if resolved.Env["API_TOKEN"] != "env-secret-123" {
		t.Fatalf("unexpected API_TOKEN: %q", resolved.Env["API_TOKEN"])
	}
	if resolved.Env["KC_TOKEN"] != "keychain-secret-xyz" {
		t.Fatalf("unexpected KC_TOKEN: %q", resolved.Env["KC_TOKEN"])
	}
	if resolved.Env["AWS_KEY"] != "aws-secret-999" {
		t.Fatalf("unexpected AWS_KEY: %q", resolved.Env["AWS_KEY"])
	}

	certPath := resolved.Env["TLS_CERT"]
	info, err := os.Stat(certPath)
	if err != nil {
		t.Fatalf("expected ephemeral secret file %s: %v", certPath, err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 perms on secret file, got %o", info.Mode().Perm())
	}

	resolved.Cleanup()
	if _, err := os.Stat(certPath); !os.IsNotExist(err) {
		t.Fatalf("expected secret file %s to be deleted after Cleanup", certPath)
	}

	// Ensure path traversal is rejected by provider.
	if _, err := (&OnePasswordProvider{Runner: runner}).Resolve(context.Background(), spec.SecretProvider{Type: "1password", Vault: "v"}, "../other/item"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	if !slices.Contains(runner.calls, "op read --no-newline op://factory-payments-dev/test-db/url") {
		t.Fatalf("expected op read call locked to vault, got %v", runner.calls)
	}
}

func TestRedactingWriterAcrossChunksAndEncodings(t *testing.T) {
	secret := "s3cr3t+tok/en=42"
	b64 := base64.StdEncoding.EncodeToString([]byte(secret))
	esc := url.QueryEscape(secret)

	var out bytes.Buffer
	rw := NewRedactingWriter(&out, map[string]string{
		"MY_SECRET": secret,
	})

	payload := "plain=" + secret + " b64=" + b64 + " url=" + esc + " ok=done\n"
	// Write 3 bytes at a time to verify boundary buffering.
	for i := 0; i < len(payload); i += 3 {
		end := i + 3
		if end > len(payload) {
			end = len(payload)
		}
		if _, err := rw.Write([]byte(payload[i:end])); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	got := out.String()
	for _, leaked := range []string{secret, b64, esc} {
		if strings.Contains(got, leaked) {
			t.Fatalf("secret form %q leaked in output: %q", leaked, got)
		}
	}
	want := "plain=[REDACTED:MY_SECRET] b64=[REDACTED:MY_SECRET] url=[REDACTED:MY_SECRET] ok=done\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExtendedSecretProvidersBitwardenVaultGCP(t *testing.T) {
	runner := &mockCmdRunner{
		reply: map[string]string{
			"bws secret list proj-uuid-1 --output json":                                                   `[{"key":"API_KEY","value":"bws-val-1"},{"key":"OTHER","value":"ignored"}]`,
			"vault kv get -address=https://vault.internal:8200 -mount=kv -field=token factory/dev/github": "hvs.vault-token-1\n",
			"gcloud secrets versions access latest --project=gcp-proj-1 --secret=osf-dev-db-pass":         "gcp-secret-val\n",
		},
	}

	reg := NewDefaultRegistry(runner)
	factory := spec.Factory{
		SecretProviders: map[string]spec.SecretProvider{
			"bw":  {Type: "bitwarden", ProjectID: "proj-uuid-1"},
			"vt":  {Type: "vault", Mount: "kv", Prefix: "factory/dev", Address: "https://vault.internal:8200"},
			"gcp": {Type: "gcp-secret-manager", ProjectID: "gcp-proj-1", Prefix: "osf-dev-"},
		},
		Projects: map[string]spec.Project{
			"app": {
				Repo:           "org/app",
				DefaultRuntime: "vm",
				Secrets: map[string]spec.SecretSpec{
					"BW_KEY":  {Ref: "bw://API_KEY", Inject: "env"},
					"VT_TOK":  {Ref: "vt://github#token", Inject: "env"},
					"DB_PASS": {Ref: "gcp://db/pass", Inject: "env"},
				},
			},
		},
	}

	res, err := reg.ResolveProjectSecrets(context.Background(), factory, "app", t.TempDir())
	if err != nil {
		t.Fatalf("ResolveProjectSecrets failed: %v", err)
	}
	defer res.Cleanup()

	if res.Env["BW_KEY"] != "bws-val-1" || res.Env["VT_TOK"] != "hvs.vault-token-1" || res.Env["DB_PASS"] != "gcp-secret-val" {
		t.Fatalf("unexpected resolved values: %+v", res.Env)
	}
	// Traversal rejected across extended providers.
	if _, err := (&VaultProvider{Runner: runner}).Resolve(context.Background(), spec.SecretProvider{Type: "vault", Mount: "kv", Prefix: "p"}, "../evil"); err == nil {
		t.Fatal("expected traversal path to be rejected by vault provider")
	}
}
