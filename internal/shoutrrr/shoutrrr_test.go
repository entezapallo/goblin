package shoutrrr

import (
	"context"
	"strings"
	"testing"
)

func TestSendUnsupportedScheme(t *testing.T) {
	// xmpp quedó fuera del fork podado: debe fallar claro, no en silencio.
	err := Send(context.Background(), "xmpp://user@example.com", "boom", "")
	if err == nil || !strings.Contains(err.Error(), "esquema no soportado") {
		t.Fatalf("err=%v", err)
	}
}

func TestSendInvalidURL(t *testing.T) {
	if err := Send(context.Background(), "://sin-esquema", "boom", ""); err == nil {
		t.Fatal("esperaba error de URL inválida")
	}
}
