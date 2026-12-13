// Package raven despacha los eventos de notifications.jsonl: ejecuta las
// primitivas ya resueltas por el productor, expande variables de entorno,
// aplica timeout y reintenta por emisión (no por evento) con backoff y
// dead-letter.
package raven

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"goblin/internal/shoutrrr"
	"goblin/pkg/notify"
)

const (
	pollInterval = 500 * time.Millisecond
	execTimeout  = 10 * time.Second
	maxLineBytes = 16 << 20
	// maxAttempts acota los reintentos de errores transitorios; al llegar
	// el evento queda en dead-letter (Permanent) en vez de reintentar eterno.
	maxAttempts = 8
	// seenTTL poda el watermark para que raven-state.json no crezca sin límite.
	// Sólo se poda un id que ya no está en el log: mientras el evento siga en
	// notifications.jsonl, borrar el watermark lo re-entregaría.
	seenTTL = 30 * 24 * time.Hour
	// stateVersion permite migrar raven-state.json sin descartarlo.
	stateVersion = 2
)

// Attempt registra un fallo de entrega de un evento.
type Attempt struct {
	Failures int       `json:"failures"`
	Next     time.Time `json:"next"`
	Error    string    `json:"error,omitempty"`
	// Done es la cantidad de emisiones ya entregadas: el reintento arranca
	// ahí y no reenvía las que tuvieron éxito.
	Done int `json:"done,omitempty"`
	// Permanent marca dead-letter: no se reintenta (error de configuración
	// o reintentos agotados).
	Permanent bool `json:"permanent,omitempty"`
}

// State es el watermark persistente del dispatcher.
type State struct {
	Version int                  `json:"version,omitempty"`
	Seen    map[string]bool      `json:"seen"`
	SeenAt  map[string]time.Time `json:"seen_at,omitempty"`
	Failed  map[string]Attempt   `json:"failed,omitempty"`
}

func newState() State {
	return State{
		Version: stateVersion,
		Seen:    map[string]bool{},
		SeenAt:  map[string]time.Time{},
		Failed:  map[string]Attempt{},
	}
}

func statePath(runtimeDir string) string {
	if runtimeDir == "" {
		runtimeDir = os.Getenv("XDG_RUNTIME_DIR")
	}
	if runtimeDir == "" {
		runtimeDir = os.TempDir()
	}
	return filepath.Join(runtimeDir, "goblin", "raven-state.json")
}

func lockPath(runtimeDir string) string { return statePath(runtimeDir) + ".lock" }

