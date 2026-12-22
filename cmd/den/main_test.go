package main

import (
	"log/slog"
	"strings"
	"testing"
)

// The runtime does not start on a setting it cannot use, and says which.
// F-RUN-01 E1, E3, E4, E5, E6, E7.
func TestRunRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"unset and unparsed": {map[string]string{"MODEL_BASE_URL": "", "MAX_TURNS": "many"}, "MODEL_BASE_URL is not set"},
		"workspace limits":   {map[string]string{"WORKSPACE_MAX_BYTES": "2000000000", "WORKSPACE_CACHE_MAX_BYTES": "1000000000"}, "WORKSPACE_MAX_BYTES"},
		"no cgroup":          {map[string]string{"SANDBOX_CGROUP": t.TempDir()}, "SANDBOX_CGROUP"},
		"skill limits":       {map[string]string{"SKILLS_MAX_UNPACKED_BYTES": "2000000000", "SKILLS_CACHE_MAX_BYTES": "1000000000"}, "SKILLS_MAX_UNPACKED_BYTES"},
		"subagent":           {map[string]string{"SUBAGENT": "all"}, "subagent"},
		"listen":             {map[string]string{"LISTEN": "127.0.0.1:99999"}, "invalid port"},
		"no inline":          {map[string]string{"OUTPUT_INLINE_BYTES": ""}, "OUTPUT_INLINE_BYTES is not set"},
		"bad inline":         {map[string]string{"OUTPUT_INLINE_BYTES": "1.5"}, "OUTPUT_INLINE_BYTES: want a positive whole number"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MODEL_BASE_URL", "http://127.0.0.1:1/v1")
			t.Setenv("OUTPUT_INLINE_BYTES", "16384")
			t.Setenv("WORKSPACE_CACHE", t.TempDir())
			t.Setenv("SKILLS_CACHE", t.TempDir())
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
			t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			err := run(slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("run: %v, want %q", err, c.want)
			}
		})
	}
}
