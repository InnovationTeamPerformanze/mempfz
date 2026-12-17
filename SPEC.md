# MemPFZ — Especificación técnica v2.1

| Campo | Valor |
|---|---|
| Estado | **Aprobado para ejecución** (las preguntas abiertas del §14 se cierran en el ticket `F-0`) |
| Fecha | 2026-12-16 |
| Producto | **MemPFZ**: binario `mempfz`, carpeta de proyecto `.mempfz/`, servidor MCP `mempfz`, datos en `~/.mempfz` |
| Base técnica | Fork privado de un proyecto MIT de memoria para agentes (tag `v3.8.0`; detalles solo en §6.1). **El producto no menciona ese proyecto en ningún sitio** (§6.3) |
| Infraestructura | Postgres 16+ en VPS con **Easypanel** (principal) · Supabase (alternativa, Anexo A) |

---

## 1. Qué es MemPFZ

MemPFZ es **memoria compartida por proyecto** para agentes de IA (Claude Code, Codex, OpenCode, Gemini CLI, Cursor…). Lo que el agente de una persona aprende en un proyecto (decisiones, bugs, convenciones…) lo encuentran los agentes del resto del equipo en ese mismo proyecto.

### 1.1 Reglas de oro

1. **Activación por proyecto.** MemPFZ se instala una vez en la máquina, pero está **inerte**. Solo trabaja en un proyecto después de ejecutar **`mempfz init`** dentro de él, lo que crea `.mempfz/`. **Sin activar: no guarda memoria local, no captura prompts, no arranca procesos y no envía nada a la nube.** Funciona igual desde la terminal de Orca, Claude Code, Codex o cualquier agente.
2. **Memoria compartida automática.** Al activar un proyecto, la persona **descarga todo el histórico** del equipo. A partir de ahí, lo que cualquiera guarda les llega a los demás en segundos (§5.5).
3. **Marca única.** Ningún comando, mensaje, log, herramienta MCP, archivo instalado, variable de entorno, metadato del binario ni pantalla web contiene la palabra "proyecto-base" (§6.3).

### 1.2 Objetivos (v1)

| ID | Objetivo | Verificación |
|---|---|---|
| O1 | Se instala con un comando | `install.sh` / `install.ps1` |
| O2 | Un proyecto no activado produce **cero escrituras locales y cero tráfico de red** | E3, E4 |
| O3 | Al activar, la persona recibe el 100 % del histórico del proyecto | E2 |
| O4 | Con las dos máquinas en línea, una memoria nueva llega a la otra persona en **≤ 35 s (p95)** | E15 |
| O5 | Sin bucles: cada memoria se sube una sola vez y nunca se reenvía | E16 |
| O6 | Sin conexión se trabaja igual, y lo pendiente se sube al volver | E17 |
| O7 | Los prompts y las memorias `scope: personal` no salen de la máquina | E11 |
| O8 | Cero apariciones de "proyecto-base" en todo lo que se distribuye | E18 |
| O9 | Un miembro dado de baja pierde el acceso en su siguiente petición | E5 |
| O10 | Solo HTTPS, backups diarios y restauración ensayada | E10 |

### 1.3 Fuera de alcance (v1)

- Búsqueda semántica.
- Login con GitHub (Anexo B).
- Creación de proyectos por miembros no admin.
- Avisar en tiempo real dentro de una sesión de agente ya abierta: la memoria nueva se encuentra al buscar, pero no se "empuja" a la conversación (§5.5.4).

---

## 2. Decisiones fijadas

| ID | Decisión | Motivo |
|---|---|---|
| D1 | **Fork ligero** del proyecto base, tag `v3.8.0`, con dos capas: (a) una rama de parches funcionales escritos sobre el código original y (b) un **generador de marca determinista** que produce el árbol MemPFZ (§6) | Las dos condiciones del producto (nada sin activar y marca propia total) exigen cambiar el motor. El generador evita los conflictos de un renombrado a mano en cada actualización |
| D2 | Un único binario `mempfz`: motor local, MCP, hooks, CLI de equipo y servidor cloud | Una sola cosa que instalar y versionar |
| D3 | Activación = existe `<raíz>/.mempfz/config.json` **y** esa raíz está en el registro local de activaciones | Un repo clonado con `.mempfz/` no empieza a capturar sin que la persona lo decida |
| D4 | Aislado de cualquier otra herramienta de memoria: datos en `~/.mempfz`, puerto local `7438`, MCP `mempfz`, servicio `dev.mempfz.daemon` | Convive con instalaciones personales |
| D5 | La nube excluye los prompts y `scope: personal` | Privacidad |
| D6 | Un managed token por persona (deny-by-default + grants por proyecto, que crea un admin) | Revocación inmediata y auditoría |
| D7 | Token en `~/.mempfz/cloud.json` (`0600`) | Lo leen igual el daemon, los hooks y la CLI |
| D8 | Imagen de servidor propia `ghcr.io/<org>/mempfz:<versión>` | Marca propia también en el servidor y el panel |
| D9 | Licencia: se distribuye el `LICENSE` MIT original (exigido por la licencia) más `NOTICE`: "Incluye software de Alan Buscaglia bajo licencia MIT". No se usa el nombre ni los logos del proyecto base | La licencia MIT solo exige conservar el aviso de copyright y la licencia; la política de marca del proyecto base pide a los forks nombre propio |
| D10 | Las memorias de equipo se escriben en el idioma de `language` | El buscador de texto no encuentra resultados entre idiomas distintos |

