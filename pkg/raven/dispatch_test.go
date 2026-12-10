package raven_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"goblin/pkg/notify"
	"goblin/pkg/raven"
)

func writeEvent(t *testing.T, runtimeDir, file string, ev notify.Event) {
	t.Helper()
	dir := filepath.Join(runtimeDir, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRunOnceExecutesPrimitive(t *testing.T) {
	runtimeDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.txt")
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-1", Channel: "custom", Data: "hola",
		Emits: []notify.EmitSpec{{
			Kind: "exec", Service: "custom",
			Argv:  []string{"sh", "-c", "cat > " + out},
			Stdin: "hola\n",
		}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || strings.TrimSpace(string(data)) != "hola" {
		t.Fatalf("out=%q err=%v", data, err)
	}
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
}

func TestRunOnceShoutrrrGeneric(t *testing.T) {
	var hits atomic.Int32
	var gotBody atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		data, _ := io.ReadAll(r.Body)
		gotBody.Store(string(data) + r.URL.RawQuery)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	t.Setenv("GOBLIN_TEST_GENERIC_URL", "generic://"+strings.TrimPrefix(srv.URL, "http://")+"/?disabletls=yes&method=POST")

	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-shoutrrr", Channel: "mail", Data: "boom",
		Emits: []notify.EmitSpec{{
			Kind: "shoutrrr", Service: "mail", URL: "$GOBLIN_TEST_GENERIC_URL", Stdin: "boom",
		}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d, body=%v", hits.Load(), gotBody.Load())
	}
	if body, _ := gotBody.Load().(string); !strings.Contains(body, "boom") {
		t.Fatalf("body=%q", body)
	}
}

func TestRunOnceRetriesFailure(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-fail", Channel: "custom", Data: "x",
		Emits: []notify.EmitSpec{{Kind: "exec", Service: "custom", Argv: []string{"false"}}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(runtimeDir, "goblin", "raven-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state raven.State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	att, ok := state.Failed["evt-fail"]
	if !ok || att.Failures != 1 {
		t.Fatalf("state=%+v", state)
	}
}

func TestRunOnceReadsRotatedFile(t *testing.T) {
	runtimeDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "rotated.txt")
	writeEvent(t, runtimeDir, "notifications.jsonl.1", notify.Event{
		ID: "evt-old", Channel: "custom", Data: "viejo",
		Emits: []notify.EmitSpec{{
			Kind: "exec", Service: "custom",
			Argv: []string{"sh", "-c", "cat > " + out}, Stdin: "viejo\n",
		}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || strings.TrimSpace(string(data)) != "viejo" {
		t.Fatalf("out=%q err=%v", data, err)
	}
}
