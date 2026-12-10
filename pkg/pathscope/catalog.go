package pathscope

import "sort"

// coreNames es el conjunto inamovible del subsistema: aunque la config no lo
// mencione, estas herramientas siempre se materializan. Sin ellos no arranca el
// goblin (gg), no corren los hooks (sh) o se rompen las reglas (gg usa awk,
// sed, cat, find, tr, kill, sleep, mkdir, rmdir, printf por nombre).
//
// Además del bootstrap se incluyen las utilidades POSIX que cualquier script
// existente espera encontrar. El default original solo traía el bootstrap y
// rompía scripts que usaban grep/ls/cp/head sin declararlos en `include`.
var coreNames = []string{
	"gash", "goblin", "gguard", "grimoire", "gg", "sh",
	"awk", "sed", "cat", "find", "tr", "kill", "sleep", "mkdir", "rmdir", "printf",
	"echo", "grep", "ls", "cp", "mv", "rm", "head", "tail", "wc", "sort",
	"uniq", "cut", "diff", "xargs", "pwd", "timeout", "ps",
	"raven", "yq",
}

// optionalBins se materializan si existen; si no, solo un aviso. gg sigue
// siendo obligatorio porque sin él no arranca el subsistema.
var optionalBins = map[string]bool{
	"raven": true, "orb": true, "summon": true,
}

// AppletNames devuelve los nombres del registry de grimoire. cmd/grimoire
// tiene un test de drift contra su registry para que esta copia no se
// desactualice al agregar applets.
func AppletNames() []string {
	names := make([]string, 0, len(appletNames))
	for name := range appletNames {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// appletNames refleja el registry de cmd/grimoire/main.go. Se duplica acá
// (en vez de importarlo) para no arrastrar todos los applets al binario de
// gash: pathscope solo necesita los nombres para validar el include.
var appletNames = map[string]bool{
	"ash": true, "awk": true, "cat": true, "cp": true, "echo": true,
	"find": true, "free": true, "gunzip": true, "gzip": true, "head": true,
	"kill": true, "killall": true, "ls": true, "mkdir": true, "mv": true,
	"nice": true, "nohup": true, "nproc": true, "pgrep": true, "pidof": true,
	"pkill": true, "ps": true, "pwd": true, "renice": true, "rm": true,
	"rmdir": true, "setsid": true, "sleep": true, "startstopdaemon": true,
	"tail": true, "tar": true, "taskset": true, "time": true, "timeout": true,
	"uptime": true, "wc": true, "xargs": true, "cut": true, "diff": true,
	"grep": true, "printf": true, "sed": true, "sort": true, "tr": true,
	"uniq": true, "pstree": true, "goblinsubmit": true, "goblinpause": true,
	"goblinresume": true, "goblinkill": true, "goblinlist": true,
	"yq": true,
}

// subsystemBins son los binarios propios que pueden ponerse en el bin
// privado por nombre (se resuelven como hermanos del ejecutable).
var subsystemBins = map[string]bool{
	"gash": true, "goblin": true, "gguard": true, "grimoire": true, "summon": true,
	"raven": true, "orb": true, "gg": true, "sh": true,
}