---

## 3. Arquitectura

```
┌──────────────────────────── Máquina de cada persona ────────────────────────────┐
│ Claude Code / Codex / OpenCode / … (Orca o cualquier terminal)                   │
│    │ MCP "mempfz" (mempfz mcp)          │ hooks (mempfz hook …)                  │
│    ▼                                    ▼                                        │
│ ┌─────────────── PUERTA DE ACTIVACIÓN (§5) ───────────────┐                      │
│ │ ¿directorio dentro de una raíz .mempfz/ activada aquí?  │── NO ─► no-op total  │
│ └──────────────────────────┬──────────────────────────────┘                      │
│                            │ SÍ                                                  │
│ mempfz serve :7438 ── SQLite ~/.mempfz/mempfz.db                                 │
│        └─ sincronizador (§5.5): sube 0,5 s después de cada cambio local,         │
│           consulta cada 30 s, filtro de privacidad, solo proyectos activos       │
└────────────────────────────────────┼─────────────────────────────────────────────┘
                                     │ HTTPS (Bearer managed token)
┌─────────────────────────── VPS · Easypanel ──────────────────────────────────────┐
│ Traefik TLS  mempfz.<dominio> → app "mempfz-cloud" (mempfz cloud serve, :18080)  │
│                                   └── postgres (red interna, backups → S3)       │
└──────────────────────────────────────────────────────────────────────────────────┘
```

### 3.1 Estados de un proyecto en una máquina

```
            mempfz init (admin, sin .mempfz/)        mempfz init (.mempfz/ ya en el repo)
INACTIVO ───────────────────────────────────► ACTIVO ◄────────────────────────────────── CLONADO
   ▲                                             │
   └──────────────── mempfz leave ───────────────┘   (--purge borra la memoria local)
```

- **INACTIVO**: no hay `.mempfz/`. Todo es no-op.
- **CLONADO**: el repo trae `.mempfz/`, pero esta máquina no lo ha activado. Todo es no-op, y se avisa **una vez por sesión**: "Este proyecto usa MemPFZ. Ejecuta `mempfz init` para activarlo."
- **ACTIVO**: captura, guarda y sincroniza.

### 3.2 `mempfz init` (comando único)

```
$ cd ~/code/proyecto-x && mempfz init [--project <nombre>] [--members u1,u2 | --all-members]
  0. raíz = git rev-parse --show-toplevel (si no es repo git: cwd)
  1. sesión válida (cloud.json + token)                      si no → exit 4 "ejecuta mempfz login"
  2. ¿existe <raíz>/.mempfz/config.json?
     ├─ NO  → proyecto nuevo, requiere admin (si no, exit 5 "pide a un admin que lo inicie")
     │        a. --project (por defecto: nombre de la carpeta, normalizado)
     │        b. --members o --all-members obligatorios (si faltan, exit 2)
     │        c. grants: el propio admin + los miembros
     │        d. escribe .mempfz/config.json y .mempfz/README.md
     └─ SÍ  → valida el config y que server == servidor de la sesión (si no, exit 8)
              GET /sync/pull?project=<p>: 401 → exit 4 · 403 → exit 5 "pide acceso al admin"
  3. registra la raíz en mempfz_activations → ACTIVO
  4. DESCARGA INICIAL (§5.5.2): importa todo el histórico del proyecto, con barra de progreso
  5. activa el proyecto en el sincronizador (desde aquí, en tiempo casi real)
  6. resumen: "N memorias descargadas de M personas. Proyecto activo."
     Si es nuevo: "Commitea la carpeta .mempfz/"
```

---

## 4. Contratos de datos

### 4.1 `.mempfz/config.json` (en el repo, commiteado, sin secretos)

```json
{
  "version": 1,
  "server": "https://mempfz.<dominio>",
  "project": "proyecto-x",
  "language": "es",
  "created_by": "nelson",
  "created_at": "2026-12-16T20:00:00Z"
}
```

| Campo | Regla | Error |
|---|---|---|
| `version` | `== 1` | `E_CONFIG_VERSION` |
| `server` | `https://`, sin path, query ni `/` final | `E_CONFIG_SERVER` |
| `project` | `^[a-z0-9][a-z0-9._-]{1,62}$` | `E_CONFIG_PROJECT` |
| `language` | ISO 639-1 | `E_CONFIG_LANGUAGE` |
| — | ≤ 4 KiB, JSON estricto (campos desconocidos = error) | `E_CONFIG_PARSE` |

### 4.2 Estado local (`~/.mempfz/`, `0700`)

```
~/.mempfz/
  mempfz.db                SQLite: memorias, sesiones, cola de sincronización, registro de activaciones
  cloud.json               { "server_url": "...", "token": "..." }               0600
  state.json               { "version":1, "username":"nelson", "role":"admin" }    0600
  activations.cache        copia de solo lectura del registro, para los hooks (§5.2 G4)
  logs/serve.out.log, logs/serve.err.log
```

`role` se deduce en `login`: `GET /admin/users` → 200 = `admin`, 403 = `member`.

### 4.3 Registro de activaciones

```sql
create table mempfz_activations (
  root_path    text primary key,   -- ruta absoluta canónica (sin symlinks)
  project      text not null,
  activated_at text not null,
  activated_by text not null
);
create index mempfz_activations_project on mempfz_activations(project);
```

Solo lo modifican `mempfz init` y `mempfz leave`. Ninguna herramienta MCP ni ruta HTTP puede tocarlo.

