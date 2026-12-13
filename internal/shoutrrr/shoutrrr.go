// Package shoutrrr es el adapter mínimo sobre github.com/nicholas-fedor/shoutrrr
// (MIT, versión fijada en go.mod). Importa sólo los servicios que usa goblin y arma el mapa
// esquema -> constructor a mano: así no se linkean el router upstream (que
// registra los ~30 servicios) ni su CLI. Lo consume el middleware de red de
// pkg/raven.
package shoutrrr

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/discord"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/mattermost"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/slack"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/teams"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/telegram"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/chat/zulip"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/email/smtp"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/push/ntfy"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/push/pushover"
	"github.com/nicholas-fedor/shoutrrr/pkg/services/specialized/generic"
	"github.com/nicholas-fedor/shoutrrr/pkg/types"
)

// ErrPermanent marca fallos que no se arreglan reintentando: esquema no
// soportado, URL inválida o configuración del servicio rechazada.
var ErrPermanent = errors.New("error permanente")

// servicesByScheme es el subconjunto de servicios upstream que expone goblin.
var servicesByScheme = map[string]func() types.Service{
	"discord":    func() types.Service { return &discord.Service{} },
	"generic":    func() types.Service { return &generic.Service{} },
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

// statusRe busca un status HTTP 4xx en el texto del error. La librería no
// expone un tipo uniforme con el código, así que la clasificación es
// heurística y conservadora: sólo 4xx (salvo 408/425/429) se consideran
// permanentes.
var statusRe = regexp.MustCompile(`\b(4\d\d)\b`)

// classify marca como permanente un error que no se arregla reintentando.
func classify(err error) error {
	if err == nil {
		return nil
	}
	switch code := statusRe.FindString(err.Error()); code {
	case "", "408", "425", "429":
		return err
	}
	return fmt.Errorf("%w: %v", ErrPermanent, err)
}

// Send entrega message al medio que identifica rawURL. El título y extra son
// opcionales y viajan como parámetros de plantilla del servicio. Respeta la
// cancelación de ctx cuando el servicio implementa types.ContextSender.
func Send(ctx context.Context, rawURL, message, title string, extra map[string]string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: URL inválida: %v", ErrPermanent, err)
	}
	ctor, ok := servicesByScheme[strings.ToLower(u.Scheme)]
	if !ok {
		return fmt.Errorf("%w: esquema no soportado %q (soportados: %s)",
			ErrPermanent, u.Scheme, strings.Join(SupportedSchemes(), ", "))
	}
	svc := ctor()
	if err := svc.Initialize(u, types.NewSlogLogger(nil)); err != nil {
		return fmt.Errorf("%w: %v", ErrPermanent, err)
	}
	params := types.Params{}
	for k, v := range extra {
		params[k] = v
	}
	if title != "" {
		params.SetTitle(title)
	}
	if cs, ok := svc.(types.ContextSender); ok {
		return classify(cs.SendContext(ctx, message, &params))
	}
	return classify(svc.Send(message, &params))
}
