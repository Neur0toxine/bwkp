#!/bin/sh
# Test literal dollar signs in untrusted configuration.
# shellcheck disable=SC2016
set -eu
cd /backups
export BWKP_SESSION=fixture

reject() {
    if timeout 3 "$@" > /tmp/output 2>&1; then
        echo 'unexpected success' >&2
        exit 1
    else
        [ "$?" = 1 ] || { cat /tmp/output >&2; exit 1; }
    fi
    if grep -q 'private fixture' /tmp/output; then exit 1; fi
}

reject env BWKP_SESSION= bwkp-cron backup
reject env TZ=Invalid/Zone bwkp-cron backup
for count in 0 -1 1.5 9999999999; do
    reject env BWKP_SNAPSHOTS_COUNT="$count" bwkp-cron backup
done
for schedule in '' '@daily' '99 * * * *' '* * * *' '* * * * * echo' '*/5 * * * *
touch /tmp/injected'; do
    reject env BWKP_CRONTAB="$schedule" bwkp-cron
done
for template in '../%s.kdbx' '$(touch /tmp/injected)-%s.kdbx' 'fixed.kdbx' '%n.kdbx' '%s.txt'; do
    reject env BWKP_FILENAME_TEMPLATE="$template" bwkp-cron backup
done
[ ! -e /tmp/injected ]

bwkp-cron backup
first=$(cat .bwkp-snapshots)
echo "$first" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}_vault-export\.kdbx$'
[ "$(stat -c %a "$first")" = 600 ]
touch unrelated.kdbx
ln -s unrelated.kdbx symlink.kdbx
for prefix in a b c d e; do
    BWKP_FILENAME_TEMPLATE="$prefix-"'$(date +%s).kdbx' bwkp-cron backup
done
[ ! -e "$first" ]
[ "$(wc -l < .bwkp-snapshots)" = 5 ]
grep -Eq '^e-[0-9]+\.kdbx$' .bwkp-snapshots

export BWKP_SNAPSHOTS_COUNT=1 BWKP_FILENAME_TEMPLATE='vault-%Y.kdbx'
reject env FAKE_EXPORT=fail bwkp-cron backup
[ "$(wc -l < .bwkp-snapshots)" = 5 ]
exec 8<.
flock -n 8
reject bwkp-cron backup
flock -u 8
exec 8<&-
printf '%s\n' symlink.kdbx >> .bwkp-snapshots
BWKP_DATABASE_PASSWORD='test $value #1!' bwkp-cron backup
reject bwkp-cron backup
[ -s "vault-$(date +%Y).kdbx" ]
[ "$(wc -l < .bwkp-snapshots)" = 1 ]
[ -f unrelated.kdbx ] && [ -L symlink.kdbx ] || exit 1
[ "$(find . -name '*.kdbx' | wc -l)" = 3 ]
printf '%s\n' ../outside.kdbx >> .bwkp-snapshots
reject env BWKP_FILENAME_TEMPLATE=unused-%s.kdbx bwkp-cron backup
[ "$(find . -name '*.kdbx' | wc -l)" = 3 ]