### 4.4 Variables de entorno (todas con prefijo `MEMPFZ_`)

**Servidor (app `mempfz-cloud`):**

| Variable | Valor | Secreto |
|---|---|---|
| `MEMPFZ_DATABASE_URL` | `postgres://mempfz_app:<pwd-urlencoded>@<host-interno>:5432/mempfz_cloud?sslmode=disable` | ✅ |
| `MEMPFZ_JWT_SECRET` | `openssl rand -hex 32` | ✅ |
| `MEMPFZ_CLOUD_TOKEN_PEPPER` | `openssl rand -hex 32` (distinto del anterior) | ✅ |
| `MEMPFZ_CLOUD_TOKEN` | `openssl rand -hex 32`. Token de emergencia; **no se reparte** | ✅ |
| `MEMPFZ_CLOUD_ADMIN` | `openssl rand -hex 32`. Acceso de emergencia al panel; **no se reparte** | ✅ |
| `MEMPFZ_CLOUD_ALLOWED_PROJECTS` | `*` (los managed tokens se rigen solo por grants) | — |
| `MEMPFZ_CLOUD_HOST` / `MEMPFZ_PORT` | `0.0.0.0` / `18080` | — |

Queda prohibido `MEMPFZ_CLOUD_INSECURE_NO_AUTH` fuera de local.

**Cliente:** el servicio del daemon define `MEMPFZ_CLOUD_AUTOSYNC=1` y `MEMPFZ_DATA_DIR`. Opcional: `MEMPFZ_SYNC_POLL_SECONDS` (por defecto `30`, mínimo `10`; §5.5.3).

---

## 5. Comportamiento del motor

### 5.1 Resolución del proyecto (G1)

1. Se busca hacia arriba, desde el directorio de la operación, el `.mempfz/config.json` más cercano. Se para en la raíz git o en `$HOME`.
2. Existe y su raíz está en `mempfz_activations` → `ACTIVE` (proyecto = `config.project`).
3. Existe pero no está en el registro → `CLONED`.
4. No existe → `INACTIVE`.

Ninguna otra fuente determina el proyecto (ni git remote, ni nombre de carpeta, ni variables, ni flags de proceso).

El "directorio de la operación" es, por orden:
1. El `directory` de `mem_session_start`.
2. El directorio de la sesión ya vinculada.
3. El `cwd` que llega en el JSON del hook.
4. El `cwd` del proceso MCP.

### 5.2 Puntos de control

| ID | Dónde | Si no está `ACTIVE` |
|---|---|---|
| G1 | Resolución de proyecto | `ErrNotActivated{state, dir}` |
| G2 | **Store** (última barrera): crear sesión, añadir observación, prompt o relación, guardados de runtime | Rechaza si `project ∉ mempfz_activations` → `ErrProjectNotActivated`. Ningún camino de código puede escribir un proyecto no activado |
| G2b | **Aplicación de cambios descargados** | Si el cambio es de un proyecto con grant pero **no activado en esta máquina**: se **descarta sin error** y el cursor de descarga avanza. Ese histórico se recupera completo en el `init` (§5.5.2). *Sin esta regla, la descarga se detendría en el primer cambio de un proyecto no activado* |
| G3 | Herramientas MCP | No guarda ni lee. Responde `isError:false` con: *"MemPFZ no está activo en `<dir>`. No se guardó nada. Para activarlo, ejecuta `mempfz init` en la raíz del proyecto."* |
| G4 | Hooks de todos los agentes | Ruta rápida sin abrir la BD (`stat` + `activations.cache`, ≤ 5 ms): `exit 0` sin salida, sin arrancar el daemon y sin capturar prompts. En estado CLONED, el aviso de §3.1 una vez por sesión |
| G5 | API HTTP local | Las escrituras heredan G2 → `409 {"code":"not_activated"}` |
| G6 | Sincronizador | Solo sube y descarga proyectos activados |
| G7 | `project` explícito ≠ el activo en el directorio | `project_mismatch`: no se puede escribir en el proyecto de equipo desde otra carpeta |
| G8 | Búsquedas globales | Limitadas a proyectos activados |

### 5.3 Salir de un proyecto

- `mempfz leave` lo quita del registro: deja de capturar y de sincronizar y conserva la memoria local.
- `mempfz leave --purge` además borra la memoria local de ese proyecto. No toca la nube.

### 5.4 Filtro de privacidad hacia la nube

| Dato | Cómo se trata al exportar |
|---|---|
| Prompts del usuario | No se exportan |
| Observaciones `scope: personal` | No se exportan |
| Borrados | Siempre se exportan |

### 5.5 Sincronización: cómo y cuándo llega la memoria

#### 5.5.1 Modelo

- Cada máquina guarda todo primero en su SQLite local, que es la **fuente de verdad local**. El agente nunca espera a la red.
- Cada cambio local (crear, editar o borrar una memoria) genera una **mutación**: un registro con un identificador único global (`sync_id`), el proyecto, el tipo de operación y el contenido. Las mutaciones se encolan con origen `local`.
- El **servidor** guarda las mutaciones en orden, con un número de secuencia creciente (`seq`), y solo entrega a cada persona las de los proyectos en los que tiene grant.
- El **sincronizador** del daemon local tiene dos tareas:
  - **Subir**: envía las mutaciones `local` pendientes en lotes de 100. Cuando el servidor confirma, se marcan como confirmadas.
  - **Descargar**: pide al servidor las mutaciones con `seq` mayor que la última recibida (el **cursor**), las aplica en local con origen `remote` y avanza el cursor.

