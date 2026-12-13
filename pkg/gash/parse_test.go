package gash_test

import (
	"strings"
	"testing"

	"goblin/pkg/contract"
	"goblin/pkg/gash"
)

const sample = `name demo
resources memory=2G cpu=1 workers=2
dir /tmp/gash-demo
frompath mi-herramienta

service mail {
  bin: shoutrrr
  params:
    url: $MAIL_URL
    to:
      - a@b.c
      - x@y.z
}

on_orphan kill

define align
let
  memory=512
  cpu=1
  workers=2
  labels part=1
  abort_when {match 'CUDA out of memory' in stderr}
  fail_when {gte failed_count 2}
  notify_when {gt time 30s}
  on_job_exit echo OK
  on_error echo FAIL
  on_leftover term 5
tel

echo before
grun align part=2
  echo working
nurg
echo after
`

func TestParse(t *testing.T) {
	s, err := gash.Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if s.Header.Name != "demo" || s.Header.MemoryMB != 2048 || s.Header.Orphan != "kill" {
		t.Fatalf("header=%+v", s.Header)
	}
	if s.Header.Dir != "/tmp/gash-demo" || len(s.Header.FromPath) != 1 || s.Header.FromPath[0] != "mi-herramienta" {
		t.Fatalf("path config=%+v %+v", s.Header.Dir, s.Header.FromPath)
	}
	if len(s.Header.Services) != 1 || s.Header.Services[0].Bin != "shoutrrr" ||
		s.Header.Services[0].Applet != "default" || len(s.Header.Services[0].Params) != 3 {
		t.Fatalf("services=%+v", s.Header.Services)
	}
	def := s.Defs["align"]
	if def == nil {
		t.Fatal("define align no encontrado")
	}
	if def.MemoryMB != 512 || def.Workers != 2 || def.Leftover != 5 {
		t.Fatalf("def=%+v", def)
	}
	if len(def.Rules) != 3 {
		t.Fatalf("rules=%+v", def.Rules)
	}
	r0 := def.Rules[0]
	if r0.Kind != "abort_when" || r0.Fact != "text" || r0.Value != "CUDA out of memory" {
		t.Fatalf("rule0=%+v", r0)
	}
	if def.OnComplete != "echo OK" || def.OnFail != "echo FAIL" {
		t.Fatalf("hooks=%+v %+v", def.OnComplete, def.OnFail)
	}
	if len(s.Items) != 3 {
		t.Fatalf("items=%d", len(s.Items))
	}
	if s.Items[1].Step == nil || s.Items[1].Step.Def != "align" {
		t.Fatalf("item1=%+v", s.Items[1])
	}
	if s.Items[1].Step.Labels["part"] != "2" {
		t.Fatalf("labels=%+v", s.Items[1].Step.Labels)
	}
	if _, err := contract.CompileAll(def.Rules); err != nil {
		t.Fatalf("compilar reglas: %v", err)
	}
}

func TestParsePolicies(t *testing.T) {
	s, err := gash.Parse(`name demo
on_orphan freeze
on_unborn keep
on_headless kill
define j
let
tel
`)
	if err != nil {
		t.Fatal(err)
	}
	if s.Header.Orphan != "freeze" || s.Header.Unborn != "keep" || s.Header.Headless != "kill" {
		t.Fatalf("header=%+v", s.Header)
	}
	if _, err := gash.Parse("on_unborn bomba\n"); err == nil {
		t.Fatal("política inválida aceptada")
	}
	if _, err := gash.Parse("on_headless\n"); err == nil {
		t.Fatal("política sin valor aceptada")
	}
}

func TestParseUnsupportedFails(t *testing.T) {
	_, err := gash.Parse("define x\nlet\n  memroy=2G\ntel\n")
	if err == nil {
		t.Fatal("se esperaba error por directiva desconocida")
	}
}

func TestParseRejectsUnterminatedBlocks(t *testing.T) {
	for name, src := range map[string]string{
		"define sin tel": "define x\nlet\n  cpu=1\n",
		"grun sin nurg":  "define x\nlet\ntel\n\ngrun x\n  echo hola\n",
	} {
		if _, err := gash.Parse(src); err == nil {
			t.Errorf("%s: se esperaba error", name)
		}
	}
}

