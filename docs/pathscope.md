# PATH privado (`pathscope`)

`gash` arma un directorio de symlinks que actúa como un **lesser chroot**. No
es un `chroot` ni un namespace: controla **qué nombres puede resolver el
shell**, no qué archivos existen en el sistema.

La config vive en el header del `.gsh` (`dir` y `frompath`) y se lee una sola
vez al arrancar. `$XDG_CONFIG_HOME/goblin/path.json` sigue siendo válido como
base, pero el header gana.

```sh
dir /srv/work        # o "dir ." para usar el cwd del instructor
frompath clustalo    # repetible; nombre resuelto con LookPath
frompath .           # heredar todos los directorios del PATH original
```

**Defaults (compatible):** si no se declara `dir`, se usa el `pwd` del
instructor; si no se declara `frompath`, se usa `.` y el PATH privado es
`<binDir>:<PATH original>`. El lesser chroot estricto es opt-in: declarar
`frompath` con una lista sin `.` deja solo `binDir` más los nombres resueltos.
`binDir` va siempre primero, así los binarios del subsistema ganan.

Los archivos `path.json` antiguos todavía aceptan:

```json
{
  "include": ["gash", "goblin", "gguard", "grimoire", "gg", "sh"],
  "extra": ["/usr/bin/awk"],
  "workdir": true
}
```

`raven` es **core opcional**: se materializa si está; si no, avisa por
stderr y `gash` sigue. `gg` es el único obligatorio. `yq` es un applet más
del registry de `grimoire` (embedded sobre `yqlib`): se symlinkea como el
resto. `shoutrrr` ya no se materializa en el PATH privado: es el adapter de
red interno de `raven` (dependencia Go); si un script lo necesita como
comando propio, lo declara con `frompath shoutrrr` usando el del PATH
original.

- `include`: nombres **adicionales** al core. El core (`gg`, `sh`, binarios
  propios, las dependencias de `gg` y las utilidades POSIX habituales:
  `echo`, `grep`, `ls`, `cp`, `mv`, `rm`, `head`, `tail`, `wc`, `sort`,
  `uniq`, `cut`, `diff`, `xargs`, `pwd`, `timeout`, `ps`) se materializa
  siempre, aunque la config no lo liste: sin él no arranca el goblin, no
  corren los hooks o se rompen las reglas y los scripts existentes. Un nombre
  del registry de `grimoire` se symlinkea a `grimoire`; un binario propio al
  hermano del ejecutable; `sh` a `/bin/sh`; `gg` a la ruta absoluta de
  `GOBLIN_GG`, `scripts/gg` (junto al ejecutable o en el cwd) o, como último
  recurso, a la ruta que resuelva `gg` en el `PATH` original (`make install`
  lo deja en `~/.local/bin`). Si no se encuentra, `gash` falla al arrancar.
  Cualquier otro nombre es error.
- `extra`: rutas **absolutas** a binarios reales; el nombre del symlink es
  `filepath.Base(ruta)` y gana si repite un nombre de `include`.
- `workdir`: acepta solo `true` (usa el directorio por worker, que es el
  default) o una **ruta absoluta** (cwd fijo para todos los workers, creado
  con `0700`). `false`, números, `null`, objetos, arrays, rutas relativas y
  strings vacíos son error de parseo.

## Cómo se propaga

`ash` es un subset de `gash`: el shell suelto del `.gsh` corre dentro del
proceso `gash` y cada cuerpo de `grun` corre como `gash --ash FILE`. Por eso
basta **un solo punto de inyección**: `cmd/gash/main.go` calcula el id, llama
a `pathscope.ApplyWithOptions` con `dir`/`frompath` del header y fija `PATH`
al directorio `$XDG_RUNTIME_DIR/goblin/<id>/bin` (más el PATH original si
`frompath .`) antes de `summon.StartSession`. `Apply`
devuelve también la ruta **absoluta** de `gg`, que es la que usa el
instructor: nunca se cae al nombre simple `gg` (que dependría del `PATH` que
se está construyendo).

El resto baja por herencia de entorno, sin tocar `summon`, `goblin`,
`gutils` ni `ash`:

```
gash (PATH scoped)
 ├─ ash.Run inline
 └─ summon → goblin → gguard → worker (gash --ash)
              └─ hooks on_job_exit / on_error (sh -c)
```

`gg` se invoca por ruta absoluta, pero su shebang es `/bin/sh` y usa
`awk/sed/cat/find/tr/kill/sleep/mkdir/rmdir/printf` por nombre: por eso el
default los incluye. `cmd.Dir` del worker se fija en `SpawnConfig.Dir`:
con `workdir: true` apunta al directorio `0700` por worker; con una ruta
configurada, a esa ruta. `GOBLIN_WORKDIR` sigue apuntando al directorio de
`status.json`.

## Límites ("lesser", no chroot)

- `pathscope` es Linux-specific: resuelve el TTY con `/proc/self/fd/0` y el
  goblin publica su estado en `cgroup.procs`. No aplica a BSD/macOS.
- Los builtins de `ash` (`echo`, `printf`, `cd`, `test`, `kill`, …) siguen
  disponibles: son el intérprete, no nombres resueltos por `PATH`.
- Rutas absolutas (`/usr/bin/head`) funcionan igual.
- `gash --ash FILE` exige `GOBLIN_ID` (lo pone `SpawnInto`), así que un
  usuario suelto ya no puede usar el modo interno con el `PATH` del
  instructor.
- Un `PATH=…` escrito dentro del `.gsh` puede ensanchar el PATH. Blindarlo
  exigiría marcar la variable readonly en `ash` y está fuera de alcance.
- Los applets son programas Go: usan varios hilos y `pids.max` cuenta
  threads en cgroup v2. Los pasos creados por `summon` ya usan un techo
  generoso (`workers*64+64`, mínimo 256); un `pids=` manual demasiado
  bajo puede matarlos.
- No hay aislamiento de red ni de montajes. Es contención de nombres.
- `summon -- CMD` usado directamente (sin `gash`) no carga esta config.
