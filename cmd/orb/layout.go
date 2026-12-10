package main

import (
	"goblin/pkg/orb"
)

// ColumnSpec describe los anchos exactos de cada columna según el terminal.
type ColumnSpec struct {
	ID       int
	Name     int
	PIDWidth int
	MemWidth int
	ShowPID  bool
	ShowMem  bool
}

// Layout es el resultado de adaptar la configuración al tamaño real de la
// terminal. Es una función pura: se puede testear sin TTY.
type Layout struct {
	Width   int
	Height  int
	Widgets []string
	Heights map[string]int
	Columns ColumnSpec
}

var widgetPriority = map[string]int{
	"goblins": 0,
	"workers": 1,
	"events":  2,
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// columnSpec distribuye el ancho interior de forma continua: cada columna
// crece de a una celda con la terminal, sin buckets fijos.
func columnSpec(width int) ColumnSpec {
	inner := max(10, width-4)
	// Reservar el espacio antes de mostrar la columna evita saltos bruscos
	// cuando aparece PID o MEM al crecer la terminal.
	pidWidth := clamp(inner*10/100, 0, 9)
	memWidth := clamp(inner*16/100, 0, 14)
	spec := ColumnSpec{
		ID:       clamp(inner*28/100, 10, 24),
		PIDWidth: pidWidth,
		MemWidth: memWidth,
		ShowPID:  pidWidth >= 7,
		ShowMem:  memWidth >= 8,
	}
	used := 2 + spec.ID + 8 + pidWidth + 3 + memWidth + 5 // cursor, ID, estado, W, MEM y separadores
	spec.Name = max(10, inner-used)
	return spec
}

// computeLayout calcula ancho de panel, columnas y alturas. Los Heights de la
// config son alturas preferidas: se respetan si caben y solo se achican cuando
// la terminal no da abasto. "top" no es panel (se dibuja aparte) y se ignora.
func computeLayout(cols, rows int, cfg orb.Config) Layout {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	width := max(20, cols-2)
	avail := max(3, rows-3-2) // topWidget + footer

	var names []string
	for _, name := range cfg.Widgets {
		if name != "top" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		names = []string{"goblins"}
	}
	for {
		heights, used := fitHeights(names, cfg.Heights, avail)
		if used <= avail || len(names) <= 1 {
			return Layout{
				Width:   width,
				Height:  rows,
				Widgets: names,
				Heights: heights,
				Columns: columnSpec(width),
			}
		}
		names = dropLowest(names)
	}
}

func fitHeights(names []string, preferred map[string]int, avail int) (map[string]int, int) {
	out := make(map[string]int, len(names))
	sum := 0
	for _, name := range names {
		h := max(3, preferred[name])
		out[name] = h
		sum += h
	}
	if sum <= avail {
		return out, sum
	}
	total := sumOf(out)
	shrunk := make(map[string]int, len(names))
	sum = 0
	for _, name := range names {
		h := max(3, avail*out[name]/total)
		shrunk[name] = h
		sum += h
	}
	return shrunk, sum
}

func sumOf(m map[string]int) int {
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}

func dropLowest(names []string) []string {
	worst := -1
	priority := -1
	for i, name := range names {
		p := widgetPriority[name]
		if p > priority {
			priority = p
			worst = i
		}
	}
	if worst < 0 {
		return names[:len(names)-1]
	}
	out := append([]string{}, names[:worst]...)
	return append(out, names[worst+1:]...)
}
