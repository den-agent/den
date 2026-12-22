// Command den serves den's API, POST /invocations and GET /ping. It is
// configured through environment variables; see README.md.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/openai"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/server"
	"github.com/den-agent/den/skills"
	"github.com/den-agent/den/telemetry"
	"github.com/den-agent/den/workspace"
)

// main starts the runtime: F-RUN-01.
func main() {
	sandbox.MaybeSupervise() // A1
	log := slog.New(telemetry.LogHandler(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(log); err != nil {
		log.Error("den", "error", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func need(name string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%s is not set", name)
}

// positive reads a required whole number above zero.
func positive(name string) (int, error) {
	v, err := need(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s: want a positive whole number, got %q", name, v)
	}
	return n, nil
}

func number[T int | int64 | float64](name string, fallback T) (T, error) {
	v := os.Getenv(name)
	if v == "" {
		return fallback, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return T(f), nil
}

// run is F-RUN-01's steps 1 to 9: it serves until a signal, then drains.
func run(log *slog.Logger) error {
	// 1.
	var errs []error
	get := func(name string) string {
		v, err := need(name)
		errs = append(errs, err)
		return v
	}
	modelURL := get("MODEL_BASE_URL")
	maxBytes, err := number("WORKSPACE_MAX_BYTES", int64(1<<30))
	errs = append(errs, err)
	memory, err := number("SANDBOX_MEMORY_BYTES", int64(2<<30))
	errs = append(errs, err)
	pids, err := number("SANDBOX_PIDS", 512)
	errs = append(errs, err)
	cpus, err := number("SANDBOX_CPUS", 2.0)
	errs = append(errs, err)
	maxTurns, err := number("MAX_TURNS", 16)
	errs = append(errs, err)
	inline, err := positive("OUTPUT_INLINE_BYTES")
	errs = append(errs, err)
	deadline, err := time.ParseDuration(env("TURN_MAX_DEADLINE", "60m"))
	errs = append(errs, err)
	shutdownWait, err := time.ParseDuration(env("SHUTDOWN_WAIT", "2m"))
	errs = append(errs, err)
	skillBytes, err := number("SKILLS_MAX_BYTES", int64(0))
	errs = append(errs, err)
	skillUnpacked, err := number("SKILLS_MAX_UNPACKED_BYTES", int64(0))
	errs = append(errs, err)
	skillEntries, err := number("SKILLS_MAX_ENTRIES", 0)
	errs = append(errs, err)
	skillCache, err := number("SKILLS_CACHE_MAX_BYTES", int64(0))
	errs = append(errs, err)
	workspaceCache, err := number("WORKSPACE_CACHE_MAX_BYTES", int64(0))
	errs = append(errs, err)
	maxCatalog, err := number("SKILLS_MAX_CATALOG_BYTES", 0)
	errs = append(errs, err)
	maxMemory, err := number("MEMORY_MAX_BYTES", 0)
	errs = append(errs, err)
	maxCallFile, err := number("MAX_CALL_FILE_BYTES", int64(0))
	errs = append(errs, err)
	compactAt, err := number("COMPACT_AT", 300000)
	errs = append(errs, err)
	window, err := number("MODEL_CONTEXT", 0)
	errs = append(errs, err)
	if err = errors.Join(errs...); err != nil {
		return err // E1
	}

	// 2.
	shutdownTracing, err := setupTracing(context.Background())
	if err != nil {
		return err // E2
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if terr := shutdownTracing(ctx); terr != nil {
			log.Warn("den", "tracing", terr)
		}
	}()

	// 3.
	store := &workspace.Store{Cache: env("WORKSPACE_CACHE", "/var/lib/agent/workspaces"), MaxSize: maxBytes, MaxTotal: workspaceCache, Log: log}
	if err = store.CheckLimits(); err != nil {
		return fmt.Errorf("WORKSPACE_MAX_BYTES, WORKSPACE_CACHE_MAX_BYTES: %w", err) // E3
	}
	if err = os.MkdirAll(store.Cache, 0o755); err != nil {
		return err // E3
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 4.
	sb := sandbox.Config{Log: os.Stderr, MaxInline: inline}
	if cg := os.Getenv("SANDBOX_CGROUP"); cg != "" {
		if err = sandbox.PrepareCgroup(cg); err != nil {
			return fmt.Errorf("SANDBOX_CGROUP: %w", err) // E4
		}
		sb.Cgroup, sb.Limits = cg, sandbox.Limits{Memory: memory, PIDs: pids, CPUs: cpus}
	}
	if ro := os.Getenv("SANDBOX_READ_ONLY"); ro != "" {
		sb.ReadOnly = strings.Split(ro, ":")
	}
	// 5.
	skillStore := &skills.Store{
		Cache:       env("SKILLS_CACHE", "/var/lib/agent/skills"),
		Origins:     origins("SKILLS_ORIGINS"),
		MaxSize:     skillBytes,
		MaxUnpacked: skillUnpacked,
		MaxEntries:  skillEntries,
		MaxTotal:    skillCache,
		Log:         log,
	}
	if err = skillStore.CheckLimits(); err != nil {
		return fmt.Errorf("SKILLS_MAX_UNPACKED_BYTES, SKILLS_CACHE_MAX_BYTES: %w", err) // E5
	}
	if err = skillStore.Sweep(); err != nil {
		return fmt.Errorf("SKILLS_CACHE: %w", err) // E5
	}

	// 6.
	defaultModel, defaultKey := os.Getenv("MODEL"), os.Getenv("MODEL_API_KEY")
	newModel := func(model, key string) agent.Model {
		return &openai.Model{BaseURL: modelURL, APIKey: cmp.Or(key, defaultKey), Model: cmp.Or(model, defaultModel)}
	}
	var model agent.Model
	if defaultModel != "" { // A3 when unset
		model = newModel("", "")
	}
	var subagentModel agent.Model
	if m := os.Getenv("SUBAGENT_MODEL"); m != "" {
		subagentModel = newModel(m, "")
	}
	// 7.
	srv, err := server.New(server.Config{
		Model:             model,
		NewModel:          newModel,
		Vision:            os.Getenv("MODEL_VISION") == "true",
		CompactAt:         compactAt,
		Window:            window,
		Store:             store,
		WorkspaceLimit:    maxBytes,
		Sandbox:           sb,
		PackageProxy:      os.Getenv("PACKAGE_PROXY"),
		Egress:            os.Getenv("EGRESS") == "on",
		EgressDial:        egressUpstream(os.Getenv("EGRESS_UPSTREAM")),
		Fetch:             hasFetch(),
		Skills:            skillStore,
		MaxCatalogBytes:   maxCatalog,
		MaxMemoryBytes:    maxMemory,
		MaxCallFileBytes:  maxCallFile,
		AttachmentOrigins: origins("ATTACHMENT_ORIGINS"),
		WorkspaceOrigins:  origins("WORKSPACE_ORIGINS"),
		Subagent:          os.Getenv("SUBAGENT"),
		SubagentFork:      os.Getenv("SUBAGENT_FORK"),
		SubagentModel:     subagentModel,
		MaxTurns:          maxTurns,
		MaxDeadline:       deadline,
		Log:               log,
	})
	if err != nil {
		return err // E6
	}

	// 8.
	go func() {
		for range time.Tick(time.Hour) {
			if perr := store.Prune(24 * time.Hour); perr != nil {
				log.WarnContext(ctx, "den", "prune", perr)
			}
		}
	}()
	// 9.
	hs := &http.Server{Addr: env("LISTEN", ":8080"), Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// F-RUN-02 1.
		log.Info("den", "shutdown", "draining", "wait", shutdownWait.String())
		drain, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		srv.Drain(drain)
		_ = hs.Shutdown(context.Background()) // F-RUN-02 4. Drain has ended every turn
	}()
	log.Info("den", "listen", hs.Addr, "default_model", defaultModel, "package_proxy", os.Getenv("PACKAGE_PROXY"), "egress", os.Getenv("EGRESS") == "on", "skill_origins", skillStore.Origins)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err // E7
	}
	<-stopped // ListenAndServe returns as soon as Shutdown starts
	return nil
}

// origins reads a list of origins, split by spaces or commas.
func origins(name string) []string {
	return strings.Fields(strings.ReplaceAll(os.Getenv(name), ",", " "))
}

// egressUpstream is, for tests, a dial of every host the egress proxy lets
// through to one host:port, such as the end-to-end tests' gateway. ""
// means the hosts themselves.
func egressUpstream(addr string) func(ctx context.Context, host string, port int) (net.Conn, error) {
	if addr == "" {
		return nil
	}
	return func(ctx context.Context, _ string, _ int) (net.Conn, error) {
		return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
	}
}

// hasFetch reports whether the image has fetch, which the sandbox sees in
// the image's /usr.
func hasFetch() bool {
	_, err := exec.LookPath("fetch")
	return err == nil
}
