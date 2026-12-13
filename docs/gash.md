# La DSL `gash`

`gash` es un frontend/prepass sobre `ash`: parsea el header y los bloques, y
delega los cuerpos de shell al intérprete `ash` real del fork. El testsuite de
busybox incluido en `testdata/ash_test` se corre contra `grimoire` como `ash`
(`TestAshBusyboxDiff`): 329 casos pasan contra sus `.right` y 4 diferencias
conocidas se documentan en el propio test.

## Estructura de un `.gsh`

```sh
name alineamiento              # header
resources memory=2G cpu=2 workers=2
dir /srv/alineamiento
frompath mi-herramienta

service mail {
  bin: shoutrrr
  params:
    url: $MAIL_URL
    title: "Job terminado"
}

on_orphan keep
on_unborn kill
on_headless kill

define align                   # declaración de un paso
let
    memory=512
    cpu=1
    workers=2
    labels part=1
    abort_when {and {gte failed_count 2} {match 'CUDA out of memory' in stderr}}
    fail_when {extreme}
    notify_when {not {eq oom_count 0}} then notify via {mail, desktop} data=log
    on_job_exit echo OK
    on_error echo FAIL
    on_leftover term 10
tel

echo inicio                    # shell normal
grun align part=2              # ejecuta el paso
    mi-herramienta -i ref.fq -o out.sam
nurg
echo fin
```

## Header

Fijo al nacer el goblin. Escribirlo después del primer `grun` es error de
parseo.

| Verbo | Significado | Default |
|---|---|---|
| Verbo | Significado | Default |
|---|---|---|
| `name` | id del goblin | generado |
| `resources` | techo del goblin entero (`memory=`, `cpu=`, `workers=`) | — |
| `dir <ruta\|.>` | cwd de los workers; `.` = cwd del instructor | pwd del instructor |
| `frompath <nombre> [nombre…]` | nombres del PATH original que entran al goblin; `.` = heredarlo todo | `.` |
| `service <nombre> {…}` | servicio de emisión (`bin`, `applet`, `params`) | built-ins |
| `on_orphan` | muere el instructor: `keep\|kill\|freeze` | `keep` + notify |
| `on_unborn` | falla el nacimiento: `keep\|kill\|freeze` | `kill` + log |
| `on_headless` | muere el goblin con workers: `keep\|kill\|freeze` | `kill` |

No hay verbo `notify` en el header: los servicios se declaran con `service` y
se nombran en la regla con `then notify via <servicio>`.

Los servicios reservados `default`, `file`, `desktop` y `terminal` no se
pueden redefinir. Un `service` declara:

```sh
service nombre {
  bin: comando
  applet: operacion
  params:
    parametro-del-bin: valor-o-$VAR
    to: [uno@example.com, otro@example.com]
}
```

El cuerpo de `service` es **YAML**: se admiten comas, `#`, `:`, comillas y
listas dentro de los valores sin escapes especiales. `params` es un mapping;
cada clave puede tener un escalar o una lista de escalares (una lista produce
un parámetro por ítem).

Los valores de `params` se pasan al binario como `--clave valor` (los
`to:` se excluyen de ese pasaje y se entregan aparte). Los secretos viajan
como **nombre de variable** (`$MAIL_URL`), nunca como valor en
`notifications.jsonl`: `raven` los expande contra su propio entorno al
entregar. Las declaraciones se validan al arrancar el script: un servicio
malformado falla antes de nacer el goblin, no cuando dispara la regla.

`bin: shoutrrr` es especial: no nombra un binario sino el middleware de red
interno de `raven`, que entrega en proceso. El medio lo fija el esquema de la
`url` (`smtp`, `teams`, `slack`, `telegram`, `discord`, `mattermost`, `zulip`,
`ntfy`, `pushover`, `generic`), con `title` opcional. `url` es obligatoria y
`applet:` no aplica (error de compilación): para shoutrrr los destinatarios
van en la URL, así que `to:` tampoco aplica. Otros params (`level`, `from`, …)
se pasan al servicio como variables de plantilla.

`to N` indexa desde 0 los `to:` declarados y sólo tiene efecto en servicios
`exec`; sin `to` en la regla se usan todos los declarados, y un valor no
numérico se toma como destinatario literal. Un índice fuera de rango es error
de compilación, no una entrega vacía.

`cpu` acepta decimales: `cpu=1.5` → `cpu.max = "150000 100000"`.

## `define … let … tel`

Declara un paso con nombre. Acepta `def` y `define`. Cuerpo:

- **Recursos:** `memory=`, `cpu=`, `workers=`, `pids=`.
- **`labels k=v`**: se pasan al struct de fallo y como `GOBLIN_LABEL_<K>` en los hooks.
- **Reglas:** `fail_when`, `abort_when`, `notify_when` (una de cada, opcional).
- **`on_job_exit <cmd>`** / **`on_error <cmd>`**: hooks al cerrar con éxito/fallo.
- **`on_leftover term <segundos>`**: cuánto espera el paso a que los procesos
  restantes salgan con SIGTERM antes de matarlos. `on_exit` todavía no está
  implementado y el parser lo rechaza explícitamente.

## `grun <paso> [k=v …] … nurg`

Bloque que bloquea hasta que terminan sus workers. El cuerpo se envía como un
`submit` real al goblin; no corre inline. Las labels de `grun` sobreescriben las
del `define`. Un `.gsh` sostiene **un solo goblin**: cada `grun` es un
`step-N` con sus propios recursos, reglas y hooks.

La espera por paso no tiene límite por defecto (los jobs largos son el caso
normal). Para acotarla, exportá `GOBLIN_STEP_TIMEOUT` (por ejemplo `30m`).
`summon` acepta además `--timeout`.

## Gramática de reglas

Sin precedencia implícita: `{}` es la única agrupación y los lógicos son
**prefijos**.

- **Hechos:** `failed_count`, `oom_count`, `time`, `mempeak(level)`,
  `memmean(level)`, `filesize(ruta)`, `min`/`max` sobre picos de workers,
  `oom`, `all`, `extreme`, `match '<pat>' in stdout|stderr`.
- **Comparadores:** `gte`, `gt`, `lte`, `lt`, `eq`, `neq` con sufijos
  `K/M/G` (memoria) y `s/m/h` (tiempo).
- **Lógicos:** `and`, `or`, `xor`, `not`.
- **Acción:** `then notify via <servicio> [to <valor>] [data <valor>]`, o
  `then notify via {s1,s2} …` para varios servicios (se deduplican y se
  entregan en orden). `to N` indexa desde 0 los `to:` del servicio (sólo
  servicios `exec`). `data=log` ≡ `data log` inyecta el `stderr_tail` del paso.

Ejemplo:

```sh
abort_when {and {gte failed_count 2} {match 'out of memory' in stderr}}
fail_when {or {extreme} {gt time 2h}}
notify_when {not {eq oom_count 0}} then notify via mail data=log
```

`extreme` es una heurística fija: dispara si ≥40% de los workers fallan de
forma severa (OOM/señal) o ≥60% fallan por cualquier causa.
