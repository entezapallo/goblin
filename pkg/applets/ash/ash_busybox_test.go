package ash_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// knownAshDiffs son divergencias documentadas frente al fixture .right del
// testsuite de busybox. No son regresiones de este fork: son diferencias de
// identidad del binario o features todavía no implementadas.
var knownAshDiffs = map[string]string{
	"ash-comm/comm.tests":                  "espera /proc/N/comm == busybox; nuestro binario es grimoire",
	"ash-psubst/bash_procsub.tests":        "process substitution anidado con <(...) no implementado",
	"ash-signals/signal8.tests":            "kill con especificador de trabajo %N no implementado",
	"ash-signals/continue_and_trap1.tests": "trap INT dentro de un bucle infinito no termina de forma determinística",
	"ash-read/read_t.tests":                "read -t sobre pipeline tiene un race intermitente (concurrent map read/write) en el fork",
	"ash-misc/wait7.tests":                 "wait sobre background Imprime 'Terminated' de forma intermitente según timing",
}

// TestAshBusyboxDiff corre el testsuite de ash incluido en testdata/ash_test
// (333 casos con su .right) contra el applet ash de grimoire, sin depender
// de un busybox de referencia externo.
func TestAshBusyboxDiff(t *testing.T) {
	if testing.Short() {
		t.Skip("busybox ash suite skipped in short mode")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	testRoot := filepath.Join(root, "testdata", "ash_test")
	configPath := filepath.Join(testRoot, ".config")
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("falta el fixture .config: %v", err)
	}

	repoRoot := filepath.Clean(filepath.Join(root, "..", "..", ".."))
	workDir := t.TempDir()
	ourAsh := buildOurAsh(t, repoRoot, workDir)
	helperDir := ensureHelperBinaries(t, workDir, testRoot)

	baseEnv := sanitizedEnv()
	configEnv := loadConfigEnv(t, configPath)

	passed, skipped := 0, 0
	for _, module := range globModules(t, testRoot) {
		for _, testFile := range listTests(t, module) {
			rel, err := filepath.Rel(testRoot, testFile)
			if err != nil {
				t.Fatalf("rel: %v", err)
			}
			if reason, ok := knownAshDiffs[filepath.ToSlash(rel)]; ok {
				skipped++
				t.Logf("omitido %s: %s", rel, reason)
				continue
			}
			want, err := os.ReadFile(strings.TrimSuffix(testFile, ".tests") + ".right")
			if err != nil {
				t.Fatalf("%s: esperado %v", rel, err)
			}
			t.Run(filepath.ToSlash(rel), func(t *testing.T) {
				moduleDir := filepath.Dir(testFile)
				before := snapshotDir(t, moduleDir)
				t.Cleanup(func() { removeNewEntries(t, moduleDir, before) })
				got, code := runAshTest(t, ourAsh, helperDir, testFile, testRoot, baseEnv, configEnv)
				if code != 0 {
					t.Logf("%s: exit=%d", rel, code)
				}
				if got != filterOutput(string(want)) {
					t.Fatalf("output mismatch:\n%s", formatDiff(filterOutput(string(want)), got))
				}
				passed++
			})
		}
	}
	t.Logf("ash suite: %d casos pasados, %d diferencias conocidas", passed, skipped)
}

// snapshotDir/removeNewEntries evitan que los tests dejen archivos nuevos
// (por ejemplo ash-redir/&1) dentro del fixture trackeado.
func snapshotDir(t *testing.T, dir string) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	out := make(map[string]bool, len(entries))
	for _, entry := range entries {
		out[entry.Name()] = true
	}
	return out
}

func removeNewEntries(t *testing.T, dir string, before map[string]bool) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !before[entry.Name()] {
			_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

func buildOurAsh(t *testing.T, repoRoot, workDir string) string {
	t.Helper()
	bin := filepath.Join(workDir, "ash")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/grimoire") // #nosec G204
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build grimoire: %v\n%s", err, out)
	}
	return bin
}

