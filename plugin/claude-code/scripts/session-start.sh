#!/usr/bin/env bash
# MemPFZ — SessionStart hook for Claude Code
#
# 1. Ensures the mempfz server is running
# 2. Creates a session in mempfz
# 3. Auto-imports git-synced chunks if .mempfz/manifest.json exists
# 4. Injects Memory Protocol instructions + memory context

IMPORT_TIMEOUT_SECS=8
LOCK_TTL_SECS=$((IMPORT_TIMEOUT_SECS + 4))
LOCK_METADATA_STALE_SECS=$((LOCK_TTL_SECS * 5))

# Load shared helpers
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "${SCRIPT_DIR}/_helpers.sh"

# Read hook input from stdin
INPUT=$(cat)
SESSION_ID=$(echo "$INPUT" | jq -r '.session_id // empty')
CWD=$(echo "$INPUT" | jq -r '.cwd // empty')
MEMPFZ_GATE_STATE=$(mempfz hook-state "${CWD:-$PWD}" 2>/dev/null || printf 'INACTIVE')
if [ "$MEMPFZ_GATE_STATE" != "ACTIVE" ]; then
  exit 0
fi

# An explicit URL is an external-server opt-in. Only the default local endpoint
# is owned by this data directory, so reachability alone is never sufficient.
if [ "${MEMPFZ_MANAGED_LOCAL:-0}" = 1 ]; then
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
  MEMPFZ_CLOUD_AUTOSYNC=1 mempfz serve > /dev/null 2>> "$MEMPFZ_SERVE_ERR_LOG" &
  sleep 0.5
fi
if ! mempfz_health_matches_instance "$MEMPFZ_INSTANCE_ID"; then
  printf '%s\n' "warning: MemPFZ server ownership mismatch; use MEMPFZ_URL, MEMPFZ_PORT, or MEMPFZ_SOCKET to isolate it." >&2
  exit 0
fi
fi


# Create session. Claude keeps the session ID on --resume, so resume=true lets
# the server register a live continuation when the original session already ended.
mempfz_claude_lifecycle_context "$SESSION_ID" "$CWD" "$INPUT"
PROJECT="$CLAUDE_LIFECYCLE_PROJECT"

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

# Fetch memory context.
#
# compact=1 renders observation bullets as `- [type] **title**` instead of
# appending 300 chars of body: no row disappears, only the inline preview,
# and the body is one mem_get_observation away when the agent actually wants
# it. pinned=20 puts a ceiling on the one section that never had one.
# max_bytes=16384 caps the final injected context without changing its defaults.
CONTEXT=""
if [ -n "$PROJECT" ]; then
  ENCODED_PROJECT=$(printf '%s' "$PROJECT" | jq -sRr @uri)
  CONTEXT=$(mempfz_curl -sf "${MEMPFZ_URL}/context?project=${ENCODED_PROJECT}&compact=1&pinned=20&max_bytes=16384" --max-time 3 | jq -r '.context // empty' 2>/dev/null)
fi

if [ "${MEMPFZ_PROFILE:-}" = core ]; then
  mempfz_print_core_context startup "$CONTEXT"
  exit 0
fi
# Resolve protocol verbosity mode for this slug. All slim/full branching
# (including the mempfz-version floor check) lives in Go — see `mempfz
# protocol-mode`. A missing/old mempfz binary or an unrecognized subcommand
# never yields "slim" here, so this always defaults safely to full. $mode is
# NEVER echoed/logged to this hook's own stdout.
mode=$(mempfz protocol-mode claude-code 2>/dev/null)
if [ "$mode" != "slim" ]; then
  mode="full"
fi

# Inject Memory Protocol + context — stdout goes to Claude as additionalContext
if [ "$mode" != "slim" ]; then
  mempfz_print_memory_protocol
fi

# Inject memory context if available
if [ -n "$CONTEXT" ]; then
  printf "\n%s\n" "$CONTEXT"
fi

exit 0
