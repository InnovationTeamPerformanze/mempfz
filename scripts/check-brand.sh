#!/usr/bin/env bash
set -euo pipefail

# MemPFZ brand guard (SPEC §6.4).
# Fails with non-zero exit if any case-insensitive base-brand match is found.
#
# Usage:
#   scripts/check-brand.sh [options] [binary ...]
#
# Options:
#   --tree <dir>        Repository/tree root to scan (default: .)
#   --bin <path>        Binary path to inspect (repeatable; also accepts positional args)
#   --image <ref>       Docker image reference to inspect (or set IMAGE env)
#   --panel-url <url>   Dashboard base URL to curl and inspect (or set PANEL_URL env)
#   --log <file>        E2E log file to inspect (repeatable; or set E2E_LOG env)
#   --self-test         Verify guard fails on a temp fixture and passes on its own files
#   -h, --help          Show help
#
# Environment hooks:
#   MEMPFZ_BIN          Default binary path if no --bin/positional arg is given
#   IMAGE               Docker image reference for layer + inspect checks
#   PANEL_URL           Dashboard URL for HTML/CSS/JS check
#   INSTALL_HOME        Temp HOME directory for install-file inspection
#   E2E_LOG             Path to E2E log file

BANNED="$(printf '\145\156\147\162\141\155')"
TREE_DIR="."
IMAGE_REF="${IMAGE:-}"
PANEL_URL_VAL="${PANEL_URL:-}"
SELF_TEST=0
BINS=()
LOGS=()

if [[ -n "${MEMPFZ_BIN:-}" ]]; then
  BINS+=("$MEMPFZ_BIN")
fi
if [[ -n "${E2E_LOG:-}" ]]; then
  LOGS+=("$E2E_LOG")
fi

usage() {
  sed -n '3,26p' "$0" | sed 's/^# \{0,1\}//'
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --tree)
      TREE_DIR="$2"
      shift 2
      ;;
    --bin)
      BINS+=("$2")
      shift 2
      ;;
    --image)
      IMAGE_REF="$2"
      shift 2
      ;;
    --panel-url)
      PANEL_URL_VAL="$2"
      shift 2
      ;;
    --log)
      LOGS+=("$2")
      shift 2
      ;;
    --self-test)
      SELF_TEST=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    --)
      shift
      while [[ $# -gt 0 ]]; do
        BINS+=("$1")
        shift
      done
      ;;
    -*)
      echo "check-brand: unknown option: $1" >&2
      exit 2
      ;;
    *)
      BINS+=("$1")
      shift
      ;;
  esac
done

FAILURES=0

report_match() {
  local scope="$1"
  local output="$2"
  echo "FAIL [$scope]: found prohibited brand string:" >&2
  echo "$output" >&2
  FAILURES=$((FAILURES + 1))
}

check_stream() {
  local scope="$1"
  local matches
  if matches=$(grep -inE "$BANNED" || true); then
    if [[ -n "$matches" ]]; then
      report_match "$scope" "$matches"
    fi
  fi
}

check_tree() {
  local dir="$1"
  local matches=""
  if git -C "$dir" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    matches=$(git -C "$dir" grep -in "$BANNED" || true)
    local path_matches
    path_matches=$(git -C "$dir" ls-files | grep -in "$BANNED" || true)
    if [[ -n "$path_matches" ]]; then
      report_match "tree-paths" "$path_matches"
    fi
  else
    matches=$(grep -rnI --exclude-dir=.git -i "$BANNED" "$dir" || true)
    local path_matches
    path_matches=$(find "$dir" -not -path '*/.git/*' -iname "*${BANNED}*" || true)
    if [[ -n "$path_matches" ]]; then
      report_match "tree-paths" "$path_matches"
    fi
  fi
  if [[ -n "$matches" ]]; then
    report_match "tree" "$matches"
  fi
}

check_binary() {
  local bin="$1"
  if [[ ! -f "$bin" ]]; then
    echo "FAIL [binary]: not found: $bin" >&2
    FAILURES=$((FAILURES + 1))
    return
  fi

  if command -v strings >/dev/null 2>&1; then
    local s_matches
    s_matches=$(strings "$bin" | grep -in "$BANNED" | head -n 25 || true)
    if [[ -n "$s_matches" ]]; then
      report_match "binary-strings:$bin" "$s_matches"
    fi
  fi

  if command -v go >/dev/null 2>&1; then
    local m_matches
    m_matches=$(go version -m "$bin" 2>/dev/null | grep -in "$BANNED" || true)
    if [[ -n "$m_matches" ]]; then
      report_match "binary-goversion:$bin" "$m_matches"
    fi
  fi
}

