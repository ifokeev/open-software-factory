package scaffold

import (
	"fmt"
	"os"
	"path/filepath"

	osf "github.com/ifokeev/open-software-factory"
)

// UpgradeOptions controls `osf upgrade` inside an existing factory repository.
type UpgradeOptions struct {
	Tools     []string
	Workflows bool
	Force     bool
	DryRun    bool
}

// UpgradeResult reports files created, updated, or already up to date.
type UpgradeResult struct {
	FactoryDir string   `json:"factoryDir"`
	Tools      []string `json:"tools,omitempty"`
	Created    []string `json:"created,omitempty"`
	Updated    []string `json:"updated,omitempty"`
	Unchanged  []string `json:"unchanged,omitempty"`
	DryRun     bool     `json:"dryRun"`
}

// Upgrade refreshes bundled operator skills, tool rules, and optional GitHub workflows
// inside an existing factory repository without touching user factory config, automations,
// triggers, runtimes, or secrets.
func Upgrade(targetDir string, opts UpgradeOptions) (*UpgradeResult, error) {
	if targetDir == "" {
		targetDir = "."
	}
	absDir, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, fmt.Errorf("resolve target dir: %w", err)
	}
	if _, err := os.Stat(filepath.Join(absDir, "factory.yaml")); err != nil {
		return nil, fmt.Errorf("%s is not an Open Software Factory repository (missing factory.yaml)", absDir)
	}

	var g toolGroups
	var appliedTools []string
	if len(opts.Tools) > 0 {
		g, appliedTools, err = resolveToolGroups(opts.Tools)
		if err != nil {
			return nil, err
		}
	} else {
		g = detectInstalledToolGroups(absDir)
	}

	files, err := buildToolFiles(g)
	if err != nil {
		return nil, err
	}

	res := &UpgradeResult{
		FactoryDir: absDir,
		Tools:      appliedTools,
		DryRun:     opts.DryRun,
	}

	record := func(rel, state string) {
		switch state {
		case "created":
			res.Created = append(res.Created, rel)
		case "updated":
			res.Updated = append(res.Updated, rel)
		case "unchanged":
			res.Unchanged = append(res.Unchanged, rel)
		}
	}

	for _, f := range files {
		if f.Rel == "AGENTS.md" && !opts.Force {
			if _, statErr := os.Stat(filepath.Join(absDir, "AGENTS.md")); statErr == nil {
				res.Unchanged = append(res.Unchanged, f.Rel)
				continue
			}
		}
		state, err := writeManagedFile(absDir, f, opts.DryRun)
		if err != nil {
			return nil, fmt.Errorf("upgrade %s: %w", f.Rel, err)
		}
		record(f.Rel, state)
	}

	if opts.Workflows {
		for _, wf := range []string{
			".github/workflows/validate-factory.yml",
			".github/workflows/factory-dispatch.yml",
			".github/workflows/deploy-ingress.yml",
		} {
			raw, readErr := osf.TemplateFS.ReadFile("template/" + wf)
			if readErr != nil {
				continue
			}
			state, writeErr := writeManagedFile(absDir, managedFile{
				Rel:     wf,
				Content: raw,
				Mode:    0o644,
			}, opts.DryRun)
			if writeErr != nil {
				return nil, fmt.Errorf("upgrade workflow %s: %w", wf, writeErr)
			}
			record(wf, state)
		}
	}

	return res, nil
}

func detectInstalledToolGroups(absDir string) toolGroups {
	var g toolGroups
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(absDir, filepath.FromSlash(rel)))
		return err == nil
	}
	if exists("AGENTS.md") || exists(".agents/skills/configure-factory/SKILL.md") {
		g.agents = true
	}
	if exists(".claude") {
		g.claude = true
	}
	if exists(".cursor") {
		g.cursor = true
	}
	if exists(".windsurf") {
		g.windsurf = true
	}
	if exists(".kiro") {
		g.kiro = true
	}
	if !g.agents && !g.claude && !g.cursor && !g.windsurf && !g.kiro {
		g.agents = true
	}
	return g
}
