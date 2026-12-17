#!/bin/sh
# Prueba local de install.sh con un servidor HTTP falso: instalación correcta y fallo por checksum.
set -eu
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'kill "${srv:-0}" 2>/dev/null || true; rm -rf "$work"' EXIT INT TERM

case "$(uname -s)" in Darwin) os=darwin ;; *) os=linux ;; esac
case "$(uname -m)" in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac
v=9.9.9
a="mempfz_${v}_${os}_${arch}.tar.gz"
mkdir -p "$work/srv" "$work/pkg"
printf '#!/bin/sh\necho fake-mempfz "$@"\n' >"$work/pkg/mempfz"
chmod +x "$work/pkg/mempfz"
tar -czf "$work/srv/$a" -C "$work/pkg" mempfz
if command -v sha256sum >/dev/null 2>&1; then h="$(sha256sum "$work/srv/$a" | awk '{print $1}')"; else h="$(shasum -a 256 "$work/srv/$a" | awk '{print $1}')"; fi
printf '%s  %s\n' "$h" "$a" >"$work/srv/checksums.txt"

port=$((20000 + $$ % 20000))
(cd "$work/srv" && exec python3 -m http.server "$port" --bind 127.0.0.1 >/dev/null 2>&1) &
srv=$!
sleep 1

run() { MEMPFZ_VERSION=$v MEMPFZ_DOWNLOAD_BASE_URL="http://127.0.0.1:$port" MEMPFZ_INSTALL_DIR="$work/bin" "$@" sh "$here/install.sh"; }

out="$(run env)"
printf '%s\n' "$out" | grep -q 'fake-mempfz install' || { echo "FALLO: no ejecutó 'mempfz install'"; exit 1; }
[ -x "$work/bin/mempfz" ] || { echo "FALLO: binario no instalado"; exit 1; }
run env >/dev/null || { echo "FALLO: no es idempotente"; exit 1; }
rm -f "$work/bin/mempfz"
printf '%s  %s\n' "0000000000000000000000000000000000000000000000000000000000000000" "$a" >"$work/srv/checksums.txt"
if run env >/dev/null 2>&1; then echo "FALLO: aceptó un checksum incorrecto"; exit 1; fi
[ ! -e "$work/bin/mempfz" ] || { echo "FALLO: instaló pese al checksum incorrecto"; exit 1; }
echo "OK: instalación, idempotencia y rechazo por checksum"
