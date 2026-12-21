#!/usr/bin/env bash
# Watchers só compilam. O Electron sobe e mata Rust e Go.
# Tudo fica no grupo de processos do `npm run dev`, então Ctrl+C / SIGTERM
# alcança cargo-watch, o watcher do Go e o Electron juntos.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

cleanup() {
  trap - INT TERM EXIT
  # Mata os irmãos deste grupo (watchers e electron-vite) sem atingir o
  # shell interativo, que está em outro grupo.
  kill 0 2>/dev/null || true
  wait || true
}
trap cleanup INT TERM EXIT

(cd backend/rust && cargo watch -x build) &
node tools/watch-go.mjs &
# Argumentos extras vão para o electron-vite (ex.: npm run dev -- --remoteDebuggingPort 9222).
npx electron-vite dev "$@" &
# Só espera o electron-vite: quando a janela do app fecha, ele termina e o trap acima derruba
# os watchers (cargo-watch e Go). Antes o `wait` esperava os três e era preciso dar Ctrl+C.
wait "$!" || true
