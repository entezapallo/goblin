// Package pathscope es el subsistema de PATH privado de gash: un directorio
// de symlinks por goblin que funciona como un "lesser chroot". La
// configuración se lee una sola vez al arrancar gash (estilo orb/config.go):
// no hay recarga en caliente ni verbo de socket que la cambie.
package pathscope

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config describe el PATH privado y el directorio de trabajo de los workers.
// Si el archivo no existe se usa DefaultConfig; si existe y es inválido,
// LoadConfig devuelve error para que gash muera antes de levantar el goblin.
type Config struct {
	Include []string `json:"include"`
	Extra   []string `json:"extra"`
	WorkDir WorkDir  `json:"workdir"`
}

// WorkDir acepta exactamente dos formas: true (usa el workDir por worker) o
// una ruta absoluta (cwd fijo). Cualquier otro valor es error de parseo.
type WorkDir struct {
	UseWorker bool
	Path      string
}

func (w *WorkDir) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case bool:
		if !v {
			return errors.New("workdir: false no permitido; use true o una ruta absoluta")
		}
		*w = WorkDir{UseWorker: true}
		return nil
	case string:
		if v == "" || !filepath.IsAbs(v) {
			return fmt.Errorf("workdir: la ruta debe ser absoluta: %q", v)
		}
		*w = WorkDir{Path: v}
		return nil
	default:
		return fmt.Errorf("workdir: se esperaba true o una ruta absoluta (string), se recibió %s", string(data))
	}
}

func (w WorkDir) MarshalJSON() ([]byte, error) {
	if w.UseWorker {
		return []byte("true"), nil
	}
	return json.Marshal(w.Path)
}

// DefaultConfig usa el core como include (es redundante: el core siempre se
// agrega). Lo que el usuario ponga en include se suma al core; lo que no esté
// en ninguno de los dos no existe por nombre.
func DefaultConfig() Config {
	return Config{
		Include: append([]string{}, coreNames...),
		WorkDir: WorkDir{UseWorker: true},
	}
}

// LoadConfig lee $XDG_CONFIG_HOME/goblin/path.json. Un archivo ausente no es
// error: se aplican los defaults. Un JSON malo (en particular un workdir con
// valor distinto de true o string) sí lo es.
func LoadConfig() (Config, error) {
	cfg := DefaultConfig()
	path := configPath()
	data, err := os.ReadFile(path) // #nosec G304 -- config del usuario
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("pathscope: %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // un typo en una clave es error, no default silencioso
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("pathscope: %s: %w", path, err)
	}
	return cfg, nil
}

func configPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return filepath.Join(os.TempDir(), "goblin", "path.json")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "goblin", "path.json")
}
