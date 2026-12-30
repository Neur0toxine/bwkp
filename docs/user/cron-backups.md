# Back up Bitwarden or Vaultwarden to local storage with cron

**Use this only on a trusted local computer, personal server, or NAS you
control. Storing this setup on a commercial VPS is very insecure.** The
session gives full access to your Bitwarden or Vaultwarden vault, including
the ability to change it. It also contains the password to open your KeePass
databases. The script only runs `bwkp export`, but anyone who obtains the
session can do much more. A host administrator or someone with access to
the running VM can recover it. Base64 provides no protection.

This Linux example uses Bash, GNU coreutils, `flock`, `systemd-creds` with
host-key support, and root's crontab. It keeps **five successful backups**
by default. Use a dedicated local directory for each vault. The script,
`bwkp`, the destination directory and their parent directories must be
controlled by root and protected from writes by other users.

## 1. Log in once

In a private root Bash shell, turn off tracing. Adjust the binary path and
account. For Vaultwarden, replace `--region us` with
`--server https://vault.example.com`.

```bash
set +x
umask 077
install -d -m 0700 /etc/bwkp /srv/backups/bwkp
systemd-creds setup
(
  set -euo pipefail
  /usr/local/bin/bwkp login --region us --email alice@example.com |
    awk '$1 == "Session:" && NF == 2 { print $2; found = 1 }
         END { if (!found) exit 1 }' |
    systemd-creds encrypt --with-key=host --name=session - /etc/bwkp/session.new
  mv -fT /etc/bwkp/session.new /etc/bwkp/session
)
```

Complete the prompts and confirm a separate KeePass password. Keep a copy
of that password in a safe place independent of the vault and backup host.
You will need it to open the backups. The pipeline extracts the value after
`Session:` and sends it directly to encryption without displaying it.
If login fails, the existing credential stays in place.

Only the encrypted credential is stored. The host can decrypt it unattended,
so protect the host key and keep it separate from copies of the credential.
Never put the session in the crontab, script, command arguments or logs.

## 2. Install the backup script

Save this as `/usr/local/sbin/bwkp-backup`, owned by `root:root` with mode
`0700`. The arguments are the destination directory, owner and group, file
mode, and optionally the number of backups to keep.

```bash
#!/bin/bash
set +x
set -euo pipefail
umask 077
export PATH=/usr/bin:/bin LC_ALL=C
unset BWKP_SESSION session

dest=${1:?missing destination directory}
owner=${2:?missing owner:group}
mode=${3:?missing file mode}
keep=${4-5}
if [[ $dest != /* || ! -d $dest || ! $keep =~ ^[1-9][0-9]{0,8}$ ||
      ! $mode =~ ^0?[0-7]{3}$ || $# -gt 4 ]]; then
    echo 'Usage: bwkp-backup /absolute/directory owner:group mode [positive-count]' >&2
    exit 2
fi

# Serialize exports and rotation for this directory.
exec 9>"$dest/.bwkp.lock"
flock -n 9 || { echo 'Backup already running' >&2; exit 1; }

tmp=$(mktemp /tmp/bwkp-XXXXXXXXXXXX.kdbx)
stage=
cleanup() {
    rm -f -- "$tmp"
    if [[ -n $stage ]]; then rm -f -- "$stage"; fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

# --force replaces only the empty file reserved by mktemp.
session=$(systemd-creds decrypt --name=session /etc/bwkp/session -)
[[ -n $session ]] || { echo 'Empty session' >&2; exit 1; }
BWKP_SESSION="$session" /usr/local/bin/bwkp export --output "$tmp" --force --no-progress
unset session
[[ -s $tmp ]] || { echo 'Empty backup' >&2; exit 1; }

# The first move can cross filesystems. Publish only after setting permissions.
stage=$(mktemp "$dest/.bwkp-XXXXXXXXXXXX")
mv -fT -- "$tmp" "$stage"
chown -- "$owner" "$stage"
chmod -- "$mode" "$stage"
final="$dest/bwkp-$(date -u +%Y%m%dT%H%M%S%NZ).kdbx"
[[ ! -e $final && ! -L $final ]] || { echo 'Backup name collision' >&2; exit 1; }
mv -T -- "$stage" "$final"
stage=
printf 'Saved %s\n' "$final"

# Bash expands the UTC filenames oldest first under LC_ALL=C.
# Reserve one place for this run, even if the system clock moved backwards.
shopt -s nullglob
older=()
for file in "$dest"/bwkp-*.kdbx; do
    [[ $file != "$final" && -f $file && ! -L $file ]] || continue
    [[ ${file##*/} =~ ^bwkp-[0-9]{8}T[0-9]{15}Z\.kdbx$ ]] || continue
    older+=("$file")
done
for ((i=0; i <= ${#older[@]} - keep; i++)); do
    rm -- "${older[i]}"
done
```

Only files matching the script's timestamp format count toward retention.
Reserve that naming pattern for this job. Once enough backups exist, each
successful run leaves exactly the requested count. A failed export, move,
ownership change or permission change stops the job before pruning.

## 3. Test and schedule

Run the script manually as root and open the resulting file in KeePassXC
with your database password. Check ownership and permissions before scheduling.

```sh
/usr/local/sbin/bwkp-backup /srv/backups/bwkp root:root 0600
ls -l /srv/backups/bwkp
```

Use `crontab -e` as root. Choose **one** of these lines. The first runs
daily at 02:15 and keeps five backups. The second keeps fourteen.

```cron
15 2 * * * /usr/local/sbin/bwkp-backup /srv/backups/bwkp root:root 0600
15 2 * * * /usr/local/sbin/bwkp-backup /srv/backups/bwkp root:root 0600 14
```

For group access, use an existing trusted group such as `root:backup` with
mode `0640` and grant that group directory traversal and read access.
Monitor cron errors and periodically verify that you can open a backup.
If the server rejects the session, repeat the login and credential steps
using the same KeePass password. The scheduled job never logs in again.
