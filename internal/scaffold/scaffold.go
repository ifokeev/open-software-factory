package scaffold

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	osf "github.com/open-software-factory/open-software-factory"
)

// Init writes the embedded starter factory template into targetDir.
// It refuses to write into a non-empty directory unless force is true.
func Init(targetDir string, force bool) ([]string, error) {
	absDir, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, fmt.Errorf("resolve target dir: %w", err)
	}

	if entries, err := os.ReadDir(absDir); err == nil {
		if len(entries) > 0 && !force {
			return nil, fmt.Errorf("directory %s is not empty (pass --force to overwrite)", absDir)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect target dir: %w", err)
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create target dir: %w", err)
	}

	var created []string
	err = fs.WalkDir(osf.TemplateFS, "template", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == "template" {
			return nil
		}
		rel := strings.TrimPrefix(path, "template/")
		dst := filepath.Join(absDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := osf.TemplateFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		created = append(created, rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("write starter template: %w", err)
	}
	return created, nil
}
