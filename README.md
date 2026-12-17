# MemPFZ

**MemPFZ** es memoria compartida por proyecto para agentes de IA (Claude Code, Codex, OpenCode, Gemini CLI, Cursor…). Lo que el agente de una persona aprende en un proyecto (decisiones, bugs, convenciones) lo encuentran los agentes del resto del equipo en ese mismo proyecto.

MemPFZ se instala una vez por máquina, pero está **inerte**: solo trabaja en un proyecto después de ejecutar `mempfz init` en él. Sin activar, no guarda memoria local, no captura prompts, no arranca procesos y no envía nada a la nube.

## Inicio rápido

```bash
# 1. Instalar
curl -fsSL https://mempfz.<dominio>/install.sh | sh

# 2. Iniciar sesión (tu administrador te envía la invitación con el token)
echo '<TOKEN>' | mempfz login --server https://mempfz.<dominio> --username <usuario> --token-stdin

# 3. Activar cada proyecto del equipo (desde su raíz)
cd ~/code/mi-proyecto
mempfz init
```

En Windows: `irm https://mempfz.<dominio>/install.ps1 | iex`. Ambos instaladores verifican el SHA-256 de la release antes de instalar.

Al ejecutar `mempfz init` descargas **todo el histórico** del proyecto. Desde ese momento, lo que cualquiera guarda llega a los demás.

## Regla de activación

| Estado | Cuándo | Qué hace MemPFZ |
|---|---|---|
| Inactivo | No existe `.mempfz/` | Nada |
| Clonado | El repo trae `.mempfz/` pero tú no lo activaste | Nada; te avisa una vez por sesión |
| Activo | Ejecutaste `mempfz init` | Captura, guarda y sincroniza |

Un administrador crea el proyecto con `mempfz init --project <nombre> --members u1,u2` (o `--all-members`) y commitea la carpeta `.mempfz/`. El resto del equipo solo ejecuta `mempfz init` tras clonar.

## Qué se comparte y qué no

| Dato | Se guarda en local | Sube a la nube |
|---|---|---|
| Cualquier cosa en un proyecto inactivo o clonado | No | No |
| Memorias, sesiones y resúmenes de un proyecto activo | Sí | Sí |
| Memorias con `scope: personal` | Sí | No |
| Prompts | Sí | No |
| Texto dentro de `<private>…</private>` | Redactado (`[REDACTED]`) | Redactado |

Nunca guardes secretos en memorias. Si ocurre, rota el secreto real y pide borrar la memoria.

## Cuándo llega la memoria de tus compañeros

| Paso | Tiempo |
|---|---|
| Se guarda en tu máquina | Inmediato |
| Subida al servidor (agrupa ráfagas) | ~0,5 s + red |
| Consulta de cambios ajenos | Cada 30 s |
| **Total de A a B** | **~1 s en el mejor caso, ~15 s de media, ≤ 35 s en el peor** |

- Sin conexión sigues trabajando: lo pendiente sube solo al volver la red.
- Para no esperar: `mempfz sync`.
- Tu agente ve lo nuevo al iniciar una sesión y cuando busca (`mem_search`, `mem_context`). No se interrumpe una conversación abierta para avisar.
- Si dos personas editan la misma memoria a la vez, gana la última según el orden del servidor; la anterior queda en el historial de revisiones.
- Intervalo configurable con `MEMPFZ_SYNC_POLL_SECONDS` (por defecto 30, mínimo 10).

## Idioma

Las memorias de equipo se escriben en el idioma definido en `language` de `.mempfz/config.json`. El buscador de texto no encuentra resultados entre idiomas distintos, así que todo el equipo debe escribir en el mismo.

## Comandos

Todos aceptan `--json` y `--verbose`.

| Comando | Qué hace |
|---|---|
| `mempfz install [--agents …] [--no-service]` | Integra MemPFZ en tus agentes e instala el servicio. Idempotente; todo queda inerte |
| `mempfz login --server <url> --username <u> [--token-stdin]` | Guarda la sesión en `~/.mempfz/cloud.json` (0600) |
| `mempfz logout` | Borra el token |
| `mempfz init [--project <n>] [--members u1,u2 \| --all-members]` | Activa el proyecto y descarga el histórico |
| `mempfz status [--all]` | Estado, proyecto, usuario, servidor y pendientes de subir |
| `mempfz sync` | Fuerza un ciclo inmediato de subida y descarga |
| `mempfz doctor [--fix]` | Diagnóstico y reparación (ver abajo) |
| `mempfz leave [--purge] [--yes]` | Desactiva el proyecto; `--purge` borra además la memoria local (no toca la nube) |

Códigos de salida: 0 OK · 1 inesperado · 2 uso incorrecto · 3 no es un proyecto MemPFZ · 4 sin sesión · 5 sin permiso · 6 versión incorrecta · 7 servidor inaccesible · 8 conflicto de configuración.

### Doctor

`mempfz doctor` comprueba el daemon y el sincronizador, el token, activaciones huérfanas, filas locales de proyectos no activados, posibles secretos en memorias recientes, permisos de `cloud.json`, el puerto `7438` y mutaciones pendientes de subir. `--fix` repara lo que puede.

### Administración

| Comando | Qué hace |
|---|---|
| `mempfz admin user add\|list\|disable\|enable` | Gestiona personas; `add` muestra la invitación una sola vez |
| `mempfz admin token rotate <usuario>` | Emite un token nuevo y revoca los anteriores |
| `mempfz admin grant\|revoke <usuario> <proyecto>` | Gestiona el acceso a proyectos |
| `mempfz admin project members <proyecto>` | Lista los miembros |

Dar de baja a alguien (`admin user disable`) le quita el acceso en su siguiente petición.

## Privacidad y seguridad

- El token vive en `~/.mempfz/cloud.json` con permisos `0600` y nunca aparece en argv, logs ni salida.
- Solo HTTPS, tokens individuales revocables y acceso por proyecto (deny-by-default).
- Los datos locales están en `~/.mempfz`; el puerto local es `7438`.

## Para equipos y administradores

Despliegue del servidor: [`deploy/easypanel/README.md`](deploy/easypanel/README.md) (Easypanel) o [`deploy/compose/docker-compose.yml`](deploy/compose/docker-compose.yml). Invitación para nuevas personas:

```bash
curl -fsSL https://mempfz.<dominio>/install.sh | sh
echo '<TOKEN>' | mempfz login --server https://mempfz.<dominio> --username <USUARIO> --token-stdin
# después, dentro de cada proyecto del equipo:  mempfz init
```

## Licencia

MIT. Ver [`LICENSE`](LICENSE) y [`NOTICE`](NOTICE).
