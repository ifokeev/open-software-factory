package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/spec"
)

// CheckIngress compiles the Cloudflare manifest and verifies optional compiled manifest parity
// and trigger usage consistency.
func CheckIngress(tree *spec.FactoryTree, manifestPath string) []Finding {
	manifest, err := spec.CompileManifest(tree)
	if err != nil {
		return []Finding{{
			Scope:       ScopeIngress,
			Check:       "ingress.compile",
			Status:      StatusFail,
			Message:     fmt.Sprintf("failed to compile ingress manifest: %v", err),
			Remediation: "Fix triggers or automation references and re-run `osf compile`.",
		}}
	}

	expectedBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return []Finding{{
			Scope:   ScopeIngress,
			Check:   "ingress.compile",
			Status:  StatusFail,
			Message: fmt.Sprintf("marshal compiled manifest: %v", err),
		}}
	}
	expectedBytes = append(expectedBytes, '\n')

	out := []Finding{{
		Scope:   ScopeIngress,
		Check:   "ingress.compile",
		Status:  StatusPass,
		Message: fmt.Sprintf("Compiled %d route(s) and %d cron job(s) (specSha256=%s).", len(manifest.Routes), len(manifest.CronJobs), manifest.SpecSHA256),
	}}

	candidate := strings.TrimSpace(manifestPath)
	explicit := candidate != ""
	if !explicit && tree.RootDir != "" {
		for _, rel := range []string{"manifest.json", filepath.Join("cloudflare-ingress", "src", "manifest.json")} {
			p := filepath.Join(tree.RootDir, rel)
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				candidate = p
				break
			}
		}
	}

	if candidate != "" {
		relName := candidate
		if tree.RootDir != "" {
			if rel, relErr := filepath.Rel(tree.RootDir, candidate); relErr == nil && !strings.HasPrefix(rel, "..") {
				relName = filepath.ToSlash(rel)
			}
		}
		onDisk, readErr := os.ReadFile(candidate)
		if readErr != nil {
			status := StatusFail
			if !explicit {
				status = StatusWarn
			}
			out = append(out, Finding{
				Scope:       ScopeIngress,
				Check:       "ingress.manifest_sync",
				Status:      status,
				File:        relName,
				Message:     fmt.Sprintf("unable to read compiled manifest %s: %v", relName, readErr),
				Remediation: fmt.Sprintf("Run `osf compile . --out %s` to generate the manifest.", relName),
			})
		} else if !bytes.Equal(onDisk, expectedBytes) {
			out = append(out, Finding{
				Scope:       ScopeIngress,
				Check:       "ingress.manifest_sync",
				Status:      StatusFail,
				File:        relName,
				Message:     fmt.Sprintf("%s is out of sync with current factory specs", relName),
				Remediation: fmt.Sprintf("Run `osf compile . --out %s` to update the compiled Cloudflare manifest.", relName),
			})
		} else {
			out = append(out, Finding{
				Scope:   ScopeIngress,
				Check:   "ingress.manifest_sync",
				Status:  StatusPass,
				File:    relName,
				Message: fmt.Sprintf("%s matches compiled spec (%s).", relName, manifest.SpecSHA256),
			})
		}
	}

	// Flag enabled triggers that no enabled automation subscribes to.
	usedTriggers := make(map[string]bool)
	for _, auto := range tree.Automations {
		if !auto.IsEnabled() {
			continue
		}
		for _, trig := range auto.Triggers {
			if trig.Name != "" && trig.Name != "manual" {
				usedTriggers[trig.Name] = true
			}
		}
	}
	for _, trigID := range spec.SortedKeys(tree.Triggers) {
		td := tree.Triggers[trigID]
		if td.IsEnabled() && !usedTriggers[trigID] {
			out = append(out, Finding{
				Scope:       ScopeIngress,
				Check:       "ingress.unused_trigger",
				Status:      StatusWarn,
				File:        "triggers/" + trigID + ".yaml",
				Message:     fmt.Sprintf("trigger %q is enabled but not referenced by any enabled automation", trigID),
				Remediation: fmt.Sprintf("Reference `- name: %s` (or `- %s`) in automations/*.md or set `enabled: false`.", trigID, trigID),
			})
		}
	}

	return out
}
