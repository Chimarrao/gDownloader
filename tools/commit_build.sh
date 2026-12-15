#!/usr/bin/env bash
# Orquestrador local. Substitui tools/commit_build.rs: as mesmas checagens,
# e o instalador só se GDOWNLOADER_SKIP_RELEASE_BUILD não estiver definido.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

npm run typecheck
npm test
(cd backend/rust && cargo test -q)
(cd backend/go && go test ./...)

if [ -n "${GDOWNLOADER_SKIP_RELEASE_BUILD:-}" ]; then
  echo "GDOWNLOADER_SKIP_RELEASE_BUILD definido; instalador pulado."
  exit 0
fi

bash tools/pack-release.sh "$@"
