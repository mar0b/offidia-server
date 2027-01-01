package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestBuildInfo(t *testing.T) {
	original := revision
	t.Cleanup(func() { revision = original })
	for _, in := range []string{"unknown", "abc", "0123456789abcdef0123456789abcdef01234567", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"} {
		revision = in
		want := in
		if len(in) > 12 {
			want = "0123456789ab"
		}
		if got := shortRevision(); got != want {
			t.Errorf("revision %q, want %q", got, want)
		}
	}
}

func TestReadyLog(t *testing.T) {
	for _, auth := range []string{"basic", "none"} {
		var out bytes.Buffer
		logReady(slog.New(slog.NewJSONHandler(&out, nil)), config{anonymous: auth == "none", limit: 7 << 20}, "localhost:8080")
		var fields map[string]any
		if err := json.Unmarshal(out.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]any{"msg": "notebook ready", "auth": auth, "backup": true, "max_size": "7MiB", "listen": "localhost:8080", "offidia": upstream, "version": version, "revision": shortRevision()} {
			if fields[key] != want {
				t.Errorf("%s = %v, want %v", key, fields[key], want)
			}
		}
	}
}
