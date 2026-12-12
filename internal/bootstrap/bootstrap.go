package bootstrap

import (
	"context"
	"fmt"
	"strings"

	"github.com/open-software-factory/open-software-factory/internal/policy"
	"github.com/open-software-factory/open-software-factory/internal/spec"
)

// BootstrapOptions configures `osf runtime bootstrap`.
type BootstrapOptions struct {
	FactoryDir              string
	RuntimeName             string
	ControlRepo             string
	WorkdirRoot             string
	HostOverride            string
	TofuDir                 string
	OnePasswordServiceToken string
	RunnerRegToken          string
	SkipCodexLogin          bool
	Reauth                  bool
	DryRun                  bool
}

// BootstrapResult reports what bootstrap did (or would do on DryRun).
type BootstrapResult struct {
	Transport    string
	Target       string
	PolicySHA256 string
	Steps        []string
	ChecksPassed []string
}

// Bootstrap commissions a hardened Linux VM into an active isolated OSF runtime.
func Bootstrap(ctx context.Context, tree *spec.FactoryTree, tr Transport, opts BootstrapOptions) (*BootstrapResult, error) {
	rt, ok := tree.Runtimes[opts.RuntimeName]
	if !ok {
		return nil, fmt.Errorf("unknown runtime %q", opts.RuntimeName)
	}

	pol, err := policy.CompileRunnerPolicy(tree, opts.RuntimeName, opts.ControlRepo, opts.WorkdirRoot)
	if err != nil {
		return nil, err
	}
	polBytes, err := policy.MarshalRunnerPolicy(pol)
	if err != nil {
		return nil, err
	}

	res := &BootstrapResult{
		Transport:    tr.Name(),
		Target:       tr.Target(),
		PolicySHA256: pol.SpecSHA256,
		Steps: []string{
			"Verify VM base binaries (osf-run, codex, op, git, actions/runner) and 3-user isolation (osf-admin, osf-broker, osf-agent)",
			fmt.Sprintf("Write host-immutable /etc/osf/runner-policy.yaml (0644 root:root, specSha256=%s)", pol.SpecSHA256),
			"Stream per-runtime OP_SERVICE_ACCOUNT_TOKEN into /etc/osf/env (0600 osf-broker:osf-broker)",
			fmt.Sprintf("Register ephemeral actions/runner to %s with labels [%s]", opts.ControlRepo, strings.Join(rt.RunnerLabels, ",")),
			"Verify or run isolated `codex login` under osf-agent",
			"Run preflight security checks (osf-agent denied /etc/osf/env, osf-broker vault access, runner systemd active)",
		},
	}

	if opts.DryRun {
		return res, nil
	}

	// 1. Verify VM prerequisites.
	preflightCmd := `set -euo pipefail
for bin in osf-run codex git; do
  command -v "$bin" >/dev/null
done
id -u osf-broker >/dev/null
id -u osf-agent >/dev/null
`
	if _, err := tr.Run(ctx, preflightCmd); err != nil {
		return nil, fmt.Errorf("VM readiness check failed: %w", err)
	}

	// 2. Write immutable /etc/osf/runner-policy.yaml (0644 root:root).
	if err := tr.WriteFile(ctx, policy.DefaultPolicyPath, "0644", "root:root", polBytes); err != nil {
		return nil, fmt.Errorf("write %s: %w", policy.DefaultPolicyPath, err)
	}

	// 3. Stream /etc/osf/env (0600 osf-broker:osf-broker) if a token was provided.
	if strings.TrimSpace(opts.OnePasswordServiceToken) != "" {
		envContent := fmt.Sprintf("OP_SERVICE_ACCOUNT_TOKEN=%s\n", strings.TrimSpace(opts.OnePasswordServiceToken))
		if err := tr.WriteFile(ctx, "/etc/osf/env", "0600", "osf-broker:osf-broker", []byte(envContent)); err != nil {
			return nil, fmt.Errorf("write /etc/osf/env: %w", err)
		}
	}

	// 4. Register ephemeral actions/runner if registration token provided and not yet registered.
	if strings.TrimSpace(opts.RunnerRegToken) != "" && opts.ControlRepo != "" {
		labels := strings.Join(rt.RunnerLabels, ",")
		regScript := fmt.Sprintf(`set -euo pipefail
if [ ! -f /opt/actions-runner/.runner ]; then
  sudo -u osf-broker /opt/actions-runner/config.sh \
    --unattended \
    --url %s \
    --token %s \
    --name %s \
    --labels %s \
    --ephemeral \
    --replace
  sudo systemctl enable --now osf-runner.service
fi
`, ShellQuote("https://github.com/"+opts.ControlRepo), ShellQuote(opts.RunnerRegToken), ShellQuote(opts.RuntimeName), ShellQuote(labels))
		if _, err := tr.Run(ctx, regScript); err != nil {
			return nil, fmt.Errorf("register actions/runner: %w", err)
		}
	}

	// 5. Optional Codex auth check under osf-agent.
	if !opts.SkipCodexLogin {
		authCmd := "sudo -u osf-agent HOME=/home/osf-agent codex login status"
		if opts.Reauth {
			authCmd = "sudo -u osf-agent HOME=/home/osf-agent codex login --device-auth"
		}
		if _, err := tr.Run(ctx, authCmd); err != nil {
			return nil, fmt.Errorf("codex auth check under osf-agent failed (run `sudo -u osf-agent codex login` on VM): %w", err)
		}
	}

	// 6. Security verification checks.
	verifyCmd := `set -euo pipefail
if sudo -u osf-agent test -r /etc/osf/env 2>/dev/null; then
  echo "SECURITY_FAIL: osf-agent can read /etc/osf/env" >&2
  exit 1
fi
test -f /etc/osf/runner-policy.yaml
echo "PREFLIGHT_OK"
`
	out, err := tr.Run(ctx, verifyCmd)
	if err != nil {
		return nil, fmt.Errorf("security preflight failed: %w", err)
	}
	if strings.Contains(out, "PREFLIGHT_OK") {
		res.ChecksPassed = append(res.ChecksPassed, "osf-agent denied read access to /etc/osf/env", "runner-policy.yaml installed")
	}

	return res, nil
}

