// Command agent serves den's API, POST /invocations and GET /ping. It is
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

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/openai"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/skills"
	"github.com/den-agent/harness/telemetry"
	"github.com/den-agent/harness/workspace"
)

func main() {
	sandbox.MaybeSupervise() // the sandbox runs this binary as its supervisor
	log := slog.New(telemetry.LogHandler(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(log); err != nil {
		log.Error("agent", "error", err)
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

func run(log *slog.Logger) error {
	var errs []error
	get := func(name string) string {
		v, err := need(name)
		errs = append(errs, err)
		return v
	}
	modelURL := get("MODEL_BASE_URL")
	s3 := get("S3_ENDPOINT")
	// The object store's key, or, with neither set, the credentials of
	// the role the runtime runs as: AgentCore's execution role, an IRSA
	// service account or an instance profile.
	s3Key, s3Secret := os.Getenv("S3_ACCESS_KEY"), os.Getenv("S3_SECRET_KEY")
	if (s3Key == "") != (s3Secret == "") {
		errs = append(errs, errors.New("S3_ACCESS_KEY and S3_SECRET_KEY: set both, or neither to use the runtime's role"))
	}
	maxBytes, err := number("WORKSPACE_MAX_BYTES", int64(1<<30))
	errs = append(errs, err)
	memory, err := number("SANDBOX_MEMORY_BYTES", int64(2<<30))
	errs = append(errs, err)
	pids, err := number("SANDBOX_PIDS", 512)
	errs = append(errs, err)
	cpus, err := number("SANDBOX_CPUS", 2.0)
	errs = append(errs, err)
	expireDays, err := number("WORKSPACE_EXPIRE_DAYS", 7)
	errs = append(errs, err)
	maxTurns, err := number("MAX_TURNS", 16)
	errs = append(errs, err)
	deadline, err := time.ParseDuration(env("TURN_MAX_DEADLINE", "30m"))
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
		return err
	}

	shutdownTracing, err := setupTracing(context.Background())
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if terr := shutdownTracing(ctx); terr != nil {
			log.Warn("agent", "tracing", terr)
		}
	}()

	creds := credentials.NewStaticV4(s3Key, s3Secret, "")
	if s3Key == "" {
		creds = credentials.NewIAM("")
	}
	secure := env("S3_SECURE", "false") == "true"
	s3Transport, err := minio.DefaultTransport(secure)
	if err != nil {
		return err
	}
	client, err := minio.New(s3, &minio.Options{
		Creds:     creds,
		Region:    os.Getenv("S3_REGION"),
		Secure:    secure,
		Transport: telemetry.Transport(s3Transport),
	})
	if err != nil {
		return err
	}
	store := &workspace.Store{Client: client, Bucket: env("WORKSPACE_BUCKET", "agent-workspaces"), Cache: env("WORKSPACE_CACHE", "/var/lib/agent/workspaces"), MaxSize: maxBytes}
	if err = os.MkdirAll(store.Cache, 0o755); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The bucket and its lifecycle rule are created before the runtime
	// starts, so the runtime's key or role needs no permissions on the
	// bucket itself, only on its objects and to read that it exists.
	if ok, berr := client.BucketExists(ctx, store.Bucket); berr != nil || !ok {
		return fmt.Errorf("bucket %s: missing or unreadable: %w", store.Bucket, berr)
	}

	sb := sandbox.Config{Log: os.Stderr}
	if cg := os.Getenv("SANDBOX_CGROUP"); cg != "" {
		if err = sandbox.PrepareCgroup(cg); err != nil {
			return fmt.Errorf("SANDBOX_CGROUP: %w", err)
		}
		sb.Cgroup, sb.Limits = cg, sandbox.Limits{Memory: memory, PIDs: pids, CPUs: cpus}
	}
	if ro := os.Getenv("SANDBOX_READ_ONLY"); ro != "" {
		sb.ReadOnly = strings.Split(ro, ":")
	}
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
		return fmt.Errorf("SKILLS_MAX_UNPACKED_BYTES, SKILLS_CACHE_MAX_BYTES: %w", err)
	}
	if err = skillStore.Sweep(); err != nil {
		return fmt.Errorf("SKILLS_CACHE: %w", err)
	}

	// A turn can name its model and gateway key. MODEL and MODEL_API_KEY
	// are the defaults for a turn that doesn't.
	defaultModel, defaultKey := os.Getenv("MODEL"), os.Getenv("MODEL_API_KEY")
	newModel := func(model, key string) agent.Model {
		return &openai.Model{BaseURL: modelURL, APIKey: cmp.Or(key, defaultKey), Model: cmp.Or(model, defaultModel)}
	}
	var model agent.Model
	if defaultModel != "" {
		model = newModel("", "")
	}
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
		MaxTurns:          maxTurns,
		MaxDeadline:       deadline,
		ExpireDays:        expireDays,
		Log:               log,
	})
	if err != nil {
		return err
	}

	go func() {
		for range time.Tick(time.Hour) {
			if perr := store.Prune(24 * time.Hour); perr != nil {
				log.WarnContext(ctx, "agent", "prune", perr)
			}
		}
	}()
	hs := &http.Server{Addr: env("LISTEN", ":8080"), Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Running turns get shutdownWait to finish, and are then paused,
		// which ends them once their tool calls finish. The pod's grace
		// period must cover that and the workspace saves.
		log.Info("agent", "shutdown", "draining", "wait", shutdownWait.String())
		drain, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		srv.Drain(drain)
		_ = hs.Shutdown(context.Background()) // Drain has ended every turn
	}()
	log.Info("agent", "listen", hs.Addr, "default_model", defaultModel, "package_proxy", os.Getenv("PACKAGE_PROXY"), "egress", os.Getenv("EGRESS") == "on", "skill_origins", skillStore.Origins)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped // ListenAndServe returns as soon as Shutdown starts
	return nil
}

// origins reads a list of origins, split by spaces or commas.
func origins(name string) []string {
	return strings.Fields(strings.ReplaceAll(os.Getenv(name), ",", " "))
}

// egressUpstream is, for tests, a dial of every host the egress proxy lets
// through to one host:port, such as a conformance runner's gateway. ""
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
