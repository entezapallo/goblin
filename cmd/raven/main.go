// cmd/raven/main.go
//
// raven es el emisor y despachador de notificaciones del contract. En modo
// `emit` escribe un evento en notifications.jsonl; en modo `serve` es el
// daemon de usuario que ejecuta las primitivas (archivo, exec y entrega de
// red vía internal/shoutrrr) con timeout, reintentos y state en disco.
// `status`, `retry` y `purge` operan las dead-letters.
//
// Uso:
//
//	raven emit <channel> <data>
//	raven check
//	raven status
//	raven retry [id]
//	raven purge [id]
//	raven serve
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"goblin/pkg/notify"
	"goblin/pkg/raven"
)

func main() {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	cmd := ""
	if len(os.Args) >= 2 {
		cmd = os.Args[1]
	}
	arg := ""
	if len(os.Args) >= 3 {
		arg = os.Args[2]
	}
	switch cmd {
	case "check":
		fail(raven.Check(runtimeDir))
	case "status":
		items, err := raven.Status(runtimeDir)
		fail(err)
		for _, it := range items {
			state := "reintento"
			if it.Permanent {
				state = "dead-letter"
			}
			fmt.Printf("%s\t%s\tfallos=%d\t%s\n", it.ID, state, it.Failures, it.Error)
		}
	case "retry":
		n, err := raven.Retry(runtimeDir, arg)
		fail(err)
		fmt.Printf("rearmados: %d\n", n)
	case "purge":
		n, err := raven.Purge(runtimeDir, arg)
		fail(err)
		fmt.Printf("descartados: %d\n", n)
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		fail(raven.Serve(ctx, runtimeDir))
	case "emit":
		if len(os.Args) < 4 {
			usage()
		}
		fail(notify.Emit(runtimeDir, os.Args[2], os.Args[3]))
	default:
		usage()
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "raven: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "uso: raven emit <channel> <data> | raven check | raven status | raven retry [id] | raven purge [id] | raven serve")
	os.Exit(2)
}