#### 5.5.2 Primera descarga (activación)

Al ejecutar `mempfz init` en un proyecto que ya tiene historia (por ejemplo, A trabajó ayer y B lo activa hoy), MemPFZ descarga **todo** el histórico de ese proyecto antes de terminar el comando.

**Duración estimada** (se mide en `F-0`): unos pocos segundos para miles de memorias, porque el formato va comprimido (unos 2 KB por cada ~20 registros). Se muestra el progreso: `Descargando… 1.240/3.100 (40 %)`.

**Si se corta:** el `init` se puede repetir y retoma donde se quedó; nada se duplica, porque cada mutación se identifica por su `sync_id`.

**Después:** el proyecto entra en la sincronización continua, y "viceversa" funciona igual: lo que B guarde le llega a A.

#### 5.5.3 Tiempos (con las dos máquinas encendidas y en línea)

| Paso | Tiempo |
|---|---|
| A guarda una memoria → se escribe en la SQLite de A | Inmediato |
| El sincronizador de A detecta el cambio y espera por si llegan más (agrupa ráfagas) | **0,5 s** |
| Subida al servidor | ~0,1–1 s (red) |
| El sincronizador de B consulta el servidor | **cada 30 s** (configurable, mínimo 10 s) |
| B aplica el cambio en su SQLite | < 0,1 s |
| **Total A → B** | **≈ 1 s en el mejor caso, ~15 s de media y ≤ 31 s en el peor caso** |

**Casos especiales:**

| Situación | Qué pasa |
|---|---|
| B tiene el ordenador apagado o sin red | Las memorias esperan en el servidor. En cuanto el daemon de B arranca, descarga todo lo pendiente en la primera consulta (0–30 s) |
| A está sin red | A sigue trabajando: las mutaciones se acumulan en su cola local y suben solas al volver la conexión. Mientras falle, se reintenta con espera creciente: 1 s, 2 s, 4 s… hasta un máximo de 5 min |
| El servidor está caído | Igual que el caso anterior, para todos. No se pierde nada |

**Carga en el servidor:** cada máquina hace 2 consultas por minuto aunque no haya cambios. Con 20 personas son ~40 peticiones por minuto, carga despreciable para el VPS.

**Tiempo real:** para algo más rápido que el sondeo (push instantáneo por SSE/WebSocket) habría que añadir una ruta nueva en el servidor. No entra en la v1: se revisará con las métricas del piloto.

#### 5.5.4 Cuándo lo "ve" el agente de B

| Momento | ¿Lo ve? |
|---|---|
| **Al iniciar una sesión nueva** | Sí: el hook de inicio carga el contexto reciente del proyecto, incluidas las memorias de los compañeros |
| **Durante una sesión abierta**, cuando el agente busca (`mem_search`, `mem_context`) | Sí: la búsqueda lee la SQLite local, ya actualizada |
| **Durante una sesión abierta**, sin que el agente busque | No: la conversación no se interrumpe para avisar |

#### 5.5.5 Por qué no hay bucles

| Riesgo | Protección (comportamiento heredado y verificado en el código base) |
|---|---|
| A sube → B descarga → B lo vuelve a subir → … | Lo descargado se aplica con origen `remote`; la subida solo toma mutaciones `local` pendientes. **Lo descargado nunca se reenvía** |
| Descargar dos veces lo mismo | Cada mutación tiene un `seq`; si es ≤ al cursor, se ignora. Aplicar es **idempotente** |
| Subir dos veces lo mismo (reintentos) | El servidor deduplica por `sync_id` |
| Dos procesos sincronizando a la vez en la misma máquina (daemon + otro arrancado por un hook) | **Lease** exclusivo de 60 s por base de datos: solo un sincronizador trabaja; el otro espera |
| Errores en cadena | Tras 10 fallos seguidos entra en `backoff` (máx. 5 min) y lo muestra en `mempfz status` / `doctor` |

E16 lo comprueba: con dos máquinas inactivas durante 10 min tras un cambio, el número de mutaciones en el servidor no varía y el tráfico es solo de consultas vacías.

#### 5.5.6 Ediciones simultáneas

Cada memoria es un registro con identificador propio; las memorias nuevas de distintas personas **nunca chocan**. Si dos personas editan **la misma** memoria casi a la vez, se aplican las dos mutaciones en el orden del servidor (`seq`) y gana la última. La versión anterior se conserva en el historial de revisiones de la memoria. `F-0` confirma este comportamiento (Q7) y lo documenta en DOC-1.

---

## 6. El fork y la marca

### 6.1 Ramas

| Rama | Contenido | ¿Contiene la marca del proyecto base? |
|---|---|---|
| `upstream` | Espejo del tag base `v3.8.0` | Sí (privada, solo para actualizar) |
| `patched` | `upstream` + parches funcionales (§6.2), escritos con los nombres originales del código | Sí (privada) |
| `main` | **Generada**: `tools/rebrand` aplicado a `patched`. Es lo único que se compila, se publica y se distribuye | **No**: lo garantiza §6.3 |

Actualizar la base: `git rebase` de `patched` sobre el nuevo tag → regenerar `main` → CI completo. Solo se usan tags de release, nunca la rama principal del proyecto base.

### 6.2 Parches funcionales (en `patched`)

