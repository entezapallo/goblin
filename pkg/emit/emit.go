// Package emit compila servicios declarados en el header de gash y efectos
// de notify_when a primitivas uniformes que raven ejecuta sin interpretar.
// Es el único lugar (además del parser de gash) donde se usa yqlib.
package emit

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/mikefarah/yq/v4/pkg/yqlib"

	"goblin/pkg/contract"
	"goblin/pkg/notify"
)

const desktopScript = `if command -v notify-send >/dev/null 2>&1; then
  exec notify-send -u "${RAVEN_URGENCY:-critical}" "goblin [$RAVEN_SERVICE]" "$(cat)"
fi
exec gdbus call --session \
  --dest org.freedesktop.Notifications \
  --object-path /org/freedesktop/Notifications \
  --method org.freedesktop.Notifications.Notify \
  "goblin" 0 "" "goblin [$RAVEN_SERVICE]" "$(cat)" "[]" '{}' 5000 >/dev/null
`

const terminalScript = `case "${RAVEN_STYLE:-bell}" in
  tmux) exec tmux display-message "$(cat)" ;;
  iterm) printf '\033]9;%s\007' "$(cat)" > "$RAVEN_TTY" ;;
  gnome) printf '\033]777;notify;goblin;%s\007' "$(cat)" > "$RAVEN_TTY" ;;
  *) [ -w "$RAVEN_TTY" ] && printf '\a' > "$RAVEN_TTY" ;;
esac
`

// Compile transforma un efecto de notify en una primitiva por servicio.
func Compile(services []notify.Service, effect contract.Effect, data string) []notify.EmitSpec {
	names := effect.Services
	if len(names) == 0 && effect.Channel != "" {
		names = []string{effect.Channel}
	}
	if len(names) == 0 {
		names = []string{"default"}
	}
	normalized := normalize(services)
	var out []notify.EmitSpec
	for _, name := range names {
		svc := find(normalized, name)
		if svc == nil {
			svc = &notify.Service{Name: name, Applet: "file"}
		}
		out = append(out, compileOne(*svc, effect.To, data))
	}
	return out
}

func compileOne(svc notify.Service, to, data string) notify.EmitSpec {
	p := notify.EmitSpec{Service: svc.Name, Stdin: data, To: resolveTo(svc, to)}
	if svc.Applet == "file" || (svc.Bin == "" && svc.Applet == "") {
		p.Kind = "file"
		return p
	}
	p.Kind = "exec"

	switch {
	case svc.Bin == "notify-send" || (svc.Bin == "sh" && svc.Applet == "notify"):
		p.Argv = []string{"sh", "-c", desktopScript}
		p.Env = map[string]string{"RAVEN_SERVICE": svc.Name}
		if v := param(svc, "urgency"); v != "" {
			p.Env["RAVEN_URGENCY"] = strings.TrimPrefix(v, "$")
		}
	case svc.Bin == "sh" && svc.Applet == "terminal":
		p.Argv = []string{"sh", "-c", terminalScript}
		p.Env = map[string]string{"RAVEN_SERVICE": svc.Name}
		if v := param(svc, "style"); v != "" {
			p.Env["RAVEN_STYLE"] = strings.TrimPrefix(v, "$")
		}
	case svc.Bin == "shoutrrr":
		// El medio lo fija el esquema de la URL ($MAIL_URL); el `applet:`
		// declarado (con histórico `smtp`) se acepta por compatibilidad DSL
		// pero no participa: shoutrrr ya no es un binario, es el middleware
		// de red que raven invoca en proceso.
		p.Kind = "shoutrrr"
		p.URL = param(svc, "url")
		if p.URL == "" {
			p.URL = "$SHOUTRRR_URL"
		}
		p.Title = param(svc, "title")
	default:
		p.Argv = []string{svc.Bin}
		if svc.Applet != "" && svc.Applet != "default" {
			p.Argv = append(p.Argv, svc.Applet)
		}
		for _, prm := range svc.Params {
			if strings.EqualFold(prm.Key, "to") || prm.Value == "" {
				continue
			}
			p.Argv = append(p.Argv, "--"+prm.Key, prm.Value)
		}
	}
	return p
}

func param(svc notify.Service, key string) string {
	for _, p := range svc.Params {
		if strings.EqualFold(p.Key, key) {
			return p.Value
		}
	}
	return ""
}

func resolveTo(svc notify.Service, to string) string {
	var values []string
	for _, p := range svc.Params {
		if strings.EqualFold(p.Key, "to") {
			values = append(values, p.Value)
		}
	}
	if to == "" {
		return strings.Join(values, ",")
	}
	if n, err := strconv.Atoi(to); err == nil {
		if n < 0 || n >= len(values) {
			return ""
		}
		return values[n]
	}
	return to
}

func find(services []notify.Service, name string) *notify.Service {
	for i := range services {
		if services[i].Name == name {
			return &services[i]
		}
	}
	return nil
}

// normalize round-trip de servicios por yqlib: el actor recibe la config ya
// serializada por gash y la normaliza antes de compilar.
func normalize(services []notify.Service) []notify.Service {
	data, err := json.Marshal(services)
	if err != nil {
		return services
	}
	dec := yqlib.NewJSONDecoder()
	if err := dec.Init(bytes.NewReader(data)); err != nil {
		return services
	}
	node, err := dec.Decode()
	if err != nil || node == nil {
		return services
	}
	var out []notify.Service
	for _, item := range node.Content {
		fields := nodeMap(item)
		svc := notify.Service{
			Name:   scalar(fields["name"]),
			Bin:    scalar(fields["bin"]),
			Applet: scalar(fields["applet"]),
		}
		if params := fields["params"]; params != nil {
			for _, entry := range params.Content {
				pf := nodeMap(entry)
				svc.Params = append(svc.Params, notify.Param{
					Key:   scalar(pf["key"]),
					Value: scalar(pf["value"]),
				})
			}
		}
		if svc.Name != "" {
			out = append(out, svc)
		}
	}
	if len(out) == 0 {
		return services
	}
	return out
}

func nodeMap(node *yqlib.CandidateNode) map[string]*yqlib.CandidateNode {
	out := map[string]*yqlib.CandidateNode{}
	if node == nil || node.Kind != yqlib.MappingNode {
		return out
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		out[node.Content[i].Value] = node.Content[i+1]
	}
	return out
}

func scalar(node *yqlib.CandidateNode) string {
	if node == nil {
		return ""
	}
	return node.Value
}
