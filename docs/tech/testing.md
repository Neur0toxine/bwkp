# Testing

`test:unit` runs race-enabled Go tests and Rust workspace tests. Conversion is
table-driven and exercises hierarchy, fields, TOTP, passkeys, SSH keys,
attachments, history, archive/trash, and deterministic output.
Login tests cover typed two-factor and new-device challenges, including a
new-device retry followed by authenticator 2FA. Rust tests verify the distinct
`newDeviceOtp` identity parameter, the token endpoint's snake_case OAuth fields,
CLI device metadata, and form encoding.

`test:native` builds KeePassXC 2.8.0 and the Bitwarden SDK adapter, then runs
Go with the `native` build tag. Its KDBX test writes and reopens through the
linked core and independently invokes the installed KeePassXC CLI. A database
written with Argon2id version 0x10 checks legacy KDBX compatibility.

`test:e2e` starts a pinned Vaultwarden 1.36.0 compose project and registers
isolated source and destination accounts. It exports login, note, card,
identity, and SSH records plus multiple attachments into a real KDBX, edits
that database with KeePassXC CLI, then imports it through `bwkp`. It verifies
secure-note fallback for a generic unsupported KeePassXC entry and exercises
skip, update, delete, and duplicate conflict modes against the live destination
vault. Newer structured SDK types are covered in pure mapping tests because the
pinned Vaultwarden server does not accept them.

The import fixture includes a root-level entry and moves a previously grouped
login directly under `Personal`. The suite checks that creation, in-place
update and replacement leave these items without a destination folder.

The suite is a separate Go module under `test/e2e`. Its test cases run
sequentially and use the Go testing lifecycle for disposable TLS certificates,
the Compose service, the WAF fixture, command timeouts, and teardown.

The identity fixture omits legacy password-reset flags from successful login
responses and checks that a refresh-shaped reply produces a controlled error
in the release binary.

The server is fronted by a small WAF fixture which returns HTTP 401 when an
attachment or mutation lacks the official Bitwarden CLI user-agent, client
name, client version, and device type headers. Rust unit tests also assert all
four headers on the native attachment request. Attachment bytes are compared
in both transfer directions.

`coverage` gates the testable Go core packages at 70%. Native SDK code is gated
by its integration/e2e behavior because line coverage across cgo and C++/Rust
static libraries would be misleading. Every native build also checks the
uncompressed executable's dependency table before optional UPX packing, so
compression cannot disguise an unexpected shared-library dependency.

Session tests run login with authenticator verification, then use the same
base64 value in separate export processes through both the environment and
the flag. The fixture moves the saved access-token expiry into the past to
exercise renewal. A rejected refresh must leave the previous KDBX unchanged.
A separate destination session exercises import with only the input path.

## Cron image

On Linux amd64 and arm64 with Docker Buildx and Compose 2.30 or later, run:

```sh
BWKP_CRON_ARTIFACT=dist BWKP_CRON_TEST_IMAGE=bwkp-cron:dev \
  go tool mage build test:cron test:e2e
```

`test:cron` builds the image and checks the wrapper with a fake exporter in an
isolated container. It tests configuration, filename safety, locking, rotation,
Compose environment handling and graceful shutdown during a real scheduled
job. Allow up to a minute for the scheduler to start the job.

With `BWKP_CRON_TEST_IMAGE` set, the e2e suite runs the source login in that
image and verifies two container backups with KeePassXC, using the embedded and
overridden passwords. This test needs a local Linux Docker daemon with host
networking to reach the WAF fixture. Use only a trusted local image.