check_cli_help() {
  local bin="$1"
  local out
  out=$("$bin" --help 2>&1 || true)
  if [[ -n "$out" ]]; then
    printf '%s\n' "$out" | check_stream "cli-help:$bin"
  fi
  out=$("$bin" help 2>&1 || true)
  if [[ -n "$out" ]]; then
    printf '%s\n' "$out" | check_stream "cli-help-sub:$bin"
  fi
  local sub
  for sub in init leave status sync login logout install doctor admin serve mcp cloud hook; do
    out=$("$bin" "$sub" --help 2>&1 || true)
    if [[ -n "$out" ]]; then
      printf '%s\n' "$out" | check_stream "cli-help:$bin:$sub"
    fi
  done
}

check_mcp_stdio() {
  local bin="$1"
  local req_init='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"brand-check","version":"1.0.0"}}}'
  local req_tools='{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
  local tmp_out
  tmp_out=$(mktemp)

  (
    printf '%s\n%s\n' "$req_init" "$req_tools"
    sleep 1
  ) | "$bin" mcp >"$tmp_out" 2>&1 &
  local pid=$!
  sleep 2
  kill "$pid" >/dev/null 2>&1 || true
  wait "$pid" >/dev/null 2>&1 || true

  local matches
  matches=$(grep -in "$BANNED" "$tmp_out" || true)
  rm -f "$tmp_out"
  if [[ -n "$matches" ]]; then
    report_match "mcp-stdio:$bin" "$matches"
  fi
}

check_install_files() {
  local bin="$1"
  local install_home="${INSTALL_HOME:-}"
  local created_tmp=0
  if [[ -z "$install_home" ]]; then
    install_home=$(mktemp -d)
    created_tmp=1
    HOME="$install_home" "$bin" install --no-service >/dev/null 2>&1 || true
  fi

  local matches
  # Ignore caches/logs written by external agent CLIs (claude/codex/npm) rather than by mempfz.
  matches=$(grep -rnI -i "$BANNED" "$install_home" --exclude='plugin-directory-cache-*.json' --exclude='*-debug-*.log' 2>/dev/null || true)
  if [[ -n "$matches" ]]; then
    report_match "install-files" "$matches"
  fi
  local path_matches
  path_matches=$(find "$install_home" -iname "*${BANNED}*" 2>/dev/null || true)
  if [[ -n "$path_matches" ]]; then
    report_match "install-paths" "$path_matches"
  fi

  if [[ "$created_tmp" -eq 1 ]]; then
    rm -rf "$install_home"
  fi
}

check_docker_image() {
  local img="$1"
  if ! command -v docker >/dev/null 2>&1; then
    echo "check-brand: docker not installed; skipping image check for $img" >&2
    return
  fi
  local inspect_out
  inspect_out=$(docker inspect "$img" 2>&1 | grep -in "$BANNED" || true)
  if [[ -n "$inspect_out" ]]; then
    report_match "docker-inspect:$img" "$inspect_out"
  fi

  local tmp_tar cid
  tmp_tar=$(mktemp -d)
  if ! docker save "$img" | tar -xf - -C "$tmp_tar" 2>/dev/null; then
    echo "FAIL [docker-save:$img]: failed to save/extract image" >&2
    FAILURES=$((FAILURES + 1))
    rm -rf "$tmp_tar"
    return
  fi
  if cid=$(docker create "$img" 2>/dev/null); then
    mkdir -p "$tmp_tar/rootfs"
    if ! docker export "$cid" | tar -xf - -C "$tmp_tar/rootfs" 2>/dev/null; then
      echo "FAIL [docker-export:$img]: failed to export container filesystem" >&2
      FAILURES=$((FAILURES + 1))
    fi
    docker rm -f "$cid" >/dev/null 2>&1 || true
  fi
  local layer_matches=""
  if command -v strings >/dev/null 2>&1; then
    layer_matches=$(find "$tmp_tar" -type f -exec strings {} + 2>/dev/null | grep -in "$BANNED" | head -n 25 || true)
  else
    layer_matches=$(grep -rnI -i "$BANNED" "$tmp_tar" 2>/dev/null | head -n 25 || true)
  fi
  if [[ -n "$layer_matches" ]]; then
    report_match "docker-layers:$img" "$layer_matches"
  fi
  rm -rf "$tmp_tar"
}

