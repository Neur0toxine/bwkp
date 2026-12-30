# Scheduled backups with Docker

Use the `bwkp-cron` image on a trusted Linux amd64 or arm64 host. It runs
`bwkp export` on a schedule and keeps the five most recent successful
snapshots by default. Choose either Docker Compose 2.30+ or plain Docker.

To try a local build from the repository before a release, run
`go tool mage cronImage` and `export BWKP_IMAGE=bwkp-cron:dev` in your shell
for Compose. Use `bwkp-cron:dev` as the image name in the Docker commands below.

**Protect the session like a vault key.** Anyone with the session can read
and change your vault and recover the original KeePass password. The session
is base64 encoded. Docker administrators can read container environment
variables, and `config/.env` stores them in plaintext. Keep that file off
shared storage and out of backups. Avoid tracing, recording your login
terminal or sharing `docker inspect` and `docker compose config` output.
See [host cron with encrypted credentials](cron-backups.md) for another setup.

## 1. Prepare the host

Copy [compose.yaml](../../compose.yaml) and
[config/.env.example](../../config/.env.example) into a private directory,
keeping the `config/` subdirectory. Run the following once from that directory.

```sh
umask 077
mkdir -p backups
chmod 700 backups config
cp -n config/.env.example config/.env
chmod 600 config/.env
```

The image runs as UID and GID 1000 by default. Give that user write access
to `backups/`, or set `user: "1234:1234"` under the Compose service or pass
`--user 1234:1234` to Docker using your own numeric IDs. Use one private
directory per vault on a filesystem that supports file locking and atomic
renames. Keep the directory writable only by trusted users.

## 2. Log in once

```sh
docker run --rm -it --log-driver none ghcr.io/neur0toxine/bwkp-cron:latest \
  login --region us --email alice@example.com
```

For Bitwarden EU use `--region eu`. For Vaultwarden replace `--region us`
with `--server https://vault.example.com`. Use an address reachable from the
container. Complete any verification prompts and choose a separate KeePass
database password. Save that password independently of the backup host and
vault so you can recover your data.

Copy only the value following `Session: ` into `BWKP_SESSION` in
`config/.env`. Use one literal `KEY=value` per line without shell quotes.
Never source the file. The same file works with both commands below.

| Setting | Meaning |
| --- | --- |
| `BWKP_SESSION` | Required. The complete base64 value from login, on one line. |
| `BWKP_CRONTAB` | Required for scheduling. Five fields in minute, hour, day of month, month, weekday order. `15 2 * * *` runs daily at 02:15. The image adds the command. |
| `BWKP_SNAPSHOTS_COUNT` | Positive integer, default `5`. |
| `BWKP_FILENAME_TEMPLATE` | Default `%Y-%m-%d_%H-%M-%S_vault-export.kdbx`. |
| `BWKP_DATABASE_PASSWORD` | Empty or omitted uses the login password for KeePass. A nonempty value overrides it for new exports only. |
| `TZ` | Timezone for scheduling and filenames, default `UTC`. For example, `Europe/Berlin`. |

Use letters, digits, underscores, dots and hyphens in the filename. Include
at least one of `%Y`, `%m`, `%d`, `%H`, `%M`, `%S` or `%s`. Names must end in
`.kdbx` and cannot start with a dot or include a directory. Both
`vault-export-%s.kdbx` and `vault-export-$(date +%s).kdbx` use Unix seconds.
The wrapper interprets the date notation without executing shell commands.
Use `%s` to avoid collisions when local clocks move back.

## 3. Test and start the scheduler

**Docker Compose**

```sh
docker compose run --rm bwkp-cron backup
docker compose up -d
docker compose logs -f bwkp-cron
```

**Docker CLI**

```sh
docker run --rm --env-file config/.env -v "$PWD/backups:/backups" \
  ghcr.io/neur0toxine/bwkp-cron:latest backup

docker run -d --name bwkp-cron --restart unless-stopped --stop-timeout 300 \
  --env-file config/.env -v "$PWD/backups:/backups" \
  ghcr.io/neur0toxine/bwkp-cron:latest
docker logs -f bwkp-cron
```

Open the manual backup in KeePassXC with the chosen password and check its
contents. Repeat this check periodically. The scheduler waits for the next
scheduled time. To pin a release, replace `latest` with its `vX.Y.Z` tag.

## Operation and recovery

- The wrapper locks the directory for export and rotation. An active backup
  or a filename collision prevents another export. A failed export never
  prunes older snapshots. The scheduler retries at the next scheduled time.
- Keep the hidden `.bwkp-snapshots` index with the backups. It tracks creation
  order across restarts and template changes. Unlisted files stay untouched.
  If the index is lost, review older files manually. A reduced count takes
  effect after the next successful export.
- Monitor job failures. Backup logs suppress raw CLI output to protect vault
  data. Check permissions, available disk space and server connectivity.
  If the server rejects the session, repeat login and replace `BWKP_SESSION`.
  Preserve the passwords for older files when changing passwords.
- After editing the environment file, use `docker compose up -d --force-recreate`
  or stop and remove the named Docker container and repeat the detached run
  command. Restarting an existing container keeps its original environment.
- Allow enough shutdown time for active exports. Both examples allow five
  minutes. Increase the timeout if a large vault takes longer.
