# Running the Hub

The Hub ships as the image `ghcr.io/tedkulp/agent-history-hub`. The sample [`compose.yaml`](../compose.yaml) in the repo root runs it:

```sh
mkdir -p data backups
docker compose up -d
docker compose ps        # STATUS shows "healthy" once the Hub is ready
```

Open `http://<host>:8080/` and point each Collector's `hub_url` at the same address.

To run the Hub without Docker, as a launchd or systemd user service on macOS or Linux, see [Running the Hub as a service (no Docker)](#running-the-hub-as-a-service-no-docker). To keep all your history on one Machine, such as a work laptop, see [Everything on one Machine](#everything-on-one-machine).

## Storage: local disk only

`/data` holds `hub.db` and its `hub.db-wal` / `hub.db-shm` files. Put it on a **local disk**. Do not use NFS, SMB or any other network filesystem: SQLite's WAL mode needs shared memory and working file locks, and it corrupts or deadlocks without them.

`/backups` gets the daily backups. Your host's own backup tool can copy it anywhere; every file in it is a consistent SQLite database.

## File ownership

The image runs as uid/gid `1000`. The host directories mounted at `/data` and `/backups` must be writable by that user. Either:

- `sudo chown -R 1000:1000 data backups`, or
- set `user:` in `compose.yaml` to the owner of those directories, e.g. `user: "501:20"` (see `id -u` and `id -g`).

If the Hub can't write `/data`, `serve` exits at start-up with a permission error in `docker compose logs`.

## Configuration

Everything is set with env vars. There is no config file. Each has a matching `serve` flag (`--listen`, `--data`, …) that wins over the env var.

| Env | Default | Meaning |
|---|---|---|
| `AGENT_HISTORY_LISTEN` | `:8080` | Listen address |
| `AGENT_HISTORY_DATA` | `$XDG_DATA_HOME/agent-history/hub`, else `~/.local/share/agent-history/hub` (Linux and macOS). The image sets `/data`. | Directory holding `hub.db` |
| `AGENT_HISTORY_BACKUP_DIR` | `backups` under the default data directory. The image sets `/backups`. | Backup target |
| `AGENT_HISTORY_BACKUP_AT` | `03:00` | Daily backup time in the container's `TZ`. Empty disables scheduled and catch-up backups. |
| `AGENT_HISTORY_BACKUP_KEEP` | `7` | Number of scheduled backups kept |
| `AGENT_HISTORY_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `AGENT_HISTORY_MIN_COLLECTOR_VERSION` | unset | Raises the minimum Collector version the Hub accepts |
| `AGENT_HISTORY_PUBLIC_URL` | unset | Base URL of the web UI, such as `https://history.example.com`, for the links the MCP endpoint returns. Unset, links use the scheme and host each request arrived on. |
| `TZ` | UTC in the image; the Machine's own time zone outside it | Time zone for the Web UI and the backup schedule |

The Docker image sets `AGENT_HISTORY_DATA=/data` and `AGENT_HISTORY_BACKUP_DIR=/backups`, so a container uses its volumes. Outside the image, `serve` creates both directories (mode `0700`) if they are missing, and `agent-history-hub backup` and `reparse` find the same database from a shell as the running Hub.

An invalid value stops `serve` with exit code 1 and names the setting, e.g. `agent-history-hub: AGENT_HISTORY_BACKUP_AT: "3am" is not a time like 03:00`.

If you change `AGENT_HISTORY_LISTEN`, change the port mapping in `compose.yaml` to match. The image's healthcheck reads the same variable.

## Health

`GET /healthz` returns `200 ok` once the Hub has migrated its database and the database answers, and `503` otherwise. The image's `HEALTHCHECK` runs `agent-history-hub healthcheck`, which calls it, so the image needs no curl.

## Backups

Every file the Hub writes to `/backups` is a complete, consistent SQLite database that opens on its own in `sqlite3`. Your host's backup tool can copy the directory at any time.

| File | Written | Pruned |
|---|---|---|
| `hub-YYYYMMDD.db` | Daily at `AGENT_HISTORY_BACKUP_AT`, or within an hour of starting or waking when the newest is more than 24 h old | Only the newest `AGENT_HISTORY_BACKUP_KEEP` are kept (never fewer than the one just written) |
| `hub-YYYYMMDD-HHMMSS.db` | On demand, by `agent-history-hub backup` | Never |
| `pre-migrate-<n>.db` | Before an upgrade migrates the database from schema `n` | Never |

Take a backup now:

```sh
docker compose exec hub agent-history-hub backup
```

A Hub that was off or asleep at `AGENT_HISTORY_BACKUP_AT` catches up: at start and every hour after that, if the newest `hub-YYYYMMDD.db` is more than 24 h old, or there is none, it writes today's now. The scheduled run then skips that day. An empty `AGENT_HISTORY_BACKUP_AT` turns off both the daily backup and the catch-up.

Ingest keeps running while a backup is written. A failed daily or catch-up backup is logged at `error`; the hourly check tries again once the newest `hub-YYYYMMDD.db` is more than 24 h old. It never stops the Hub. The Hub won't migrate the database if it can't write the `pre-migrate` backup first; `serve` exits with the reason instead.

Delete old manual and `pre-migrate` backups yourself once you no longer need them.

## Rolling back an upgrade

Without Docker, see [Rolling back without Docker](#rolling-back-without-docker).

An upgrade that changes the schema writes `pre-migrate-<n>.db` before it migrates. An older image refuses to start on the migrated database, with `database is from a newer Hub; restore a pre-migrate backup to roll back`. To go back:

1. Stop the Hub: `docker compose down`
2. Copy the backup over the database: `cp backups/pre-migrate-<n>.db data/hub.db`, where `<n>` is the newest number
3. Delete the WAL files: `rm -f data/hub.db-wal data/hub.db-shm`
4. Set `image:` in `compose.yaml` to the old version's tag, e.g. `ghcr.io/tedkulp/agent-history-hub:v0.3.1`
5. Start it: `docker compose up -d`

The Hub loses whatever it ingested after the upgrade. Each Collector's next reconcile against the Hub's manifest re-sends what is still in its Sources on disk.

## Stopping

`docker compose stop` sends `SIGTERM`. The Hub stops accepting connections, gives in-flight requests up to 10 s, lets the parse worker finish its current write, folds the WAL back into `hub.db`, and exits `0`. Every chunk the Hub acked is kept. The default compose stop timeout of 10 s is usually enough; raise `stop_grace_period` if your Hub is busy.

## TLS

The Hub speaks plain HTTP. For TLS, put a reverse proxy in front of it. With [Caddy](https://caddyserver.com/), which fetches a certificate on its own:

```caddyfile
history.example.com {
	reverse_proxy hub:8080
}
```

Run Caddy in the same compose project so it reaches the Hub as `hub`, and drop the Hub's `ports:` mapping so only Caddy is exposed. Collectors then use `hub_url = "https://history.example.com"`.

Each open Transcript page, and the feed's first page, keeps one connection to the Hub for live updates. Over plain HTTP/1.1 a browser allows about 6 connections per host, so with 6 such tabs open a 7th page waits. Caddy serves HTTP/2 by default, which removes the limit.

## Litestream (optional)

The built-in daily backups are enough for most setups. If you want continuous replication of `hub.db` to S3-compatible storage, [Litestream](https://litestream.io/) works alongside the Hub as a sidecar container that mounts the same `/data` volume. It is not built into the image.

## Building the image locally

```sh
just image                                   # builds agent-history-hub:dev for this machine's arch
```

Then set `image: agent-history-hub:dev` in `compose.yaml`. The `Dockerfile` does not compile Go: it copies a prebuilt `linux/<arch>/agent-history-hub` from the build context, which is how GoReleaser builds the published multi-arch image.

## Running the Hub as a service (no Docker)

On macOS and Linux, the Hub also runs without Docker, as a per-user service: a launchd agent on macOS, a systemd user unit on Linux. It has its own name (`com.tedkulp.agent-history-hub` / `agent-history-hub.service`), so it runs next to the Collector's service. System-wide (root) services are not supported.

### Install

`agent-history-hub` ships in the same release archive as the Collector, `agent-history_<os>_<arch>.tar.gz`, for macOS and Linux on `amd64` and `arm64`. Install it one of three ways.

With [Homebrew](https://brew.sh), from the `tedkulp/tap` tap:

```sh
brew install --cask tedkulp/tap/agent-history
```

The cask installs both binaries and clears the macOS quarantine flag on them.

Or download the archive yourself:

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m); case $arch in x86_64) arch=amd64;; aarch64) arch=arm64;; esac
curl -fsSL "https://github.com/tedkulp/agent-history/releases/latest/download/agent-history_${os}_${arch}.tar.gz" | tar -xz agent-history agent-history-hub
mkdir -p ~/.local/bin && install -m 755 agent-history agent-history-hub ~/.local/bin/
```

On macOS, use `curl` as above rather than a browser: Gatekeeper refuses to run a quarantined, unsigned binary. If you did use a browser, run `xattr -d com.apple.quarantine agent-history-hub`.

Or use [mise](https://mise.jdx.dev):

```sh
mise use -g github:tedkulp/agent-history
```

mise makes a shim for every executable in the archive, so this installs `agent-history-hub` as well as `agent-history`.

Then install and start the service:

```sh
agent-history-hub service install
```

It prints `installed and started <definition path>, listening on 127.0.0.1:7878`. Open `http://127.0.0.1:7878/`. On Linux, `install` also runs `loginctl enable-linger $USER` so the Hub keeps running after you log out; if that fails, it prints the command for you to run.

### `service install` flags

| Flag | Default | Meaning |
|---|---|---|
| `--listen <addr>` | The installed value, else `127.0.0.1:7878` | Listen address. `127.0.0.1:7878` is loopback only; see [Listening on the network](#listening-on-the-network) before changing it. |
| `--data <dir>` | The installed value, else `$AGENT_HISTORY_DATA` if set in your shell, else `$XDG_DATA_HOME/agent-history/hub`, else `~/.local/share/agent-history/hub` | Directory holding `hub.db` |
| `--backup-dir <dir>` | The installed value, else `$AGENT_HISTORY_BACKUP_DIR` if set in your shell, else `backups` under the default data directory | Backup target |
| `--backup-at <HH:MM\|off>` | The installed value, else `$AGENT_HISTORY_BACKUP_AT` if set in your shell, else `03:00` | Daily backup time. `off` turns off scheduled and catch-up backups. |
| `--backup-keep <n>` | The installed value, else `$AGENT_HISTORY_BACKUP_KEEP` if set in your shell, else `7` | Number of scheduled backups kept |
| `--log-level <level>` | The installed value, else `$AGENT_HISTORY_LOG_LEVEL` if set in your shell, else `info` | `debug`, `info`, `warn` or `error` |
| `--public-url <url>` | The installed value, else `$AGENT_HISTORY_PUBLIC_URL` if set in your shell, else unset | Base URL for the links the MCP endpoint returns |
| `--min-collector-version <version>` | The installed value, else `$AGENT_HISTORY_MIN_COLLECTOR_VERSION` if set in your shell, else unset | Raises the minimum Collector version the Hub accepts |
| `--exec <path>` | The mise shim `$MISE_DATA_DIR/shims/agent-history-hub` if it exists, else Homebrew's `bin/agent-history-hub` link when you ran the cask's binary, else the binary you ran | The path the service runs. Without `--exec`, `install` refuses to use a versioned mise install path, because the next `mise upgrade` would remove it. |

`--data` and `--backup-dir`, or the variables they default to, are made absolute. The settings are written into the service definition; there is no config file. To change one, run `service install` again with just that flag: it rewrites the definition and restarts the service, and a flag you leave out keeps the value already installed, even over your shell's variable. To reset a setting to its default instead, pass the flag empty, as in `--listen=""`, `--data=""` or `--backup-dir=""`: the default is then what a first install would use. If the installed definition can't be read, `install` stops with an error naming it and changes nothing. The last five flags set the matching settings in [Configuration](#configuration) and work the same way, except that your shell's variable counts when it is set at all, even empty, and that it applies only when nothing is installed or the flag is given empty, as in `--public-url=""`. `--backup-at off` writes an empty `AGENT_HISTORY_BACKUP_AT`, so backups stay off across re-installs until you pass another time. `install` checks every value, whether from a flag, the installed definition or your shell, as `serve` does, and writes nothing if one is invalid. The daily backup runs in the Machine's own time zone.

`install` picks the mise shim when it exists, so after moving from mise to a manual install, remove the shim (`mise uninstall github:tedkulp/agent-history`) or pass `--exec`, then run `service install` again.

The other service commands:

| Command | Does |
|---|---|
| `agent-history-hub service start` / `stop` / `restart` | Start, stop or restart the service. `stop` shuts the Hub down cleanly, as in [Stopping](#stopping). |
| `agent-history-hub service status` | The service manager's report. It adds "service definition outdated, run `agent-history-hub service install`" when a newer binary has a newer template; run `service install` again to rewrite it, which keeps your settings. |
| `agent-history-hub service uninstall` | Stops the service and removes its definition. The database and backups stay. |

### Paths, listen address and logs

| What | Where |
|---|---|
| Database | `~/.local/share/agent-history/hub/hub.db`, or under `$XDG_DATA_HOME/agent-history/hub` when it is set |
| Backups | `backups/` in the same directory |
| Listen address | `127.0.0.1:7878` |
| Service definition | macOS: `~/Library/LaunchAgents/com.tedkulp.agent-history-hub.plist`. Linux: `~/.config/systemd/user/agent-history-hub.service`, or under `$XDG_CONFIG_HOME` |
| Logs | macOS: `~/.local/state/agent-history/hub.log`, or under `$XDG_STATE_HOME`. Linux: `journalctl --user -u agent-history-hub` |

`serve` creates the data and backup directories with mode `0700` when they are missing. The [local disk rule](#storage-local-disk-only) applies here too. `install` copies `MISE_DATA_DIR`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME` and `XDG_STATE_HOME` into the definition when they are set in the shell you run it from.

To check the Hub is up:

```sh
AGENT_HISTORY_LISTEN=127.0.0.1:7878 agent-history-hub healthcheck && echo healthy
```

### Backups without Docker

The Hub writes the same files as in [Backups](#backups), to the backup directory above. Take one now from a shell on the same Machine:

```sh
agent-history-hub backup
```

`backup` and `reparse` find the service's database by the same defaults. If you installed with `--data` or `--backup-dir`, pass the same flags to them, or export `AGENT_HISTORY_DATA` and `AGENT_HISTORY_BACKUP_DIR`. When there is no `hub.db` where they look, they stop with "no Hub database at <path>" instead of creating an empty one.

A laptop that is asleep at `03:00` still gets its daily backup: the Hub writes today's within an hour of waking or starting. Your Machine's own backup tool can copy the backup directory at any time.

### Upgrades

Upgrade both binaries the way you installed them: `brew upgrade agent-history`, `mise upgrade`, or download the new archive and `install -m 755 agent-history agent-history-hub ~/.local/bin/` (or `mv` them into place). Never `cp` over a binary: Linux refuses to overwrite a running one ("text file busy"), and on macOS an in-place overwrite can break it.

You don't restart anything. Every 5 minutes the Hub runs `<path> version` on the path its service runs. When the version differs from its own, it logs `new version X found, restarting`, shuts down as on `service stop`, and launchd or systemd starts the new binary. An upgrade that changes the schema writes `pre-migrate-<n>.db` before it migrates. The Collector restarts onto its new binary within one rescan. To restart the Hub at once, run `agent-history-hub service restart`.

The check runs only in a Hub the service started: the service definition sets `AGENT_HISTORY_SERVICE=1`, and `serve` checks only when it sees it. A `serve` you start by hand, even next to an installed service, never checks and keeps running. Give it its own `--listen` and `--data` so it doesn't clash with the service.

### Rolling back without Docker

An older binary refuses to start on a database a newer one migrated, with `database is from a newer Hub; restore a pre-migrate backup to roll back`. To go back:

1. Stop the Hub: `agent-history-hub service stop`
2. Copy the backup over the database, where `<n>` is the newest number:
   `cp ~/.local/share/agent-history/hub/backups/pre-migrate-<n>.db ~/.local/share/agent-history/hub/hub.db`
3. Delete the WAL files: `rm -f ~/.local/share/agent-history/hub/hub.db-wal ~/.local/share/agent-history/hub/hub.db-shm`
4. Put the old binary back. From the old release's archive (`https://github.com/tedkulp/agent-history/releases/download/vX.Y.Z/agent-history_<os>_<arch>.tar.gz`): `install -m 755 agent-history-hub ~/.local/bin/`. Under mise: `mise use -g github:tedkulp/agent-history@X.Y.Z`, which moves the Collector back too.
5. Start it: `agent-history-hub service start`

Use your own paths if you installed with `--data` or `--backup-dir`. Stop the service before step 4: a running Hub would notice the old binary, restart into it, and the old binary would refuse the migrated database until you restore the backup.

The Hub loses whatever it ingested after the upgrade. Each Collector's next reconcile re-sends what is still in its Sources on disk.

## Everything on one Machine

To keep all your history on one Machine, such as a work laptop, run the Hub and the Collector there side by side. Install both binaries as in [Install](#install), then:

```sh
agent-history-hub service install
agent-history init --hub http://127.0.0.1:7878
```

Open `http://127.0.0.1:7878/`. For the [MCP endpoint](../README.md#mcp-endpoint), use `http://127.0.0.1:7878/mcp`.

History stays on the Machine:

- **The Hub makes no outbound connections.** It never phones home, checks for updates over the network or downloads anything. Its upgrade check runs the local binary's `version`, and the Web UI's scripts and styles are served by the Hub itself. One caveat: a Transcript whose Markdown embeds a remote image (`![](https://…)`) makes your browser fetch that image when you open the page, as any Markdown viewer would.
- **It listens on loopback only** (`127.0.0.1:7878`), so nothing else on the network can connect to it.
- **The Collector sends history only to its `hub_url`**, here the Hub on the same Machine.

### Listening on the network

`agent-history-hub service install --listen 0.0.0.0:7878` makes the Hub reachable from other machines, for example so Collectors elsewhere can ship to it. The Hub has no authentication: anyone who can reach that port can read every Transcript, in the Web UI and through `/mcp`, and can register a Machine and upload to it. History then no longer stays on the Machine. Do it only on a network you trust, such as a VPN, and see [TLS](#tls). To go back to loopback, run `service install --listen=""`.
