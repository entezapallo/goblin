// cmd/orb/main.go
//
// orb es el TUI de gestión de goblins: consulta manifiestos y cgroupfs, y
// muta por socket vía pkg/verbs. Usa ttbox para el dibujo: el screen es
// double-buffered, redimensiona solo y repinta por diff.
//
// Teclas: j/k o ↑/↓ navegar, p pausar, r reanudar, x matar, ? ayuda, q salir.
package main

import (
	"fmt"
	"os"
	"time"

	tb "github.com/ttasc/ttbox"

	"goblin/pkg/orb"
	"goblin/pkg/verbs"
)

const (
	colorDefault  = tb.ColorDefault
	colorGreen    = 46
	colorYellow   = 226
	colorRed      = 196
	colorCyan     = 51
	colorDim      = 245
	colorCursorFg = 16
	colorCursorBg = 255
)

// row es una línea de texto con el color que debe usar ttbox.
type row struct {
	text string
	fg   int
	bg   int
}

type model struct {
	cfg      orb.Config
	goblins  []orb.Goblin
	selected int
	message  string
	events   []orb.Event
	sampler  *orb.Sampler
	help     bool
}

func (m *model) current() *orb.Goblin {
	if len(m.goblins) == 0 {
		return nil
	}
	if m.selected >= len(m.goblins) {
		m.selected = 0
	}
	return &m.goblins[m.selected]
}

func stateColor(state string) int {
	switch state {
	case "running", "success":
		return colorGreen
	case "paused", "frozen", "orphaned", "alive":
		return colorYellow
	case "failed", "killed", "dead", "aborted":
		return colorRed
	default:
		return colorCyan
	}
}

func humanBytes(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%dG", n/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%dM", n/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%dK", n/(1<<10))
	default:
		return fmt.Sprintf("%d", n)
	}
}

func orbShort(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// printRunes dibuja una fila respetando celdas (ttbox asume 1 rune = 1 celda).
func printRunes(x, y int, text string, fg, bg int, width int) {
	i := 0
	for _, r := range text {
		if i >= width {
			break
		}
		tb.SetCell(x+i, y, r, fg, bg)
		i++
	}
	for ; i < width; i++ {
		tb.SetCell(x+i, y, ' ', fg, bg)
	}
}

func drawPanel(x, y, w, h int, title string, rows []row) {
	if w < 4 || h < 3 {
		return
	}
	h = min(h, len(rows)+2)
	tb.SetColor(colorCyan, colorDefault)
	tb.Box(x, y, w, h)
	tb.SetCell(x+1, y, ' ', colorCyan, colorDefault)
	printRunes(x+3, y, title, colorCyan, colorDefault, min(w-5, len([]rune(title))))
	tb.ResetAttr()

	for i := 0; i < h-2 && i < len(rows); i++ {
		r := rows[i]
		printRunes(x+1, y+1+i, r.text, r.fg, r.bg, w-2)
	}
}

func plain(text string, fg int) row { return row{text: text, fg: fg} }

func (m *model) topRows() []row {
	cpuSpark, memSpark := m.sampler.Sparklines()
	var totalWorkers int
	var totalMem uint64
	for _, g := range m.goblins {
		totalWorkers += len(g.Workers)
		for _, w := range g.Workers {
			totalMem += w.MemCurrent
		}
	}
	return []row{
		plain(fmt.Sprintf(" cpu %s   mem %s %s", cpuSpark, memSpark, humanBytes(totalMem)), colorCyan),
		plain(fmt.Sprintf(" goblins %d  workers %d  %s", len(m.goblins), totalWorkers, m.message), colorDim),
	}
}

func (m *model) goblinsRows(cols ColumnSpec) []row {
	head := " ID" + spaces(max(1, cols.ID-2)) + " ESTADO  "
	if cols.ShowPID {
		head += spaces(max(1, cols.PIDWidth-3)) + "PID "
	}
	head += " W"
	if cols.ShowMem {
		head += spaces(max(1, cols.MemWidth-3)) + "MEM"
	}
	rows := []row{plain(head, colorDim)}
	for i, g := range m.goblins {
		cursor := "  "
		fg, bg := colorDefault, colorDefault
		if i == m.selected {
			cursor = "> "
			fg, bg = colorCursorFg, colorCursorBg
		}
		line := fmt.Sprintf("%s%-*s %-*s ", cursor, cols.ID, orbShort(g.ID, cols.ID), 7, orbShort(g.State, 7))
		if cols.ShowPID {
			line += fmt.Sprintf("%-*d ", cols.PIDWidth, g.PID)
		}
		line += fmt.Sprintf("%-2d", len(g.Workers))
		if cols.ShowMem {
			line += " " + orbShort(g.MemMax, cols.MemWidth)
		}
		rows = append(rows, row{text: line, fg: fg, bg: bg})
	}
	if len(m.goblins) == 0 {
		rows = append(rows, plain("(sin goblins vivos)", colorDim))
	}
	return rows
}

func (m *model) workersRows(cols ColumnSpec) []row {
	g := m.current()
	if g == nil {
		return []row{plain("(selecciona un goblin)", colorDim)}
	}
	head := " NAME" + spaces(max(1, cols.Name-4))
	if cols.ShowPID {
		head += spaces(max(1, cols.PIDWidth-3)) + "PID "
	}
	head += "ESTADO"
	rows := []row{
		plain(fmt.Sprintf(" Workers de %s", orbShort(g.ID, cols.Name)), colorDim),
		plain(head, colorDim),
	}
	for _, w := range g.Workers {
		state := "running"
		if w.Frozen {
			state = "frozen"
		}
		line := fmt.Sprintf(" %-*s ", cols.Name, orbShort(w.Name, cols.Name))
		if cols.ShowPID {
			line += fmt.Sprintf("%-*d ", cols.PIDWidth, w.PID)
		}
		line += fmt.Sprintf("%-8s", state)
		rows = append(rows, row{text: line, fg: stateColor(state), bg: colorDefault})
	}
	if len(g.Workers) == 0 {
		rows = append(rows, plain("(sin workers)", colorDim))
	}
	return rows
}

func (m *model) eventsRows(width int) []row {
	if len(m.events) == 0 {
		return []row{plain("(sin eventos)", colorDim)}
	}
	rows := make([]row, 0, len(m.events))
	for _, e := range m.events {
		stamp := ""
		if !e.Time.IsZero() {
			stamp = e.Time.Format("15:04:05") + " "
		}
		rows = append(rows, plain(orbShort(stamp+e.Text, width), colorDefault))
	}
	return rows
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = ' '
	}
	return string(out)
}

