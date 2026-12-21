#!/usr/bin/env bash
# Compila os backends e gera o instalador do sistema atual (ou do alvo passado
# ao electron-builder, ex.: --mac, --win nsis, --linux deb).
# A versão no package.json é trocada só neste processo e restaurada no final.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

version="$(bash tools/release-version.sh)"
export GIT_SHORT_SHA="$(git rev-parse --short=7 HEAD)"

# Sem certificado, não tenta achar uma identidade no keychain (isso trava o CI).
# Se CSC_LINK vier preenchido (secret), a assinatura acontece.
export CSC_IDENTITY_AUTO_DISCOVERY="${CSC_IDENTITY_AUTO_DISCOVERY:-false}"
if [ -z "${CSC_LINK:-}" ]; then
  unset CSC_LINK || true
  unset CSC_KEY_PASSWORD || true
fi

backup="$(mktemp)"
cp package.json "$backup"
restore_package_json() {
  cp "$backup" package.json
  rm -f "$backup"
}
trap restore_package_json EXIT

node -e '
const fs = require("fs");
const file = "package.json";
const pkg = JSON.parse(fs.readFileSync(file, "utf8"));
pkg.version = process.argv[1];
fs.writeFileSync(file, JSON.stringify(pkg, null, 2) + "\n");
' "$version"

# O checkout do git não garante +x nos binários do Tor. Sem isso o app
# empacotado no Linux/macOS sobe o Tor e ele não executa.
if [ "$(uname -s)" != "Darwin" ] && [ "$(uname -s)" != "Linux" ]; then
  :
else
  find resources/tor -type f \
    \( -name tor -o -name lyrebird -o -name conjure-client -o -name '*.dylib' -o -name 'lib*.so*' \) \
    -exec chmod +x {} +
fi

if [ -z "${GDOWNLOADER_SKIP_TYPECHECK:-}" ]; then
  npm run typecheck
fi
npx electron-vite build
(cd backend/rust && cargo build --release)
out="out/gdownloader-go"
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) out="${out}.exe" ;;
esac
mkdir -p out
(cd backend/go && go build -o "../../${out}" .)

# yt-dlp e ffmpeg que vão dentro do instalador (o app usa só as cópias dele). Pega os sistemas
# pedidos nos argumentos do electron-builder (--mac/--win/--linux); sem nenhum, o sistema atual.
fetch_args=()
for arg in "$@"; do
  case "$arg" in
    --mac|--win|--linux) fetch_args+=("$arg") ;;
  esac
done
node tools/fetch-binaries.mjs ${fetch_args[@]+"${fetch_args[@]}"}

echo "empacotando ${version} (${GIT_SHORT_SHA})"
npx electron-builder "$@"
