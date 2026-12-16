package security_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolchainPins_CrossRepoConsistency(t *testing.T) {
	root := filepath.Join("..", "..")

	// 1. Both installer copies must remain byte-for-byte identical.
	scriptInstall, err := os.ReadFile(filepath.Join(root, "scripts", "install.sh"))
	if err != nil {
		t.Fatalf("read scripts/install.sh: %v", err)
	}
	siteInstall, err := os.ReadFile(filepath.Join(root, "site", "public", "install.sh"))
	if err != nil {
		t.Fatalf("read site/public/install.sh: %v", err)
	}
	if !bytes.Equal(scriptInstall, siteInstall) {
		t.Fatal("scripts/install.sh and site/public/install.sh drifted out of sync")
	}

	// 2. ci.yml and release.yml must derive Go version from go.mod, and ci.yml/deploy-site.yml must share Node 22.
	for _, wf := range []string{"ci.yml", "release.yml"} {
		raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", wf))
		if err != nil {
			t.Fatalf("read workflow %s: %v", wf, err)
		}
		if !strings.Contains(string(raw), "go-version-file: go.mod") {
			t.Fatalf("workflow %s must pin Go version via go-version-file: go.mod", wf)
		}
	}
	for _, wf := range []string{"ci.yml", "deploy-site.yml"} {
		raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", wf))
		if err != nil {
			t.Fatalf("read workflow %s: %v", wf, err)
		}
		if !strings.Contains(string(raw), `node-version: "22"`) {
			t.Fatalf("workflow %s must pin Node.js 22 consistently", wf)
		}
	}

	// 3. Shared Cloudflare/Vite devDependencies between cloudflare-ingress and site must stay aligned.
	type pkgJSON struct {
		DevDependencies map[string]string `json:"devDependencies"`
	}
	readPkg := func(rel string) pkgJSON {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		var pkg pkgJSON
		if err := json.Unmarshal(raw, &pkg); err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		return pkg
	}
	ingressPkg := readPkg(filepath.Join("cloudflare-ingress", "package.json"))
	sitePkg := readPkg(filepath.Join("site", "package.json"))

	for _, dep := range []string{"cf", "@cloudflare/vite-plugin", "vite", "typescript"} {
		a := ingressPkg.DevDependencies[dep]
		b := sitePkg.DevDependencies[dep]
		if a == "" || a != b {
			t.Fatalf("devDependency %q drifted between cloudflare-ingress (%q) and site (%q)", dep, a, b)
		}
	}
}
