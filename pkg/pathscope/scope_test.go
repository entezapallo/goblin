package pathscope

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBinaries(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeCoreEnv apunta el core a rutas falsas para los tests que no crean los
// binarios hermanos: buildLinks solo necesita resolver nombres, no ejecutarlos.
func fakeCoreEnv(t *testing.T, gg string) {
	t.Helper()
	t.Setenv("GOBLIN_GG", gg)
	t.Setenv("GOBLIN_GRIMOIRE", "/fake/grimoire")
	t.Setenv("GOBLIN_BIN", "/fake/goblin")
	t.Setenv("GOBLIN_GUARD", "/fake/gguard")
	t.Setenv("GOBLIN_GASH", "/fake/gash")
}

func TestApplyDefaultScope(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	exeDir := t.TempDir()
	fakeBinaries(t, exeDir, "gash", "goblin", "gguard", "grimoire")
	gg := filepath.Join(t.TempDir(), "gg")
	fakeBinaries(t, filepath.Dir(gg), "gg")
	t.Setenv("GOBLIN_GG", gg)

	runtime := t.TempDir()
	scope, err := Apply("un-goblin", runtime, exeDir)
	if err != nil {
		t.Fatal(err)
	}
	binDir := scope.BinDir
	if want := filepath.Join(runtime, "goblin", "un-goblin", "bin"); binDir != want {
		t.Fatalf("binDir=%s, want %s", binDir, want)
	}
	if scope.GGPath != gg || !filepath.IsAbs(scope.GGPath) {
		t.Fatalf("GGPath=%q, want %q", scope.GGPath, gg)
	}
	if got := os.Getenv("PATH"); !strings.HasPrefix(got, binDir+string(os.PathListSeparator)) {
		t.Fatalf("PATH=%s, want prefijo %s", got, binDir)
	}
	if got := os.Getenv("GOBLIN_WORKDIR_ROOT"); got == "" {
		t.Fatal("GOBLIN_WORKDIR_ROOT vacío; esperaba pwd")
	}
	for name, wantTarget := range map[string]string{
		"cat":      filepath.Join(exeDir, "grimoire"),
		"gash":     filepath.Join(exeDir, "gash"),
		"gg":       gg,
		"grimoire": filepath.Join(exeDir, "grimoire"),
	} {
		target, err := os.Readlink(filepath.Join(binDir, name))
		if err != nil {
			t.Errorf("symlink %s: %v", name, err)
		} else if target != wantTarget {
			t.Errorf("symlink %s -> %s, want %s", name, target, wantTarget)
		}
	}
	if target, err := os.Readlink(filepath.Join(binDir, "sh")); err != nil || target == "" {
		t.Errorf("symlink sh: %s (%v)", target, err)
	}
}

func TestApplyCustomWorkDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	work := filepath.Join(home, "work")
	dir := filepath.Join(home, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	body := `{"include":["sh"],"workdir":"` + work + `"}`
	if err := os.WriteFile(filepath.Join(dir, "path.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	gg := filepath.Join(t.TempDir(), "gg")
	fakeBinaries(t, filepath.Dir(gg), "gg")
	fakeCoreEnv(t, gg)

	if _, err := Apply("otro", t.TempDir(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GOBLIN_WORKDIR_ROOT"); got != work {
		t.Fatalf("GOBLIN_WORKDIR_ROOT=%s, want %s", got, work)
	}
	if st, err := os.Stat(work); err != nil || !st.IsDir() {
		t.Fatalf("workdir %s: %v", work, err)
	}
}

func TestApplyWithOptions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	exeDir := t.TempDir()
	fakeBinaries(t, exeDir, "gash", "goblin", "gguard", "grimoire")
	gg := filepath.Join(t.TempDir(), "gg")
	fakeBinaries(t, filepath.Dir(gg), "gg")
	t.Setenv("GOBLIN_GG", gg)

	toolDir := t.TempDir()
	tool := filepath.Join(toolDir, "mi-herramienta")
	fakeBinaries(t, toolDir, "mi-herramienta")
	t.Setenv("PATH", toolDir)

	dir := t.TempDir()
	scope, err := ApplyWithOptions("opts", t.TempDir(), exeDir, Options{
		Dir:      dir,
		FromPath: []string{"mi-herramienta"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("GOBLIN_WORKDIR_ROOT"); got != dir {
		t.Fatalf("WORKDIR_ROOT=%q, want %q", got, dir)
	}
	if target, err := os.Readlink(filepath.Join(scope.BinDir, "mi-herramienta")); err != nil || target != tool {
		t.Fatalf("symlink herramienta=%q (%v)", target, err)
	}
	if os.Getenv("PATH") != scope.BinDir {
		t.Fatalf("PATH con frompath explícito no debe heredar: %q", os.Getenv("PATH"))
	}
}

func TestApplyRejectsInvalid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := Apply("con/slash", t.TempDir(), t.TempDir()); err == nil {
		t.Error("id con slash: esperaba error")
	}
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "path.json"), []byte(`{"include":["programa-inexistente"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	gg := filepath.Join(t.TempDir(), "gg")
	fakeBinaries(t, filepath.Dir(gg), "gg")
	fakeCoreEnv(t, gg)
	if _, err := Apply("id", t.TempDir(), t.TempDir()); err == nil {
		t.Error("include desconocido: esperaba error")
	}
}

func TestApplyCoreIsMandatory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// La config pide solo "head": el core debe seguir ahí.
	if err := os.WriteFile(filepath.Join(dir, "path.json"), []byte(`{"include":["head"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	exeDir := t.TempDir()
	fakeBinaries(t, exeDir, "gash", "goblin", "gguard", "grimoire")
	gg := filepath.Join(t.TempDir(), "gg")
	fakeBinaries(t, filepath.Dir(gg), "gg")
	t.Setenv("GOBLIN_GG", gg)

	scope, err := Apply("core", t.TempDir(), exeDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range append([]string{"head"}, coreNames...) {
		if optionalBins[name] {
			continue
		}
		if target, err := os.Readlink(filepath.Join(scope.BinDir, name)); err != nil || target == "" {
			t.Errorf("falta el symlink de %s (%v)", name, err)
		}
	}

	// Sin gg no hay bootstrap: error inmediato, no un goblin muerto luego.
	// PATH se aísla para que un gg instalado en el sistema no invalide el test.
	t.Setenv("GOBLIN_GG", "")
	t.Setenv("PATH", t.TempDir())
	exeNoGG := t.TempDir()
	if _, err := Apply("core", t.TempDir(), exeNoGG); err == nil {
		t.Error("sin gg: esperaba error")
	}
}

func TestMaterializeRemovesStale(t *testing.T) {
	binDir := t.TempDir()
	stale := filepath.Join(binDir, "head")
	if err := os.Symlink("/bin/true", stale); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{"cat": "/bin/true"}
	if err := materialize(binDir, links); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Errorf("symlink viejo sigue ahí: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(binDir, "cat")); err != nil {
		t.Errorf("symlink nuevo falta: %v", err)
	}
	// Un archivo real (no symlink) no se sobreescribe: es error.
	if err := os.WriteFile(filepath.Join(binDir, "intruso"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := materialize(binDir, links); err == nil {
		t.Error("entrada inesperada: esperaba error")
	}
}
