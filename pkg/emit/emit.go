// Package emit compila servicios declarados en el header de gash y efectos
// de notify_when a primitivas uniformes que raven ejecuta sin interpretar.
// No depende de yqlib: el parser del header (pkg/gash) ya entrega servicios
// estructurados.
package emit

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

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
// Devuelve error si la declaración no puede entregarse: servicio inexistente,
// `to` fuera de rango o inaplicable, URL ausente o esquema inválido. Nada de
// eso se degrada en silencio a una notificación local.
func Compile(services []notify.Service, effect contract.Effect, data string) ([]notify.EmitSpec, error) {
	names := effect.Services
	if len(names) == 0 && effect.Channel != "" {
		names = []string{effect.Channel}
	}
	if len(names) == 0 {
		names = []string{"default"}
	}
	var out []notify.EmitSpec
	for _, name := range names {
		svc, err := find(services, name)
		if err != nil {
			return nil, err
		}
		p, err := compileOne(svc, effect.To, data)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Validate chequea las declaraciones de servicio sin depender de un efecto.
// Se llama al arrancar: un servicio malformado falla temprano, no recién
// cuando dispara la regla que lo usa.
func Validate(services []notify.Service) error {
	for _, svc := range services {
		if _, err := compileOne(svc, "", ""); err != nil {
			return err
		}
	}
	return nil
}

func compileOne(svc notify.Service, to, data string) (notify.EmitSpec, error) {
	recipients, err := resolveTo(svc, to)
	if err != nil {
		return notify.EmitSpec{}, fmt.Errorf("servicio %s: %w", svc.Name, err)
	}
	p := notify.EmitSpec{Service: svc.Name, Stdin: data}
	if svc.Applet == "file" || (svc.Bin == "" && svc.Applet == "") {
		if len(recipients) > 0 {
			return notify.EmitSpec{}, fmt.Errorf("servicio %s: `to` no aplica a una notificación local", svc.Name)
		}
		p.Kind = "file"
		return p, nil
	}
	if svc.Bin == "" {
		return notify.EmitSpec{}, fmt.Errorf("servicio %s: applet %q requiere bin", svc.Name, svc.Applet)
	}
	p.Kind = "exec"

	switch {
	case svc.Bin == "notify-send" || (svc.Bin == "sh" && svc.Applet == "notify"):
		if len(recipients) > 0 {
			return notify.EmitSpec{}, fmt.Errorf("servicio %s: `to` no aplica a una notificación de escritorio", svc.Name)
		}
		p.Argv = []string{"sh", "-c", desktopScript}
		p.Env = map[string]string{"RAVEN_SERVICE": svc.Name}
		if v := svc.First("urgency"); v != "" {
			// Se conserva la referencia $VAR: raven la expande contra su
			// entorno al entregar. Resolverla acá la dejaría vacía.
			p.Env["RAVEN_URGENCY"] = v
		}
	case svc.Bin == "sh" && svc.Applet == "terminal":
		if len(recipients) > 0 {
			return notify.EmitSpec{}, fmt.Errorf("servicio %s: `to` no aplica a una notificación de terminal", svc.Name)
		}
		p.Argv = []string{"sh", "-c", terminalScript}
		p.Env = map[string]string{"RAVEN_SERVICE": svc.Name}
		if v := svc.First("style"); v != "" {
			p.Env["RAVEN_STYLE"] = v
		}
	case svc.Bin == "shoutrrr":
		if svc.Applet != "" && svc.Applet != "default" {
			return notify.EmitSpec{}, fmt.Errorf(
				"servicio %s: `applet: %s` no aplica a shoutrrr: el medio lo fija el esquema de la URL",
				svc.Name, svc.Applet)
		}
		if len(recipients) > 0 {
			return notify.EmitSpec{}, fmt.Errorf(
				"servicio %s: `to` no aplica a shoutrrr: los destinatarios van en la URL", svc.Name)
		}
		rawURL := svc.First("url")
		if rawURL == "" {
			return notify.EmitSpec{}, fmt.Errorf("servicio %s: shoutrrr requiere `url`", svc.Name)
		}
		if err := validateShoutrrrURL(rawURL); err != nil {
			return notify.EmitSpec{}, fmt.Errorf("servicio %s: %w", svc.Name, err)
		}
		p.Kind = "shoutrrr"
		p.URL = rawURL
		p.Title = svc.First("title")
		// El resto de params son variables de plantilla del servicio
		// (level, from, …): se pasan tal cual en vez de descartarse.
		for _, prm := range svc.Params {
			switch strings.ToLower(prm.Key) {
			case "url", "title", "to":
				continue
			}
			if prm.Value == "" {
				continue
			}
			if p.Params == nil {
				p.Params = map[string]string{}
			}
			p.Params[prm.Key] = prm.Value
		}
	default:
		p.Argv = []string{svc.Bin}
		if svc.Applet != "" && svc.Applet != "default" {
			p.Argv = append(p.Argv, svc.Applet)
		}
		for _, prm := range svc.Params {
			if strings.EqualFold(prm.Key, "to") {
				continue
			}
			p.Argv = append(p.Argv, "--"+prm.Key, prm.Value)
		}
		for _, r := range recipients {
			p.Argv = append(p.Argv, "--to", r)
		}
	}
	p.To = notify.Recipients(recipients)
	return p, nil
}

// validateShoutrrrURL valida una URL literal. Si empieza con $ es una
// referencia a variable de entorno y el esquema sólo se conoce en raven.
func validateShoutrrrURL(raw string) error {
	if strings.HasPrefix(raw, "$") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("url inválida: %w", err)
	}
	if u.Scheme == "" {
		return fmt.Errorf("url sin esquema: %q", raw)
	}
	if !notify.IsShoutrrrScheme(u.Scheme) {
		return fmt.Errorf("esquema no soportado %q (soportados: %s)",
			u.Scheme, strings.Join(notify.ShoutrrrSchemes, ", "))
	}
	return nil
}

// resolveTo traduce el `to` del efecto a destinatarios concretos: sin `to` se
// usan todos los declarados; un número indexa; cualquier otra cosa es un
// destinatario literal.
func resolveTo(svc notify.Service, to string) ([]string, error) {
	var values []string
	for _, v := range svc.Values("to") {
		if v != "" {
			values = append(values, v)
		}
	}
	if to == "" {
		return values, nil
	}
	if n, err := strconv.Atoi(to); err == nil {
		if n < 0 || n >= len(values) {
			return nil, fmt.Errorf("`to %d` fuera de rango: el servicio declara %d destinatario(s)", n, len(values))
		}
		return []string{values[n]}, nil
	}
	return []string{to}, nil
}

func find(services []notify.Service, name string) (notify.Service, error) {
	for i := range services {
		if services[i].Name == name {
			return services[i], nil
		}
	}
	declared := make([]string, 0, len(services))
	for _, s := range services {
		declared = append(declared, s.Name)
	}
	return notify.Service{}, fmt.Errorf("servicio desconocido %q (declarados: %s)", name, strings.Join(declared, ", "))
}