| Parche | Contenido |
|---|---|
| P-C `gate` | §5.1–5.3, G1–G8, tabla de activaciones, `activations.cache` |
| P-D `privacy` | §5.4 |
| P-S `sync` | G2b (descartar sin error lo no activado), descarga inicial con progreso y reanudable, `MEMPFZ_SYNC_POLL_SECONDS` |
| P-E `team` | Archivos nuevos: `init`, `leave`, `status`, `login`, `logout`, `install`, `doctor`, `admin …` |
| P-V `version` | El aviso de "nueva versión" consulta las releases de nuestro repo, no las del proyecto base |
| P-F `assets` | Logo e iconos propios para el panel y los plugins |

### 6.3 Generador de marca (`tools/rebrand`)

Programa determinista e idempotente que transforma **todo** el árbol (código, tests, plugins, plantillas, docs, scripts, Dockerfile y CI):

| Se reemplaza | Por |
|---|---|
| Ruta del módulo Go `github.com/Gentleman-Programming/proyecto-base/v3` | `github.com/<org>/mempfz` |
| Directorio `cmd/proyecto-base` y cualquier ruta o archivo con el nombre | `cmd/mempfz`, etc. |
| Identificadores y textos `proyecto-base` / `proyecto-base` / `proyecto-base` (incluido `proyecto-base Cloud`) | `mempfz` / `MemPFZ` / `MEMPFZ` (`MemPFZ Cloud`) |
| Directorios de datos y marcador (`.proyecto-base`) | `.mempfz` |
| Nombre del servidor MCP y prefijos `mcp__proyecto-base__` de los hooks | `mempfz`, `mcp__mempfz__` |
| Tipos de contenido del protocolo (`application/vnd.proyecto-base.sync+gzip`) | `application/vnd.mempfz.sync+gzip` (cliente y servidor son ambos nuestros) |
| Nombres de base de datos, tablas o archivos que contengan el nombre | Equivalentes `mempfz` |
| Puerto por defecto `7437` | `7438` |
| Logos y assets del proyecto base | Assets propios (P-F); los originales se **eliminan** del árbol |

**Excepciones:** ninguna en los artefactos distribuidos. `LICENSE` conserva su texto MIT original, que no contiene el nombre del proyecto.

Después de generar, se ejecutan `go generate` / `templ generate` para reconstruir las plantillas del panel.

### 6.4 Guarda de marca (CI, bloqueante): `scripts/check-brand.sh`

Busca `proyecto-base` sin distinguir mayúsculas en todos los artefactos. **Cualquier coincidencia hace fallar la build:**

1. Todo el árbol de `main` (`git grep -i proyecto-base` = 0).
2. Los binarios compilados de las 6 plataformas: `strings` + `go version -m`, para cubrir rutas de módulo y metadatos.
3. La imagen Docker (capas + `docker inspect`).
4. La salida de `mempfz --help` y de cada subcomando.
5. Las respuestas `initialize` y `tools/list` del MCP.
6. Todos los archivos que escribe `mempfz install` / `setup` para los 14 agentes.
7. El HTML, CSS y JS que sirve el panel.
8. Los logs y la salida completos de una ejecución E2E (E1–E17), incluidos los mensajes de error.

---

## 7. CLI `mempfz`

Todos los comandos aceptan `--json` y `--verbose`; los mensajes van en español.

**Exit codes:** 0 OK · 1 inesperado · 2 uso incorrecto · 3 no es un proyecto MemPFZ · 4 sin sesión/401 · 5 sin permiso/403/requiere admin · 6 versión incorrecta · 7 servidor inaccesible · 8 conflicto de configuración.

El token nunca aparece en argv, logs ni salida; se muestra como `abcd…wxyz`.

| Comando | Qué hace |
|---|---|
| `mempfz install [--agents …] [--no-service]` | Integra MemPFZ en los agentes detectados (14 soportados) e instala el servicio del daemon (launchd / systemd --user / tarea de Windows). Idempotente. Al terminar, **todo está inerte** |
| `mempfz login --server <url> --username <u> [--token-stdin]` | Comprueba `/health` → valida el token (`GET /sync/pull?project=__mempfz_probe__`: 401 → exit 4) → deduce el rol → escribe `cloud.json` (0600, atómico) y `state.json` → reinicia el daemon y espera a que el sincronizador esté activo (≤ 10 s) |
| `mempfz logout` | Vacía el token y reinicia el daemon |
| `mempfz init …` | §3.2 |
| `mempfz leave [--purge] [--yes]` | §5.3 |
| `mempfz status [--all]` | Estado del directorio actual (INACTIVO / CLONADO / ACTIVO), proyecto, usuario, servidor, fase del sincronizador, última sincronización y pendientes de subir |
| `mempfz sync` | Fuerza un ciclo inmediato de subida y descarga (para no esperar los 30 s) |
| `mempfz doctor [--fix]` | §7.1 |
| `mempfz admin user add/list/disable/enable` | `add` muestra una sola vez el bloque de invitación |
| `mempfz admin token rotate <u>` | Crea un token nuevo y revoca todos los anteriores |
| `mempfz admin grant/revoke <u> <project>` | Gestiona grants |
| `mempfz admin project members <project>` | Lista los miembros |
| `mempfz mcp`, `mempfz serve`, `mempfz hook …`, `mempfz cloud serve` | Internos: los usan los agentes, el servicio y el servidor |

