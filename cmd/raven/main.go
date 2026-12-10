// cmd/raven/main.go
//
// raven es el emisor de notificaciones del contract: una CLI delgada sobre
// pkg/notify. No es un daemon y no habla por red: escribe en
// notifications.jsonl para que cualquier proceso pueda observar los avisos.
//
// Uso:
//
//	raven emit <channel> <data>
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
	if len(os.Args) >= 2 && os.Args[1] == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := raven.Serve(ctx, os.Getenv("XDG_RUNTIME_DIR")); err != nil {
			fmt.Fprintf(os.Stderr, "raven: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) < 4 || os.Args[1] != "emit" {
		fmt.Fprintln(os.Stderr, "uso: raven emit <channel> <data> | raven serve")
		os.Exit(2)
	}
	if err := notify.Emit("", os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintf(os.Stderr, "raven: %v\n", err)
		os.Exit(1)
	}
}
