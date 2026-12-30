#!/bin/sh
set -efu
umask 077

fail() {
    echo "bwkp-cron: $1" >&2
    exit 1
}

if [ "$#" -gt 0 ]; then
    if [ "$1" != backup ]; then exec /usr/local/bin/bwkp "$@"; fi
    [ "$#" = 1 ] || fail 'backup takes no arguments'
fi

export LC_ALL=C TZ="${TZ:-UTC}"
case $TZ in
    /*|*..*) fail 'invalid TZ' ;;
esac
[ -f "/usr/share/zoneinfo/$TZ" ] || fail 'unknown TZ'
[ -n "${BWKP_SESSION:-}" ] || fail 'BWKP_SESSION is required'
keep=${BWKP_SNAPSHOTS_COUNT:-5}
case $keep in
    *[!0-9]*|0*|??????????*) fail 'BWKP_SNAPSHOTS_COUNT must be a positive number of up to nine digits' ;;
esac
if [ ! -d /backups ] || [ ! -w /backups ]; then
    fail 'mount a writable directory at /backups'
fi
cd /backups

# Translate the literal $(date +FORMAT) notation. Never evaluate shell code.
template=${BWKP_FILENAME_TEMPLATE:-%Y-%m-%d_%H-%M-%S_vault-export.kdbx}
case $template in
    *[[:cntrl:]]*) fail 'invalid BWKP_FILENAME_TEMPLATE' ;;
esac
format=$(printf '%s\n' "$template" | sed -E 's/\$\(date \+([%a-zA-Z0-9._-]+)\)/\1/g')
if [ "$format" = "${format#*%}" ] ||
    ! printf '%s\n' "$format" | grep -Eq '^([a-zA-Z0-9_-]|%[YmdHMSs])([a-zA-Z0-9._-]|%[YmdHMSs])*\.kdbx$'; then
    fail 'invalid BWKP_FILENAME_TEMPLATE'
fi
name=$(date "+$format")
[ "${#name}" -le 255 ] || fail 'snapshot filename is too long'

if [ "$#" = 0 ]; then
    # Only the schedule is configurable. Reject assignments, comments and extra lines.
    printf '%s\n' "${BWKP_CRONTAB:-}" | awk '
        NR != 1 || NF != 5 || /[^a-zA-Z0-9*,\/ \t-]/ { exit 1 }
    ' || fail 'BWKP_CRONTAB must contain exactly five schedule fields'
    tab=$(mktemp /tmp/bwkp-crontab.XXXXXXXX)
    printf '%s /usr/local/bin/bwkp-cron backup\n' "$BWKP_CRONTAB" > "$tab"
    supercronic -test "$tab" >/dev/null 2>&1 || fail 'invalid BWKP_CRONTAB schedule'
    exec supercronic "$tab"
fi

# Lock the mounted directory itself, including across simultaneous one-off runs.
exec 9<.
flock -n 9 || fail 'backup already running or locking unavailable'
if [ -e "$name" ] || [ -L "$name" ]; then fail 'snapshot filename already exists'; fi
index=.bwkp-snapshots
if [ -L "$index" ] || { [ -e "$index" ] && [ ! -f "$index" ]; }; then
    fail 'unsafe snapshot index'
fi

export_vault() {
    set -- /usr/local/bin/bwkp export --no-progress --output "/backups/$name"
    if [ -n "${BWKP_DATABASE_PASSWORD:-}" ]; then
        printf '%s' "$BWKP_DATABASE_PASSWORD" | "$@" --database-password-file /dev/stdin
    else
        "$@"
    fi
}

# Prepare the newest-first index before exporting. A damaged index must not
# create untracked snapshots or cause unrelated files to be pruned.
work=$(mktemp -d .bwkp-rotation.XXXXXXXX)
trap 'rm -f "$work/index" "$work/prune"; rmdir "$work"' EXIT
printf '%s\n' "$name" > "$work/index"
if [ -f "$index" ]; then
    awk -v latest="$name" '
        !/^[a-zA-Z0-9_-][a-zA-Z0-9._-]*\.kdbx$/ { exit 1 }
        $0 != latest && !seen[$0]++ { print }
    ' "$index" > "$work/prune" || fail 'invalid snapshot index, skipping backup'
    while IFS= read -r file; do
        if [ -f "$file" ] && [ ! -L "$file" ]; then
            printf '%s\n' "$file" >> "$work/index"
        fi
    done < "$work/prune"
fi

# CLI warnings and errors can include vault data. Keep them out of container logs.
export_vault >/dev/null 2>&1 || fail 'export failed, check connectivity and renew the session if necessary'
if [ ! -f "$name" ] || [ -L "$name" ] || [ ! -s "$name" ]; then
    fail 'missing or empty snapshot'
fi

# Publish the full index before pruning so a failed deletion can be retried.
mv -T "$work/index" "$index"
tail -n "+$((keep + 1))" "$index" > "$work/prune"
while IFS= read -r file; do
    if [ -f "$file" ] && [ ! -L "$file" ]; then
        rm -- "$file"
    fi
done < "$work/prune"
head -n "$keep" "$index" > "$work/index"
mv -T "$work/index" "$index"
echo 'bwkp-cron: snapshot saved and rotation complete'
