# Security model

`bwkp` is stateless. Neither direction persists a Bitwarden session, device
token, plaintext JSON, decrypted attachment, or configuration file. During
export, the only disk output is a permission-restricted encrypted KDBX
candidate and its final atomic rename. Import creates no local output.

Only `bwkp login` emits reusable credentials to stdout. Its base64 output
contains access and refresh tokens, account and endpoint information, vault
key material and the KDBX password. It excludes the Bitwarden master password,
one-time codes, key files and vault contents. Treat it as a trusted secret.
Base64 supplies neither confidentiality nor authenticity. A substituted
session can change the target account and server. Restrict access to the
job environment and disable shell tracing. Transfers never persist renewed
tokens or emit the session. Replace rejected sessions through fresh login.

The optional cron container reads a user-managed session from its environment.
Protect `config/.env` as a plaintext full-access credential. Docker administrators
and anyone able to inspect container configuration can retrieve it. Keep this
file separate from backups and use `--log-driver none` for interactive login.
The scheduler writes a fixed command and the schedule to its crontab. The job
passes any database password override through an anonymous pipe, suppresses
vault-specific CLI output and rotates only indexed snapshots. Protect the
backup directory and its index against modification by other users.

Interactive passwords are read without terminal echo or from files checked for restrictive
Unix permissions. Go and Rust buffers are cleared on normal return where their
runtimes permit it. This is defense in depth, not a guarantee against runtime,
allocator, swap, core-dump, or privileged process inspection.

The Rust ABI owns SDK sessions and allocations. Go receives opaque handles and
copies returned buffers before invoking the matching free function. The C++ ABI
has a separate allocator/free pair. Both boundaries catch language failures.

Database verification uses the same statically linked KeePassXC reader that
wrote the file, with the selected password/key file, before replacement. CI
also opens and inventories output with a separately installed KeePassXC CLI.

Vaultwarden attachment URLs are signed, unauthenticated `/attachments/...`
URLs and are fetched without the account bearer token. The download request
does carry the official Bitwarden CLI user-agent and platform headers so that
client-aware reverse proxies and WAF policies treat it consistently with API
requests.

Import reads KDBX through the pinned KeePassXC reader and keeps the decrypted
tree in memory. Record encryption and attachment encryption use the official
Bitwarden SDK. Mutation and attachment-upload requests carry the official CLI
user-agent plus mandatory client name, version, and platform device headers.
Import completes conversion, folder resolution, and conflict detection before
the first mutation, but remote mutations are not transactional: a network or
server failure can leave earlier planned changes applied. Re-running with the
default `skip` policy is safe for items that were already created.
