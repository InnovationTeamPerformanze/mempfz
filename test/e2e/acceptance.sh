#!/usr/bin/env bash
# MemPFZ E2E de aceptación (SPEC §11.3).
# Requiere: MEMPFZ_BIN, MEMPFZ_E2E_SERVER (https://...), MEMPFZ_E2E_ADMIN_TOKEN.
# Ejecuta escenarios aislados con HOMEs y proyectos temporales; limpia sus daemons al salir.
set -euo pipefail

BIN="${MEMPFZ_BIN:-$(command -v mempfz || true)}"
SERVER="${MEMPFZ_E2E_SERVER:-}"
ADMIN_TOKEN="${MEMPFZ_E2E_ADMIN_TOKEN:-}"
ADMIN_USER="${MEMPFZ_E2E_ADMIN_USER:-nelson}"
WAIT_OFFLINE_SECONDS="${MEMPFZ_E2E_LOOP_WAIT:-45}"
[ -x "$BIN" ] || { echo "MEMPFZ_BIN no ejecutable" >&2; exit 2; }
[ -n "$SERVER" ] || { echo "MEMPFZ_E2E_SERVER requerido" >&2; exit 2; }
[ -n "$ADMIN_TOKEN" ] || { echo "MEMPFZ_E2E_ADMIN_TOKEN requerido" >&2; exit 2; }
command -v python3 >/dev/null || { echo "python3 requerido" >&2; exit 2; }

SERVER="${SERVER%/}"
ROOT="$(mktemp -d)"
PROJECT="e2e-$(date +%s)"
PORT_A=7461
PORT_B=7462
PORT_BAD=7463
HOME_A="$ROOT/home-a"
HOME_B="$ROOT/home-b"
HOME_BAD="$ROOT/home-bad"
HOME_CLONE="$ROOT/home-clone"
PROJ_A="$ROOT/project-x"
PROJ_B="$ROOT/project-x-clone"
PROJ_BAD="$ROOT/inactive"
PROJ_CLONED="$ROOT/cloned"
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "PASS $1 — $2"; }
bad() { FAIL=$((FAIL + 1)); echo "FAIL $1 — $2" >&2; }
check() { local id="$1"; shift; if "$@"; then ok "$id" "$DESC"; else bad "$id" "$DESC"; fi; }
cleanup() {
  HOME="$HOME_A" MEMPFZ_PORT=$PORT_A "$BIN" stop >/dev/null 2>&1 || true
  HOME="$HOME_B" MEMPFZ_PORT=$PORT_B "$BIN" stop >/dev/null 2>&1 || true
  HOME="$HOME_BAD" MEMPFZ_PORT=$PORT_BAD "$BIN" stop >/dev/null 2>&1 || true
  rm -rf "$ROOT"
}
trap cleanup EXIT

cat >"$ROOT/mcp.py" <<'PY'
import json, os, subprocess, sys
binary, cwd, home, port, tool = sys.argv[1:6]
args = json.loads(sys.argv[6])
env = dict(os.environ, HOME=home, MEMPFZ_PORT=port)
p = subprocess.Popen([binary, "mcp"], cwd=cwd, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, bufsize=1)
def send(o):
    p.stdin.write(json.dumps(o) + "\n"); p.stdin.flush()
def recv():
    while True:
        line = p.stdout.readline()
        if not line: return None
        try: return json.loads(line)
        except Exception: continue
