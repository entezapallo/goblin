// Package raven es el despachador tonto: lee eventos de notifications.jsonl
// y ejecuta las primitivas que ya vienen resueltas. No decide nada.
package raven

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
)

// Attempt registra un fallo de entrega de un evento.
type Attempt struct {
	Failures int       `json:"failures"`
	Next     time.Time `json:"next"`
	Error    string    `json:"error,omitempty"`
}

// State es el watermark persistente del dispatcher.
type State struct {
	Seen   map[string]bool    `json:"seen"`
	Failed map[string]Attempt `json:"failed,omitempty"`
}

func newState() State {
	return State{Seen: map[string]bool{}, Failed: map[string]Attempt{}}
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
	now := time.Now()
	for _, ev := range events {
		if state.Seen[ev.ID] {
			continue
		}
		if att, ok := state.Failed[ev.ID]; ok && now.Before(att.Next) {
			continue
		}
		failed := ""
		for _, p := range ev.Emits {
			if p.Kind == "file" || p.Kind == "" {
				continue
			}
			if err := execute(p, ev.TTY); err != nil {
				failed = err.Error()
				break
			}
		}
		if failed == "" {
			state.Seen[ev.ID] = true
			delete(state.Failed, ev.ID)
		} else {
			prev := state.Failed[ev.ID].Failures
			backoff := time.Duration(1<<min(prev, 5)) * time.Second
			state.Failed[ev.ID] = Attempt{Failures: prev + 1, Next: now.Add(backoff), Error: failed}
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return saveState(runtimeDir, state)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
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
			if ev.ID == "" {
				ev.ID = fmt.Sprintf("%s:%d", filepath.Base(path), lineNo)
			}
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
	data, err := os.ReadFile(statePath(runtimeDir)) // #nosec G304
	if os.IsNotExist(err) {
		return newState(), nil
	}
	if err != nil {
		return State{}, err
	}
	state := newState()
	if err := json.Unmarshal(data, &state); err != nil {
		return newState(), nil
	}
	if state.Seen == nil {
		state.Seen = map[string]bool{}
	}
	if state.Failed == nil {
		state.Failed = map[string]Attempt{}
	}
	return state, nil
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

func execute(p notify.EmitSpec, tty string) error {
	if p.Kind == "shoutrrr" {
		return executeShoutrrr(p)
	}
	argv := make([]string, len(p.Argv))
	for i, arg := range p.Argv {
		argv[i] = os.Expand(arg, os.Getenv)
	}
	if len(argv) == 0 {
		return fmt.Errorf("primitiva %s sin argv", p.Service)
	}
	env := append([]string{}, os.Environ()...)
	for k, v := range p.Env {
		if strings.HasPrefix(v, "$") {
			v = os.Getenv(strings.TrimPrefix(v, "$"))
		}
		env = append(env, k+"="+v)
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

// executeShoutrrr entrega por el middleware de red interno (fork podado de
// shoutrrr): raven pone la cola y el timeout, el servicio pone el protocolo
// del medio que identifica la URL ya expandida.
func executeShoutrrr(p notify.EmitSpec) error {
	url := os.Expand(p.URL, os.Getenv)
	if url == "" {
		return fmt.Errorf("%s: primitiva shoutrrr sin url", p.Service)
	}
	title := os.Expand(p.Title, os.Getenv)
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	if err := shoutrrr.Send(ctx, url, p.Stdin, title); err != nil {
		return fmt.Errorf("%s: %w", p.Service, err)
	}
	return nil
}

func validTTY(path string) bool {
	return strings.HasPrefix(path, "/dev/pts/") || strings.HasPrefix(path, "/dev/tty")
}