Bloque de invitación (por un canal privado):
```
curl -fsSL https://mempfz.<dominio>/install.sh | sh
echo '<TOKEN>' | mempfz login --server https://mempfz.<dominio> --username <USERNAME> --token-stdin
# después, dentro de cada proyecto del equipo:  mempfz init
```

**Activación desde el agente:** `install` instala la skill `mempfz`, que enseña al agente que "inicia MemPFZ" significa ejecutar `mempfz init` en la raíz del proyecto. No existe una herramienta MCP para activar: la activación es siempre un comando explícito.

### 7.1 `mempfz doctor`

| ID | Chequeo | Nivel | `--fix` |
|---|---|---|---|
| DR1 | Daemon en `:7438`, sincronizador activo y sin `backoff` ni errores | FAIL | Reinicia el servicio |
| DR2 | Token presente y válido | FAIL | Indica `login` |
| DR3 | Activación cuya raíz ya no existe | WARN | La limpia |
| DR4 | Filas locales de proyectos no activados (detecta un fallo de la puerta) | FAIL | Informa con los IDs |
| DR5 | Posibles secretos en memorias recientes de proyectos activos | FAIL | Lista los IDs y cómo borrarlos |
| DR6 | `cloud.json` ≠ `0600` o token en una variable de entorno | WARN | `chmod 600` |
| DR7 | Otro proceso en el puerto `7438` | FAIL | Lo indica |
| DR8 | Mutaciones pendientes de subir con más de 10 min de antigüedad | WARN | Ejecuta `mempfz sync` y muestra el error |

---

## 8. Estructura del repositorio (`main`, generado)

```
mempfz/
├── cmd/mempfz/                     # binario único
├── internal/…                      # motor (incluye activation.go, privacy.go, sync de proyectos)
├── plugin/…                        # integraciones de los 14 agentes
├── tools/rebrand/                  # generador de marca (también vive en `patched`)
├── scripts/check-brand.sh
├── deploy/easypanel/README.md, deploy/compose/docker-compose.yml, deploy/sql/harden.sql
├── install/install.sh, install.ps1
├── test/e2e/acceptance.sh
├── LICENSE (MIT original), NOTICE, README.md, SPEC.md
└── .goreleaser.yaml                # binario mempfz, 6 plataformas, imagen ghcr.io/<org>/mempfz
```

---

## 9. Infraestructura en Easypanel

Requisitos: VPS con Easypanel (≥ 2 vCPU / 2 GB / 20 GB), subdominio `mempfz.<dominio>` y bucket S3-compatible.

### 9.1 Postgres
1. **Create Project** → `mempfz`.
2. **+ Service → Postgres**: nombre `postgres`, imagen `postgres:16`+, base `mempfz_cloud`, usuario administrador `pgadmin` (contraseña ≥ 32 caracteres, en el gestor de secretos).
3. Antes del primer arranque de la app, ejecutar `deploy/sql/harden.sql`:
   ```sql
   create role mempfz_app login password '<contraseña ≥32>' nosuperuser nocreatedb nocreaterole;
   alter database mempfz_cloud owner to mempfz_app;
   \c mempfz_cloud
   alter schema public owner to mempfz_app;
   revoke create on schema public from public;
   ```
4. Sin puerto público. Anotar el host interno de la pestaña de credenciales.
5. Backup diario al bucket, con retención de 14 días.

### 9.2 App `mempfz-cloud`
1. **+ Service → App** desde imagen `ghcr.io/<org>/mempfz:<versión>`. Nunca `:latest`. Si el registro es privado, configurar las credenciales en Easypanel.
2. Comando: el de la imagen (`mempfz cloud serve`).
3. Variables de §4.4, con `mempfz_app` en la URL desde el primer arranque.
4. **Domains**: `mempfz.<dominio>` → puerto `18080`, HTTPS.
5. Verificación: `curl -fsS https://mempfz.<dominio>/health` → `{"status":"ok","service":"mempfz-cloud"}`.

### 9.3 Primer admin
Desde la consola de la app:
```bash
mempfz cloud bootstrap admin --username nelson --email <email> --issue-token mempfz-nelson-bootstrap
```
El token se muestra una sola vez y va directo al gestor de secretos.

### 9.4 Endurecimiento
- Firewall: solo 22 (restringido por IP), 80 y 443.
- Comprobar `select current_user` = `mempfz_app`.
- `MEMPFZ_JWT_SECRET`: rotación anual.
- `MEMPFZ_CLOUD_TOKEN_PEPPER`: solo ante compromiso, porque invalida todos los tokens; después hay que reemitirlos.
- `install.sh` / `install.ps1` verifican el SHA-256 de la release antes de instalar.

---

## 10. Seguridad y privacidad

| # | Amenaza | Control |
|---|---|---|
| T1 | Memoria de un proyecto personal guardada o enviada | G1–G8; DR4 |
| T2 | Prompts o notas personales en la nube | §5.4 |
| T3 | Robo de token | `0600`, revocación inmediata, nunca en argv ni logs |
| T4 | Postgres expuesto | Sin puerto público, firewall, rol sin superusuario |
| T5 | Tráfico interceptado | Solo HTTPS |
| T6 | Secretos en memorias | `<private>…</private>` → `[REDACTED]`; DR5; runbook §12.5. v1.1: bloqueo antes de subir |
| T7 | Ex-miembro | `admin user disable` → 401 inmediato |
| T8 | Pérdida de datos | Backups diarios + ensayo trimestral |
| T9 | Supply chain | Checksums, imagen fijada, `govulncheck` en cada actualización de la base |

