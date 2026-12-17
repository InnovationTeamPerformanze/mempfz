#!/usr/bin/env bash
# MemPFZ — SessionStart hook for Codex
#
# 1. Ensures the mempfz server is running
# 2. Creates a session in mempfz
# 3. Auto-imports git-synced chunks if .mempfz/manifest.json exists
# 4. Injects Memory Protocol instructions + memory context

MEMPFZ_PORT="${MEMPFZ_PORT:-7438}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_URL:-}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_EXTERNAL_URL#"${MEMPFZ_EXTERNAL_URL%%[![:space:]]*}"}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_EXTERNAL_URL%"${MEMPFZ_EXTERNAL_URL##*[![:space:]]}"}"
MEMPFZ_NATIVE_URL="$MEMPFZ_EXTERNAL_URL"
if [ -n "$MEMPFZ_EXTERNAL_URL" ]; then
  MEMPFZ_URL="$MEMPFZ_EXTERNAL_URL"
  MEMPFZ_MANAGED_LOCAL=0
else
  MEMPFZ_URL="http://127.0.0.1:${MEMPFZ_PORT}"
  MEMPFZ_MANAGED_LOCAL=1
fi
IMPORT_TIMEOUT_SECS=8
LOCK_TTL_SECS=$((IMPORT_TIMEOUT_SECS + 4))
LOCK_METADATA_STALE_SECS=$((LOCK_TTL_SECS * 5))

# Load shared helpers
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "${SCRIPT_DIR}/_helpers.sh"

# Read hook input from stdin
INPUT=$(cat)
CWD=$(echo "$INPUT" | jq -r '.cwd // empty')
MEMPFZ_GATE_STATE=$(mempfz hook-state "${CWD:-$PWD}" 2>/dev/null || printf 'INACTIVE')
if [ "$MEMPFZ_GATE_STATE" != "ACTIVE" ]; then
  if [ "$MEMPFZ_GATE_STATE" = "CLONED" ]; then
    printf '%s\n' 'Este proyecto usa MemPFZ. Ejecuta `mempfz init` para activarlo.'
  fi
  exit 0
fi

# Explicit MEMPFZ_URL intentionally delegates ownership to an external server.
if [ "$MEMPFZ_MANAGED_LOCAL" = 1 ]; then
  MEMPFZ_INSTANCE_ID=$(mempfz instance-id 2>/dev/null) || {
    printf '%s\n' "warning: MemPFZ could not resolve its local server identity." >&2
    exit 0
  }
if ! mempfz_health_matches_instance "$MEMPFZ_INSTANCE_ID"; then
  MEMPFZ_SERVE_DATA_DIR="${MEMPFZ_DATA_DIR:-$HOME/.mempfz}"
  if mkdir -p "$MEMPFZ_SERVE_DATA_DIR" 2>/dev/null && : >> "$MEMPFZ_SERVE_DATA_DIR/serve.err.log" 2>/dev/null; then
    MEMPFZ_SERVE_ERR_LOG="$MEMPFZ_SERVE_DATA_DIR/serve.err.log"
  else
    MEMPFZ_SERVE_ERR_LOG="${TMPDIR:-/tmp}/mempfz-serve.err.log"
  fi
  if [ "${OS:-}" = "Windows_NT" ]; then
    MEMPFZ_CLOUD_AUTOSYNC=1 mempfz serve-background "$MEMPFZ_SERVE_ERR_LOG" || true
  else
    MEMPFZ_CLOUD_AUTOSYNC=1 mempfz serve > /dev/null 2>> "$MEMPFZ_SERVE_ERR_LOG" &
  fi
  sleep 0.5
fi
if ! mempfz_health_matches_instance "$MEMPFZ_INSTANCE_ID"; then
  printf '%s\n' "warning: MemPFZ server ownership mismatch; use MEMPFZ_URL, MEMPFZ_PORT, or MEMPFZ_SOCKET to isolate it." >&2
  exit 0
fi
fi

PROJECT=$(resolve_project "$CWD") || PROJECT=""

# Register and retain only the server-confirmed runtime identity.
SESSION_HANDOFF=$(mempfz_session_handoff "$INPUT" "$PROJECT" "$CWD" codex-register) && SESSION_REGISTERED=1 || SESSION_REGISTERED=0

# Auto-import git-synced chunks
if [ -f "${CWD}/.mempfz/manifest.json" ]; then
  (
    cd "$CWD" 2>/dev/null || exit 0
    IMPORT_LOCK="/tmp/mempfz-sync-import-$(printf '%s' "$CWD" | cksum | cut -d ' ' -f 1).lock"
    write_import_lock_info() {
      LOCK_INFO_TMP="$IMPORT_LOCK/info.$$"
      printf '%s %s\n' "$LOCK_PID" "$LOCK_NOW" > "$LOCK_INFO_TMP" 2>/dev/null \
        && mv "$LOCK_INFO_TMP" "$IMPORT_LOCK/info" 2>/dev/null
    }
    lock_path_age_secs() {
      LOCK_PATH=$1
      LOCK_MTIME=""
      if LOCK_MTIME=$(stat -f %m "$LOCK_PATH" 2>/dev/null); then
        :
      elif LOCK_MTIME=$(stat -c %Y "$LOCK_PATH" 2>/dev/null); then
        :
      else
        return 1
      fi
      case "$LOCK_MTIME" in
        ''|*[!0-9]*) return 1 ;;
      esac
      printf '%s\n' $(( LOCK_NOW - LOCK_MTIME ))
    }
    lock_metadata_is_stale() {
      LOCK_METADATA_PATH=$1
      LOCK_METADATA_AGE=$(lock_path_age_secs "$LOCK_METADATA_PATH") || return 1
      [ "$LOCK_METADATA_AGE" -gt "$LOCK_METADATA_STALE_SECS" ]
    }
    acquire_import_lock() {
      LOCK_PID="${BASHPID:-$$}"
      LOCK_NOW=$(date +%s)
      if mkdir "$IMPORT_LOCK" 2>/dev/null; then
        write_import_lock_info || true
        return 0
      fi

      LOCK_INFO=""
      if [ -f "$IMPORT_LOCK/info" ]; then
        LOCK_INFO=$(cat "$IMPORT_LOCK/info" 2>/dev/null || true)
      fi
      read -r OLD_PID OLD_EPOCH LOCK_INFO_EXTRA <<< "$LOCK_INFO"
      STALE_LOCK=0
      if [ -z "$LOCK_INFO" ] || [ -z "$OLD_PID" ] || [ -z "$OLD_EPOCH" ] || [ -n "$LOCK_INFO_EXTRA" ]; then
        lock_metadata_is_stale "$IMPORT_LOCK" || return 1
        STALE_LOCK=1
      elif [[ "$OLD_PID" == *[!0-9]* ]] || [[ "$OLD_EPOCH" == *[!0-9]* ]]; then
        lock_metadata_is_stale "$IMPORT_LOCK/info" || return 1
        STALE_LOCK=1
      elif kill -0 "$OLD_PID" 2>/dev/null; then
        return 1
      elif [ $(( LOCK_NOW - OLD_EPOCH )) -gt "$LOCK_TTL_SECS" ]; then
        STALE_LOCK=1
      fi

      if [ "$STALE_LOCK" -ne 1 ]; then
        return 1
      fi
      rm -f "$IMPORT_LOCK/info" 2>/dev/null || true
      rmdir "$IMPORT_LOCK" 2>/dev/null || return 1
      if mkdir "$IMPORT_LOCK" 2>/dev/null; then
        write_import_lock_info || true
        return 0
      fi
      return 1
    }
    if ! acquire_import_lock; then
      exit 0
    fi
    trap 'rm -f "$IMPORT_LOCK/info" 2>/dev/null || true; rmdir "$IMPORT_LOCK" 2>/dev/null || true' EXIT
    if command -v timeout >/dev/null 2>&1; then
      timeout "${IMPORT_TIMEOUT_SECS}s" mempfz sync --import >/dev/null 2>&1 || true
    else
      mempfz sync --import >/dev/null 2>&1 &
      IMPORT_PID=$!
      (sleep "$IMPORT_TIMEOUT_SECS"; kill "$IMPORT_PID" 2>/dev/null || true) &
      WAITER_PID=$!
      wait "$IMPORT_PID" 2>/dev/null || true
      kill "$WAITER_PID" 2>/dev/null || true
    fi
  ) >/dev/null 2>&1 &
fi

# Fetch memory context
CONTEXT=""
if [ -n "$PROJECT" ]; then
  ENCODED_PROJECT=$(printf '%s' "$PROJECT" | jq -sRr @uri)
  CONTEXT=$(curl -sf "${MEMPFZ_URL}/context?project=${ENCODED_PROJECT}" --max-time 3 2>/dev/null | jq -r '.context // empty')
fi

# Inject Memory Protocol + context — stdout is returned to Codex as additionalContext
printf '%s\n' "$SESSION_HANDOFF"
if [ "${MEMPFZ_PROFILE:-}" = core ] && [ "$SESSION_REGISTERED" = 1 ]; then
  mempfz_print_core_context startup "$CONTEXT"
  exit 0
fi
if [ "$SESSION_REGISTERED" = 1 ]; then
  mempfz_print_memory_protocol
fi

# Inject memory context if available
if [ -n "$CONTEXT" ]; then
  printf "\n%s\n" "$CONTEXT"
fi

exit 0
