#!/usr/bin/env bash
# 2.02: how smooth the remote view is on a large screen (owner 10.12.2026:
# "Vollbild ist sehr stockelig und hakelig", a very wide monitor).
#
#   viewer/test-perf.sh [image] [sizes...]   (default: titanos-viewer:dev 3440x1440 2560x1440 1920x1080)
#
# Starts the viewer with titand's container settings (also its CPU limit:
# at most 2 cores, docker --cpus 2) on an internal network with a busybox
# web server that serves a long chat-like page (like Nod's conversation),
# and the Go test client turns the wheel for 8 s per size (testclient
# -phase scroll). The PERF lines show the agent's stats per second (fps,
# kbps, latency), the mode switches (tiles/video), the bytes and the time
# from one wheel tick on a calm screen to the first picture data. CPU only:
# no GPU is passed in (VA-API is not measured here).
# Everything it creates is named fern63-perf-* and removed at the end.
set -euo pipefail

IMAGE=${1:-titanos-viewer:dev}
shift || true
SIZES=("$@")
[ ${#SIZES[@]} -gt 0 ] || SIZES=(3440x1440 2560x1440 1920x1080)
ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
NET=fern63-perf-net
KEY=fern63-perf-key-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')
cleanup() {
	docker rm -f fern63-perf-viewer fern63-perf-web >/dev/null 2>&1 || true
	docker network rm "$NET" >/dev/null 2>&1 || true
	rm -rf "$WORK"
}
trap cleanup EXIT
ip_of() { docker inspect -f "{{(index .NetworkSettings.Networks \"$NET\").IPAddress}}" "$1"; }

(cd "$ROOT/backend" && CGO_ENABLED=0 go build -o "$WORK/testclient" ./cmd/titanos-viewer/testclient)
mkdir -p "$WORK/www" "$WORK/profile" "$WORK/policy"
chmod 777 "$WORK/profile"
# A long conversation: alternating text blocks with a little colour, a
# fixed bar at the top and a composer at the bottom, like Nod.
python3 - "$WORK/www/index.html" <<'EOF'
import sys
words = "Das NAS hat drei Platten im RAID 5 und eine Sicherung jede Nacht. Die Antwort nennt Schritte, Befehle und einen Link. ".split()
blocks = []
for i in range(400):
    text = " ".join(words[(i * 7 + k) % len(words)] for k in range(40 + i % 60))
    who = "me" if i % 3 == 0 else "nod"
    code = f"<pre>docker compose -f /mnt/data/app{i}.yml up -d\nsystemctl status titand</pre>" if i % 5 == 0 else ""
    blocks.append(f'<div class="m {who}"><b>{"Du" if who == "me" else "Nod"}</b><p>{text}</p>{code}</div>')
open(sys.argv[1], "w").write("""<!doctype html><html><head><meta charset="utf-8"><title>chat</title><style>
html,body{margin:0;background:#1c1c1e;color:#e5e5ea;font:16px/1.5 sans-serif}
header{position:fixed;top:0;left:0;right:0;height:52px;background:#2c2c2e;border-bottom:1px solid #3a3a3c}
main{max-width:820px;margin:70px auto 120px;padding:0 24px}
.m{margin:18px 0;padding:12px 16px;border-radius:14px}.me{background:#0a84ff33;margin-left:120px}.nod{background:#2c2c2e}
pre{background:#000;color:#9f9;padding:10px;border-radius:8px;overflow:auto}
footer{position:fixed;bottom:0;left:0;right:0;height:90px;background:#2c2c2e;border-top:1px solid #3a3a3c}
</style></head><body><header></header><main>""" + "".join(blocks) + "</main><footer></footer></body></html>")
EOF

docker network create --internal "$NET" >/dev/null
docker run -d --name fern63-perf-web --network "$NET" -v "$WORK/www:/www:ro" busybox:1.37 httpd -f -p 80 -h /www >/dev/null
WEBIP=$(ip_of fern63-perf-web)
"$WORK/testclient" policy "http://$WEBIP:80" "$WORK/policy/titanos.json"
docker run --rm -v "$WORK/policy:/p" busybox:1.37 chown 0:0 /p/titanos.json

for size in "${SIZES[@]}"; do
	docker rm -f fern63-perf-viewer >/dev/null 2>&1 || true
	docker run -d --name fern63-perf-viewer --network "$NET" \
		--read-only --tmpfs /tmp:rw,nosuid,nodev,size=256m,mode=1777 --tmpfs /run:rw,nosuid,nodev,noexec,size=16m,mode=0755 \
		--cap-drop ALL --security-opt no-new-privileges --user 1000:1000 --ipc private \
		--memory 1536m --memory-swap 1536m --pids-limit 512 --shm-size 512m --cpus 2 --cpu-shares 512 \
		-v "$WORK/profile:/profile" -e HOME=/profile \
		-v "$WORK/policy/titanos.json:/etc/chromium/policies/managed/titanos.json:ro" \
		-e VIEWER_URL="http://$WEBIP:80" -e VIEWER_KEY="$KEY" -e VIEWER_AUDIO=0 \
		-e VIEWER_TRANSPORT="${TRANSPORT:-auto}" -e VIEWER_FPS="${FPS:-30}" "$IMAGE" >/dev/null
	for _ in $(seq 50); do
		docker logs fern63-perf-viewer 2>&1 | grep -q 'ready on' && break
		sleep 0.2
	done
	VIP=$(ip_of fern63-perf-viewer)
	docker run --rm --network "$NET" -v "$WORK/testclient:/testclient:ro" busybox:1.37 \
		/testclient -addr "$VIP:7300" -key "$KEY" -phase scroll -size "$size" -for "${SCROLL_FOR:-8s}" | grep -E '^(PERF|FAIL)' || true
	docker stats --no-stream --format 'CPU {{.CPUPerc}} MEM {{.MemUsage}}' fern63-perf-viewer
	docker logs fern63-perf-viewer 2>&1 | grep -E 'tiles:|video:' | tail -6 | sed 's/^/  /'
done
