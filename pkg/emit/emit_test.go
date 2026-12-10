package emit_test

import (
	"testing"

	"goblin/pkg/contract"
	"goblin/pkg/emit"
	"goblin/pkg/notify"
)

func testServices() []notify.Service {
	return append(notify.BuiltinServices(), notify.Service{
		Name:   "mail",
		Bin:    "shoutrrr",
		Applet: "smtp",
		Params: []notify.Param{
			{Key: "url", Value: "$MAIL_URL"},
			{Key: "to", Value: "a@b.c"},
			{Key: "to", Value: "x@y.z"},
		},
	})
}

func TestCompileShoutrrr(t *testing.T) {
	got := emit.Compile(testServices(), contract.Effect{
		Kind: "notify", Services: []string{"mail"}, To: "1", Data: "boom",
	}, "boom")
	if len(got) != 1 {
		t.Fatalf("primitives=%+v", got)
	}
	p := got[0]
	if p.Kind != "shoutrrr" || p.To != "x@y.z" || p.URL != "$MAIL_URL" {
		t.Fatalf("primitive=%+v", p)
	}
	if len(p.Argv) != 0 {
		t.Fatalf("argv debería estar vacío, es %+v", p.Argv)
	}
	if p.Stdin != "boom" {
		t.Fatalf("stdin=%q", p.Stdin)
	}
}

func TestCompileViaList(t *testing.T) {
	got := emit.Compile(testServices(), contract.Effect{
		Kind: "notify", Services: []string{"mail", "desktop"}, Data: "log line",
	}, "log line")
	if len(got) != 2 {
		t.Fatalf("primitives=%+v", got)
	}
	if got[0].Service != "mail" || got[1].Service != "desktop" {
		t.Fatalf("orden=%+v", got)
	}
	if got[0].Kind != "shoutrrr" || got[1].Kind != "exec" {
		t.Fatalf("kinds=%+v", got)
	}
}

func TestCompileDefaultIsFile(t *testing.T) {
	got := emit.Compile(testServices(), contract.Effect{Kind: "notify"}, "hola")
	if len(got) != 1 || got[0].Kind != "file" {
		t.Fatalf("default=%+v", got)
	}
}

func TestCompileTerminalEnv(t *testing.T) {
	got := emit.Compile(testServices(), contract.Effect{Services: []string{"terminal"}}, "hola")
	if len(got) != 1 || got[0].Env["RAVEN_SERVICE"] != "terminal" {
		t.Fatalf("terminal=%+v", got)
	}
}
