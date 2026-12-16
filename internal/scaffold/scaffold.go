package scaffold

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	osf "github.com/ifokeev/open-software-factory"
)

const (
	ghDetectTimeout      = 3 * time.Second
	placeholderActorLine = "- 12345 # your-github-username"
)

// Actor identifies a numeric GitHub user ID and optional sanitized username comment.
type Actor struct {
	ID    int64
	Login string
}

// InitOptions configures starter template initialization and optional GitHub actor detection.
type InitOptions struct {
	Force       bool
	Actor       *Actor
	DetectActor func(context.Context) (*Actor, error)
	SkipDetect  bool
	Tools       []string
}

// InitResult reports files created by InitWithOptions and any auto-populated actor.
type InitResult struct {
	Created       []string `json:"created"`
	Tools         []string `json:"tools,omitempty"`
	DetectedActor *Actor   `json:"detectedActor,omitempty"`
}

// DetectGitHubActor queries `gh api user` when the GitHub CLI is installed and authenticated.
// Missing `gh` or unauthenticated states return (nil, nil) or a non-fatal error for callers to ignore.
func DetectGitHubActor(ctx context.Context) (*Actor, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, nil
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, ghDetectTimeout)
		defer cancel()
	}

	out, err := exec.CommandContext(ctx, "gh", "api", "user").Output()
	if err != nil {
		return nil, fmt.Errorf("run gh api user: %w", err)
	}

	var payload struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return nil, fmt.Errorf("parse gh api user output: %w", err)
	}
	if payload.ID <= 0 {
		return nil, nil
	}
	return &Actor{
		ID:    payload.ID,
		Login: sanitizeGitHubLogin(payload.Login),
	}, nil
}

func sanitizeGitHubLogin(login string) string {
	var b strings.Builder
	for i := 0; i < len(login); i++ {
		c := login[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func formatActorLine(actor *Actor) string {
	if actor.Login == "" {
		return fmt.Sprintf("- %d", actor.ID)
	}
	return fmt.Sprintf("- %d # %s", actor.ID, actor.Login)
}

// Init writes the embedded starter factory template into targetDir offline (without calling `gh`).
// It refuses to write into a non-empty directory unless force is true.
func Init(targetDir string, force bool) ([]string, error) {
	res, err := InitWithOptions(context.Background(), targetDir, InitOptions{
		Force:      force,
		SkipDetect: true,
	})
	if err != nil {
		return nil, err
	}
	return res.Created, nil
}

// InitWithOptions writes the embedded starter factory template into targetDir and optionally
// populates github.allowedActorIds using opts.Actor or `gh api user`.
func InitWithOptions(ctx context.Context, targetDir string, opts InitOptions) (*InitResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	absDir, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, fmt.Errorf("resolve target dir: %w", err)
	}

	if entries, err := os.ReadDir(absDir); err == nil {
		if len(entries) > 0 && !opts.Force {
			return nil, fmt.Errorf("directory %s is not empty (pass --force to overwrite)", absDir)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect target dir: %w", err)
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create target dir: %w", err)
	}

	var groups toolGroups
	var resolvedTools []string
	explicitTools := len(opts.Tools) > 0
	if explicitTools {
		groups, resolvedTools, err = resolveToolGroups(opts.Tools)
		if err != nil {
			return nil, err
		}
	}

	var actor *Actor
	if opts.Actor != nil && opts.Actor.ID > 0 {
		actor = &Actor{
			ID:    opts.Actor.ID,
			Login: sanitizeGitHubLogin(opts.Actor.Login),
		}
	} else if !opts.SkipDetect {
		detectFn := opts.DetectActor
		if detectFn == nil {
			detectFn = DetectGitHubActor
		}
		if detected, detectErr := detectFn(ctx); detectErr == nil && detected != nil && detected.ID > 0 {
			actor = &Actor{
				ID:    detected.ID,
				Login: sanitizeGitHubLogin(detected.Login),
			}
		}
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
		if explicitTools && (rel == "AGENTS.md" || rel == ".agents" || strings.HasPrefix(rel, ".agents/")) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		dst := filepath.Join(absDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := osf.TemplateFS.ReadFile(path)
		if err != nil {
			return err
		}
		if rel == "factory.yaml" && actor != nil {
			replaced := strings.Replace(string(data), placeholderActorLine, formatActorLine(actor), 1)
			data = []byte(replaced)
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

	if explicitTools {
		toolFiles, err := buildToolFiles(groups)
		if err != nil {
			return nil, err
		}
		for _, f := range toolFiles {
			state, err := writeManagedFile(absDir, f, false)
			if err != nil {
				return nil, fmt.Errorf("write tool file %s: %w", f.Rel, err)
			}
			if state == "created" || state == "updated" {
				created = append(created, f.Rel)
			}
		}
	}

	return &InitResult{
		Created:       created,
		Tools:         resolvedTools,
		DetectedActor: actor,
	}, nil
}