// Serve corre el daemon hasta que se cancela el contexto. Solo una instancia
// por usuario: toma un flock sobre el state file.
func Serve(ctx context.Context, runtimeDir string) error {
	if err := os.MkdirAll(filepath.Dir(statePath(runtimeDir)), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath(runtimeDir), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("raven: ya hay un daemon corriendo: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := RunOnce(runtimeDir); err != nil {
			fmt.Fprintf(os.Stderr, "raven: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// RunOnce procesa los eventos pendientes. Exportado para tests.
func RunOnce(runtimeDir string) error {
	events, err := readEvents(runtimeDir)
	if err != nil {
		return err
	}
	state, err := loadState(runtimeDir)
	if err != nil {
		return err
	}
	changed := false
	delivered := false
	now := time.Now()
	for _, ev := range events {
		if state.Seen[ev.ID] {
			continue
		}
		att := state.Failed[ev.ID]
		if att.Permanent {
			continue
		}
		if !att.Next.IsZero() && now.Before(att.Next) {
			continue
		}
		// completed cuenta las emisiones entregadas: un reintento retoma
		// desde la primera que falló.
		completed := att.Done
		failed := ""
		permanent := false
		for i := completed; i < len(ev.Emits); i++ {
			p := ev.Emits[i]
			if p.Kind == "file" || p.Kind == "" {
				completed = i + 1
				continue
			}
			if err := execute(p, ev.TTY); err != nil {
				failed = err.Error()
				permanent = errors.Is(err, shoutrrr.ErrPermanent)
				break
			}
			completed = i + 1
		}
		if failed == "" {
			state.Seen[ev.ID] = true
			state.SeenAt[ev.ID] = now
			delete(state.Failed, ev.ID)
			delivered = true
		} else {
			fmt.Fprintf(os.Stderr, "raven: %s: %s\n", ev.ID, failed)
			failures := att.Failures + 1
			next := Attempt{Failures: failures, Done: completed, Error: failed}
			switch {
			case permanent:
				next.Permanent = true
				next.Next = now
			case failures >= maxAttempts:
				next.Permanent = true
				next.Next = now
			default:
				next.Next = now.Add(time.Duration(1<<min(failures-1, 5)) * time.Second)
			}
			state.Failed[ev.ID] = next
		}
		changed = true
	}
	// El state se guarda antes de tocar el log: si se corta en el medio, el
	// evento sigue en el log pero ya está marcado como visto (a lo sumo se
	// descarta en la próxima compactación), nunca se pierde.
	if changed {
		if err := saveState(runtimeDir, state); err != nil {
			return err
		}
	}
	// Sólo hace falta compactar si algo se entregó: los pendientes y las
	// dead-letters se quedan en el log.
	var kept map[string]bool
	if delivered {
		kept, err = compactLog(runtimeDir, state)
		if err != nil {
			return err
		}
	}
	if pruneState(state, now, kept) {
		return saveState(runtimeDir, state)
	}
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// eventID devuelve la identidad estable del evento. Los eventos escritos por
// notify.EmitEvent siempre traen id; el fallback archivo:línea es sólo para
// JSONL escrito a mano (cambia si el archivo se compacta o rota).
func eventID(ev notify.Event, path string, lineNo int) string {
	if ev.ID != "" {
		return ev.ID
	}
	return fmt.Sprintf("%s:%d", filepath.Base(path), lineNo)
}

func readEvents(runtimeDir string) ([]notify.Event, error) {
	paths := []string{notify.Path(runtimeDir) + ".1", notify.Path(runtimeDir)}
	var out []notify.Event
	for _, path := range paths {
		f, err := os.Open(path) // #nosec G304
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev notify.Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			ev.ID = eventID(ev, path, lineNo)
			out = append(out, ev)
		}
		_ = f.Close()
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func loadState(runtimeDir string) (State, error) {
	path := statePath(runtimeDir)
	data, err := os.ReadFile(path) // #nosec G304
	if os.IsNotExist(err) {
		return newState(), nil
	}
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		// No resetear en silencio: se aparta el archivo roto y se avisa.
		corrupt := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
		if rerr := os.Rename(path, corrupt); rerr != nil {
			return State{}, fmt.Errorf("raven: state corrupto y no se pudo mover: %w", rerr)
		}
		fmt.Fprintf(os.Stderr, "raven: state corrupto movido a %s: %v\n", corrupt, err)
		return newState(), nil
	}
	if state.Version == 0 { // state de la versión anterior: los campos son aditivos
		state.Version = stateVersion
	}
	if state.Seen == nil {
		state.Seen = map[string]bool{}
	}
	if state.SeenAt == nil {
		state.SeenAt = map[string]time.Time{}
	}
	if state.Failed == nil {
		state.Failed = map[string]Attempt{}
	}
	return state, nil
}

// pruneState descarta watermarks viejos cuyo evento ya no está en el log.
// kept es nil si no hubo compactación en esta corrida: sin esa información no
// se poda nada, para no re-entregar un evento que sigue pendiente.
func pruneState(state State, now time.Time, kept map[string]bool) bool {
	if kept == nil {
		return false
	}
	changed := false
	for id, at := range state.SeenAt {
		if kept[id] || now.Sub(at) <= seenTTL {
			continue
		}
		delete(state.SeenAt, id)
		delete(state.Seen, id)
		changed = true
	}
	return changed
}

// compactLog reescribe notifications.jsonl sin los eventos ya entregados y
// fusiona la rotación .1 en el archivo actual. Toma el mismo flock que
// notify.EmitEvent, así ningún productor escribe mientras se reemplaza el
// archivo. Devuelve el conjunto de ids que quedaron en el log.
func compactLog(runtimeDir string, state State) (map[string]bool, error) {
	path := notify.Path(runtimeDir)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600) // #nosec G304
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()

	kept := map[string]bool{}
	handled := map[string]bool{}
	var lines []string
	for _, src := range []string{path + ".1", path} {
		data, err := os.ReadFile(src) // #nosec G304
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		lineNo := 0
		for _, raw := range strings.Split(string(data), "\n") {
			lineNo++
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			var ev notify.Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				fmt.Fprintf(os.Stderr, "raven: línea ilegible descartada de %s:%d: %v\n",
					filepath.Base(src), lineNo, err)
				continue
			}
			id := eventID(ev, src, lineNo)
			if handled[id] {
				continue
			}
			handled[id] = true
			if state.Seen[id] {
				continue
			}
			kept[id] = true
			lines = append(lines, line)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".notifications-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	for _, line := range lines {
		if _, err := tmp.WriteString(line + "\n"); err != nil {
			tmp.Close()
			return nil, err
		}
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return nil, err
	}
	// .1 ya está fusionado en el archivo actual.
	if err := os.Remove(path + ".1"); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return kept, nil
}

func saveState(runtimeDir string, state State) error {
	path := statePath(runtimeDir)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".raven-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// DeadLetter es un evento que raven no pudo entregar (dead-letter o
// reintento pendiente).
type DeadLetter struct {
	ID string `json:"id"`
	Attempt
}

// Status lista los eventos fallidos, ordenados por id.
func Status(runtimeDir string) ([]DeadLetter, error) {
	state, err := loadState(runtimeDir)
	if err != nil {
		return nil, err
	}
	out := make([]DeadLetter, 0, len(state.Failed))
	for id, att := range state.Failed {
		out = append(out, DeadLetter{ID: id, Attempt: att})
	}
	slices.SortFunc(out, func(a, b DeadLetter) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// Retry rearma los eventos fallidos (todos si id == "") conservando las
// emisiones ya entregadas.
func Retry(runtimeDir, id string) (int, error) {
	state, err := loadState(runtimeDir)
	if err != nil {
		return 0, err
	}
	n := 0
	for eid, att := range state.Failed {
		if id != "" && eid != id {
			continue
		}
		att.Failures = 0
		att.Next = time.Time{}
		att.Error = ""
		att.Permanent = false
		state.Failed[eid] = att
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("raven: no hay eventos fallidos que coincidan")
	}
	return n, saveState(runtimeDir, state)
}

// Purge descarta los eventos fallidos (todos si id == "") del state y del
// log: no se vuelven a intentar.
func Purge(runtimeDir, id string) (int, error) {
	state, err := loadState(runtimeDir)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	n := 0
	for eid := range state.Failed {
		if id != "" && eid != id {
			continue
		}
		delete(state.Failed, eid)
		state.Seen[eid] = true
		state.SeenAt[eid] = now
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("raven: no hay eventos fallidos que coincidan")
	}
	if err := saveState(runtimeDir, state); err != nil {
		return 0, err
	}
	// compactLog los saca del log porque quedaron marcados como vistos.
	if _, err := compactLog(runtimeDir, state); err != nil {
		return 0, err
	}
	return n, nil
}

func execute(p notify.EmitSpec, tty string) error {
	if p.Kind == "shoutrrr" {
		return executeShoutrrr(p)
	}
	argv := make([]string, len(p.Argv))
	for i, arg := range p.Argv {
		v, err := expandArg(arg)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Service, err)
		}
		argv[i] = v
	}
	if len(argv) == 0 {
		return fmt.Errorf("%w: primitiva %s sin argv", shoutrrr.ErrPermanent, p.Service)
	}
	env := append([]string{}, os.Environ()...)
	for k, v := range p.Env {
		expanded, err := expandArg(v)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", p.Service, k, err)
		}
		env = append(env, k+"="+expanded)
	}
	if tty != "" && validTTY(tty) {
		for _, k := range []string{"RAVEN_TTY", "TTY"} {
			found := false
			for _, e := range env {
				if strings.HasPrefix(e, k+"=") {
					found = true
					break
				}
			}
			if !found {
				env = append(env, k+"="+tty)
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- argv compuesto por el productor
	cmd.Env = env
	cmd.Stdin = strings.NewReader(p.Stdin)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", p.Service, err)
	}
	return nil
}

// executeShoutrrr entrega por el adapter de red (internal/shoutrrr): raven
// pone la cola, la expansión de variables y el timeout; el servicio pone el
// protocolo del medio que identifica la URL.
func executeShoutrrr(p notify.EmitSpec) error {
	url, err := expandEnv(p.URL)
	if err != nil {
		return fmt.Errorf("%s: url: %w", p.Service, err)
	}
	if url == "" {
		return fmt.Errorf("%w: %s: primitiva shoutrrr sin url", shoutrrr.ErrPermanent, p.Service)
	}
	title, err := expandEnv(p.Title)
	if err != nil {
		return fmt.Errorf("%s: title: %w", p.Service, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	if err := shoutrrr.Send(ctx, url, p.Stdin, title, p.Params); err != nil {
		return fmt.Errorf("%s: %w", p.Service, err)
	}
	return nil
}

// varRef matchea un argumento que es exactamente $VAR o ${VAR}.
var varRef = regexp.MustCompile(`^\$\{?[A-Za-z_][A-Za-z0-9_]*\}?$`)

// expandArg expande sólo referencias puras a variables. Los scripts de shell
// (p. ej. el de desktop) contienen $VAR que debe expandir el shell al correr,
// con el entorno que raven les pasa: tocarlos acá los rompería.
func expandArg(s string) (string, error) {
	if !varRef.MatchString(s) {
		return s, nil
	}
	return expandEnv(s)
}

// Check valida que las variables de entorno referenciadas por los eventos
// pendientes existan en el entorno de raven, sin ejecutar ninguna primitiva.
// Sirve de preflight para `raven serve`.
func Check(runtimeDir string) error {
	events, err := readEvents(runtimeDir)
	if err != nil {
		return err
	}
	var missing []string
	for _, ev := range events {
		for _, p := range ev.Emits {
			if p.Kind != "shoutrrr" && p.Kind != "exec" {
				continue
			}
			for _, s := range []string{p.URL, p.Title} {
				missing = append(missing, missingRefs(s)...)
			}
			for _, arg := range p.Argv {
				if varRef.MatchString(arg) {
					missing = append(missing, missingRefs(arg)...)
				}
			}
			for _, v := range p.Env {
				if varRef.MatchString(v) {
					missing = append(missing, missingRefs(v)...)
				}
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	return fmt.Errorf("raven: variables de entorno sin definir: %s", strings.Join(missing, ", "))
}

// missingRefs devuelve las variables referenciadas en s que no están en el
// entorno. `$$` es un $ literal, igual que en expandEnv.
func missingRefs(s string) []string {
	var missing []string
	os.Expand(s, func(name string) string {
		if name == "$" {
			return "$"
		}
		if _, ok := os.LookupEnv(name); !ok {
			missing = append(missing, name)
		}
		return ""
	})
	return missing
}

// expandEnv expande $VAR/${VAR} contra el entorno de raven. $$ produce un $
// literal. Una variable sin definir es error permanente: entregar con el
// valor vacío escondería una configuración rota.
func expandEnv(s string) (string, error) {
	var missing []string
	out := os.Expand(s, func(name string) string {
		if name == "$" {
			return "$"
		}
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%w: variable(s) de entorno sin definir: %s",
			shoutrrr.ErrPermanent, strings.Join(missing, ", "))
	}
	return out, nil
}

func validTTY(path string) bool {
	return strings.HasPrefix(path, "/dev/pts/") || strings.HasPrefix(path, "/dev/tty")
}
