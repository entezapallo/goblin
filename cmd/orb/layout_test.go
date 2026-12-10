package main

import (
	"testing"

	"goblin/pkg/orb"
)

func TestComputeLayoutWidths(t *testing.T) {
	cases := []struct {
		name       string
		cols, rows int
		wantWidth  int
	}{
		{"chico", 40, 12, 38},
		{"medio", 80, 24, 78},
		{"grande", 120, 40, 118},
		{"fallback", 0, 0, 78},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := computeLayout(tc.cols, tc.rows, orb.DefaultConfig())
			if got.Width != tc.wantWidth {
				t.Fatalf("width=%d want %d", got.Width, tc.wantWidth)
			}
		})
	}
}

func TestPreferredHeightsAreNotScaledUp(t *testing.T) {
	got := computeLayout(80, 40, orb.DefaultConfig())
	if _, ok := got.Heights["top"]; ok {
		t.Fatal("top no debe reservar altura de panel")
	}
	want := map[string]int{"goblins": 6, "workers": 6, "events": 5}
	for name, h := range want {
		if got.Heights[name] != h {
			t.Fatalf("%s=%d, want %d", name, got.Heights[name], h)
		}
	}
}

func TestComputeLayoutHidesWidgetsWhenShort(t *testing.T) {
	got := computeLayout(80, 10, orb.DefaultConfig())
	if len(got.Widgets) == 0 {
		t.Fatal("sin widgets")
	}
	visible := map[string]bool{}
	for _, name := range got.Widgets {
		visible[name] = true
	}
	if !visible["goblins"] {
		t.Fatal("goblins se ocultó antes que events/workers")
	}
	for name, h := range got.Heights {
		if h < 3 {
			t.Fatalf("%s: altura %d < 3", name, h)
		}
	}
}

func TestColumnSpecIsContinuous(t *testing.T) {
	var prevID, prevName int
	first := true
	for cols := 40; cols <= 200; cols++ {
		cols := cols
		spec := columnSpec(computeLayout(cols, 24, orb.DefaultConfig()).Width)
		if first {
			prevID, prevName, first = spec.ID, spec.Name, false
			continue
		}
		if spec.ID < prevID {
			t.Fatalf("ID no monótono en %d: %d→%d", cols, prevID, spec.ID)
		}
		if spec.ID-prevID > 2 || spec.Name-prevName > 3 || prevName-spec.Name > 2 {
			t.Fatalf("salto brusco en %d: ID %d→%d, Name %d→%d",
				cols, prevID, spec.ID, prevName, spec.Name)
		}
		if spec.ID < 10 || spec.Name < 10 {
			t.Fatalf("ancho inválido en %d: %+v", cols, spec)
		}
		prevID, prevName = spec.ID, spec.Name
	}
}

func TestStateColorMapping(t *testing.T) {
	cases := map[string]int{
		"running": colorGreen,
		"paused":  colorYellow,
		"failed":  colorRed,
		"alive":   colorYellow,
		"otro":    colorCyan,
	}
	for state, want := range cases {
		if got := stateColor(state); got != want {
			t.Fatalf("%s: color=%d, want %d", state, got, want)
		}
	}
}

func TestGoblinRowsUseSelectedColor(t *testing.T) {
	m := &model{goblins: []orb.Goblin{{ID: "uno", State: "running"}}, selected: 0}
	rows := m.goblinsRows(columnSpec(78))
	if len(rows) < 2 {
		t.Fatalf("rows=%+v", rows)
	}
	selected := rows[1]
	if selected.bg != colorCursorBg || selected.fg != colorCursorFg {
		t.Fatalf("fila seleccionada=%+v", selected)
	}
}
