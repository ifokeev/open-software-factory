package state

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Store abstracts persistence for per-automation cross-run state envelopes and optional artifacts.
type Store interface {
	Load(ctx context.Context, automationID, project string) (*AutomationState, error)
	StageArtifacts(ctx context.Context, automationID, project, destDir string) ([]string, error)
	Save(ctx context.Context, st *AutomationState, artifactsOutDir string, artifactPaths []string) (ref string, err error)
	Reset(ctx context.Context, automationID, project string) error
	List(ctx context.Context) ([]StateSummary, error)
}

// PresignStore is optionally implemented by object-storage backends supporting read-only presigned GET URLs.
type PresignStore interface {
	PresignReadURLs(ctx context.Context, automationID, project string, refs []ArtifactRef, ttl time.Duration) ([]ArtifactRef, error)
}

// ProbeStore is optionally implemented by backends supporting a read-only connectivity and temp-key check.
type ProbeStore interface {
	Probe(ctx context.Context, automationID, project string) error
}

// FileStore persists JSON state and artifact files under a local directory (`--state-dir`).
type FileStore struct {
	BaseDir string
}

func (f *FileStore) stateFilePath(automationID, project string) (string, error) {
	if err := validateIdentifier("automationId", automationID); err != nil {
		return "", err
	}
	if err := validateIdentifier("project", project); err != nil {
		return "", err
	}
	if strings.TrimSpace(f.BaseDir) == "" {
		return "", fmt.Errorf("state BaseDir is required")
	}
	return filepath.Join(f.BaseDir, automationID, project+".json"), nil
}

func (f *FileStore) artifactsDirPath(automationID, project string) (string, error) {
	if err := validateIdentifier("automationId", automationID); err != nil {
		return "", err
	}
	if err := validateIdentifier("project", project); err != nil {
		return "", err
	}
	if strings.TrimSpace(f.BaseDir) == "" {
		return "", fmt.Errorf("state BaseDir is required")
	}
	return filepath.Join(f.BaseDir, automationID, project, "artifacts"), nil
}

func (f *FileStore) Load(_ context.Context, automationID, project string) (*AutomationState, error) {
	p, err := f.stateFilePath(automationID, project)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read state file %s: %w", p, err)
	}
	var st AutomationState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse state file %s: %w", p, err)
	}
	return &st, nil
}

func (f *FileStore) StageArtifacts(_ context.Context, automationID, project, destDir string) ([]string, error) {
	artDir, err := f.artifactsDirPath(automationID, project)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(artDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}

	var staged []string
	err = filepath.WalkDir(artDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(artDir, p)
		if err != nil {
			return err
		}
		cleanRel, err := ValidateRelativePath(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(destDir, filepath.FromSlash(cleanRel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, raw, 0o444); err != nil {
			return err
		}
		staged = append(staged, cleanRel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(staged)
	return staged, nil
}

func (f *FileStore) Save(_ context.Context, st *AutomationState, artifactsOutDir string, artifactPaths []string) (string, error) {
	if st == nil {
		return "", fmt.Errorf("nil state")
	}
	p, err := f.stateFilePath(st.AutomationID, st.Project)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", fmt.Errorf("create state directory: %w", err)
	}

	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')

	tmpFile, err := os.CreateTemp(filepath.Dir(p), ".state-*.json")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	if len(artifactPaths) > 0 && artifactsOutDir != "" {
		artRoot, err := f.artifactsDirPath(st.AutomationID, st.Project)
		if err != nil {
			return "", err
		}
		if err := os.RemoveAll(artRoot); err != nil {
			return "", err
		}
		for _, rel := range artifactPaths {
			cleanRel, err := ValidateRelativePath(rel)
			if err != nil {
				return "", err
			}
			src := filepath.Join(artifactsOutDir, filepath.FromSlash(cleanRel))
			data, err := os.ReadFile(src)
			if err != nil {
				return "", err
			}
			dst := filepath.Join(artRoot, filepath.FromSlash(cleanRel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(dst, data, 0o600); err != nil {
				return "", err
			}
		}
	}

	return p, nil
}

func (f *FileStore) Reset(_ context.Context, automationID, project string) error {
	p, err := f.stateFilePath(automationID, project)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	artDir, err := f.artifactsDirPath(automationID, project)
	if err != nil {
		return err
	}
	return os.RemoveAll(artDir)
}

func (f *FileStore) List(_ context.Context) ([]StateSummary, error) {
	if strings.TrimSpace(f.BaseDir) == "" {
		return nil, fmt.Errorf("state BaseDir is required")
	}
	info, err := os.Stat(f.BaseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}

	var out []StateSummary
	err = filepath.WalkDir(f.BaseDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || filepath.Ext(d.Name()) != ".json" {
			return nil
		}
		rel, err := filepath.Rel(f.BaseDir, p)
		if err != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		// Only load top-level `<automation>/<project>.json`, skip artifact files.
		if len(parts) != 2 {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var st AutomationState
		if err := json.Unmarshal(raw, &st); err != nil {
			return nil
		}
		out = append(out, summarizeState(&st))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AutomationID != out[j].AutomationID {
			return out[i].AutomationID < out[j].AutomationID
		}
		return out[i].Project < out[j].Project
	})
	return out, nil
}
