package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/doctor"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/status"
)

// Options configures the local read-only `osf dashboard` HTTP server.
type Options struct {
	FactoryDir  string
	Host        string
	Port        int
	AllowRemote bool
	ControlRepo string
	NoGitHub    bool
	Window      time.Duration
	Limit       int
	Ready       func(addr string)
}

// AutomationVerification exposes non-secret checks/review counts for UI badges.
type AutomationVerification struct {
	ID            string `json:"id"`
	ChecksCount   int    `json:"checksCount"`
	ReviewHarness string `json:"reviewHarness,omitempty"`
}

// Snapshot is the read-only, zero-secret payload returned by GET /api/snapshot.
type Snapshot struct {
	GeneratedAt   time.Time                `json:"generatedAt"`
	FactoryDir    string                   `json:"factoryDir"`
	Manifest      *spec.Manifest           `json:"manifest"`
	Status        *status.Report           `json:"status"`
	Doctor        *doctor.Report           `json:"doctor"`
	Verifications []AutomationVerification `json:"verifications,omitempty"`
}

// ValidateListenAddr verifies the bind host is loopback unless AllowRemote is true.
func ValidateListenAddr(opts Options) (string, error) {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := opts.Port
	if port <= 0 {
		port = 8787
	}
	if !opts.AllowRemote && !isLoopbackHost(host) {
		return "", fmt.Errorf("refusing non-loopback bind host %q without --allow-remote (default 127.0.0.1)", host)
	}
	return net.JoinHostPort(host, fmt.Sprintf("%d", port)), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// BuildSnapshot freshly validates factoryDir, compiles manifest, gathers status, and runs
// value-free doctor diagnostics.
func BuildSnapshot(ctx context.Context, opts Options) (*Snapshot, error) {
	dir := strings.TrimSpace(opts.FactoryDir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve factory dir: %w", err)
	}

	tree, err := spec.ValidateDir(absDir)
	if err != nil {
		return nil, err
	}
	manifest, err := spec.CompileManifest(tree)
	if err != nil {
		return nil, err
	}

	window := opts.Window
	if window <= 0 {
		window = 24 * time.Hour
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 15
	}

	statRep, err := status.Collect(ctx, tree, status.Options{
		ControlRepo: opts.ControlRepo,
		Window:      window,
		Limit:       limit,
		NoGitHub:    opts.NoGitHub,
	})
	if err != nil {
		return nil, err
	}

	docRep, err := doctor.Run(ctx, doctor.Options{
		FactoryDir: absDir,
		Scope:      doctor.ScopeAll,
	})
	if err != nil {
		return nil, err
	}

	verifs := make([]AutomationVerification, 0, len(tree.Automations))
	for _, id := range spec.SortedKeys(tree.Automations) {
		a := tree.Automations[id]
		v := AutomationVerification{
			ID:          id,
			ChecksCount: len(a.Checks),
		}
		if a.Review != nil {
			v.ReviewHarness = a.Review.Harness
		}
		verifs = append(verifs, v)
	}

	return &Snapshot{
		GeneratedAt:   time.Now().UTC(),
		FactoryDir:    absDir,
		Manifest:      manifest,
		Status:        statRep,
		Doctor:        docRep,
		Verifications: verifs,
	}, nil
}

// NewHandler returns an http.Handler serving `/` and `/api/snapshot` (GET-only, no-store).
func NewHandler(opts Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write([]byte(dashboardHTML))
	})

	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		snap, err := BuildSnapshot(r.Context(), opts)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(snap)
	})

	return mux
}

// Serve starts the local dashboard HTTP server until ctx is cancelled.
func Serve(ctx context.Context, opts Options) error {
	addr, err := ValidateListenAddr(opts)
	if err != nil {
		return err
	}
	if _, err := BuildSnapshot(ctx, opts); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           NewHandler(opts),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if opts.Ready != nil {
		opts.Ready("http://" + ln.Addr().String())
	}

	errCh := make(chan error, 1)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return <-errCh
	case serveErr := <-errCh:
		return serveErr
	}
}
