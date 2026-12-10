// Package shoutrrr es un hard fork podado de
// github.com/nicholas-fedor/shoutrrr v0.25.1 (MIT, ver NOTICE).
//
// Solo viven acá los medios de notificación que usa goblin: el registro de
// servicios del router upstream (30 paquetes) se reemplaza por construcción
// directa por esquema, y la CLI cobra (send/verify/generate/docs/completion)
// no se copia. Lo consume el middleware de red de pkg/raven.
package shoutrrr

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"goblin/internal/shoutrrr/pkg/services/chat/discord"
	"goblin/internal/shoutrrr/pkg/services/chat/mattermost"
	"goblin/internal/shoutrrr/pkg/services/chat/slack"
	"goblin/internal/shoutrrr/pkg/services/chat/teams"
	"goblin/internal/shoutrrr/pkg/services/chat/telegram"
	"goblin/internal/shoutrrr/pkg/services/chat/zulip"
	"goblin/internal/shoutrrr/pkg/services/email/smtp"
	"goblin/internal/shoutrrr/pkg/services/push/ntfy"
	"goblin/internal/shoutrrr/pkg/services/push/pushover"
	"goblin/internal/shoutrrr/pkg/services/specialized/generic"
	"goblin/internal/shoutrrr/pkg/services/specialized/logger"
	"goblin/internal/shoutrrr/pkg/types"
)

// servicesByScheme es el mapa podado upstream: esquema de URL -> servicio.
var servicesByScheme = map[string]func() types.Service{
	"discord":    func() types.Service { return &discord.Service{} },
	"generic":    func() types.Service { return &generic.Service{} },
	"logger":     func() types.Service { return &logger.Service{} },
	"mattermost": func() types.Service { return &mattermost.Service{} },
	"ntfy":       func() types.Service { return &ntfy.Service{} },
	"pushover":   func() types.Service { return &pushover.Service{} },
	"slack":      func() types.Service { return &slack.Service{} },
	"smtp":       func() types.Service { return &smtp.Service{} },
	"teams":      func() types.Service { return &teams.Service{} },
	"telegram":   func() types.Service { return &telegram.Service{} },
	"zulip":      func() types.Service { return &zulip.Service{} },
}

// SupportedSchemes devuelve los esquemas aceptados, para mensajes de error.
func SupportedSchemes() []string {
	out := make([]string, 0, len(servicesByScheme))
	for scheme := range servicesByScheme {
		out = append(out, scheme)
	}
	return out
}

// Send entrega message al medio que identifica rawURL. El título es opcional
// y viaja como parámetro común del servicio. Respeta la cancelación de ctx
// cuando el servicio implementa types.ContextSender.
func Send(ctx context.Context, rawURL, message, title string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("shoutrrr: URL inválida: %w", err)
	}
	ctor, ok := servicesByScheme[strings.ToLower(u.Scheme)]
	if !ok {
		return fmt.Errorf("shoutrrr: esquema no soportado %q (soportados: %s)", u.Scheme, strings.Join(SupportedSchemes(), ", "))
	}
	svc := ctor()
	if err := svc.Initialize(u, types.NewSlogLogger(nil)); err != nil {
		return fmt.Errorf("shoutrrr: %w", err)
	}
	params := types.Params{}
	if title != "" {
		params.SetTitle(title)
	}
	if cs, ok := svc.(types.ContextSender); ok {
		return cs.SendContext(ctx, message, &params)
	}
	return svc.Send(message, &params)
}
