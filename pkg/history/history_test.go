package history

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSummaryPathUsesHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := home + "/.local/share/goblin/history.jsonl"
	if got := SummaryPath(); got != want {
		t.Fatalf("SummaryPath=%q, want %q", got, want)
	}
}

func TestCompactDropsOldEntries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := SummaryEntry{
		GoblinPID: 1,
		Cmd:       []string{"echo", "viejo"},
		State:     "done",
		StartedAt: time.Now().Add(-60 * 24 * time.Hour),
		EndedAt:   time.Now().Add(-50 * 24 * time.Hour),
	}
	recent := SummaryEntry{
		GoblinPID: 2,
		Cmd:       []string{"echo", "nuevo"},
		State:     "done",
		StartedAt: time.Now().Add(-time.Hour),
		EndedAt:   time.Now().Add(-time.Minute),
	}
	if err := AppendSummary(old); err != nil {
		t.Fatal(err)
	}
	if err := AppendSummary(recent); err != nil {
		t.Fatal(err)
	}
	if err := Compact(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(SummaryPath())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "viejo") {
		t.Fatalf("entrada vieja sobrevivió: %s", text)
	}
	if !strings.Contains(text, "nuevo") {
		t.Fatalf("entrada reciente desapareció: %s", text)
	}
}

func TestCompactMissingFileIsOK(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Compact(); err != nil {
		t.Fatalf("Compact sin archivo: %v", err)
	}
}
