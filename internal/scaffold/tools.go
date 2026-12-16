package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	osf "github.com/ifokeev/open-software-factory"
)

const configureSkillTemplatePath = "template/.agents/skills/configure-factory/SKILL.md"

// SupportedTools returns the canonical `--tool` targets accepted by `osf init` and `osf upgrade`.
func SupportedTools() []string {
	return []string{"agents", "codex", "claude", "cursor", "antigravity", "opencode", "copilot", "amp", "windsurf", "kiro", "all", "none"}
}

type toolGroups struct {
	agents   bool
	claude   bool
	cursor   bool
	windsurf bool
	kiro     bool
	none     bool
}

func resolveToolGroups(tools []string) (toolGroups, []string, error) {
	var g toolGroups
	if len(tools) == 0 {
		g.agents = true
		return g, []string{"agents"}, nil
	}

	var canonical []string
	addCanonical := func(name string) {
		if !slices.Contains(canonical, name) {
			canonical = append(canonical, name)
		}
	}

	for _, raw := range tools {
		for _, part := range strings.Split(raw, ",") {
			tok := strings.ToLower(strings.TrimSpace(part))
			if tok == "" {
				continue
			}
			switch tok {
			case "none":
				if len(canonical) > 0 {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.none = true
				addCanonical("none")
			case "all":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.agents = true
				g.claude = true
				g.cursor = true
				g.windsurf = true
				g.kiro = true
				addCanonical("all")
			case "agents", "codex", "antigravity", "agy", "opencode", "open-code", "copilot", "amp":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.agents = true
				addCanonical(tok)
			case "claude", "claude-code":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.claude = true
				addCanonical("claude")
			case "cursor":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.cursor = true
				g.agents = true
				addCanonical("cursor")
			case "windsurf":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.windsurf = true
				g.agents = true
				addCanonical("windsurf")
			case "kiro":
				if g.none {
					return toolGroups{}, nil, fmt.Errorf("--tool none cannot be combined with other tools")
				}
				g.kiro = true
				addCanonical("kiro")
			default:
				return toolGroups{}, nil, fmt.Errorf("unsupported --tool %q (supported: %s)", tok, strings.Join(SupportedTools(), ", "))
			}
		}
	}
	if len(canonical) == 0 {
		g.agents = true
		return g, []string{"agents"}, nil
	}
	return g, canonical, nil
}

type managedFile struct {
	Rel     string
	Content []byte
	Mode    os.FileMode
}

func buildToolFiles(g toolGroups) ([]managedFile, error) {
	if g.none {
		return nil, nil
	}
	skillBytes, err := osf.TemplateFS.ReadFile(configureSkillTemplatePath)
	if err != nil {
		return nil, fmt.Errorf("read embedded %s: %w", configureSkillTemplatePath, err)
	}
	agentsMDBytes, err := osf.TemplateFS.ReadFile("template/AGENTS.md")
	if err != nil {
		return nil, fmt.Errorf("read embedded template/AGENTS.md: %w", err)
	}

	var files []managedFile
	if g.agents {
		files = append(files,
			managedFile{Rel: "AGENTS.md", Content: agentsMDBytes, Mode: 0o644},
			managedFile{Rel: ".agents/skills/configure-factory/SKILL.md", Content: skillBytes, Mode: 0o644},
		)
	}
	if g.claude {
		files = append(files,
			managedFile{Rel: ".claude/rules/osf.md", Content: []byte(claudeRuleMarkdown), Mode: 0o644},
			managedFile{Rel: ".claude/skills/configure-factory/SKILL.md", Content: skillBytes, Mode: 0o644},
		)
	}
	if g.cursor {
		files = append(files,
			managedFile{Rel: ".cursor/rules/osf.mdc", Content: []byte(cursorRuleMDC), Mode: 0o644},
		)
	}
	if g.windsurf {
		files = append(files,
			managedFile{Rel: ".windsurf/rules/osf.md", Content: []byte(windsurfRuleMarkdown), Mode: 0o644},
		)
	}
	if g.kiro {
		files = append(files,
			managedFile{Rel: ".kiro/steering/osf.md", Content: []byte(kiroSteeringMarkdown), Mode: 0o644},
			managedFile{Rel: ".kiro/skills/configure-factory/SKILL.md", Content: skillBytes, Mode: 0o644},
		)
	}
	return files, nil
}

func writeManagedFile(absRoot string, f managedFile, dryRun bool) (state string, err error) {
	dst := filepath.Join(absRoot, filepath.FromSlash(f.Rel))
	existing, readErr := os.ReadFile(dst)
	if readErr == nil {
		if string(existing) == string(f.Content) {
			return "unchanged", nil
		}
		if !dryRun {
			if err := os.WriteFile(dst, f.Content, f.Mode); err != nil {
				return "", err
			}
		}
		return "updated", nil
	}
	if !os.IsNotExist(readErr) {
		return "", readErr
	}
	if !dryRun {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, f.Content, f.Mode); err != nil {
			return "", err
		}
	}
	return "created", nil
}

