#!/usr/bin/env bash
# Builds and installs a release on wood-hk, keeping the last 5:  deploy/release.sh
# Roll back: ssh wood-hk 'ls /opt/navmuse/releases', point /opt/navmuse/current at one, restart navmuse.
set -euo pipefail
cd "$(dirname "$0")/.."
host=${1:-wood-hk}
v=$(date +%Y%m%d-%H%M%S)
(cd web && npm run build >/dev/null)
make build VERSION="$v" >/dev/null
ssh "$host" "mkdir -p /opt/navmuse/releases/$v"
scp -q bin/navmuse "$host:/opt/navmuse/releases/$v/navmuse"
ssh "$host" bash -s "$v" <<'R'
set -euo pipefail
v=$1; b=/opt/navmuse
prev=$(readlink -f $b/current 2>/dev/null || true)
chmod 755 $b/releases/$v $b/releases/$v/navmuse
use() { ln -sfn "$1" $b/current.tmp; mv -Tf $b/current.tmp $b/current; systemctl restart navmuse; }
use $b/releases/$v
for _ in $(seq 40); do
  if [[ $(curl -fsS -m 2 http://127.0.0.1:8798/healthz 2>/dev/null) == "ok $v" ]]; then
    ls -1dt $b/releases/*/ | tail -n +6 | xargs -r rm -rf
    echo "DEPLOYED $v"; exit 0
  fi
  sleep 0.25
done
journalctl -u navmuse -n 20 --no-pager >&2
[[ -n $prev ]] && use "$prev"
echo "health check failed; restored ${prev:-nothing}" >&2; exit 1
R
