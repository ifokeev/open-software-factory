package harness

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// StagedSkills records which global skills were staged vs. overridden by repo-local skills.
type StagedSkills struct {
	CodexHome    string
	StagedGlobal []string
	SkippedLocal []string
	createdFiles []string
	createdDirs  []string
}

// Cleanup restores writable permissions inside the ephemeral CODEX_HOME and removes it.
func (s *StagedSkills) Cleanup() {
	if s == nil || s.CodexHome == "" {
		return
	}
	_ = filepath.WalkDir(s.CodexHome, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o755)
		} else {
			_ = os.Chmod(path, 0o644)
		}
		return nil
	})
	_ = os.RemoveAll(s.CodexHome)
}

// StageSkills creates an isolated harness home, symlinks auth.json from agentAuthDir if present,
// and copies global skills/<slug> read-only unless overridden by repo-local skills directories
// (enforcing repo-local > global precedence).
func StageSkills(factorySkillsDir, targetRepoDir, codexHomeDir, agentAuthDir string) (*StagedSkills, error) {
	if err := os.MkdirAll(codexHomeDir, 0o755); err != nil {
		return nil, fmt.Errorf("create CODEX_HOME %s: %w", codexHomeDir, err)
	}

	res := &StagedSkills{CodexHome: codexHomeDir}

	// Link persistent subscription auth.json without sharing persistent skills/ or history.
	if agentAuthDir != "" {
		authSrc := filepath.Join(agentAuthDir, "auth.json")
		if _, err := os.Stat(authSrc); err == nil {
			authDst := filepath.Join(codexHomeDir, "auth.json")
			_ = os.Remove(authDst)
			if err := os.Symlink(authSrc, authDst); err != nil {
				return res, fmt.Errorf("symlink auth.json: %w", err)
			}
		}
	}

	localOverrides := detectRepoLocalSkills(targetRepoDir)
	skillsDstRoot := filepath.Join(codexHomeDir, "skills")
	if err := os.MkdirAll(skillsDstRoot, 0o755); err != nil {
		return res, fmt.Errorf("create skills root: %w", err)
	}

	if factorySkillsDir == "" {
		return res, nil
	}
	entries, err := os.ReadDir(factorySkillsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, fmt.Errorf("read global skills dir %s: %w", factorySkillsDir, err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		if _, overridden := localOverrides[slug]; overridden {
			res.SkippedLocal = append(res.SkippedLocal, slug)
			continue
		}
		srcDir := filepath.Join(factorySkillsDir, slug)
		dstDir := filepath.Join(skillsDstRoot, slug)
		if err := copyReadOnlyTree(srcDir, dstDir, &res.createdDirs, &res.createdFiles); err != nil {
			res.Cleanup()
			return nil, fmt.Errorf("stage global skill %q: %w", slug, err)
		}
		res.StagedGlobal = append(res.StagedGlobal, slug)
	}

	sort.Strings(res.StagedGlobal)
	sort.Strings(res.SkippedLocal)
	return res, nil
}

func detectRepoLocalSkills(targetRepoDir string) map[string]struct{} {
	found := make(map[string]struct{})
	if targetRepoDir == "" {
		return found
	}
	for _, rel := range []string{
		".agents/skills",
		".codex/skills",
		".claude/skills",
		".gemini/skills",
		".opencode/skills",
		".muse/skills",
		".deepseek/skills",
		".cursor/skills",
		".goose/skills",
		".cline/skills",
	} {
		dir := filepath.Join(targetRepoDir, rel)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				found[e.Name()] = struct{}{}
			}
		}
	}
	return found
}

func copyReadOnlyTree(srcDir, dstDir string, createdDirs, createdFiles *[]string) error {
	var dirsToLock []string

	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstDir, rel)
		if d.IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return err
			}
			dirsToLock = append(dirsToLock, dstPath)
			*createdDirs = append(*createdDirs, dstPath)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o444)
		if info, statErr := d.Info(); statErr == nil && info.Mode()&0o111 != 0 {
			mode = 0o555
		} else if strings.HasPrefix(filepath.ToSlash(rel), "scripts/") {
			mode = 0o555
		}
		if err := os.WriteFile(dstPath, data, mode); err != nil {
			return err
		}
		*createdFiles = append(*createdFiles, dstPath)
		return nil
	})
	if err != nil {
		return err
	}

	// Lock directories bottom-up so nested files were written before removing write bit.
	for i := len(dirsToLock) - 1; i >= 0; i-- {
		_ = os.Chmod(dirsToLock[i], 0o555)
	}
	return nil
}