check_panel() {
  local base_url="${1%/}"
  if ! command -v curl >/dev/null 2>&1; then
    echo "check-brand: curl not installed; skipping panel check" >&2
    return
  fi
  local path body
  if ! body=$(curl -fsSL "${base_url}/dashboard/" 2>/dev/null); then
    echo "FAIL [panel:${base_url}/dashboard/]: unreachable or HTTP error" >&2
    FAILURES=$((FAILURES + 1))
  elif [[ -n "$body" ]]; then
    printf '%s\n' "$body" | check_stream "panel:${base_url}/dashboard/"
  fi
  for path in "/dashboard/login" "/dashboard/static/styles.css"; do
    body=$(curl -fsSL "${base_url}${path}" 2>/dev/null || true)
    if [[ -n "$body" ]]; then
      printf '%s\n' "$body" | check_stream "panel:${base_url}${path}"
    fi
  done
}

check_logs() {
  local log_file="$1"
  if [[ ! -f "$log_file" ]]; then
    echo "FAIL [log]: not found: $log_file" >&2
    FAILURES=$((FAILURES + 1))
    return
  fi
  local matches
  matches=$(grep -in "$BANNED" "$log_file" || true)
  if [[ -n "$matches" ]]; then
    report_match "log:$log_file" "$matches"
  fi
}

run_self_test() {
  local self_dir
  self_dir=$(cd "$(dirname "$0")/.." && pwd)

  # 1. Verify owned brand-guard & rebrand files contain zero banned matches.
  local owned_matches
  owned_matches=$(grep -rnI -i "$BANNED" \
    "$self_dir/scripts/check-brand.sh" \
    "$self_dir/tools/rebrand" \
    "$self_dir/assets/brand" \
    "$self_dir/docs/brand" \
    "$self_dir/.github/workflows/ci.yml" 2>/dev/null || true)
  if [[ -n "$owned_matches" ]]; then
    echo "SELF-TEST FAIL: owned brand files contain banned string:" >&2
    echo "$owned_matches" >&2
    exit 1
  fi

  # 2. Verify check-brand fails on a fixture containing the banned string.
  local fix_dir
  fix_dir=$(mktemp -d)
  printf 'hello %s world\n' "$BANNED" > "$fix_dir/sample.txt"
  if "$0" --tree "$fix_dir" >/dev/null 2>&1; then
    rm -rf "$fix_dir"
    echo "SELF-TEST FAIL: guard did not fail on fixture containing banned string" >&2
    exit 1
  fi
  rm -rf "$fix_dir"
  echo "SELF-TEST PASSED: guard detects banned fixture and own files are clean."
  exit 0
}

if [[ "$SELF_TEST" -eq 1 ]]; then
  run_self_test
fi

# 1. Tree check
check_tree "$TREE_DIR"

# 2. Auto-discover dist/ binaries if none passed explicitly
if [[ ${#BINS[@]} -eq 0 && -d "$TREE_DIR/dist" ]]; then
  while IFS= read -r f; do
    BINS+=("$f")
  done < <(find "$TREE_DIR/dist" -type f -perm -111 2>/dev/null || true)
fi

# 3. Binary + CLI help + MCP + install checks
HOST_BIN=""
for b in "${BINS[@]:-}"; do
  [[ -z "$b" ]] && continue
  check_binary "$b"
  if [[ -x "$b" && -z "$HOST_BIN" ]]; then
    # Only run runtime checks if binary is executable on host OS/arch
    if "$b" --help >/dev/null 2>&1; then
      HOST_BIN="$b"
    fi
  fi
done

if [[ -n "$HOST_BIN" ]]; then
  check_cli_help "$HOST_BIN"
  check_mcp_stdio "$HOST_BIN"
  check_install_files "$HOST_BIN"
elif [[ -n "${INSTALL_HOME:-}" && -d "$INSTALL_HOME" ]]; then
  check_install_files ""
fi

# 4. Docker image check
if [[ -n "$IMAGE_REF" ]]; then
  check_docker_image "$IMAGE_REF"
fi

# 5. Panel HTML/CSS/JS check
if [[ -n "$PANEL_URL_VAL" ]]; then
  check_panel "$PANEL_URL_VAL"
fi

# 6. E2E log checks
for lf in "${LOGS[@]:-}"; do
  [[ -z "$lf" ]] && continue
  check_logs "$lf"
done

if [[ "$FAILURES" -gt 0 ]]; then
  echo "check-brand: FAILED ($FAILURES check(s) found prohibited matches)" >&2
  exit 1
fi

echo "check-brand: PASSED (0 matches)"
