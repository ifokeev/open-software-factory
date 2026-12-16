package completions

import (
	"slices"
	"strings"
	"testing"
)

func TestGenerateScriptsAndDynamicCandidates(t *testing.T) {
	for _, sh := range []string{"bash", "zsh", "fish"} {
		script, err := Generate(sh)
		if err != nil {
			t.Fatalf("Generate(%q): %v", sh, err)
		}
		if !strings.Contains(script, "osf __complete") {
			t.Fatalf("expected dynamic completion hook in %s script", sh)
		}
	}
	if _, err := Generate("csh"); err == nil {
		t.Fatal("expected unsupported shell error")
	}

	scopes := DynamicCandidates("doctor-scopes", "../../template")
	if !slices.Contains(scopes, "secrets") || !slices.Contains(scopes, "providers") {
		t.Fatalf("unexpected doctor-scopes: %v", scopes)
	}
	autos := DynamicCandidates("automations", "../../template")
	if !slices.Contains(autos, "fix-issue") {
		t.Fatalf("expected fix-issue automation from template, got %v", autos)
	}
	rts := DynamicCandidates("runtimes", "../../template")
	if !slices.Contains(rts, "local") {
		t.Fatalf("expected local runtime from template, got %v", rts)
	}
}