func (m *model) render() {
	cols, rows := tb.Size()
	l := computeLayout(cols, rows, m.cfg)
	tb.Clear()

	tb.SetColor(colorDefault, colorDefault)
	for i, r := range m.topRows() {
		printRunes(0, i, r.text, r.fg, r.bg, cols)
	}
	y := len(m.topRows()) + 1

	if m.help {
		helpRows := []row{
			plain("j / ↓    siguiente goblin", colorDefault),
			plain("k / ↑    goblin anterior", colorDefault),
			plain("p        pausar workers", colorDefault),
			plain("r        reanudar workers", colorDefault),
			plain("x        matar workers", colorDefault),
			plain("?        cerrar ayuda", colorDefault),
			plain("q        salir", colorDefault),
		}
		drawPanel(0, y, cols, max(5, min(10, rows-y-1)), "ayuda", helpRows)
		tb.Present()
		return
	}

	for _, name := range l.Widgets {
		var title string
		var widgetRows []row
		switch name {
		case "goblins":
			title, widgetRows = "Goblins", m.goblinsRows(l.Columns)
		case "workers":
			title, widgetRows = "Workers", m.workersRows(l.Columns)
		case "events":
			title, widgetRows = "Eventos", m.eventsRows(l.Width-4)
		default:
			continue
		}
		drawPanel(0, y, cols, l.Heights[name], title, widgetRows)
		y += min(l.Heights[name], len(widgetRows)+2)
	}

	footer := " [j/k] navegar  [p] pausar  [r] reanudar  [x] matar  [?] ayuda  [q] salir"
	printRunes(0, rows-2, footer, colorDim, colorDefault, cols)
	tb.Present()
}

func (m *model) refresh() {
	gs, err := orb.List()
	if err != nil {
		m.message = "error: " + err.Error()
	} else {
		m.goblins = gs
	}
	m.sampler.Capture(m.goblins)
	m.events = orb.Events("", 20)
}

func (m *model) mutate(verb string) {
	g := m.current()
	if g == nil {
		m.message = "sin goblin seleccionado"
		return
	}
	if len(g.Workers) == 0 {
		m.message = "el goblin no tiene workers"
		return
	}
	for _, w := range g.Workers {
		if _, err := verbs.Mutate(g.ID, verb, w.PID, nil); err != nil {
			m.message = fmt.Sprintf("%s: %v", verb, err)
			return
		}
	}
	m.message = fmt.Sprintf("%s → %d worker(s) de %s", verb, len(g.Workers), g.ID)
	m.refresh()
}

func main() {
	if err := tb.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "orb:", err)
		os.Exit(1)
	}
	defer func() { _ = tb.Close() }()

	m := &model{
		cfg:     orb.LoadConfig(),
		message: "listo",
		sampler: orb.NewSampler(28),
	}
	m.refresh()
	m.render()

	lastRefresh := time.Now()
	for {
		ev, err := tb.PollEventTimeout(200 * time.Millisecond)
		if err == nil {
			switch ev.Type {
			case tb.EventResize:
				m.render()
			case tb.EventKey:
				switch {
				case ev.Key == tb.KeyCtrlC || ev.Ch == 'q':
					return
				case ev.Key == tb.KeyEscape:
					if m.help {
						m.help = false
						m.render()
					}
				case ev.Ch == '?':
					m.help = !m.help
					m.render()
				case ev.Key == tb.KeyArrowDown || ev.Ch == 'j':
					if m.selected < len(m.goblins)-1 {
						m.selected++
						m.render()
					}
				case ev.Key == tb.KeyArrowUp || ev.Ch == 'k':
					if m.selected > 0 {
						m.selected--
						m.render()
					}
				case ev.Ch == 'p':
					m.mutate("pause")
					m.render()
				case ev.Ch == 'r':
					m.mutate("resume")
					m.render()
				case ev.Ch == 'x':
					m.mutate("kill")
					m.render()
				}
			}
		}
		if time.Since(lastRefresh) >= 2*time.Second {
			m.refresh()
			m.render()
			lastRefresh = time.Now()
		}
	}
}
