package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseFrontmatter splits a Markdown file with `---` YAML frontmatter fences into raw YAML and body.
func ParseFrontmatter(raw string) (frontmatterYAML string, body string, err error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	if !strings.HasPrefix(normalized, "---\n") {
		return "", "", fmt.Errorf("missing opening '---' YAML frontmatter fence")
	}
	rest := normalized[len("---\n"):]
	// Handle empty frontmatter `---\n---\n`.
	if strings.HasPrefix(rest, "---\n") || rest == "---" {
		if rest == "---" {
			return "", "", nil
		}
		return "", strings.TrimPrefix(rest, "---\n"), nil
	}

	idx := strings.Index(rest, "\n---\n")
	if idx >= 0 {
		return rest[:idx], rest[idx+len("\n---\n"):], nil
	}
	if strings.HasSuffix(rest, "\n---") {
		return rest[:len(rest)-len("\n---")], "", nil
	}
	return "", "", fmt.Errorf("missing closing '---' YAML frontmatter fence")
}

// LoadFactoryTree reads factory.yaml, runtimes/*.yaml, automations/*.md, and skills/*/SKILL.md
// without enforcing schema or cross-file rules (see ValidateTree).
func LoadFactoryTree(rootDir string) (*FactoryTree, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve factory root: %w", err)
	}

	tree := &FactoryTree{
		RootDir:     absRoot,
		Runtimes:    make(map[string]Runtime),
		Automations: make(map[string]Automation),
		Skills:      make(map[string]Skill),
	}

	factoryBytes, err := os.ReadFile(filepath.Join(absRoot, "factory.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read factory.yaml: %w", err)
	}
	if err := yaml.Unmarshal(factoryBytes, &tree.Factory); err != nil {
		return nil, fmt.Errorf("parse factory.yaml: %w", err)
	}

	if err := loadRuntimes(absRoot, tree.Runtimes); err != nil {
		return nil, err
	}
	if err := loadAutomations(absRoot, tree.Automations); err != nil {
		return nil, err
	}
	if err := loadSkills(absRoot, tree.Skills); err != nil {
		return nil, err
	}

	return tree, nil
}

func loadRuntimes(root string, out map[string]Runtime) error {
	dir := filepath.Join(root, "runtimes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read runtimes/: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".yaml")
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return fmt.Errorf("read runtimes/%s: %w", entry.Name(), err)
		}
		var rt Runtime
		if err := yaml.Unmarshal(raw, &rt); err != nil {
			return fmt.Errorf("parse runtimes/%s: %w", entry.Name(), err)
		}
		rt.Name = name
		out[name] = rt
	}
	return nil
}

func loadAutomations(root string, out map[string]Automation) error {
	dir := filepath.Join(root, "automations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read automations/: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".md")
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return fmt.Errorf("read automations/%s: %w", entry.Name(), err)
		}
		fm, body, err := ParseFrontmatter(string(raw))
		if err != nil {
			return fmt.Errorf("automations/%s: %w", entry.Name(), err)
		}
		var auto Automation
		if err := yaml.Unmarshal([]byte(fm), &auto); err != nil {
			return fmt.Errorf("parse automations/%s frontmatter: %w", entry.Name(), err)
		}
		auto.ID = id
		auto.Prompt = strings.TrimSpace(body)
		out[id] = auto
	}
	return nil
}

func loadSkills(root string, out map[string]Skill) error {
	dir := filepath.Join(root, "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read skills/: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		skillDir := filepath.Join(dir, slug)
		raw, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("skills/%s is missing SKILL.md", slug)
			}
			return fmt.Errorf("read skills/%s/SKILL.md: %w", slug, err)
		}
		fm, body, err := ParseFrontmatter(string(raw))
		if err != nil {
			return fmt.Errorf("skills/%s/SKILL.md: %w", slug, err)
		}
		var meta SkillFrontmatter
		if err := yaml.Unmarshal([]byte(fm), &meta); err != nil {
			return fmt.Errorf("parse skills/%s/SKILL.md frontmatter: %w", slug, err)
		}
		out[slug] = Skill{
			Slug:        slug,
			Dir:         skillDir,
			Name:        strings.TrimSpace(meta.Name),
			Description: strings.TrimSpace(meta.Description),
			Body:        strings.TrimSpace(body),
		}
	}
	return nil
}

// SortedKeys returns map keys in deterministic lexicographical order.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