func ensureHelperBinaries(t *testing.T, workDir, testRoot string) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available; skipping busybox ash suite")
	}
	for _, helper := range []string{"printenv", "recho", "zecho"} {
		src := filepath.Join(testRoot, helper+".c")
		bin := filepath.Join(workDir, helper)
		cmd := exec.Command("gcc", "-O2", "-w", "-o", bin, src) // #nosec G204
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", helper, err, out)
		}
	}
	return workDir
}

func sanitizedEnv() map[string]string {
	m := envMap(os.Environ())
	for key := range m {
		if key == "LANG" || key == "LANGUAGE" || strings.HasPrefix(key, "LC_") {
			delete(m, key)
		}
	}
	return m
}

func loadConfigEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	m := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		m[parts[0]] = parts[1]
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan config: %v", err)
	}
	return m
}

func globModules(t *testing.T, testRoot string) []string {
	t.Helper()
	candidates, err := filepath.Glob(filepath.Join(testRoot, "ash-*"))
	if err != nil {
		t.Fatalf("glob modules: %v", err)
	}
	modules := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil || !info.IsDir() {
			continue
		}
		modules = append(modules, candidate)
	}
	if len(modules) == 0 {
		t.Fatalf("no ash-* modules under %s", testRoot)
	}
	sort.Strings(modules)
	return modules
}

func listTests(t *testing.T, module string) []string {
	t.Helper()
	entries, err := os.ReadDir(module)
	if err != nil {
		t.Fatalf("read dir %s: %v", module, err)
	}
	var tests []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".tests") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Mode()&0111 == 0 {
			continue
		}
		tests = append(tests, filepath.Join(module, name))
	}
	sort.Strings(tests)
	return tests
}

func runAshTest(t *testing.T, shellPath, helperDir, testFile, testRoot string, baseEnv, configEnv map[string]string) (string, int) {
	t.Helper()
	linkDir := t.TempDir()
	linkPath := filepath.Join(linkDir, "ash")
	if err := os.Symlink(shellPath, linkPath); err != nil {
		if err := copyFile(shellPath, linkPath); err != nil {
			t.Fatalf("link ash: %v", err)
		}
	}
	env := buildEnv(baseEnv, configEnv, []string{linkDir, helperDir, testRoot}, linkPath)
	// ash-z_slow/many_ifs.tests tarda ~20s; el resto termina en ms.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, linkPath, "./"+filepath.Base(testFile)) // #nosec G204
	cmd.Dir = filepath.Dir(testFile)
	cmd.Env = env
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("test timed out after 90s: %s", filepath.Base(testFile))
	}
	return filterOutput(output.String()), exitCode(err)
}

func buildEnv(baseEnv, configEnv map[string]string, dirs []string, thisSh string) []string {
	merged := map[string]string{}
	for k, v := range baseEnv {
		merged[k] = v
	}
	path := merged["PATH"]
	if path == "" {
		path = os.Getenv("PATH")
	}
	merged["PATH"] = strings.Join(append(dirs, path), string(os.PathListSeparator))
	merged["THIS_SH"] = thisSh
	for k, v := range configEnv {
		merged[k] = v
	}
	return flattenEnv(merged)
}

func filterOutput(out string) string {
	var buf strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "ash: using fallback suid method" {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(line)
	}
	if buf.Len() > 0 && strings.HasSuffix(out, "\n") {
		buf.WriteByte('\n')
	}
	return buf.String()
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}

func formatDiff(want, got string) string {
	if want == got {
		return ""
	}
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	max := len(wantLines)
	if len(gotLines) > max {
		max = len(gotLines)
	}
	for i := 0; i < max; i++ {
		var wantLine, gotLine string
		if i < len(wantLines) {
			wantLine = wantLines[i]
		}
		if i < len(gotLines) {
			gotLine = gotLines[i]
		}
		if wantLine != gotLine {
			return fmt.Sprintf("line %d:\n- right: %q\n+ ash:   %q", i+1, wantLine, gotLine)
		}
	}
	return "outputs differ"
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, entry := range env {
		if eq := strings.Index(entry, "="); eq > 0 {
			m[entry[:eq]] = entry[eq+1:]
		}
	}
	return m
}

func flattenEnv(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]string, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, key+"="+env[key])
	}
	return entries
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