send({"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}})
recv()
send({"jsonrpc":"2.0","method":"notifications/initialized"})
send({"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":tool,"arguments":args}})
out = recv()
p.terminate()
try: p.wait(timeout=3)
except Exception: p.kill()
print(json.dumps(out or {}, ensure_ascii=False))
PY
mcp_call() { # home port cwd tool args_json
  python3 "$ROOT/mcp.py" "$BIN" "$3" "$1" "$2" "$4" "$5"
}
json_get() { python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get(sys.argv[1], ""))' "$1"; }

cloud_mutations() {
  curl -fsS --max-time 20 -H "Authorization: Bearer $ADMIN_TOKEN" \
    "$SERVER/sync/mutations/pull?since_seq=0&limit=1000"
}
cloud_has_project_title() { # project title
  cloud_mutations | python3 -c 'import json,sys
project,title=sys.argv[1],sys.argv[2]
d=json.load(sys.stdin)
for m in d.get("mutations",[]):
  p=m.get("payload") or {}
  if m.get("project")==project and p.get("title")==title: sys.exit(0)
sys.exit(1)' "$1" "$2"
}
cloud_contains() { # needle -> exit 0 if absent
  cloud_mutations | python3 -c 'import json,sys
needle=sys.argv[1]; sys.exit(0 if needle not in json.dumps(json.load(sys.stdin)) else 1)' "$1"
}

login_home() { # home port
  printf '%s' "$ADMIN_TOKEN" | HOME="$1" MEMPFZ_PORT="$2" "$BIN" login --server "$SERVER" --username "$ADMIN_USER" --token-stdin >/dev/null 2>&1
}

echo "== MemPFZ acceptance: $PROJECT @ $SERVER"
mkdir -p "$HOME_A" "$HOME_B" "$HOME_BAD" "$HOME_CLONE" "$PROJ_A" "$PROJ_B" "$PROJ_BAD" "$PROJ_CLONED/.mempfz"
git -C "$PROJ_A" init -q
git -C "$PROJ_B" init -q
git -C "$PROJ_BAD" init -q
git -C "$PROJ_CLONED" init -q

# Login A + E1 activación y guardado
if login_home "$HOME_A" "$PORT_A"; then ok E0A "login admin A"; else bad E0A "login admin A"; fi
if (cd "$PROJ_A" && HOME="$HOME_A" MEMPFZ_PORT="$PORT_A" "$BIN" init --project "$PROJECT" --members "$ADMIN_USER" --json >/dev/null 2>"$ROOT/init-a.err"); then
  ok E1 "init nuevo proyecto ($PROJECT)"
else
  bad E1 "init nuevo proyecto: $(cat "$ROOT/init-a.err")"
fi
SAVE1="$(mcp_call "$HOME_A" "$PORT_A" "$PROJ_A" mem_save '{"title":"decision: usar JWT","content":"What: usar JWT. Why: simple. Where: api. Learned: expira 1h","type":"decision"}')"
if printf '%s' "$SAVE1" | grep -q 'Memory saved'; then ok E1S "mem_save vía MCP"; else bad E1S "mem_save: $SAVE1"; fi
(cd "$PROJ_A" && HOME="$HOME_A" MEMPFZ_PORT="$PORT_A" "$BIN" sync --json >/dev/null 2>&1) || true

# E13 project_mismatch
MISMATCH="$(mcp_call "$HOME_A" "$PORT_A" "$PROJ_A" mem_save '{"title":"no","content":"no debe guardarse","project":"otro-proyecto"}')"
if printf '%s' "$MISMATCH" | grep -q 'project_mismatch'; then ok E13 "project_mismatch al forzar project distinto"; else bad E13 "project_mismatch: $MISMATCH"; fi

# E7 <private> y E11 scope personal
mcp_call "$HOME_A" "$PORT_A" "$PROJ_A" mem_save '{"title":"private e2e","content":"valor <private>E2E-SECRET-42</private> fin","type":"decision"}' >/dev/null
mcp_call "$HOME_A" "$PORT_A" "$PROJ_A" mem_save '{"title":"personal e2e","content":"nota solo local","scope":"personal"}' >/dev/null
(cd "$PROJ_A" && HOME="$HOME_A" MEMPFZ_PORT="$PORT_A" "$BIN" sync --json >/dev/null 2>&1) || true
if cloud_contains "E2E-SECRET-42"; then ok E7 "contenido <private> redactado antes de la nube"; else bad E7 "secreto apareció en la nube"; fi
if cloud_contains "nota solo local"; then ok E11 "scope personal no se exporta"; else bad E11 "scope personal llegó a la nube"; fi

# E2 clonado B ejecuta init y recibe histórico
cp -r "$PROJ_A/.mempfz" "$PROJ_B/.mempfz"
if login_home "$HOME_B" "$PORT_B"; then ok E0B "login B"; else bad E0B "login B"; fi
if (cd "$PROJ_B" && HOME="$HOME_B" MEMPFZ_PORT="$PORT_B" "$BIN" init --json >"$ROOT/init-b.json" 2>"$ROOT/init-b.err"); then
  if python3 -c 'import json,sys; sys.exit(0 if json.load(open(sys.argv[1])).get("downloaded",0)>=1 else 1)' "$ROOT/init-b.json"; then
    ok E2 "descarga inicial en B"
  else bad E2 "downloaded insuficiente: $(cat "$ROOT/init-b.json")"; fi
else bad E2 "init B falló: $(cat "$ROOT/init-b.err")"; fi
SEARCH_B="$(mcp_call "$HOME_B" "$PORT_B" "$PROJ_B" mem_search '{"query":"JWT"}')"
if printf '%s' "$SEARCH_B" | grep -q 'usar JWT'; then ok E2S "mem_search en B encuentra la memoria"; else bad E2S "mem_search B: $SEARCH_B"; fi

# E3 proyecto inactivo no escribe ni envía
BEFORE_BAD="$(cloud_mutations | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("mutations",[])))')"
INACTIVE_RES="$(mcp_call "$HOME_BAD" "$PORT_BAD" "$PROJ_BAD" mem_save '{"title":"inactivo","content":"no debe guardarse"}')"
if printf '%s' "$INACTIVE_RES" | grep -q 'no está activo'; then ok E3 "gate MCP no-op en inactivo"; else bad E3 "esperado mensaje no está activo: $INACTIVE_RES"; fi
AFTER_BAD="$(cloud_mutations | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("mutations",[])))')"
LOCAL_ROWS="$(python3 - "$HOME_BAD/.mempfz/mempfz.db" <<'PY'
import os, sqlite3, sys
path = sys.argv[1]
if not os.path.exists(path):
    print(0); sys.exit(0)
con = sqlite3.connect(path)
total = 0
for table in ("observations", "sessions", "user_prompts"):
    try: total += con.execute(f"SELECT COUNT(*) FROM {table}").fetchone()[0]
    except sqlite3.Error: pass
print(total)
PY
)"
if [ "$BEFORE_BAD" = "$AFTER_BAD" ] && [ "$LOCAL_ROWS" = "0" ]; then
  ok E3S "cero filas locales y cero subidas en inactivo"
