#!/usr/bin/env bash
# Run from the repository root with a local image, without a vault or network.
set -euo pipefail
image=${BWKP_IMAGE:-bwkp-cron:dev}
fixture="$PWD/test/cron/bwkp:/usr/local/bin/bwkp:ro"
docker run --rm "$image" version
docker run --rm "$image" login --help
docker run --rm --network none --tmpfs /backups:mode=1777 \
    -v "$fixture" -v "$PWD/test/cron:/test:ro" --entrypoint sh "$image" /test/rotation.sh

work=$(mktemp -d)
container=
cleanup() {
    if [[ -n "$container" ]]; then docker rm -f "$container" >/dev/null; fi
    rm -rf "$work"
}
trap cleanup EXIT
mkdir "$work/config" "$work/backups"
cp compose.yaml "$work/"
compose=(docker compose -f "$work/compose.yaml")
if "${compose[@]}" config --quiet 2>/dev/null; then
    echo 'Compose accepted a missing config/.env' >&2
    exit 1
fi
cat > "$work/config/.env" <<'ENV'
BWKP_SESSION=fixture
BWKP_CRONTAB=* * * * *
BWKP_FILENAME_TEMPLATE=scheduled-$(date +%s).kdbx
BWKP_DATABASE_PASSWORD=test $value #1!
TZ=Asia/Tokyo
ENV
cat > "$work/local.yaml" <<'YAML'
services:
  bwkp-cron:
    network_mode: none
    pull_policy: never
YAML
expected=$(sed -n 's/^BWKP_DATABASE_PASSWORD=//p' "$work/config/.env")
actual=$(BWKP_IMAGE="$image" "${compose[@]}" -f "$work/local.yaml" run --rm --entrypoint printenv bwkp-cron BWKP_DATABASE_PASSWORD)
[[ "$actual" = "$expected" ]]

args=(--network none --user "$(id -u):$(id -g)" -v "$fixture" -v "$work/backups:/backups"
    --env-file "$work/config/.env")
container=$(docker run -d "${args[@]}" -e FAKE_EXPORT=wait "$image")
for ((i=0; i<75; i++)); do
    if [[ -f "$work/backups/running" ]]; then break; fi
    sleep 1
done
[[ -f "$work/backups/running" ]] || { docker logs "$container"; exit 1; }
docker stop -t 20 "$container" >/dev/null
[[ $(docker wait "$container") = 0 ]]
[[ -s "$work/backups/.bwkp-snapshots" ]]
if docker logs "$container" 2>&1 | grep -F -e 'private fixture' -e "$expected"; then exit 1; fi

# A separate container uses the same rotation history.
docker run --rm "${args[@]}" -e BWKP_SNAPSHOTS_COUNT=1 \
    -e BWKP_FILENAME_TEMPLATE=manual-%Y.kdbx "$image" backup
[[ -s "$work/backups/manual-$(TZ=Asia/Tokyo date +%Y).kdbx" ]]
[[ $(find "$work/backups" -name '*.kdbx' | wc -l) = 1 ]]
