package shoutrrr

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"goblin/pkg/notify"
)

func TestSendUnsupportedScheme(t *testing.T) {
	// xmpp no está en el adapter: debe fallar claro y como permanente.
	err := Send(context.Background(), "xmpp://user@example.com", "boom", "", nil)
	if err == nil || !strings.Contains(err.Error(), "esquema no soportado") {
		t.Fatalf("err=%v", err)
	}
	if !errors.Is(err, ErrPermanent) {
		t.Fatalf("err=%v, se esperaba permanente", err)
	}
}

func TestSendInvalidURL(t *testing.T) {
	if err := Send(context.Background(), "://sin-esquema", "boom", "", nil); err == nil {
		t.Fatal("esperaba error de URL inválida")
	}
}

func genericURL(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	return "generic://" + strings.TrimPrefix(srv.URL, "http://") + "/?disabletls=yes&method=POST"
}

func TestSendClientErrorIsPermanent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	err := Send(context.Background(), genericURL(t, srv), "boom", "", nil)
	if err == nil || !errors.Is(err, ErrPermanent) {
		t.Fatalf("err=%v, se esperaba permanente", err)
	}
}

func TestSendServerErrorIsTransient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	err := Send(context.Background(), genericURL(t, srv), "boom", "", nil)
	if err == nil || errors.Is(err, ErrPermanent) {
		t.Fatalf("err=%v, se esperaba transitorio", err)
	}
}

// TestSchemesMatchNotify evita que la lista liviana del productor y el
// adapter real se desincronicen.
func TestSchemesMatchNotify(t *testing.T) {
	got := SupportedSchemes()
	want := slices.Clone(notify.ShoutrrrSchemes)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("adapter=%v notify=%v", got, want)
	}
}
