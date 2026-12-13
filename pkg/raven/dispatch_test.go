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
	"time"

	"goblin/pkg/notify"
	"goblin/pkg/raven"
)

func readState(t *testing.T, runtimeDir string) raven.State {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(runtimeDir, "goblin", "raven-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state raven.State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func writeState(t *testing.T, runtimeDir string, state raven.State) {
	t.Helper()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtimeDir, "goblin", "raven-state.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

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

func TestCheckReportsMissingEnv(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-check", Channel: "mail", Data: "x",
		Emits: []notify.EmitSpec{
			{Kind: "shoutrrr", Service: "mail", URL: "$GOBLIN_TEST_CHECK_MISSING"},
			{Kind: "exec", Service: "custom", Argv: []string{"sh", "-c", "echo $NO_EXPANDIR"}},
		},
	})
	err := raven.Check(runtimeDir)
	if err == nil || !strings.Contains(err.Error(), "GOBLIN_TEST_CHECK_MISSING") {
		t.Fatalf("err=%v", err)
	}
	if strings.Contains(err.Error(), "NO_EXPANDIR") {
		t.Fatalf("el script no debe inspeccionarse: %v", err)
	}
	t.Setenv("GOBLIN_TEST_CHECK_MISSING", "valor")
	if err := raven.Check(runtimeDir); err != nil {
		t.Fatal(err)
	}
}

func TestRunOnceExpandsOnlyVariableReferences(t *testing.T) {
	runtimeDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.txt")
	t.Setenv("GOBLIN_TEST_TO", "dest@example.com")
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-expand", Channel: "custom", Data: "x",
		Emits: []notify.EmitSpec{{
			Kind: "exec", Service: "custom",
			// El script contiene $1 y $RAVEN_TO: los expande el shell, no raven.
			Argv: []string{"sh", "-c", `printf '%s|%s' "$1" "$RAVEN_TO" > ` + out, "sh", "$GOBLIN_TEST_TO"},
			Env:  map[string]string{"RAVEN_TO": "$GOBLIN_TEST_TO"},
		}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != "dest@example.com|dest@example.com" {
		t.Fatalf("out=%q err=%v", data, err)
	}
}

func TestRunOnceRetryDoesNotRepeatDeliveredEmits(t *testing.T) {
	runtimeDir := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.txt")
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-partial", Channel: "custom", Data: "x",
		Emits: []notify.EmitSpec{
			{Kind: "exec", Service: "first", Argv: []string{"sh", "-c", "echo uno >> " + out}},
			{Kind: "exec", Service: "second", Argv: []string{"false"}},
		},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(out)
	if err != nil || strings.Count(string(first), "uno") != 1 {
		t.Fatalf("out=%q err=%v", first, err)
	}
	state := readState(t, runtimeDir)
	att := state.Failed["evt-partial"]
	if att.Failures != 1 || att.Done != 1 {
		t.Fatalf("attempt=%+v", att)
	}
	// Fuerza el vencimiento del backoff sin dormir.
	att.Next = time.Now().Add(-time.Second)
	state.Failed["evt-partial"] = att
	writeState(t, runtimeDir, state)
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(out)
	if strings.Count(string(again), "uno") != 1 {
		t.Fatalf("la primera emisión se repitió: %q", again)
	}
}

func TestRunOncePermanentErrorIsDeadLetter(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-perm", Channel: "mail", Data: "x",
		Emits: []notify.EmitSpec{{
			Kind: "shoutrrr", Service: "mail", URL: "xmpp://user@example.com", Stdin: "x",
		}},
	})
	for i := 0; i < 2; i++ {
		if err := raven.RunOnce(runtimeDir); err != nil {
			t.Fatal(err)
		}
	}
	att := readState(t, runtimeDir).Failed["evt-perm"]
	if !att.Permanent || att.Failures != 1 {
		t.Fatalf("attempt=%+v", att)
	}
}

