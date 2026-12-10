// Package notify es el canal de salida de notify_when: un archivo JSONL
// local, observable con cat, sin red ni credenciales. No es un daemon.
package notify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

// BuiltinServices son los servicios que existen aunque el script no los
// declare. Se compilan a primitivas en pkg/emit.
func BuiltinServices() []Service {
	return []Service{
		{Name: "default", Applet: "file"},
		{Name: "file", Applet: "file"},
		{Name: "desktop", Bin: "notify-send", Applet: "notify"},
		{Name: "terminal", Bin: "sh", Applet: "terminal"},
	}
}

// IsReservedService indica si un nombre no puede redefinirse con `service`.
func IsReservedService(name string) bool {
	switch name {
	case "default", "file", "desktop", "terminal":
		return true
	}
	return false
}

var eventSeq atomic.Uint64

// nextID genera un id único por proceso para dedupe/state del dispatcher.
func nextID() string {
	return fmt.Sprintf("%d-%d-%d", time.Now().UnixNano(), os.Getpid(), eventSeq.Add(1))
}

// Param es un parámetro de un servicio declarado en el header de gash.
// Key es el nombre que espera el binario; Value es el nombre en la regla o
// una variable de entorno ($VAR).
type Param struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Service describe un destino de notificación ya resuelto por el productor.
type Service struct {
	Name   string  `json:"name"`
	Bin    string  `json:"bin,omitempty"`
	Applet string  `json:"applet,omitempty"`
	Params []Param `json:"params,omitempty"`
}

// EmitSpec es la primitiva de salida que raven ejecuta sin interpretarla.
// Kind es "file" (ya está en el JSONL), "exec" (un argv) o "shoutrrr" (el
// middleware de red interno entrega al medio que identifica URL).
type EmitSpec struct {
	Kind    string            `json:"kind"`
	Argv    []string          `json:"argv,omitempty"`
	URL     string            `json:"url,omitempty"`
	Title   string            `json:"title,omitempty"`
	Stdin   string            `json:"stdin,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Service string            `json:"service,omitempty"`
	To      string            `json:"to,omitempty"`
}

// Event es una línea de notifications.jsonl.
type Event struct {
	TS      time.Time  `json:"ts"`
	ID      string     `json:"id,omitempty"`
	Channel string     `json:"channel"`
	Data    string     `json:"data"`
	TTY     string     `json:"tty,omitempty"`
	Emits   []EmitSpec `json:"emits,omitempty"`
}

// Dir devuelve el directorio de estado del usuario.
func Dir() string {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = os.TempDir()
	}
	return filepath.Join(runtimeDir, "goblin")
}

// Path devuelve el archivo de notificaciones.
func Path(runtimeDir string) string {
	if runtimeDir == "" {
		return filepath.Join(Dir(), "notifications.jsonl")
	}
	return filepath.Join(runtimeDir, "goblin", "notifications.jsonl")
}

// MaxFileBytes es el tamaño a partir del cual notifications.jsonl se rota
// a notifications.jsonl.1. Es var para poder acortarlo en los tests.
var MaxFileBytes int64 = 4 << 20

// Emit escribe una notificación local (primitiva file). Es el comportamiento
// histórico y el que usan on_orphan/unborn.
func Emit(runtimeDir, channel, data string) error {
	return EmitEvent(runtimeDir, Event{
		Channel: channel,
		Data:    data,
		Emits:   []EmitSpec{{Kind: "file", Service: channel}},
	})
}

// EmitEvent escribe un evento ya compuesto por el productor. El lock evita
// que dos goblins roten/copartan el archivo al mismo tiempo.
func EmitEvent(runtimeDir string, ev Event) error {
	path := Path(runtimeDir)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600) // #nosec G304 -- path derivado del runtime dir
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		_ = lock.Close()
		return err
	}
	defer func() {
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		_ = lock.Close()
	}()

	if info, err := os.Stat(path); err == nil && info.Size() > MaxFileBytes {
		if err := rotate(path); err != nil {
			return err
		}
	}
	if ev.ID == "" {
		ev.ID = nextID()
	}
	if ev.TS.IsZero() {
		ev.TS = time.Now()
	}
	if ev.TTY == "" {
		ev.TTY = os.Getenv("RAVEN_TTY")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600) // #nosec G304 -- path derivado del runtime dir
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(ev)
}

// rotate descarta la rotación anterior y mueve el archivo actual a .1.
func rotate(path string) error {
	backup := path + ".1"
	if err := os.Remove(backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(path, backup)
}
