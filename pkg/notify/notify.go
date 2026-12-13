// Package notify define el evento de salida de notify_when y el canal JSONL
// que lo transporta: el productor escribe eventos con primitivas ya resueltas
// y raven las entrega (archivo local, exec o red). El paquete en sí no abre
// red ni corre como daemon.
package notify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// ShoutrrrSchemes son los medios que entiende el middleware de red de raven.
// La lista vive acá (liviana) para que el productor valide la URL sin
// arrastrar los senders; internal/shoutrrr tiene un test de drift.
var ShoutrrrSchemes = []string{
	"discord", "generic", "mattermost", "ntfy", "pushover",
	"slack", "smtp", "teams", "telegram", "zulip",
}

// IsShoutrrrScheme indica si el esquema pertenece al middleware.
func IsShoutrrrScheme(scheme string) bool {
	for _, s := range ShoutrrrSchemes {
		if strings.EqualFold(scheme, s) {
			return true
		}
	}
	return false
}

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

// Values devuelve todos los valores de un parámetro, en el orden declarado.
func (s Service) Values(key string) []string {
	var out []string
	for _, p := range s.Params {
		if strings.EqualFold(p.Key, key) {
			out = append(out, p.Value)
		}
	}
	return out
}

// First devuelve el primer valor de un parámetro, o "".
func (s Service) First(key string) string {
	for _, p := range s.Params {
		if strings.EqualFold(p.Key, key) {
			return p.Value
		}
	}
	return ""
}

// Recipients es la lista de destinatarios resueltos de una primitiva.
// Acepta tanto una lista como el string de la versión anterior del JSONL:
// un evento viejo no se descarta por incompatibilidad de formato.
type Recipients []string

func (r *Recipients) UnmarshalJSON(data []byte) error {
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*r = list
		return nil
	}
	var one string
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*r = []string{one}
	return nil
}

// EmitSpec es la primitiva de salida que raven ejecuta sin interpretarla.
// Kind es "file" (ya está en el JSONL), "exec" (un argv) o "shoutrrr" (el
// adapter de red entrega al medio que identifica URL).
type EmitSpec struct {
	Kind    string            `json:"kind"`
	Argv    []string          `json:"argv,omitempty"`
	URL     string            `json:"url,omitempty"`
	Title   string            `json:"title,omitempty"`
	Stdin   string            `json:"stdin,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
	Service string            `json:"service,omitempty"`
	To      Recipients        `json:"to,omitempty"`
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
