package artifacts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ifokeev/open-software-factory/internal/state"
)

// LocalStore wraps state.FileStore with directory probe verification for type=local artifact stores.
type LocalStore struct {
	state.FileStore
}

// Probe confirms the local directory exists (or can be created) and is readable without mutating state.
func (l *LocalStore) Probe(_ context.Context, _, _ string) error {
	clean := filepath.Clean(l.BaseDir)
	if clean == "" || clean == "." {
		return fmt.Errorf("local artifact store path is required")
	}
	info, err := os.Stat(clean)
	if err != nil {
		if os.IsNotExist(err) {
			parent := filepath.Dir(clean)
			pInfo, pErr := os.Stat(parent)
			if pErr != nil {
				return fmt.Errorf("local store parent %s not accessible: %w", parent, pErr)
			}
			if !pInfo.IsDir() {
				return fmt.Errorf("local store parent %s is not a directory", parent)
			}
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("local artifact store path %s is not a directory", clean)
	}
	return nil
}