func TestRunOnceMissingEnvIsPermanent(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-env", Channel: "mail", Data: "x",
		Emits: []notify.EmitSpec{{
			Kind: "shoutrrr", Service: "mail", URL: "$GOBLIN_TEST_NO_EXISTE", Stdin: "x",
		}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	att := readState(t, runtimeDir).Failed["evt-env"]
	if !att.Permanent || !strings.Contains(att.Error, "GOBLIN_TEST_NO_EXISTE") {
		t.Fatalf("attempt=%+v", att)
	}
}

func TestRunOnceDoesNotPruneSeenWhileEventInLog(t *testing.T) {
	runtimeDir := t.TempDir()
	// Evento ya entregado hace 31 días, pero todavía presente en el log:
	// podar su watermark lo re-entregaría.
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "viejo", Channel: "custom", Data: "x",
		Emits: []notify.EmitSpec{{Kind: "file", Service: "custom"}},
	})
	old := time.Now().Add(-31 * 24 * time.Hour)
	writeState(t, runtimeDir, raven.State{
		Seen:   map[string]bool{"viejo": true},
		SeenAt: map[string]time.Time{"viejo": old},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	if !readState(t, runtimeDir).Seen["viejo"] {
		t.Fatal("se podó el watermark de un evento que sigue en el log")
	}
}

func TestRunOncePrunesSeenAfterCompaction(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl.1", notify.Event{
		ID: "viejo", Channel: "custom", Data: "x",
		Emits: []notify.EmitSpec{{Kind: "file", Service: "custom"}},
	})
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "nuevo", Channel: "custom", Data: "y",
		Emits: []notify.EmitSpec{{Kind: "file", Service: "custom"}},
	})
	old := time.Now().Add(-31 * 24 * time.Hour)
	writeState(t, runtimeDir, raven.State{
		Seen:   map[string]bool{"viejo": true},
		SeenAt: map[string]time.Time{"viejo": old},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	state := readState(t, runtimeDir)
	if state.Seen["viejo"] || len(state.SeenAt) != 1 || !state.Seen["nuevo"] {
		t.Fatalf("state=%+v", state)
	}
	data, err := os.ReadFile(filepath.Join(runtimeDir, "goblin", "notifications.jsonl"))
	if err != nil || strings.TrimSpace(string(data)) != "" {
		t.Fatalf("el log no se compactó: %q err=%v", data, err)
	}
}

func TestRetryAndPurge(t *testing.T) {
	runtimeDir := t.TempDir()
	writeEvent(t, runtimeDir, "notifications.jsonl", notify.Event{
		ID: "evt-dead", Channel: "mail", Data: "x",
		Emits: []notify.EmitSpec{{Kind: "shoutrrr", Service: "mail", URL: "xmpp://user@example.com"}},
	})
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	items, err := raven.Status(runtimeDir)
	if err != nil || len(items) != 1 || !items[0].Permanent || items[0].ID != "evt-dead" {
		t.Fatalf("status=%+v err=%v", items, err)
	}
	if _, err := raven.Retry(runtimeDir, "evt-dead"); err != nil {
		t.Fatal(err)
	}
	if att := readState(t, runtimeDir).Failed["evt-dead"]; att.Permanent || !att.Next.IsZero() {
		t.Fatalf("attempt=%+v", att)
	}
	if _, err := raven.Purge(runtimeDir, "evt-dead"); err != nil {
		t.Fatal(err)
	}
	state := readState(t, runtimeDir)
	if _, ok := state.Failed["evt-dead"]; ok || !state.Seen["evt-dead"] {
		t.Fatalf("state=%+v", state)
	}
	data, err := os.ReadFile(filepath.Join(runtimeDir, "goblin", "notifications.jsonl"))
	if err != nil || strings.TrimSpace(string(data)) != "" {
		t.Fatalf("log=%q err=%v", data, err)
	}
}

func TestRunOnceCorruptStateIsSetAside(t *testing.T) {
	runtimeDir := t.TempDir()
	dir := filepath.Join(runtimeDir, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "raven-state.json"), []byte("{no es json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := raven.RunOnce(runtimeDir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "raven-state.json.corrupt-") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no se apartó el state corrupto: %v", entries)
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
