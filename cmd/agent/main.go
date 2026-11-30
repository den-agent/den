// Command agent serves POST /v1/turns. It is configured through
// environment variables; see README.md.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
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
	"github.com/den-agent/harness/workspace"
)

func main() {
	sandbox.MaybeSupervise() // the sandbox runs this binary as its supervisor
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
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
	s3, s3Key, s3Secret := get("S3_ENDPOINT"), get("S3_ACCESS_KEY"), get("S3_SECRET_KEY")
	key := get("AGENT_KEY")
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
	maxCatalog, err := number("SKILLS_MAX_CATALOG_BYTES", 0)
	errs = append(errs, err)
	if err := errors.Join(errs...); err != nil {
		return err
	}

	client, err := minio.New(s3, &minio.Options{
		Creds:  credentials.NewStaticV4(s3Key, s3Secret, ""),
		Secure: env("S3_SECURE", "false") == "true",
	})
	if err != nil {
		return err
	}
	store := &workspace.Store{Client: client, Bucket: env("WORKSPACE_BUCKET", "agent-workspaces"), Cache: env("WORKSPACE_CACHE", "/var/lib/agent/workspaces"), MaxSize: maxBytes}
	if err := os.MkdirAll(store.Cache, 0o755); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The bucket, its user and its lifecycle rule are created before the
	// runtime starts (by the server's objectstore-init job), so the
	// runtime's key needs no permissions on the bucket itself.
	if ok, err := client.BucketExists(ctx, store.Bucket); err != nil || !ok {
		return fmt.Errorf("bucket %s: missing or unreadable: %v", store.Bucket, err)
	}

	sb := sandbox.Config{Log: os.Stderr}
	if cg := os.Getenv("SANDBOX_CGROUP"); cg != "" {
		if err := sandbox.PrepareCgroup(cg); err != nil {
			return fmt.Errorf("SANDBOX_CGROUP: %w", err)
		}
		sb.Cgroup, sb.Limits = cg, sandbox.Limits{Memory: memory, PIDs: pids, CPUs: cpus}
	}
	if ro := os.Getenv("SANDBOX_READ_ONLY"); ro != "" {
		sb.ReadOnly = strings.Split(ro, ":")
	}
	var ms []server.Mirror
	if up := os.Getenv("PACKAGE_PROXY"); up != "" {
		ms = append(ms, server.PackageProxy(up))
	}
	var skillStore *skills.Store
	if b, d := os.Getenv("SKILLS_BUCKET"), os.Getenv("SKILLS_DIR"); b != "" || d != "" {
		skillStore = &skills.Store{Cache: env("SKILLS_CACHE", "/var/lib/agent/skills"), MaxSize: skillBytes, MaxUnpacked: skillUnpacked, MaxEntries: skillEntries}
		if d != "" {
			skillStore.Fetch = skills.Dir(d)
		} else {
			if ok, err := client.BucketExists(ctx, b); err != nil || !ok {
				return fmt.Errorf("bucket %s: missing or unreadable: %v", b, err)
			}
			skillStore.Fetch = skills.S3(client, b)
		}
	}
	var sources []server.Source
	if f := os.Getenv("SOURCES_FILE"); f != "" {
		if sources, err = loadSources(f); err != nil {
			return fmt.Errorf("SOURCES_FILE: %w", err)
		}
	}

	var profileData []byte
	if f := os.Getenv("PROFILES_FILE"); f != "" {
		if profileData, err = os.ReadFile(f); err != nil {
			return fmt.Errorf("PROFILES_FILE: %w", err)
		}
	}
	profiles, err := server.Profiles(profileData)
	if err != nil {
		return fmt.Errorf("PROFILES_FILE: %w", err)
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
		Model:           model,
		NewModel:        newModel,
		ModelName:       defaultModel,
		Profiles:        profiles,
		Store:           store,
		WorkspaceLimit:  maxBytes,
		Sandbox:         sb,
		Key:             key,
		Sources:         sources,
		Mirrors:         ms,
		Skills:          skillStore,
		MaxCatalogBytes: maxCatalog,
		MaxTurns:        maxTurns,
		MaxDeadline:     deadline,
		ExpireDays:      expireDays,
		Log:             log,
	})
	if err != nil {
		return err
	}

	go func() {
		for range time.Tick(time.Hour) {
			store.Prune(24 * time.Hour)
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
		hs.Shutdown(context.Background())
	}()
	log.Info("agent", "listen", hs.Addr, "default_model", defaultModel, "package_proxy", os.Getenv("PACKAGE_PROXY"), "sources", len(sources), "skills", skillStore != nil, "profiles", len(profiles))
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped // ListenAndServe returns as soon as Shutdown starts
	return nil
}