func TestParseRejectsHeaderAfterBody(t *testing.T) {
	src := "define x\nlet\ntel\n\ngrun x\n  echo hola\nnurg\n\nname tardio\n"
	if _, err := gash.Parse(src); err == nil {
		t.Fatal("header después del cuerpo aceptado")
	}
}

func TestParseRejectsUnimplementedOnExit(t *testing.T) {
	src := "define x\nlet\n  on_exit kill\ntel\n"
	if _, err := gash.Parse(src); err == nil {
		t.Fatal("on_exit debería rechazarse hasta estar implementado")
	}
}

func TestParseMemorySubMB(t *testing.T) {
	for _, spec := range []string{"512K", "1K", "1.5G"} {
		s, err := gash.Parse("resources memory=" + spec + "\n")
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		if s.Header.MemoryMB < 1 {
			t.Fatalf("%s: memory=%d, se esperaba >= 1", spec, s.Header.MemoryMB)
		}
	}
	if s, err := gash.Parse("resources memory=1.5G\n"); err != nil || s.Header.MemoryMB != 1536 {
		t.Fatalf("1.5G parse=%+v err=%v", s, err)
	}
}

func TestParseRejectsBadName(t *testing.T) {
	if _, err := gash.Parse("name con/slash\n"); err == nil {
		t.Fatal("name con / aceptado")
	}
	if _, err := gash.Parse("name con.punto\n"); err == nil {
		t.Fatal("name con . aceptado")
	}
}

func TestParseNotifyViaList(t *testing.T) {
	src := `name demo
define j
let
  notify_when {not {eq oom_count 0}} then notify via {mail, desktop} to 1 data=log
tel
`
	s, err := gash.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Defs["j"].Rules[0]
	if len(r.Services) != 2 || r.Services[0] != "mail" || r.Services[1] != "desktop" {
		t.Fatalf("services=%+v", r.Services)
	}
	if r.To != "1" || r.Data != "log" {
		t.Fatalf("to/data=%q/%q", r.To, r.Data)
	}
}

func TestParseRejectsNotifyHeaderAndReservedService(t *testing.T) {
	if _, err := gash.Parse("notify email=a@b.c\n"); err == nil {
		t.Fatal("notify en el header aceptado")
	}
	if _, err := gash.Parse("service desktop {\n  bin: sh\n  applet: notify\n}\n"); err == nil {
		t.Fatal("redefinición de servicio reservado aceptada")
	}
}

func TestParseServiceNeedsApplet(t *testing.T) {
	src := "service custom {\n  bin: curl\n}\n"
	if _, err := gash.Parse(src); err != nil {
		t.Fatalf("applet por defecto: %v", err)
	}
}

func TestParseServiceYAMLValues(t *testing.T) {
	src := `service mail {
  bin: shoutrrr
  params:
    url: $MAIL_URL
    title: "Hola, mundo: #1"
    to: [a@b.c, x@y.z]
}
`
	s, err := gash.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	svc := s.Header.Services[0]
	if svc.Bin != "shoutrrr" || len(svc.Params) != 4 {
		t.Fatalf("service=%+v", svc)
	}
	if got := svc.Params[1]; got.Key != "title" || got.Value != "Hola, mundo: #1" {
		t.Fatalf("title=%+v", got)
	}
	if svc.Params[2].Value != "a@b.c" || svc.Params[3].Value != "x@y.z" {
		t.Fatalf("to=%+v", svc.Params[2:])
	}
}

func TestParseServiceBlockScalarKeepsBrace(t *testing.T) {
	src := "service mail {\n  bin: shoutrrr\n  params:\n    url: $MAIL_URL\n    title: |\n      linea\n      }\n}\n"
	s, err := gash.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	title := s.Header.Services[0].First("title")
	if !strings.Contains(title, "}") || !strings.Contains(title, "linea") {
		t.Fatalf("title=%q", title)
	}
}

func TestParseServiceRejectsLegacySyntax(t *testing.T) {
	_, err := gash.Parse("service mail {\n  bin:shoutrrr,\n  applet:smtp,\n  params{ url:$MAIL_URL }\n}\n")
	if err == nil || !strings.Contains(err.Error(), "sintaxis vieja") {
		t.Fatalf("err=%v", err)
	}
}