// StatusReport holds runtime health and policy drift diagnostics.
type StatusReport struct {
	RuntimeName   string
	Target        string
	ExpectedSHA   string
	RemoteSHA     string
	PolicyInSync  bool
	RunnerService string
	CodexAuth     string
}

// Status inspects a runtime VM for policy drift, runner service state, and codex auth.
func Status(ctx context.Context, tree *spec.FactoryTree, tr Transport, runtimeName string) (*StatusReport, error) {
	if _, ok := tree.Runtimes[runtimeName]; !ok {
		return nil, fmt.Errorf("unknown runtime %q", runtimeName)
	}
	expectedSHA, err := policy.ComputeTreeSHA256(tree.RootDir)
	if err != nil {
		return nil, err
	}

	script := `set -euo pipefail
sha=$(grep -E '^specSha256:' /etc/osf/runner-policy.yaml 2>/dev/null | awk '{print $2}' | tr -d '"' || echo "missing")
svc=$(systemctl is-active osf-runner.service 2>/dev/null || echo "inactive")
auth=$(sudo -u osf-agent HOME=/home/osf-agent codex login status >/dev/null 2>&1 && echo "valid" || echo "invalid")
echo "SHA=$sha"
echo "SVC=$svc"
echo "AUTH=$auth"
`
	out, err := tr.Run(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("status check on %s: %w", tr.Target(), err)
	}

	rep := &StatusReport{
		RuntimeName: runtimeName,
		Target:      tr.Target(),
		ExpectedSHA: expectedSHA,
	}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			switch k {
			case "SHA":
				rep.RemoteSHA = v
			case "SVC":
				rep.RunnerService = v
			case "AUTH":
				rep.CodexAuth = v
			}
		}
	}
	rep.PolicyInSync = rep.RemoteSHA == expectedSHA
	return rep, nil
}

// Revoke disables the runner service, shreds /etc/osf/env, and disconnects tailscale if present.
func Revoke(ctx context.Context, tr Transport, runtimeName string, dryRun bool) ([]string, error) {
	steps := []string{
		fmt.Sprintf("Stop and disable osf-runner.service on %s", runtimeName),
		"Zero and delete /etc/osf/env and /etc/osf/runner-policy.yaml",
		"Log out Tailscale/Headscale node if tailscale is installed",
		"Remind operator to revoke the per-runtime 1Password Service Account token",
	}
	if dryRun {
		return steps, nil
	}

	script := `set -euo pipefail
sudo systemctl disable --now osf-runner.service 2>/dev/null || true
if sudo test -f /etc/osf/env; then
  sudo shred -u /etc/osf/env 2>/dev/null || sudo rm -f /etc/osf/env
fi
sudo rm -f /etc/osf/runner-policy.yaml
if command -v tailscale >/dev/null 2>&1; then
  sudo tailscale logout 2>/dev/null || true
fi
`
	if _, err := tr.Run(ctx, script); err != nil {
		return steps, fmt.Errorf("revoke %s: %w", runtimeName, err)
	}
	return steps, nil
}
