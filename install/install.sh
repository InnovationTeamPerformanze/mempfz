#!/bin/sh
# Instalador de MemPFZ.  Uso: curl -fsSL https://mempfz.<dominio>/install.sh | sh
# Variables: MEMPFZ_VERSION, MEMPFZ_INSTALL_DIR, MEMPFZ_RELEASE_BASE_URL,
#            MEMPFZ_DOWNLOAD_BASE_URL (alias de MEMPFZ_RELEASE_BASE_URL), MEMPFZ_NO_SETUP=1
set -eu

DEFAULT_VERSION="0.1.1"
REPO="InnovationTeamPerformanze/mempfz"
DEFAULT_SERVER="${MEMPFZ_INSTALL_SERVER:-__MEMPFZ_DEFAULT_SERVER__}"

say() { printf '%s\n' "$*"; }
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || fail "se necesita curl"
command -v tar >/dev/null 2>&1 || fail "se necesita tar"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "sistema no soportado: $(uname -s). En Windows usa install.ps1" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "arquitectura no soportada: $(uname -m)" ;;
esac

version="${MEMPFZ_VERSION:-$DEFAULT_VERSION}"
version="${version#v}"
case "$version" in
  *[!0-9A-Za-z.+_-]* | "") fail "versión no válida: $version" ;;
esac

base_url="${MEMPFZ_DOWNLOAD_BASE_URL:-${MEMPFZ_RELEASE_BASE_URL:-https://github.com/${REPO}/releases/download/v${version}}}"
base_url="${base_url%/}"
archive="mempfz_${version}_${os}_${arch}.tar.gz"

if command -v sha256sum >/dev/null 2>&1; then
  sha_cmd="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  sha_cmd="shasum -a 256"
else
  fail "se necesita sha256sum o shasum para verificar la descarga"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

case "$base_url" in http://*) say "Aviso: descarga sin TLS (solo para pruebas locales)." >&2 ;; esac
say "Descargando MemPFZ ${version} (${os}/${arch})..."
curl -fsSL --proto '=https,http' -o "$tmp/$archive" "$base_url/$archive" || fail "no se pudo descargar $base_url/$archive"
curl -fsSL --proto '=https,http' -o "$tmp/checksums.txt" "$base_url/checksums.txt" || fail "no se pudo descargar checksums.txt"

expected="$(awk -v f="$archive" '$2 == f || $2 == "*" f { print $1; exit }' "$tmp/checksums.txt")"
[ -n "$expected" ] || fail "checksums.txt no incluye $archive"
actual="$($sha_cmd "$tmp/$archive" | awk '{ print $1 }')"
if [ "$expected" != "$actual" ]; then
  fail "el SHA-256 no coincide (esperado $expected, obtenido $actual). Instalación abortada"
fi
say "SHA-256 verificado."

tar -xzf "$tmp/$archive" -C "$tmp" mempfz || fail "el archivo no contiene el binario mempfz"

if [ -n "${MEMPFZ_INSTALL_DIR:-}" ]; then
  dest="$MEMPFZ_INSTALL_DIR"
else
  dest="$HOME/.local/bin"
fi
if ! mkdir -p "$dest" 2>/dev/null || [ ! -w "$dest" ]; then
  if [ -z "${MEMPFZ_INSTALL_DIR:-}" ] && [ -w /usr/local/bin ]; then
    dest=/usr/local/bin
  else
    fail "no se puede escribir en $dest. Define MEMPFZ_INSTALL_DIR"
  fi
fi

chmod +x "$tmp/mempfz"
mv -f "$tmp/mempfz" "$dest/mempfz.new"
mv -f "$dest/mempfz.new" "$dest/mempfz"
say "Instalado en $dest/mempfz"

case ":$PATH:" in
  *":$dest:"*) ;;
  *) say "Aviso: $dest no está en tu PATH. Añade: export PATH=\"$dest:\$PATH\"" ;;
esac

install_server="$DEFAULT_SERVER"
case "$install_server" in __MEMPFZ_*) install_server="" ;; esac

if [ "${MEMPFZ_NO_SETUP:-}" = "1" ]; then
  say "MEMPFZ_NO_SETUP=1: se omite 'mempfz install'."
else
  if [ -n "$install_server" ]; then
    MEMPFZ_INSTALL_SERVER="$install_server" "$dest/mempfz" install --prompt-login
  else
    "$dest/mempfz" install --prompt-login
  fi
fi

if [ -n "$install_server" ]; then
  say "Listo. Si omitiste el token: echo '<TOKEN>' | mempfz login --server $install_server --username <usuario> --token-stdin"
else
  say "Listo. Siguiente paso: mempfz login --server https://mempfz.<dominio> --username <usuario> --token-stdin"
fi
