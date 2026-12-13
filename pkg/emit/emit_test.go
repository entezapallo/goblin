package emit_test

import (
	"strings"
	"testing"

	"goblin/pkg/contract"
	"goblin/pkg/emit"
	"goblin/pkg/notify"
)

func testServices() []notify.Service {
	return append(notify.BuiltinServices(),
		notify.Service{
			Name: "mail",
			Bin:  "shoutrrr",
			Params: []notify.Param{
				{Key: "url", Value: "$MAIL_URL"},
				{Key: "title", Value: "Job terminado"},
			},
		},
		notify.Service{
			Name: "chat",
			Bin:  "shoutrrr",
			Params: []notify.Param{
				{Key: "url", Value: "telegram://token@telegram?chats=123"},
			},
		},
		notify.Service{
			Name: "sender",
			Bin:  "mail",
			Params: []notify.Param{
				{Key: "to", Value: "a@b.c"},
				{Key: "to", Value: "x@y.z"},
			},
		},
	)
}

func mustCompile(t *testing.T, eff contract.Effect) []notify.EmitSpec {
	t.Helper()
	got, err := emit.Compile(testServices(), eff, "boom")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCompileShoutrrr(t *testing.T) {
	got := mustCompile(t, contract.Effect{Kind: "notify", Services: []string{"mail"}, Data: "boom"})
	if len(got) != 1 {
		t.Fatalf("primitives=%+v", got)
	}
	p := got[0]
	if p.Kind != "shoutrrr" || p.URL != "$MAIL_URL" || p.Title != "Job terminado" {
		t.Fatalf("primitive=%+v", p)
	}
	if len(p.Argv) != 0 || len(p.To) != 0 {
		t.Fatalf("argv/to deberían estar vacíos: %+v", p)
	}
	if p.Stdin != "boom" {
		t.Fatalf("stdin=%q", p.Stdin)
	}
}

func TestCompileViaList(t *testing.T) {
	got := mustCompile(t, contract.Effect{Kind: "notify", Services: []string{"mail", "desktop"}, Data: "log line"})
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
	got := mustCompile(t, contract.Effect{Kind: "notify"})
	if len(got) != 1 || got[0].Kind != "file" {
		t.Fatalf("default=%+v", got)
	}
}

func TestCompileTerminalEnv(t *testing.T) {
	got := mustCompile(t, contract.Effect{Services: []string{"terminal"}})
	if len(got) != 1 || got[0].Env["RAVEN_SERVICE"] != "terminal" {
		t.Fatalf("terminal=%+v", got)
	}
}

func TestCompileDesktopKeepsEnvReference(t *testing.T) {
	services := append(notify.BuiltinServices(), notify.Service{
		Name: "desk", Bin: "notify-send",
		Params: []notify.Param{{Key: "urgency", Value: "$URG"}},
	})
	got, err := emit.Compile(services, contract.Effect{Services: []string{"desk"}}, "hola")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Env["RAVEN_URGENCY"] != "$URG" {
		t.Fatalf("urgency=%q, se esperaba la referencia sin resolver", got[0].Env["RAVEN_URGENCY"])
	}
}

func TestCompileExecTo(t *testing.T) {
	got := mustCompile(t, contract.Effect{Services: []string{"sender"}, To: "1"})
	argv := strings.Join(got[0].Argv, " ")
	if !strings.HasSuffix(argv, "--to x@y.z") {
		t.Fatalf("argv=%v", got[0].Argv)
	}
	if len(got[0].To) != 1 || got[0].To[0] != "x@y.z" {
		t.Fatalf("to=%v", got[0].To)
	}
}

func TestCompileExecToAllByDefault(t *testing.T) {
	got := mustCompile(t, contract.Effect{Services: []string{"sender"}})
	if len(got[0].To) != 2 {
		t.Fatalf("to=%v", got[0].To)
	}
}

func TestCompileErrors(t *testing.T) {
	services := append(testServices(), notify.Service{
		Name: "smtpapplet", Bin: "shoutrrr", Applet: "smtp",
		Params: []notify.Param{{Key: "url", Value: "$MAIL_URL"}},
	}, notify.Service{
		Name: "withto", Bin: "shoutrrr",
		Params: []notify.Param{
			{Key: "url", Value: "$MAIL_URL"},
			{Key: "to", Value: "a@b.c"},
		},
	})
	cases := []struct {
		name string
		eff  contract.Effect
		want string
	}{
		{"servicio inexistente", contract.Effect{Services: []string{"nope"}}, "servicio desconocido"},
		{"to fuera de rango", contract.Effect{Services: []string{"sender"}, To: "5"}, "fuera de rango"},
		{"to declarado en shoutrrr", contract.Effect{Services: []string{"withto"}}, "`to` no aplica a shoutrrr"},
		{"to del efecto en shoutrrr", contract.Effect{Services: []string{"withto"}, To: "0"}, "`to` no aplica a shoutrrr"},
		{"applet en shoutrrr", contract.Effect{Services: []string{"smtpapplet"}}, "`applet: smtp` no aplica"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := emit.Compile(services, tc.eff, "boom")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v, se esperaba %q", err, tc.want)
			}
		})
	}
}

func TestCompileShoutrrrParams(t *testing.T) {
	services := append(notify.BuiltinServices(), notify.Service{
		Name: "mail", Bin: "shoutrrr",
		Params: []notify.Param{
			{Key: "url", Value: "$MAIL_URL"},
			{Key: "level", Value: "error"},
			{Key: "title", Value: "hola"},
		},
	})
	got, err := emit.Compile(services, contract.Effect{Services: []string{"mail"}}, "boom")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Params["level"] != "error" || got[0].Title != "hola" {
		t.Fatalf("primitive=%+v", got[0])
	}
	if _, ok := got[0].Params["url"]; ok {
		t.Fatalf("url no debe viajar como param: %+v", got[0].Params)
	}
}

func TestCompileExecKeepsEmptyParam(t *testing.T) {
	services := []notify.Service{{
		Name: "x", Bin: "tool",
		Params: []notify.Param{{Key: "flag", Value: ""}},
	}}
	got, err := emit.Compile(services, contract.Effect{Services: []string{"x"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got[0].Argv, " ") != "tool --flag " {
		t.Fatalf("argv=%q", got[0].Argv)
	}
}

func TestValidateDetectsBrokenService(t *testing.T) {
	if err := emit.Validate(testServices()); err != nil {
		t.Fatal(err)
	}
	if err := emit.Validate([]notify.Service{{Name: "x", Applet: "notify"}}); err == nil ||
		!strings.Contains(err.Error(), "requiere bin") {
		t.Fatalf("err=%v", err)
	}
}

func TestCompileShoutrrrNeedsURL(t *testing.T) {
	services := append(notify.BuiltinServices(), notify.Service{Name: "mail", Bin: "shoutrrr"})
	if _, err := emit.Compile(services, contract.Effect{Services: []string{"mail"}}, "boom"); err == nil ||
		!strings.Contains(err.Error(), "requiere `url`") {
		t.Fatalf("err=%v", err)
	}
}

func TestCompileShoutrrrRejectsBadScheme(t *testing.T) {
	services := append(notify.BuiltinServices(), notify.Service{
		Name: "mail", Bin: "shoutrrr",
		Params: []notify.Param{{Key: "url", Value: "xmpp://user@example.com"}},
	})
	if _, err := emit.Compile(services, contract.Effect{Services: []string{"mail"}}, "boom"); err == nil ||
		!strings.Contains(err.Error(), "esquema no soportado") {
		t.Fatalf("err=%v", err)
	}
}
