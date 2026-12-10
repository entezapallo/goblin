package pathscope

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "goblin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "path.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.WorkDir.UseWorker || cfg.WorkDir.Path != "" {
		t.Fatalf("workdir=%+v", cfg.WorkDir)
	}
	if len(cfg.Include) == 0 || len(cfg.Extra) != 0 {
		t.Fatalf("config=%+v", cfg)
	}
}

func TestLoadConfigValid(t *testing.T) {
	writeConfig(t, `{"include":["cat","sh"],"extra":["/usr/bin/awk"],"workdir":"/srv/work"}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Include) != 2 || cfg.Include[0] != "cat" {
		t.Fatalf("include=%v", cfg.Include)
	}
	if len(cfg.Extra) != 1 || cfg.Extra[0] != "/usr/bin/awk" {
		t.Fatalf("extra=%v", cfg.Extra)
	}
	if cfg.WorkDir.UseWorker || cfg.WorkDir.Path != "/srv/work" {
		t.Fatalf("workdir=%+v", cfg.WorkDir)
	}
}

func TestLoadConfigWorkdirTrue(t *testing.T) {
	writeConfig(t, `{"workdir":true}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.WorkDir.UseWorker || cfg.WorkDir.Path != "" {
		t.Fatalf("workdir=%+v", cfg.WorkDir)
	}
}

func TestLoadConfigRejectsUnknownKey(t *testing.T) {
	writeConfig(t, `{"workdir":true,"workdirs":false}`)
	if _, err := LoadConfig(); err == nil {
		t.Error("clave desconocida: esperaba error")
	}
}

func TestLoadConfigRejectsWorkdir(t *testing.T) {
	cases := []string{
		`{"workdir":false}`,
		`{"workdir":0}`,
		`{"workdir":null}`,
		`{"workdir":{}}`,
		`{"workdir":["/tmp"]}`,
		`{"workdir":"relativa"}`,
		`{"workdir":""}`,
		`{"workdir":`,
	}
	for _, body := range cases {
		writeConfig(t, body)
		if _, err := LoadConfig(); err == nil {
			t.Errorf("workdir %s: esperaba error", body)
		}
	}
}
