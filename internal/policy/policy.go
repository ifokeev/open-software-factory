package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/spec"
	"gopkg.in/yaml.v3"
)

// DefaultPolicyPath is the host-immutable policy file location on provisioned VMs.
const DefaultPolicyPath = "/etc/osf/runner-policy.yaml"

// MasterSecretEnvVars lists host-only credential variables that MUST be stripped
// before launching any untrusted coding agent process.
var MasterSecretEnvVars = []string{
	"OP_SERVICE_ACCOUNT_TOKEN",
	"OP_CONNECT_TOKEN",
	"OP_SESSION",
	"SOPS_AGE_KEY",
	"SOPS_AGE_KEY_FILE",
	"AWS_SECRET_ACCESS_KEY",
	"AWS_SESSION_TOKEN",
	"BWS_ACCESS_TOKEN",
	"VAULT_TOKEN",
	"GOOGLE_APPLICATION_CREDENTIALS",
	"GITHUB_APP_PRIVATE_KEY",
	"GH_TOKEN",
	"GITHUB_TOKEN",
}

// CompileRunnerPolicy builds a RunnerPolicy for a given runtime from a validated FactoryTree.
func CompileRunnerPolicy(tree *spec.FactoryTree, runtimeName, controlRepo, workdirRoot string) (*spec.RunnerPolicy, error) {
	rt, ok := tree.Runtimes[runtimeName]
	if !ok {
		return nil, fmt.Errorf("unknown runtime %q", runtimeName)
	}
	if workdirRoot == "" {
		workdirRoot = "/var/lib/osf/work"
	}

	repos := make([]string, 0, len(rt.Projects))
	for _, projID := range rt.Projects {
		proj, ok := tree.Factory.Projects[projID]
		if !ok {
			return nil, fmt.Errorf("runtime %q references unknown project %q", runtimeName, projID)
		}
		repos = append(repos, proj.Repo)
	}
	sort.Strings(repos)

	actors := append([]int64(nil), tree.Factory.GitHub.AllowedActorIds...)
	sort.Slice(actors, func(i, j int) bool { return actors[i] < actors[j] })

	harnesses := make(map[string]string, len(rt.Harnesses))
	for k, h := range rt.Harnesses {
		harnesses[k] = h.Command
	}

	specHash, err := ComputeTreeSHA256(tree.RootDir)
	if err != nil {
		return nil, err
	}

	return &spec.RunnerPolicy{
		SchemaVersion:    spec.SchemaVersion,
		RuntimeName:      runtimeName,
		ControlRepo:      controlRepo,
		AllowedRepos:     repos,
		AllowedActorIds:  actors,
		AllowedHarnesses: harnesses,
		WorkdirRoot:      workdirRoot,
		BranchPrefix:     tree.Factory.GitHub.BranchPrefix,
		DraftPROnly:      tree.Factory.GitHub.DraftPROnly,
		SpecSHA256:       specHash,
	}, nil
}

