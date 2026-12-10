package pathscope

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Scope es el resultado de Apply: PATH instalado, directorio privado, la
// ruta absoluta de gg que debe usar el instructor y el workdir configurado.
type Scope struct {
	Path    string
	BinDir  string
	GGPath  string
	WorkDir string
}

// Options es la config de PATH/cwd que viene del header de gash.
type Options struct {
	Dir      string   // cwd de los workers; vacío o "." = pwd del instructor
	FromPath []string // nombres a resolver; vacío = "." (heredar todo el PATH)
}

// Apply usa los defaults: pwd como cwd y PATH original heredado.
func Apply(id, runtimeDir, exeDir string) (Scope, error) {
	return ApplyWithOptions(id, runtimeDir, exeDir, Options{})
}

// ApplyWithOptions materializa el directorio privado de symlinks e instala
// el PATH del subsistema. Debe llamarse una sola vez, al arrancar gash.
func ApplyWithOptions(id, runtimeDir, exeDir string, opts Options) (Scope, error) {
	var empty Scope
	if id == "" || strings.ContainsAny(id, "/.") {
		return empty, fmt.Errorf("pathscope: id inválido: %q", id)
	}
	if exeDir == "" {
		exe, err := os.Executable()
		if err != nil {
			return empty, err
		}
		exeDir = filepath.Dir(exe)
	}

	cfg, err := LoadConfig()
	if err != nil {
		return empty, err
	}
	fromPath := opts.FromPath
	if len(fromPath) == 0 {
		fromPath = []string{"."}
	}
	links, ggPath, appendAll, err := buildLinks(cfg, exeDir, fromPath)
	if err != nil {
		return empty, err
	}

	binDir := filepath.Join(runtimeOrTemp(runtimeDir), "goblin", id, "bin")
	if err := materialize(binDir, links); err != nil {
		return empty, err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return empty, err
	}
	dir := opts.Dir
	if dir == "" && cfg.WorkDir.Path != "" {
		dir = cfg.WorkDir.Path
	}
	if dir == "" || dir == "." {
		dir = cwd
	}
	if !filepath.IsAbs(dir) {
		return empty, fmt.Errorf("pathscope: dir debe ser absoluto: %q", dir)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return empty, fmt.Errorf("pathscope: workdir %s: %w", dir, err)
	}
	if err := os.Setenv("GOBLIN_WORKDIR_ROOT", dir); err != nil {
		return empty, err
	}

	path := binDir
	if appendAll {
		path = binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	if err := os.Setenv("PATH", path); err != nil {
		return empty, err
	}
	return Scope{Path: path, BinDir: binDir, GGPath: ggPath, WorkDir: dir}, nil
}

// buildLinks resuelve cada nombre a un target absoluto. Lo hace antes de
// cambiar PATH, para que LookPath todavía vea el PATH original. El core va
// primero y no puede ser removido por la config.
func buildLinks(cfg Config, exeDir string, fromPath []string) (map[string]string, string, bool, error) {
	appendAll := false
	fromSet := map[string]bool{}
	for _, name := range fromPath {
		if name == "." {
			appendAll = true
			continue
		}
		if name == "" || strings.ContainsAny(name, "/\\") || name == ".." {
			return nil, "", false, fmt.Errorf("pathscope: frompath inválido: %q", name)
		}
		fromSet[name] = true
	}

	names := make([]string, 0, len(coreNames)+len(cfg.Include)+len(fromSet))
	seen := map[string]bool{}
	for _, name := range append(append(append([]string{}, coreNames...), cfg.Include...), keysOf(fromSet)...) {
		if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
			return nil, "", false, fmt.Errorf("pathscope: include inválido: %q", name)
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}

	links := make(map[string]string, len(names)+len(cfg.Extra))
	grimoire := ""
	for _, name := range names {
		switch {
		case name == "sh":
			path, err := exec.LookPath("sh")
			if err != nil {
				path = "/bin/sh"
			}
			links[name] = path
		case name == "gg":
			path := resolveGG(exeDir)
			if path == "" {
				return nil, "", false, fmt.Errorf("pathscope: no se encontró gg (GOBLIN_GG o scripts/gg)")
			}
			links[name] = path
		case appletNames[name]:
			if grimoire == "" {
				var ok bool
				grimoire, ok = resolveBinary("grimoire", exeDir)
				if !ok {
					return nil, "", false, fmt.Errorf("pathscope: no se encontró grimoire para los applets")
				}
			}
			links[name] = grimoire
		case subsystemBins[name]:
			path, ok := resolveBinary(name, exeDir)
			if !ok {
				if optionalBins[name] {
					fmt.Fprintf(os.Stderr, "pathscope: %s no encontrado (opcional)\n", name)
					continue
				}
				return nil, "", false, fmt.Errorf("pathscope: no se encontró el binario %q", name)
			}
			links[name] = path
		case fromSet[name]:
			path, err := exec.LookPath(name)
			if err != nil {
				return nil, "", false, fmt.Errorf("pathscope: frompath %q no resuelve: %w", name, err)
			}
			links[name] = path
		default:
			return nil, "", false, fmt.Errorf("pathscope: include desconocido: %q", name)
		}
	}
	for _, path := range cfg.Extra {
		if !filepath.IsAbs(path) {
			return nil, "", false, fmt.Errorf("pathscope: extra debe ser absoluto: %q", path)
		}
		st, err := os.Stat(path) // #nosec G304 -- ruta declarada por el usuario
		if err != nil {
			return nil, "", false, fmt.Errorf("pathscope: extra %s: %w", path, err)
		}
		if st.IsDir() {
			return nil, "", false, fmt.Errorf("pathscope: extra es un directorio: %s", path)
		}
		links[filepath.Base(path)] = path // extra gana si repite un nombre
	}
	return links, links["gg"], appendAll, nil
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// binaryEnv usa las mismas variables que cmd/gash/cmd/summon para resolver
// los binarios propios, de modo que el bin privado no apunte a otro goblin
// ni a otro guard que los que va a lanzar este instructor.
func binaryEnv(name string) string {
	switch name {
	case "goblin":
		return "GOBLIN_BIN"
	case "gguard":
		return "GOBLIN_GUARD"
	default:
		return "GOBLIN_" + strings.ToUpper(name)
	}
}

func resolveBinary(name, exeDir string) (string, bool) {
	if env := os.Getenv(binaryEnv(name)); env != "" {
		return env, true
	}
	path := filepath.Join(exeDir, name)
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		return path, true
	}
	path, err := exec.LookPath(name)
	return path, err == nil
}

// resolveGG devuelve una ruta absoluta o vacío. Nunca devuelve el nombre
// simple "gg": con el PATH ya scopeado eso dependería de que el bin privado
// tenga el symlink, que es justo lo que estamos construyendo. Como último
// recurso se busca gg en el PATH original (make install lo deja en ~/.local/bin).
func resolveGG(exeDir string) string {
	candidates := []string{os.Getenv("GOBLIN_GG")}
	candidates = append(candidates,
		filepath.Join(exeDir, "scripts", "gg"),
		filepath.Join(exeDir, "..", "scripts", "gg"),
		filepath.Join("scripts", "gg"),
	)
	if p, err := exec.LookPath("gg"); err == nil && p != "" {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		abs, err := filepath.Abs(c) // #nosec G304 -- ruta declarada por el instructor
		if err != nil {
			continue
		}
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs
		}
	}
	return ""
}

// materialize crea el bin privado y deja exactamente los symlinks pedidos:
// los que sobraron de una corrida anterior se borran para que la config no
// se ensanche sin querer.
func materialize(binDir string, links map[string]string) error {
	if err := os.MkdirAll(binDir, 0700); err != nil {
		return fmt.Errorf("pathscope: crear %s: %w", binDir, err)
	}
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if _, wanted := links[name]; wanted {
			continue
		}
		if entry.Type()&os.ModeSymlink == 0 {
			return fmt.Errorf("pathscope: entrada inesperada en %s: %s", binDir, name)
		}
		if err := os.Remove(filepath.Join(binDir, name)); err != nil {
			return err
		}
	}
	for name, target := range links {
		path := filepath.Join(binDir, name)
		if _, err := os.Lstat(path); err == nil {
			if err := os.Remove(path); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.Symlink(target, path); err != nil {
			return fmt.Errorf("pathscope: symlink %s -> %s: %w", name, target, err)
		}
	}
	return nil
}

func runtimeOrTemp(runtimeDir string) string {
	if runtimeDir == "" {
		return os.TempDir()
	}
	return runtimeDir
}
