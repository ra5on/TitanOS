#!/usr/bin/env bash
# 2.00: end-to-end test of an account's Nod with the real images (docs/NOD.md
# "Ende-zu-Ende-Prüfung"). Needs Docker (the host's), Chromium and Playwright,
# the built web UI (make web or npm run build) and the viewer image
# (scripts/build-viewer-image.sh <version> <dir>, then its tag):
#
#   VIEWER_IMAGE=titanos-viewer:2.0.0 \
#   PLAYWRIGHT_MODULE=/abs/playwright/index.mjs BROWSER_EXECUTABLE=/abs/chrome \
#   scripts/test-nod-e2e.sh <scratch-dir>
#
# The Go harness (TestNodE2E in backend/internal/api) runs as root in a
# throwaway container with the host's network and Docker socket, as titand
# does on a NAS: Chromium's policy of the remote view must belong to root.
# It writes and starts the Nod stack (postgres + server of version.json)
# with docker compose, the app proxy on https://thor.local:8443 and
# https://127.0.0.1:8443, and the remote view with VIEWER_IMAGE.
# test-nod-e2e.mjs then opens every way; screenshots and report.json land
# in <scratch-dir>/shots. Everything is removed at the end (the images stay).
# 2.01: the harness also connects like Nod's desktop app (desktop key as
# Bearer, no pass) and the browser part opens Nod as the app's window does.
# 2.02: copy and paste on every way (test-nod-e2e-clipboard.mjs; reads the
# NAS side with xclip in the viewer container); NOD_E2E_ONLY=clipboard runs
# only that.
# 2.03: NOD_E2E_ONLY=rights runs the rights of Nod end to end: a model of
# the test (nod_e2e_rights_test.go) calls a read and a change at Nie,
# Nachfragen and Automatisch, test-nod-e2e.mjs confirms every card in the
# TitanOS UI; model.jsonl and rights.json land in <scratch-dir>.
set -euo pipefail
dir=$(realpath -m "${1:?usage: $0 <scratch-dir>}")
repo=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$dir"
# The remote view keeps profiles only on a disk, never in RAM (tmpfs).
mnt=${NOD_E2E_MNT:-$HOME/.cache/titanos-nod-e2e-mnt}
mkdir -p "$mnt"
rm -f "$dir/info.json" "$dir/stop"
# NOD_E2E_ONLY=desktop (2.01): only Nod's desktop app, without the remote
# view (no VIEWER_IMAGE needed).
image=
if [ "${NOD_E2E_ONLY:-}" != desktop ] && [ "${NOD_E2E_ONLY:-}" != rights ]; then
	image=$(docker image inspect --format '{{.Id}}' "${VIEWER_IMAGE:?set VIEWER_IMAGE}")
fi
server=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["images"]["server"])' "$repo/backend/internal/nod/version.json")
docker image inspect "$server" >/dev/null 2>&1 || docker pull -q "$server" >/dev/null
(cd "$repo/backend" && GOFLAGS=-p=2 go test -c -o "$dir/api.test" ./internal/api)
ui="$repo/backend/internal/webui/dist"
[ -f "$ui/index.html" ] || { echo "build the web UI first (npm run build in web/)" >&2; exit 1; }
compose=$(docker info --format '{{range .ClientInfo.Plugins}}{{if eq .Name "compose"}}{{.Path}}{{end}}{{end}}')
name=titanos-nod-e2e
# Views of the remote view that were there before stay; the test's go.
before=$(docker ps -a --format '{{.Names}}' | grep '^titanos-viewer-' || true)
docker rm -f "$name" >/dev/null 2>&1 || true
cleanup() {
	docker logs "$name" >"$dir/harness.log" 2>&1 || true
	for v in $(docker ps -a --format '{{.Names}}' | grep '^titanos-viewer-' || true); do
		docker logs "$v" >"$dir/$v.log" 2>&1 || true
	done
	touch "$dir/stop"
	for _ in $(seq 1 120); do
		[ "$(docker inspect -f '{{.State.Running}}' "$name" 2>/dev/null)" = true ] || break
		sleep 1
	done
	docker rm -f "$name" >/dev/null 2>&1 || true
	for v in $(docker ps -a --format '{{.Names}}' | grep '^titanos-viewer-' || true); do
		grep -qx "$v" <<<"$before" && continue
		docker rm -f "$v" >/dev/null 2>&1 || true
		docker network rm "$v" >/dev/null 2>&1 || true
	done
	# Folders the root harness left (stack data of the Nod, profiles).
	docker run --rm --user 0 -v "$dir:$dir" -v "$mnt:$mnt" --entrypoint sh "$server" -c "rm -rf '$dir/nod' '$dir/docker' '$dir/run' '$dir/mnt' '$dir/policy' '$dir/api.test' '$mnt'" || true
	rmdir "$mnt" 2>/dev/null || true
}
trap cleanup EXIT
# The server image has a glibc for the test binary and the Docker CLI.
docker run -d --name "$name" --user 0 --network host \
	-v /run/docker.sock:/run/docker.sock \
	-v "$(command -v docker)":/usr/local/bin/docker:ro \
	-v "$compose":/usr/local/lib/docker/cli-plugins/docker-compose:ro \
	-v "$dir:$dir" -v "$ui:$ui:ro" -v "$mnt:$mnt" -e NOD_E2E_MNT="$mnt" \
	-e NOD_E2E_DIR="$dir" -e NOD_E2E_UI="$ui" -e NOD_E2E_VIEWER="$image" \
	-e NOD_E2E_DOMAIN="${NOD_E2E_DOMAIN:-}" -e NOD_E2E_ONLY="${NOD_E2E_ONLY:-}" \
	--entrypoint "$dir/api.test" "$server" \
	-test.run '^TestNodE2E$' -test.v -test.timeout 120m >/dev/null
for _ in $(seq 1 600); do
	[ -f "$dir/info.json" ] && break
	docker inspect -f '{{.State.Running}}' "$name" | grep -q true || { docker logs "$name" | tail -40; exit 1; }
	sleep 1
done
[ -f "$dir/info.json" ] || { docker logs "$name" | tail -40; exit 1; }
NOD_E2E_DIR="$dir" NOD_E2E_ONLY="${NOD_E2E_ONLY:-}" node "$repo/scripts/test-nod-e2e.mjs"