| Dato | ¿Se guarda en local? | ¿Sube a la nube? |
|---|---|---|
| Cualquier cosa en un proyecto INACTIVO o CLONADO | **No** | **No** |
| Memorias, sesiones y resúmenes de un proyecto ACTIVO | Sí | Sí |
| `scope: personal` en un proyecto ACTIVO | Sí | No |
| Prompts en un proyecto ACTIVO | Sí | No |
| `<private>…</private>` | Redactado | Redactado |

---

## 11. Pruebas

### 11.1 Unitarias
- **Tabla de verdad de la puerta**: {INACTIVO, CLONADO, ACTIVO, ACTIVO + `project` distinto} × {cada herramienta MCP, cada hook, cada escritura HTTP, aplicación de cambios descargados}.
- **G2 directo**: cada función de escritura del store con un proyecto no activado → error.
- **G2b**: lote descargado que mezcla un proyecto activado y otro no → se aplica solo el activado y el cursor avanza hasta el final.
- **Privacidad**: lote mixto → sin prompts ni `personal`, con borrados.
- **Sincronización**:
  - Lo aplicado con origen `remote` nunca aparece entre los pendientes de subir.
  - Aplicar dos veces el mismo `seq` no cambia nada.
  - La descarga inicial interrumpida y reanudada no duplica.
- **Config / estado / `cloud.json`**: validación, escritura atómica, permisos y nunca resetear en silencio.
- **Token**: nunca en argv, logs ni errores.
- **Golden files**: archivos de integración de los 14 agentes y unit/plist del servicio.

### 11.2 Suite heredada
Los tests originales, ya regenerados con la marca, tienen que seguir en verde. Si un test choca con la puerta, se adapta su fixture activando el proyecto; nunca se desactiva la puerta.

### 11.3 E2E de aceptación (`test/e2e/acceptance.sh`, en CI y antes del go-live)

| # | Escenario | Esperado |
|---|---|---|
| E1 | Admin: `init` en X; A guarda "decision: usar JWT" | En la nube con `project='x'` |
| E2 | Al día siguiente, B clona X y ejecuta `mempfz init` | B recibe el **100 %** de las memorias de X (conteo idéntico al servidor) y `mem_search "JWT"` la encuentra |
| E3 | A trabaja en el repo Y **sin** `.mempfz/`: sesión de agente completa, `mem_save`, prompts | **0 filas** de Y en la SQLite y en Postgres; el daemon no recibió ninguna petición de Y |
| E4 | B clona X y **no** ejecuta `init` | 0 filas nuevas de X en B y aviso único en la sesión |
| E5 | `admin user disable B`; B sincroniza | 401; estado `auth_required` |
| E6 | Un miembro ejecuta `init` en un proyecto nuevo | exit 5 |
| E7 | `<private>valor-de-prueba</private>` | `[REDACTED]` en local y en la nube |
| E8 | Clave AWS sintética en una memoria | DR5 = FAIL |
| E9 | Se borra la memoria de E8 en A | Desaparece en B |
| E10 | Restauración de un backup en un entorno aislado | `/health` OK y los datos esperados |
| E11 | `scope: personal` y prompts en X | No aparecen en Postgres |
| E12 | Otra herramienta de memoria instalada y en uso en la misma máquina | Sin interferencias |
| E13 | Desde X, `mem_save(project="y")` | `project_mismatch` |
| E14 | `leave` / `leave --purge` | 0 escrituras nuevas / 0 filas locales |
| E15 | A y B en línea: A guarda 50 memorias espaciadas | Latencia A→B: p50 ≤ 20 s, p95 ≤ 35 s |
| E16 | Tras E15, 10 min sin actividad | El número de mutaciones en el servidor no varía; solo hay consultas vacías (**sin bucles**) |
| E17 | A sin red: guarda 20 memorias; vuelve la red | Las 20 llegan a B; 0 duplicados |
| E18 | `scripts/check-brand.sh` sobre todos los artefactos | 0 apariciones de "proyecto-base" |

---

## 12. Runbooks

1. **Alta**:
   1. `admin user add maria`.
   2. `admin grant maria <proyecto>`.
   3. Enviar la invitación.
   4. María: `install`, `login` y luego `mempfz init` en cada proyecto.
2. **Baja**: `admin user disable maria`.
3. **Token comprometido**: `admin token rotate <u>`. Si lo comprometido es el pepper o el JWT secret: rotarlos y reemitir todos los tokens.
4. **Restauración (trimestral)**:
   1. Crear un entorno aislado con secretos distintos.
   2. Restaurar el último backup.
   3. Ejecutar E10.
   4. Anotar el resultado en `deploy/RESTORE-LOG.md`.
5. **Secreto filtrado**:
   1. Rotar primero el secreto real.
   2. Borrar la memoria con `mem_delete` (el borrado se propaga).
   3. Comprobar en Postgres que ya no está.
6. **Actualizar la base**:
   1. Rebase de `patched` sobre el nuevo tag.
   2. Regenerar `main`.
   3. CI completo, incluida la guarda de marca.
   4. Nueva imagen y nuevo binario.
   5. En Easypanel: anotar el tag actual, hacer backup, cambiar el tag y comprobar `/health`.

---

## 13. Plan de trabajo

Estimaciones en días-persona.