// ComputeTreeSHA256 hashes factory.yaml, secrets/*.yaml, triggers/*.yaml, runtimes/*.yaml,
// automations/*.md, and skills/*/SKILL.md in deterministic path order so drift between local
// policy and Git control repo is detectable.
func ComputeTreeSHA256(rootDir string) (string, error) {
	var paths []string
	candidates := []string{
		filepath.Join(rootDir, "factory.yaml"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	for _, glob := range []string{
		filepath.Join(rootDir, "secrets", "*.yaml"),
		filepath.Join(rootDir, "triggers", "*.yaml"),
		filepath.Join(rootDir, "runtimes", "*.yaml"),
		filepath.Join(rootDir, "automations", "*.md"),
		filepath.Join(rootDir, "skills", "*", "SKILL.md"),
	} {
		matches, err := filepath.Glob(glob)
		if err != nil {
			return "", err
		}
		paths = append(paths, matches...)
	}
	sort.Strings(paths)

	h := sha256.New()
	for _, p := range paths {
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// LoadRunnerPolicy reads and schema-validates a runner-policy.yaml file.
func LoadRunnerPolicy(path string) (*spec.RunnerPolicy, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read runner policy %s: %w", path, err)
	}
	if err := spec.ValidateRunnerPolicyYAML(raw); err != nil {
		return nil, fmt.Errorf("invalid runner policy %s: %w", path, err)
	}
	var pol spec.RunnerPolicy
	if err := yaml.Unmarshal(raw, &pol); err != nil {
		return nil, fmt.Errorf("decode runner policy %s: %w", path, err)
	}
	return &pol, nil
}

// MarshalRunnerPolicy serializes a RunnerPolicy to YAML and validates it against the JSON Schema.
func MarshalRunnerPolicy(pol *spec.RunnerPolicy) ([]byte, error) {
	raw, err := yaml.Marshal(pol)
	if err != nil {
		return nil, err
	}
	if err := spec.ValidateRunnerPolicyYAML(raw); err != nil {
		return nil, fmt.Errorf("generated runner policy failed schema validation: %w", err)
	}
	return raw, nil
}

// RunCheckRequest represents the execution parameters checked against RunnerPolicy.
type RunCheckRequest struct {
	Repo        string
	ActorID     int64
	HarnessName string
	Command     string
	Workdir     string
}

// VerifyRun enforces that an execution request conforms to the immutable RunnerPolicy.
func VerifyRun(pol *spec.RunnerPolicy, req RunCheckRequest) error {
	if pol == nil {
		return fmt.Errorf("runner policy is required")
	}
	if !slices.Contains(pol.AllowedRepos, req.Repo) {
		return fmt.Errorf("policy denied: repository %q is not in allowedRepos %v", req.Repo, pol.AllowedRepos)
	}
	if req.ActorID <= 0 || !slices.Contains(pol.AllowedActorIds, req.ActorID) {
		return fmt.Errorf("policy denied: actorId %d is not in allowedActorIds", req.ActorID)
	}
	allowedCmd, ok := pol.AllowedHarnesses[req.HarnessName]
	if !ok {
		return fmt.Errorf("policy denied: harness %q is not in allowedHarnesses", req.HarnessName)
	}
	if req.Command != "" && allowedCmd != req.Command {
		return fmt.Errorf("policy denied: harness command %q does not match policy command %q", req.Command, allowedCmd)
	}
	if req.Workdir != "" && pol.WorkdirRoot != "" {
		absRoot, err := filepath.Abs(pol.WorkdirRoot)
		if err != nil {
			return fmt.Errorf("resolve policy workdirRoot: %w", err)
		}
		absWorkdir, err := filepath.Abs(req.Workdir)
		if err != nil {
			return fmt.Errorf("resolve workdir: %w", err)
		}
		rel, err := filepath.Rel(absRoot, absWorkdir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("policy denied: workdir %q escapes workdirRoot %q", absWorkdir, absRoot)
		}
	}
	return nil
}

// ScrubMasterEnv strips all master secret-provider / GitHub App tokens from an environment slice
// and merges explicit per-run key=value pairs.
func ScrubMasterEnv(baseEnv []string, extra map[string]string) []string {
	blocked := make(map[string]struct{}, len(MasterSecretEnvVars))
	for _, k := range MasterSecretEnvVars {
		blocked[k] = struct{}{}
	}
	// Never pass OS-level OP_*, SOPS_*, or AWS_SECRET* tokens into the agent.
	outMap := make(map[string]string, len(baseEnv)+len(extra))
	for _, entry := range baseEnv {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, isBlocked := blocked[k]; isBlocked {
			continue
		}
		if strings.HasPrefix(k, "OP_") || strings.HasPrefix(k, "SOPS_") ||
			strings.HasPrefix(k, "BWS_") || strings.HasPrefix(k, "VAULT_") {
			continue
		}
		outMap[k] = v
	}
	for k, v := range extra {
		if _, isBlocked := blocked[k]; isBlocked {
			continue
		}
		outMap[k] = v
	}
	keys := make([]string, 0, len(outMap))
	for k := range outMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+outMap[k])
	}
	return out
}
