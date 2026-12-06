#!/usr/bin/env bash
# Refresh the shared UI from the matching Kyce Android checkout.
set -eu
src=$(realpath "$1")
cd "$(dirname "$0")/../static/kyce"
cp "$src"/app/src/main/assets/*.{js,css} .
cp "$src"/LICENSE.md KYCE-LICENSE.md
sed '/<script defer src="app.js"/i\    <script defer src="host.js"></script>' "$src/app/src/main/assets/index.html" > index.html
