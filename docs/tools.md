# Tools

Todas las herramientas que tocan el contrato (`gash`, `summon`, `goblin`,
`gguard`, `gg`, `orb`) requieren **Linux con cgroup v2**. `raven` y `notify` son
POSIX, pero consumen el estado que produce el goblin. Los applets de
`grimoire` son POSIX.

## `gash`

Frontend de la DSL. Compila un `.gsh` y lo ejecuta.

```bash
gash pipeline.gsh
gash --ash FILE          # modo interno de workers; exige GOBLIN_ID
```

Lee el header, los `define` y los `grun`, levanta un goblin con `summon` y
envía cada bloque como un paso. Ver [gash.md](gash.md).

## `summon`

Launcher del contract. Crea cgroup, socket y pipe, lanza el goblin, hace
`submit` y espera al cierre del paso.

```bash
summon [--detach] [--name ID] [--memory M] [--cpu C] [--workers N]
       [--orphan keep|kill|freeze] [--unborn …] [--headless …] -- CMD [ARGS...]
```

Sin `--detach` espera y limpia todo. Con `--detach` devuelve el id apenas hace
`submit`; el pipe se omite (`DEATH_FD=-1`) y el goblin vive hasta que terminen
sus pasos. Env: `GOBLIN_GG`, `GOBLIN_BIN`, `GOBLIN_GUARD`.

## `goblin`

Daemon efímero del contrato. No se invoca a mano; lo lanza `summon`.

```
goblin ID SOCKET CGROUP DEATH_FD OWNER_PID [GG_PATH]
```

Env: `GOBLIN_ORPHAN`, `GOBLIN_UNBORN`, `GOBLIN_HEADLESS`, `GOBLIN_NOTIFY`,
`GOBLIN_GUARD`, `GOBLIN_ON_COMPLETE`, `GOBLIN_ON_FAIL`, `GOBLIN_LEFTOVER`.

## `gguard`

Supervisor de liveness por worker. Recibe el fd del pipe (fd 3) y el comando.

```
gguard LIVENESS_FD -- CMD [ARGS...]
```

Al EOF del pipe aplica `GOBLIN_HEADLESS`: `kill`→SIGKILL (default),
`freeze`→SIGSTOP, `keep`→sin señal. Mata al grupo, no solo al líder.

## `raven`

Escribe en `$XDG_RUNTIME_DIR/goblin/notifications.jsonl` y, como daemon,
ejecuta las primitivas de emisión ya resueltas por `gash`/`goblin`: las
`exec` como procesos y las `shoutrrr` en proceso vía el adapter de red
(ver la sección siguiente). Los reintentos son por emisión: una primitiva ya
entregada no se reenvía; los errores permanentes y los reintentos agotados
quedan en dead-letter. Los eventos entregados se sacan del JSONL (compactación
bajo el mismo lock que usan los productores), así el daemon no reparsea un log
que crece para siempre.

```bash
raven emit email 'job terminado'   # notificación local (primitiva file)
raven check                        # preflight: variables de entorno sin definir
raven status                       # dead-letters y reintentos pendientes
raven retry [id]                   # rearma uno o todos (conserva lo entregado)
raven purge [id]                   # descarta uno o todos (state + log)
raven serve                        # daemon: reintentos, state y entrega real
```

## `shoutrrr` y `yq`

Ninguno de los dos es un binario externo: el subsistema no instala nada que
no compile desde este repo.

`shoutrrr` es el **middleware de red de `raven`**: `internal/shoutrrr/` es
un adapter chico sobre `github.com/nicholas-fedor/shoutrrr` (dependencia de
`go.mod`) que importa sólo los servicios usados (`smtp`, `teams`, `slack`,
`telegram`, `discord`, `mattermost`, `zulip`, `ntfy`, `pushover`, `generic`)
y arma el mapa esquema→servicio a mano. Así no se linkean el router upstream
ni su CLI. `raven serve` lo invoca en proceso para los servicios declarados
con `bin:shoutrrr` en el header. El medio lo fija el esquema de la URL
(`$MAIL_URL`); no hay CLI de shoutrrr ni applet en `grimoire`. Las primitivas
viajan en el JSONL como `{"kind":"shoutrrr","url":"$MAIL_URL",…}` y raven
expande las variables contra su entorno y entrega con su timeout/reintentos.

`yq` es un **applet embedded de `grimoire`** sobre `yqlib`: se despacha con
`grimoire yq …` o por su symlink, y está disponible por nombre en el PATH
privado para los scripts. Parsea expresiones complejas (yaml/json/toml/xml/
csv/ini/hcl/…) sin la capa CLI de cobra de mikefarah — sin completions de
shell — y **sin el formato lua** (excluido del build con el tag `yq_nolua`;
el resto de formatos queda intacto). Es un **subconjunto** de yq: soporta
`-o`, `-p`, `-i` (atómico, vía temporal + rename), `-n`, `--version` y `-h`;
la salida por default es `auto` (sigue la extensión del archivo; stdin es
YAML), como upstream. `yqlib` además se usa dentro de `gash` para parsear el
bloque `service` del header.

## `orb`

TUI estilo `btm`. Consulta cgroupfs/manifiestos y muta por socket. El dibujo
usa `ttbox` (screen double-buffered con diffing): el layout se adapta al
tamaño real de la terminal y se repinta solo al redimensionar (`SIGWINCH`).
Si la terminal no reporta tamaño, respeta `COLUMNS`/`LINES`.

| Tecla | Acción |
|---|---|
| `j` / `k`, ↑/↓ | navegar |
| `p` | pausar workers |
| `r` | reanudar |
| `x` | matar |
| `?` | ayuda |
| `q` | salir |

Layout configurable en `$XDG_CONFIG_HOME/orb/config.json`:

```json
{
  "widgets": ["top", "goblins", "workers", "events"],
  "heights": { "top": 3, "goblins": 6, "workers": 6, "events": 5 }
}
```

No es dinámico: se edita y se reinicia.

## `grimoire`

Dispatcher multi-call de los applets heredados del fork (45 applets: `ash`,
`awk`, `sed`, `grep`, `ps`, `kill`, `pgrep`, …, más `yq` embedded). Invocable por symlink
(`ln -s grimoire sed`) o como `grimoire <applet> [args...]`. `grimoire --help`
muestra el uso y `grimoire --list` el catálogo ordenado de applets. También
expone `pstree` y los 5 verbos de contrato (`goblinsubmit`, `goblinpause`,
`goblinresume`, `goblinkill`, `goblinlist`).

## `scripts/gg`

Superset de cgroups v2 escrito como script `sh` (lenguaje POSIX), agnóstico a
systemd/init. Requiere Linux con cgroup v2.

```bash
gg discover                 # ancestro escribible sin procesos internos
gg create NAME              # crea el grupo y habilita controladores
gg limit NAME memory=2G cpu=1.5 pids=4
gg freeze NAME / gg thaw NAME
gg kill NAME / gg wait NAME / gg stat NAME / gg list
gg sweep                    # borra grupos huérfanos
```

`GOBLIN_CGROUP` sobreescribe la base. `make test-gg` lo prueba contra
cgroupfs real.
