#!/usr/bin/env bash
# MemPFZ — Post-compaction hook for Codex
#
# When compaction happens, inject Memory Protocol + context and instruct
# the agent to persist the compacted summary via mem_session_summary.

MEMPFZ_PORT="${MEMPFZ_PORT:-7438}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_URL:-}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_EXTERNAL_URL#"${MEMPFZ_EXTERNAL_URL%%[![:space:]]*}"}"
MEMPFZ_EXTERNAL_URL="${MEMPFZ_EXTERNAL_URL%"${MEMPFZ_EXTERNAL_URL##*[![:space:]]}"}"
MEMPFZ_NATIVE_URL="$MEMPFZ_EXTERNAL_URL"
MEMPFZ_URL="${MEMPFZ_EXTERNAL_URL:-http://127.0.0.1:${MEMPFZ_PORT}}"

# Load shared helpers
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "${SCRIPT_DIR}/_helpers.sh"

# Read hook input from stdin
INPUT=$(cat)
CWD=$(echo "$INPUT" | jq -r '.cwd // empty')
MEMPFZ_GATE_STATE=$(mempfz hook-state "${CWD:-$PWD}" 2>/dev/null || printf 'INACTIVE')
if [ "$MEMPFZ_GATE_STATE" != "ACTIVE" ]; then
  exit 0
fi
# Negotiate local compaction with the same process that resolves the session.
# An older CLI rejects the option with usage before contacting the daemon.
LEGACY=1
NATIVE_COMPLETED=0
if [ -z "$MEMPFZ_EXTERNAL_URL" ] && [ -z "${MEMPFZ_SOCKET:-}" ]; then
  if RESOLUTION=$(printf '%s' "$INPUT" | mempfz_native_hook codex-resolve --local-compaction 2>&1); then
    LEGACY=0
    NATIVE_COMPLETED=1
  elif [ "$?" -ne 1 ] || [[ "$RESOLUTION" != 'usage: mempfz hook '* || "$RESOLUTION" == *$'\n'* ]]; then
    LEGACY=0
    RESOLUTION=""
  fi
fi

if [ "$LEGACY" -eq 1 ]; then
  PROJECT=$(resolve_project "$CWD") || PROJECT=""
  SESSION_HANDOFF=$(MEMPFZ_HOOK_CODEX_COMPACTION=1 mempfz_session_handoff "$INPUT" "$PROJECT" "$CWD" codex-resolve) && REGISTERED=1 || REGISTERED=0
else
  PROJECT=""
  if [ "$NATIVE_COMPLETED" -eq 1 ]; then
    PROJECT=$(printf '%s' "$RESOLUTION" | jq -ers '
      if length == 1 and .[0].project_lookup_complete != true
        and (.[0].project | type) == "string" and (.[0].project | test("\\S"))
      then .[0].project else error("missing confirmed project") end
    ' 2>/dev/null) || PROJECT=""
    if [ -z "$PROJECT" ] && ! printf '%s' "$RESOLUTION" | jq -es 'length == 1 and .[0].project_lookup_complete == true' >/dev/null 2>&1; then
      PROJECT=$(resolve_project "$CWD") || { PROJECT=""; RESOLUTION=""; }
    fi
  fi
  SESSION_HANDOFF=$(MEMPFZ_HOOK_CODEX_COMPACTION=1 mempfz_render_session_handoff "$RESOLUTION") && REGISTERED=1 || REGISTERED=0
fi

# Fetch context from previous sessions
CONTEXT=""
if [ -n "$PROJECT" ]; then
  ENCODED_PROJECT=$(printf '%s' "$PROJECT" | jq -sRr @uri)
  CONTEXT=$(curl -sf "${MEMPFZ_URL}/context?project=${ENCODED_PROJECT}" --max-time 3 2>/dev/null | jq -r '.context // empty')
fi

# Inject Memory Protocol + compaction instruction + context
printf '%s\n' "$SESSION_HANDOFF"
if [ "$REGISTERED" -ne 1 ]; then
  printf '%s\n' 'Registration was not confirmed after compaction. Keep the compacted summary and any retained context for the current task; do not invoke agent-attributed memory tools until the host hook re-registers the runtime session.'
  if [ -n "$CONTEXT" ]; then
    printf '\n%s\n' "$CONTEXT"
  fi
  exit 0
fi
if [ "${MEMPFZ_PROFILE:-}" = core ]; then
  mempfz_print_core_context compact "$CONTEXT"
  exit 0
fi
mempfz_print_memory_protocol
cat <<'PROTOCOL'

---

CRITICAL INSTRUCTION POST-COMPACTION — follow these steps IN ORDER:
PROTOCOL

printf "\n1. FIRST: Call mem_session_summary with the content of the compacted summary above. Use project: '%s'.\n" "$PROJECT"
printf "   This preserves what was accomplished before compaction.\n\n"
printf "2. THEN: Call mem_context with project: '%s' to recover recent session history and observations.\n" "$PROJECT"
printf "   Read the returned context carefully — it tells you what was being worked on.\n\n"
cat <<'PROTOCOL'
3. If you need more detail on a specific topic, call mem_search with relevant keywords.

4. Only THEN continue working on what the user asked.

All 4 steps are MANDATORY. Without them, you lose context and start blind.
PROTOCOL

# Inject memory context if available
if [ -n "$CONTEXT" ]; then
  printf "\n%s\n" "$CONTEXT"
fi

exit 0