| ID | Tarea | Dep. | Est. | Aceptación |
|---|---|---|---|---|
| F-0 | Fork del tag base (ramas `upstream`/`patched`), CI con la suite original en verde; responder Q1–Q8 en `docs/spike-results.md` | — | 2 | Suite verde + respuestas con evidencia |
| F-1 | `tools/rebrand` + `check-brand.sh` (8 comprobaciones de §6.4) + assets P-F + P-V | F-0 | 4 | `main` generado compila, pasa la suite y `check-brand` = 0 (E18) |
| F-2 | **P-C `gate`** | F-0 | 4 | Tabla de verdad + E3, E4, E13, E14 |
| F-3 | **P-S `sync`** + P-D `privacy` | F-2 | 3 | E2, E11, E15, E16, E17 |
| F-4 | P-E: `init`, `leave`, `status`, `sync`, `login`, `logout`, `install` | F-2 | 3 | E1, E6 |
| F-5 | P-E: `doctor` + `admin` | F-4 | 2 | E5, E8 |
| F-6 | Imagen Docker + releases para 6 plataformas + `install.sh`/`install.ps1` | F-1 | 1.5 | Instalación limpia en macOS, Ubuntu y Windows |
| F-7 | E2E E1–E18 en CI | F-3..F-6 | 2 | Todo en verde |
| INF-1 | DNS + bucket | — | 0.25 | `dig` OK |
| INF-2 | Postgres + `harden.sql` + backups | INF-1 | 0.5 | Backup visible |
| INF-3 | App `mempfz-cloud` + HTTPS | INF-2, F-6 | 0.5 | `/health` por HTTPS |
| INF-4 | Endurecimiento + primer admin | INF-3 | 0.5 | Solo 22/80/443 |
| INF-5 | Ensayo de restauración | INF-2 | 0.5 | E10 |
| DOC-1 | README de usuario: instalar, `init`, qué se comparte, tiempos de sincronización, `<private>`, idioma | F-5 | 0.5 | Una persona nueva lo logra sola |
| DOC-2 | Runbook de Easypanel con capturas | INF-4 | 0.5 | Otra persona redespliega desde cero |

**Plazos:**
- Ruta crítica: F-0 → F-2 → F-3 → F-4 → F-5 → F-7 ≈ **16 días**.
- F-1, F-6 e INF van en paralelo.
- Con 2 personas: **~3,5 semanas hasta el piloto**.

### 13.1 Go-live
- **Piloto**: 3 personas, 1 proyecto, 5 días. Se miden la latencia real (O4) y la descarga inicial (O3), y se revisan DR4, DR5 y DR8 a diario.
- **Checklist**:
  - [ ] E1–E18 en verde.
  - [ ] `/health` monitorizado.
  - [ ] Backups verificados y una restauración ensayada.
  - [ ] Secretos en el gestor de secretos.
  - [ ] Solo 22/80/443 abiertos.
  - [ ] DOC-1 y DOC-2 publicados.
  - [ ] Al menos 2 admins.
- **Terminado**:
  - Una persona nueva instala MemPFZ y ejecuta `mempfz init` en un proyecto del equipo.
  - Recibe todo el histórico, y su agente responde con una decisión que otra persona tomó la semana anterior.
  - Lo que esa persona guarda le llega al resto en menos de un minuto.
  - En sus proyectos personales no queda ni una fila, y nada en lo instalado dice "proyecto-base".

---

## 14. Preguntas abiertas (las cierra `F-0`)

| ID | Pregunta | Si la respuesta es "no" |
|---|---|---|
| Q1 | ¿Los agentes prioritarios (Claude Code, Codex, OpenCode) lanzan el MCP con `cwd` = proyecto? | La puerta usa el directorio de la sesión vinculada por el hook; sin sesión, INACTIVO |
| Q2 | Inventario completo de caminos de escritura del store | Ampliar G2 |
| Q3 | ¿Funcionan las migraciones cloud con `mempfz_app` sin superusuario? | Conceder solo el permiso concreto que falte |
| Q4 | ¿Es `GET /sync/pull?project=<p>` de solo lectura y responde 200 con grant y sin datos? | Usar otra ruta de lectura |
| Q5 | ¿Comparten el MCP y el daemon la SQLite, con el daemon como único sincronizador? | Activar el sincronizador también en el proceso MCP (el lease evita duplicados) |
| Q6 | ¿La descarga de mutaciones del servidor ya viene filtrada por proyecto/grant o trae todos los proyectos con grant? | En ambos casos aplica G2b; si viene filtrada por proyecto, la descarga inicial usa ese filtro directamente |
| Q7 | Política exacta ante ediciones simultáneas de la misma memoria | Documentar el comportamiento real en §5.5.6 y DOC-1 |
| Q8 | Tiempo real de la descarga inicial con 1.000 / 10.000 memorias | Si supera 60 s: descarga por páginas en segundo plano, con el proyecto ya utilizable |

---

## Anexo A — Supabase como Postgres
- Conexión directa o session pooler (5432, `sslmode=require`); no usar el transaction pooler (6543).
- Tras el primer arranque, activar RLS y `revoke all … from anon, authenticated` en todas las tablas de `public`.
- Comprobar con `curl` usando la anon key que no se pueden leer, y pasar los advisors de seguridad.

## Anexo B — v2
- Login con GitHub: un endpoint emite el managed token y el admin token nunca sale del servidor.
- Autoservicio para crear proyectos.
- Push en tiempo real (SSE) para bajar la latencia por debajo de 1 s si el piloto lo pide.
