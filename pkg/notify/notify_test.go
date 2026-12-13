package notify_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"goblin/pkg/notify"
)

func TestEmit(t *testing.T) {
	dir := t.TempDir()
	if err := notify.Emit(dir, "email", "hola"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "goblin", "notifications.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var got notify.Event
	if err := json.Unmarshal(bytes.TrimSpace(data), &got); err != nil {
		t.Fatal(err)
	}
	if got.Channel != "email" || got.Data != "hola" || got.TS.IsZero() {
		t.Fatalf("event=%+v", got)
	}
}

func TestEmitSpecAcceptsLegacyTo(t *testing.T) {
	var p notify.EmitSpec
	if err := json.Unmarshal([]byte(`{"kind":"exec","to":"a@b.c"}`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.To) != 1 || p.To[0] != "a@b.c" {
		t.Fatalf("to=%v", p.To)
	}
	if err := json.Unmarshal([]byte(`{"kind":"exec","to":["a@b.c","x@y.z"]}`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.To) != 2 {
		t.Fatalf("to=%v", p.To)
	}
}

func TestEmitRotates(t *testing.T) {
	old := notify.MaxFileBytes
	notify.MaxFileBytes = 128
	t.Cleanup(func() { notify.MaxFileBytes = old })

	dir := t.TempDir()
	for i := 0; i < 20; i++ {
		if err := notify.Emit(dir, "email", "mensaje-largo-para-forzar-rotacion"); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "goblin", "notifications.jsonl")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > notify.MaxFileBytes+256 {
		t.Fatalf("archivo actual no rotó: %d bytes", info.Size())
	}
	backup, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("falta la rotación: %v", err)
	}
	if !bytes.Contains(backup, []byte(`"channel":"email"`)) {
		t.Fatalf("backup=%q", backup)
	}
}
