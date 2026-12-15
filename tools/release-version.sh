#!/bin/sh
# Versão de 3 partes derivada do git, sem editar package.json na mão.
# 4 partes (0.0.1.<commits>) não é semver: o pacote `semver` devolve null,
# e o electron-builder recusa antes de gerar dmg, exe e deb.
set -eu
count="$(git rev-list --count HEAD)"
printf '0.1.%s\n' "$count"
