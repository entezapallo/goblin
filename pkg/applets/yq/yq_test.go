package yq_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"goblin/pkg/applets/yq"
	"goblin/pkg/core"
)

func runYq(t *testing.T, in string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb strings.Builder
	code := yq.Run(&core.Stdio{In: strings.NewReader(in), Out: &out, Err: &errb}, args)
	return out.String(), errb.String(), code
}

func TestRunYqYAMLPath(t *testing.T) {
	out, errb, code := runYq(t, "a:\n  b: 42\nlist:\n  - uno\n  - dos\n", ".a.b")
	if code != 0 || strings.TrimSpace(out) != "42" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errb)
	}
}

func TestRunYqJSONOutput(t *testing.T) {
	out, _, code := runYq(t, "a: 1\n", "-o", "json", ".")
	if code != 0 || !strings.Contains(out, `"a": 1`) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestRunYqJSONOutputEqualsForm(t *testing.T) {
	out, _, code := runYq(t, "a: 1\n", "-o=json", ".")
	if code != 0 || !strings.Contains(out, `"a": 1`) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestRunYqAutoOutputFollowsExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.json")
	if err := os.WriteFile(path, []byte(`{"a": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code := runYq(t, "", ".", path)
	if code != 0 || !strings.Contains(out, `"a": 1`) {
		t.Fatalf("code=%d out=%q err=%q", code, out, errb)
	}
}

func TestRunYqComplexExpression(t *testing.T) {
	out, errb, code := runYq(t, "items:\n  - name: x\n    ok: true\n  - name: y\n    ok: false\n", `.items[] | select(.ok) | .name`)
	if code != 0 || strings.TrimSpace(out) != "x" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errb)
	}
}

func TestRunYqTomlInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conf.toml")
	if err := os.WriteFile(path, []byte("title = \"hola\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code := runYq(t, "", ".title", path)
	if code != 0 || strings.TrimSpace(out) != "hola" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errb)
	}
}

func TestRunYqLuaRejected(t *testing.T) {
	_, errb, code := runYq(t, "a: 1\n", "-o", "lua", ".")
	if code == 0 || !strings.Contains(errb, "lua") {
		t.Fatalf("code=%d err=%q", code, errb)
	}
}

func TestRunYqBadExpression(t *testing.T) {
	_, _, code := runYq(t, "a: 1\n", ".[")
	if code == 0 {
		t.Fatal("esperaba error de expresión")
	}
}

func TestRunYqInPlace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.yaml")
	if err := os.WriteFile(path, []byte("a: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errb, code := runYq(t, "", "-i", `.b = "nuevo"`, path)
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errb)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "nuevo") {
		t.Fatalf("archivo=%q err=%v", data, err)
	}
}
