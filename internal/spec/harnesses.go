package spec

import (
	"slices"
	"strings"
)

var canonicalHarnessAdapters = []string{
	"codex",
	"claude-code",
	"antigravity",
	"muse",
	"deepseek",
	"opencode",
	"gemini",
	"aider",
	"goose",
	"amp",
	"cline",
	"cursor",
	"copilot",
	"custom",
}

var harnessAdapterAliases = map[string]string{
	"":                 "codex",
	"codex":            "codex",
	"claude-code":      "claude-code",
	"claude":           "claude-code",
	"antigravity":      "antigravity",
	"agy":              "antigravity",
	"muse":             "muse",
	"muse-code":        "muse",
	"deepseek":         "deepseek",
	"dsh":              "deepseek",
	"deepseek-harness": "deepseek",
	"opencode":         "opencode",
	"open-code":        "opencode",
	"gemini":           "gemini",
	"gemini-cli":       "gemini",
	"aider":            "aider",
	"goose":            "goose",
	"goose-cli":        "goose",
	"amp":              "amp",
	"ampcode":          "amp",
	"cline":            "cline",
	"cline-cli":        "cline",
	"cursor":           "cursor",
	"cursor-agent":     "cursor",
	"copilot":          "copilot",
	"copilot-cli":      "copilot",
	"github-copilot":   "copilot",
	"custom":           "custom",
	"generic":          "custom",
}

// CanonicalHarnessAdapter maps a harness name or alias to its canonical built-in adapter ID.
func CanonicalHarnessAdapter(name string) (string, bool) {
	canonical, ok := harnessAdapterAliases[strings.ToLower(strings.TrimSpace(name))]
	return canonical, ok
}

// SupportedHarnessAdapters returns a copy of all canonical built-in adapter IDs.
func SupportedHarnessAdapters() []string {
	return slices.Clone(canonicalHarnessAdapters)
}