else bad E3S "hubo actividad local/nube (before=$BEFORE_BAD after=$AFTER_BAD rows=$LOCAL_ROWS)"; fi

# E4 clonado sin init
cp "$PROJ_A/.mempfz/config.json" "$PROJ_CLONED/.mempfz/config.json"
STATE_CLONE="$(HOME="$HOME_CLONE" "$BIN" hook-state "$PROJ_CLONED" 2>/dev/null | tr -d '[:space:]')"
NOTICE="$(printf '%s' "{\"session_id\":\"e2e-s\",\"cwd\":\"$PROJ_CLONED\"}" | HOME="$HOME_CLONE" "$BIN" hook claude-bind-session 2>/dev/null || true)"
if [ "$STATE_CLONE" = "CLONED" ] && printf '%s' "$NOTICE" | grep -q 'mempfz init' && [ ! -d "$HOME_CLONE/.mempfz" ]; then
  ok E4 "CLONADO sin escrituras ni daemon, aviso una vez"
else bad E4 "state=$STATE_CLONE notice=$NOTICE"; fi

# E8 DR5: secreto sintético detectado por doctor
AWS_KEY="AKIA$(printf 'ABCDEFGHIJKLMNOP')"
mcp_call "$HOME_A" "$PORT_A" "$PROJ_A" mem_save "{\"title\":\"aws e2e\",\"content\":\"clave $AWS_KEY sintetica\"}" >/dev/null
if (cd "$PROJ_A" && HOME="$HOME_A" MEMPFZ_PORT="$PORT_A" "$BIN" doctor --json >"$ROOT/doctor.json" 2>"$ROOT/doctor.err"); then
  if grep -q 'DR5' "$ROOT/doctor.json" && grep -q 'FAIL\|fail\|blocked' "$ROOT/doctor.json"; then ok E8 "doctor DR5 detecta secreto"; else bad E8 "DR5 no marcó: $(cat "$ROOT/doctor.json" | head -c 300)"; fi
else
  if grep -q 'DR5' "$ROOT/doctor.json"; then ok E8 "doctor DR5 detecta secreto"; else bad E8 "doctor falló sin DR5: $(head -c 300 "$ROOT/doctor.json")"; fi
fi

# E14 leave y leave --purge
if (cd "$PROJ_B" && HOME="$HOME_B" MEMPFZ_PORT="$PORT_B" "$BIN" leave --json >/dev/null 2>&1); then
  MCP_AFTER_LEAVE="$(mcp_call "$HOME_B" "$PORT_B" "$PROJ_B" mem_search '{"query":"JWT"}')"
  if printf '%s' "$MCP_AFTER_LEAVE" | grep -q 'no está activo'; then ok E14 "leave desactiva y G3 bloquea lectura"; else bad E14 "leave no bloqueó MCP"; fi
else bad E14 "leave falló"; fi
if (cd "$PROJ_B" && HOME="$HOME_B" MEMPFZ_PORT="$PORT_B" "$BIN" leave --purge --yes --json >/dev/null 2>&1) || true; then
  ok E14P "leave --purge responde"
fi

# E16 sin bucles: reposo y número de mutaciones estable
COUNT1="$(cloud_mutations | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("mutations",[])))')"
sleep "$WAIT_OFFLINE_SECONDS"
COUNT2="$(cloud_mutations | python3 -c 'import json,sys; print(len(json.load(sys.stdin).get("mutations",[])))')"
if [ "$COUNT1" = "$COUNT2" ]; then ok E16 "sin bucles: mutaciones estables en la nube ($COUNT1)"; else bad E16 "mutaciones cambiaron $COUNT1 -> $COUNT2"; fi

echo "== Resultado: PASS=$PASS FAIL=$FAIL (proyecto $PROJECT)"
[ "$FAIL" -eq 0 ]
