// cmd/gash/main.go
//
// gash es el frontend de la DSL sobre ash: lee un .gsh, parsea el header y
// los bloques define…let…tel / grun…nurg, y corre los cuerpos con el ash
// real del fork. Cada grun se envía como un paso al goblin vía summon.
//
// Uso:
//
//	gash script.gsh
//	gash --ash FILE     (modo interno de los workers; exige GOBLIN_ID)
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"goblin/pkg/applets/ash"
	"goblin/pkg/core"
	"goblin/pkg/gash"
	"goblin/pkg/pathscope"
)

func resolveSibling(name, env string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	exe, _ := os.Executable()
	c := filepath.Join(filepath.Dir(exe), name)
	if st, err := os.Stat(c); err == nil && !st.IsDir() {
		return c
	}
	return name
}

func main() {
	stdio := core.DefaultStdio()

	// Modo interno: solo lo invoca el goblin como worker de un paso. El
	// marker GOBLIN_ID lo pone SpawnInto; sin él, un usuario suelto podría
	// ejecutar un archivo con el PATH del instructor y saltar el scope.
	if len(os.Args) >= 3 && os.Args[1] == "--ash" {
		if os.Getenv("GOBLIN_ID") == "" {
			fmt.Fprintln(os.Stderr, "gash: --ash es modo interno: requiere GOBLIN_ID")
			os.Exit(2)
		}
		data, err := os.ReadFile(os.Args[2]) // #nosec G304 -- archivo temporal generado por gash
		if err != nil {
			fmt.Fprintf(os.Stderr, "gash: %v\n", err)
			os.Exit(1)
		}
		os.Exit(ash.Run(stdio, []string{"-c", string(data)}))
	}

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "uso: gash script.gsh")
		os.Exit(2)
	}

	script, err := gash.ParseFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "gash: %v\n", err)
		os.Exit(1)
	}

	// Un solo punto de inyección: ash es un subset de gash (el shell suelto
	// corre en este proceso y los cuerpos de grun lo hacen como gash --ash),
	// así que fijar PATH aquí alcanza a todo el subsistema por herencia.
	name := script.Header.Name
	if name == "" {
		name = "gash-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		script.Header.Name = name
	}
	scope, err := pathscope.Apply(name, os.Getenv("XDG_RUNTIME_DIR"), "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gash: pathscope: %v\n", err)
		os.Exit(1)
	}

	self, _ := os.Executable()
	runner := &gash.Runner{
		GGPath:     scope.GGPath, // siempre absoluta, nunca el nombre simple
		GoblinBin:  resolveSibling("goblin", "GOBLIN_BIN"),
		GuardBin:   resolveSibling("gguard", "GOBLIN_GUARD"),
		RuntimeDir: os.Getenv("XDG_RUNTIME_DIR"),
		AshBin:     self,
		Stdio:      stdio,
	}
	os.Exit(runner.Run(script))
}
