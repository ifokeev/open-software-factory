package bootstrap

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/open-software-factory/open-software-factory/internal/spec"
)

// Transport abstracts remote or local VM command execution (`ssh`, `orb`, `limactl`).
type Transport interface {
	Name() string
	Target() string
	Run(ctx context.Context, script string) (string, error)
	WriteFile(ctx context.Context, path, mode, owner string, content []byte) error
}

// ResolveTarget determines the target host/VM identifier and transport kind.
// Priority: explicit --host -> local orb/lima -> runtime.ssh.host -> MagicDNS (<runtime>.osf.internal) -> tofu output -> runtimeName.
func ResolveTarget(
	runtimeName string,
	rt spec.Runtime,
	hostOverride string,
	tfDir string,
	lookPath func(string) (string, error),
	tofuHostFn func(string) (string, error),
) (target string, transportKind string) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	explicitTransport := ""
	if rt.SSH != nil && rt.SSH.Transport != "" && rt.SSH.Transport != "auto" {
		explicitTransport = rt.SSH.Transport
	}
	transportKind = explicitTransport
	if transportKind == "" {
		transportKind = "ssh"
	}

	if hostOverride != "" {
		return hostOverride, transportKind
	}

	if rt.Location == "local" && explicitTransport != "ssh" {
		if _, err := lookPath("orb"); err == nil && (explicitTransport == "" || explicitTransport == "orb") {
			return runtimeName, "orb"
		}
		if _, err := lookPath("limactl"); err == nil && (explicitTransport == "" || explicitTransport == "lima") {
			return runtimeName, "lima"
		}
	}

	if rt.SSH != nil && rt.SSH.Host != "" {
		return rt.SSH.Host, transportKind
	}
	if tfDir != "" && tofuHostFn != nil {
		if h, err := tofuHostFn(tfDir); err == nil && strings.TrimSpace(h) != "" {
			return strings.TrimSpace(h), transportKind
		}
	}
	if rt.Location == "remote" {
		return runtimeName + ".osf.internal", transportKind
	}
	return runtimeName, transportKind
}

// NewTransport constructs the concrete Transport for a resolved target and kind.
func NewTransport(kind, target, user string) (Transport, error) {
	if user == "" {
		user = "osf-admin"
	}
	switch kind {
	case "ssh", "":
		return &SSHTransport{Host: target, User: user}, nil
	case "orb":
		return &OrbTransport{VM: target, User: user}, nil
	case "lima":
		return &LimaTransport{VM: target, User: user}, nil
	default:
		return nil, fmt.Errorf("unsupported transport %q", kind)
	}
}

// SSHTransport executes commands over native `ssh` (inheriting SSH_AUTH_SOCK for 1Password SSH Agent / YubiKey / Tailscale SSH).
type SSHTransport struct {
	Host string
	User string
}

func (t *SSHTransport) Name() string   { return "ssh" }
func (t *SSHTransport) Target() string { return t.User + "@" + t.Host }

func (t *SSHTransport) Run(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", t.Target(), "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	return runAndCapture(cmd)
}

func (t *SSHTransport) WriteFile(ctx context.Context, path, mode, owner string, content []byte) error {
	return writeFileViaTransport(ctx, t, path, mode, owner, content)
}

// OrbTransport executes commands inside a local OrbStack Linux VM (`orb -m <vm> -u <user>`).
type OrbTransport struct {
	VM   string
	User string
}

func (t *OrbTransport) Name() string   { return "orb" }
func (t *OrbTransport) Target() string { return t.VM }

func (t *OrbTransport) Run(ctx context.Context, script string) (string, error) {
	args := []string{"-m", t.VM}
	if t.User != "" {
		args = append(args, "-u", t.User)
	}
	args = append(args, "bash", "-s")
	cmd := exec.CommandContext(ctx, "orb", args...)
	cmd.Stdin = strings.NewReader(script)
	return runAndCapture(cmd)
}

func (t *OrbTransport) WriteFile(ctx context.Context, path, mode, owner string, content []byte) error {
	return writeFileViaTransport(ctx, t, path, mode, owner, content)
}

// LimaTransport executes commands inside a local Lima VM (`limactl shell <vm>`).
type LimaTransport struct {
	VM   string
	User string
}

func (t *LimaTransport) Name() string   { return "lima" }
func (t *LimaTransport) Target() string { return t.VM }

func (t *LimaTransport) Run(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "limactl", "shell", t.VM, "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	return runAndCapture(cmd)
}

func (t *LimaTransport) WriteFile(ctx context.Context, path, mode, owner string, content []byte) error {
	return writeFileViaTransport(ctx, t, path, mode, owner, content)
}

func writeFileViaTransport(ctx context.Context, tr Transport, path, mode, owner string, content []byte) error {
	marker := "OSF_EOF_7F9A2C"
	script := fmt.Sprintf(`set -euo pipefail
sudo install -d -m 0755 -o root -g root "$(dirname %s)"
tmp=$(mktemp)
cat <<'%s' > "$tmp"
%s
%s
sudo install -m %s -o %s "$tmp" %s
rm -f "$tmp"
`, ShellQuote(path), marker, strings.TrimSuffix(string(content), "\n"), marker, mode, ownerArg(owner), ShellQuote(path))
	_, err := tr.Run(ctx, script)
	return err
}

func ownerArg(owner string) string {
	user, group, ok := strings.Cut(owner, ":")
	if !ok {
		return ShellQuote(owner)
	}
	return ShellQuote(user) + " -g " + ShellQuote(group)
}

// ShellQuote wraps s in POSIX single quotes safely.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func runAndCapture(cmd *exec.Cmd) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%s failed: %s", cmd.Path, msg)
	}
	return stdout.String(), nil
}

// TofuOutputHost reads `ssh_host` output via `tofu` or `terraform` in tfDir.
func TofuOutputHost(tfDir string) (string, error) {
	bin := "tofu"
	if _, err := exec.LookPath(bin); err != nil {
		bin = "terraform"
	}
	cmd := exec.Command(bin, "-chdir="+tfDir, "output", "-raw", "ssh_host")
	return runAndCapture(cmd)
}
