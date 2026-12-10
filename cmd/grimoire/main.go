// cmd/grimoire/main.go
//
// Dispatcher multi-call de goblin. Expone los applets del registry, pstree y
// los cinco verbos de contrato (goblinsubmit/pause/resume/kill/list). El
// binario se llama grimoire; sus symlinks (make install) despachan cada
// applet por argv[0].
package main

import (
	"fmt"
	stdsort "sort"
	"strings"

	"goblin/pkg/applets/ash"
	"goblin/pkg/applets/awk"
	"goblin/pkg/applets/cat"
	"goblin/pkg/applets/cp"
	"goblin/pkg/applets/cut"
	"goblin/pkg/applets/diff"
	"goblin/pkg/applets/echo"
	"goblin/pkg/applets/find"
	"goblin/pkg/applets/free"
	"goblin/pkg/applets/goblinkill"
	"goblin/pkg/applets/goblinlist"
	"goblin/pkg/applets/goblinpause"
	"goblin/pkg/applets/goblinresume"
	"goblin/pkg/applets/goblinsubmit"
	"goblin/pkg/applets/grep"
	"goblin/pkg/applets/gunzip"
	"goblin/pkg/applets/gzip"
	"goblin/pkg/applets/head"
	"goblin/pkg/applets/kill"
	"goblin/pkg/applets/killall"
	"goblin/pkg/applets/ls"
	"goblin/pkg/applets/mkdir"
	"goblin/pkg/applets/mv"
	"goblin/pkg/applets/nice"
	"goblin/pkg/applets/nohup"
	"goblin/pkg/applets/nproc"
	"goblin/pkg/applets/pgrep"
	"goblin/pkg/applets/pidof"
	"goblin/pkg/applets/pkill"
	"goblin/pkg/applets/printf"
	"goblin/pkg/applets/ps"
	"goblin/pkg/applets/pstree"
	"goblin/pkg/applets/pwd"
	"goblin/pkg/applets/renice"
	"goblin/pkg/applets/rm"
	"goblin/pkg/applets/rmdir"
	"goblin/pkg/applets/sed"
	"goblin/pkg/applets/setsid"
	"goblin/pkg/applets/sleep"
	"goblin/pkg/applets/sort"
	"goblin/pkg/applets/startstopdaemon"
	"goblin/pkg/applets/tail"
	"goblin/pkg/applets/tar"
	"goblin/pkg/applets/taskset"
	apptime "goblin/pkg/applets/time" // alias: choca con el paquete stdlib "time"
	"goblin/pkg/applets/timeout"
	"goblin/pkg/applets/tr"
	"goblin/pkg/applets/uniq"
	"goblin/pkg/applets/uptime"
	"goblin/pkg/applets/wc"
	"goblin/pkg/applets/xargs"
	"goblin/pkg/applets/yq"
	"goblin/pkg/core"
	"os"
	"path/filepath"
)

type runFunc func(stdio *core.Stdio, args []string) int

// registry: applets despachables (52 en total), incluidos pstree, los cinco
// verbos de contrato e yq (embedded sobre yqlib). El catálogo vive acá y
// pathscope lo refleja en su copia, con un test de drift en
// cmd/grimoire/registry_test.go. shoutrrr no es un applet: es el middleware
// de red interno de raven (internal/shoutrrr).
var registry = map[string]runFunc{
	"ash":             ash.Run,
	"awk":             awk.Run,
	"cat":             cat.Run,
	"cp":              cp.Run,
	"echo":            echo.Run,
	"find":            find.Run,
	"free":            free.Run,
	"gunzip":          gunzip.Run,
	"gzip":            gzip.Run,
	"head":            head.Run,
	"kill":            kill.Run,
	"killall":         killall.Run,
	"ls":              ls.Run,
	"mkdir":           mkdir.Run,
	"mv":              mv.Run,
	"nice":            nice.Run,
	"nohup":           nohup.Run,
	"nproc":           nproc.Run,
	"pgrep":           pgrep.Run,
	"pidof":           pidof.Run,
	"pkill":           pkill.Run,
	"ps":              ps.Run,
	"pwd":             pwd.Run,
	"renice":          renice.Run,
	"rm":              rm.Run,
	"rmdir":           rmdir.Run,
	"setsid":          setsid.Run,
	"sleep":           sleep.Run,
	"startstopdaemon": startstopdaemon.Run,
	"tail":            tail.Run,
	"tar":             tar.Run,
	"taskset":         taskset.Run,
	"time":            apptime.Run,
	"timeout":         timeout.Run,
	"uptime":          uptime.Run,
	"wc":              wc.Run,
	"xargs":           xargs.Run,
	"cut":             cut.Run,
	"diff":            diff.Run,
	"grep":            grep.Run,
	"printf":          printf.Run,
	"sed":             sed.Run,
	"sort":            sort.Run,
	"tr":              tr.Run,
	"uniq":            uniq.Run,
	"pstree":          pstree.Run,
	"goblinsubmit":    goblinsubmit.Run,
	"goblinpause":     goblinpause.Run,
	"goblinresume":    goblinresume.Run,
	"goblinkill":      goblinkill.Run,
	"goblinlist":      goblinlist.Run,
	"yq":              yq.Run,
}

// appletNames devuelve el catálogo ordenado; --list y --help lo comparten.
func appletNames() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	stdsort.Strings(names)
	return names
}

func helpText() string {
	return "uso: grimoire <applet> [args...]\n" +
		"     grimoire --list\n\n" +
		"applets: " + strings.Join(appletNames(), " ") + "\n"
}

func listText() string {
	return strings.Join(appletNames(), "\n") + "\n"
}

func main() {
	stdio := core.DefaultStdio()

	// Caso 1: invocado por symlink (argv[0] == nombre del applet)
	name := filepath.Base(os.Args[0])
	if run, ok := registry[name]; ok {
		os.Exit(run(stdio, os.Args[1:]))
	}

	// Caso 2: ayuda y catálogo, antes de intentar despachar un applet.
	if len(os.Args) >= 2 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Fprint(os.Stdout, helpText())
			return
		case "--list":
			fmt.Fprint(os.Stdout, listText())
			return
		}
	}

	// Caso 3: invocado como "grimoire <applet> [args...]"
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, helpText())
		os.Exit(2)
	}
	name = os.Args[1]
	run, ok := registry[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "grimoire: applet desconocido: %s (ver grimoire --list)\n", name)
		os.Exit(2)
	}
	os.Exit(run(stdio, os.Args[2:]))
}