const claudeRuleMarkdown = `# Open Software Factory (` + "`osfs/0.1`" + `) Control Repository

Use the ` + "`configure-factory`" + ` skill before editing ` + "`factory.yaml`" + `, ` + "`secrets/`" + `, ` + "`triggers/`" + `, ` + "`runtimes/`" + `, ` + "`automations/`" + `, or ` + "`skills/`" + `.

- Run ` + "`osf validate .`" + ` and ` + "`osf doctor secrets .`" + ` after any spec change.
- Never place plaintext tokens or private keys in Git (` + "`factory.yaml`" + `, ` + "`triggers/*.yaml`" + `, or ` + "`secrets/*.yaml`" + `); use ` + "`<provider>://<path>`" + ` URIs or SOPS ` + "`*.enc.yaml`" + `.
- Recompile ` + "`manifest.json`" + ` (` + "`osf compile . --out manifest.json`" + `) before deploying ` + "`cloudflare-ingress/`" + `.
`

const cursorRuleMDC = `---
description: Open Software Factory (osfs/0.1) control-plane YAML/Markdown conventions and validation checks
globs:
  - factory.yaml
  - secrets/**
  - triggers/**
  - runtimes/**
  - automations/**
  - skills/**
alwaysApply: false
---

Use the ` + "`configure-factory`" + ` skill (` + "`.agents/skills/configure-factory/SKILL.md`" + `) before modifying factory specs.

1. Never store plaintext secrets inside ` + "`factory.yaml`" + `, ` + "`triggers/`" + `, or ` + "`secrets/*.yaml`" + `. Use scoped ` + "`<provider>://<path>`" + ` URIs.
2. Validate every change with ` + "`osf validate .`" + ` and ` + "`osf doctor .`" + `.
`

const windsurfRuleMarkdown = `# Open Software Factory (` + "`osfs/0.1`" + `) Rules

- Follow the ` + "`configure-factory`" + ` skill (` + "`.agents/skills/configure-factory/SKILL.md`" + `) when adding projects, triggers, runtimes, secrets providers, or automations.
- Run ` + "`osf validate .`" + ` and ` + "`osf doctor secrets .`" + ` before committing.
- Use ` + "`osf compile . --out manifest.json`" + ` whenever ` + "`triggers/`" + ` or ` + "`automations/`" + ` changes.
`

const kiroSteeringMarkdown = `# Open Software Factory (` + "`osfs/0.1`" + `) Steering

Use the ` + "`configure-factory`" + ` skill before editing any ` + "`osfs/0.1`" + ` configuration file.

- Secrets belong only in scoped external providers (` + "`secrets/*.yaml`" + `) or SOPS-encrypted ` + "`secrets/*.enc.yaml`" + `.
- Validate every change with ` + "`osf validate .`" + ` and ` + "`osf doctor secrets .`" + `.
`
