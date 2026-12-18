# Agent History

Gathers your coding-agent conversation history from every machine you use
into one place to browse and search.

A **Collector** runs on each machine. It finds each coding tool's history on
disk and ships it, raw, to one **Hub**. The Hub keeps every record verbatim,
parses it into readable transcripts, and serves a web UI with full-text
search. It never deletes anything.

Supported today: **Claude Code**, **Codex**, **oh-my-pi**, **opencode** and **Hermes Agent**.

## Features

- **One feed for every Machine.** Every session from every tool, newest
  first, filtered by Machine, tool or project.
- **Full-text search** across every transcript, with highlighted matches
  and counts by Machine, tool and project.
- **Readable transcripts.** Markdown and syntax-highlighted code, images,
  tool calls folded into one line each (or hidden entirely), a list of your
  own prompts to jump between, and sub-agent sessions linked from the
  session that started them.
- **Live.** Open pages update as sessions grow; the Collector ships new
  history in the background as soon as it's written.
- **Nothing is lost.** The Hub keeps every original record verbatim and
  never deletes. When an upgrade improves a parser, existing history is
  parsed again automatically.
- **Recall from your agent.** A read-only [MCP endpoint](#mcp-endpoint)
  lets Claude Code or Codex search your past sessions mid-task.
- **Keep projects private.** Sessions from directories you
  [exclude](#keep-a-project-off-the-hub) never leave the Machine.
- **Small to run.** The Hub is one Docker image or one binary run as a
  user service, with SQLite inside, daily backups, and a backup before
  every schema change. The Collector is one binary run as a launchd or
  systemd user service.
- **Or keep it all on one Machine.** Run the Hub next to the Collector on a
  work laptop, listening on loopback only, and no history leaves it.

![The feed: every session from every machine, newest first](docs/images/feed.png)
*The feed: every session from every machine, newest first.*

![Search: matches grouped by session, with the hits highlighted](docs/images/search.png)
*Search: matches grouped by session, with the hits highlighted.*

![A transcript, with tool calls collapsed](docs/images/transcript.png)
*A transcript, with tool calls collapsed.*

> [!WARNING]
> The Hub has no authentication and no TLS. Run it on a private network
> (a VPN such as Tailscale or WireGuard), or put your own reverse proxy in
> front of it. Its [MCP endpoint](#mcp-endpoint) at `/mcp` hands your whole
> history, from every machine, to any agent that can reach the Hub.

## Install

Each release has one archive per platform, holding both programs:
`agent-history` (the Collector) and `agent-history-hub` (the Hub), for
macOS and Linux on `amd64` and `arm64`. Install it on every Machine you use,
whichever way you like.

**[Homebrew](https://brew.sh)**:

```sh
brew install --cask tedkulp/tap/agent-history
```

**[mise](https://mise.jdx.dev)**:

```sh
mise use -g github:tedkulp/agent-history
```

**Download**:

```sh
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m); case $arch in x86_64) arch=amd64;; aarch64) arch=arm64;; esac
curl -fsSL "https://github.com/tedkulp/agent-history/releases/latest/download/agent-history_${os}_${arch}.tar.gz" | tar -xz agent-history agent-history-hub
mkdir -p ~/.local/bin && install -m 755 agent-history agent-history-hub ~/.local/bin/
```

On macOS, download with `curl` as above rather than a browser: a browser
download is quarantined, and Gatekeeper refuses to run the unsigned binary.
If you did use a browser, clear it with
`xattr -d com.apple.quarantine agent-history agent-history-hub`. The
Homebrew cask clears it for you.

### Upgrade

Upgrade the way you installed: `brew upgrade agent-history`,
`mise upgrade`, or download the new archive the same way. For a download,
replace the files with `install -m 755` (or `mv`), never `cp` over them:
Linux refuses to overwrite a running binary ("text file busy"), and on
macOS an in-place overwrite can break it.

You don't restart anything. A running Collector or Hub service notices its
new binary and restarts itself onto it. Upgrade the Hub before the
Collectors.

The services run a path that survives upgrades: the mise shim when it
exists, else Homebrew's `bin/` link, else the binary you ran. So after
switching from one install method to another, remove the old one (for
mise, `mise uninstall github:tedkulp/agent-history`), then run
`agent-history init` and `agent-history-hub service install` again.
`--exec <path>` picks another path.

## Run the Hub

Run one Hub, on the Machine you want all your history to land on. Either:

- **As a user service** on macOS or Linux, no Docker: one command, after
  [installing](#install) the binaries.
- **In Docker**: the image `ghcr.io/tedkulp/agent-history-hub`, for
  `linux/amd64` and `linux/arm64`.

### As a user service

```sh
agent-history-hub service install
```

This installs and starts a launchd agent on macOS or a systemd user unit
on Linux, next to the Collector's. Open `http://127.0.0.1:7878/`. The
database lives in `~/.local/share/agent-history/hub`, with daily backups in
`backups/` there.

It listens on loopback only, which suits
[everything on one Machine](docs/hub-deploy.md#everything-on-one-machine):
a work laptop whose history must not leave it. For Collectors on other
Machines to reach it, run
`agent-history-hub service install --listen 0.0.0.0:7878`, but read the
warning above and
[Listening on the network](docs/hub-deploy.md#listening-on-the-network)
first. Flags set the backup time, retention, log level and more, and a
re-run keeps them; see
[Running the Hub as a service](docs/hub-deploy.md#running-the-hub-as-a-service-no-docker).

### In Docker

Docker Compose and plain Docker both keep the database in `./data` and
daily backups in `./backups`.

#### Before you run it

- **Local disk only.** `./data` must not be on NFS, SMB or any other
  network filesystem; SQLite corrupts or deadlocks there.
  [More](docs/hub-deploy.md#storage-local-disk-only)
- **uid 1000.** The Hub runs as uid/gid 1000, so `data` and `backups` must
  be writable by it. On Linux, if `id -u` isn't 1000, then after the
  `mkdir` below either run `sudo chown -R 1000:1000 data backups`, or run
  the Hub as their owner with `user: "<uid>:<gid>"` in `compose.yaml` or
  `--user "$(id -u):$(id -g)"` on `docker run`. Otherwise the Hub exits at
  start-up with a permission error in the logs. Docker Desktop on macOS
  needs neither.
  [More](docs/hub-deploy.md#file-ownership)
- **Settings are env vars.** The ones you're most likely to set: `TZ`
  (Web UI and backup time zone, default UTC), `AGENT_HISTORY_BACKUP_AT`
  (daily backup time, default `03:00`) and `AGENT_HISTORY_BACKUP_KEEP`
  (daily backups kept, default `7`). Pass them under `environment:` or
  with `-e` on `docker run`.
  [All settings](docs/hub-deploy.md#configuration)

#### Compose

Save this as `compose.yaml` (it is the [`compose.yaml`](compose.yaml) in
this repo):

```yaml
services:
  hub:
    image: ghcr.io/tedkulp/agent-history-hub:v0.14
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data
      - ./backups:/backups
    environment:
      TZ: America/New_York
      # AGENT_HISTORY_BACKUP_KEEP: "7"
    # user: "1000:1000"   # match the owner of ./data and ./backups
```

Then, in the same directory:

```sh
mkdir -p data backups
docker compose up -d
docker compose ps        # STATUS shows "healthy" once the Hub is ready
```

The healthcheck is built into the image, so `compose.yaml` doesn't need
one.

#### Plain Docker

```sh
mkdir -p data backups
docker run -d --name agent-history-hub -p 8080:8080 -v "$PWD/data:/data" -v "$PWD/backups:/backups" --restart unless-stopped ghcr.io/tedkulp/agent-history-hub:v0.14
docker ps --filter name=agent-history-hub   # STATUS shows "(healthy)" once the Hub is ready
```

Either way, open `http://<host>:8080/`. That address is the `--hub` you
give each Collector.

#### Image tags

| Tag | Points at |
|---|---|
| `vX.Y.Z`, e.g. `v0.1.0` | That exact release |
| `vX.Y`, e.g. `v0.1` | The newest `vX.Y.*` patch release |
| `latest` | The newest release |

Pin `vX.Y`: you get bug fixes with each pull, and move to a new minor
version only when you change the tag.

#### Upgrade the image

With Compose:

```sh
docker compose pull && docker compose up -d
```

With plain Docker, pull, remove the container, and run the same
`docker run` command again; the data stays in `./data`:

```sh
docker pull ghcr.io/tedkulp/agent-history-hub:v0.14
docker rm -f agent-history-hub
docker run -d --name agent-history-hub -p 8080:8080 -v "$PWD/data:/data" -v "$PWD/backups:/backups" --restart unless-stopped ghcr.io/tedkulp/agent-history-hub:v0.14
```

To move to a new minor version, change the tag first. An upgrade that
changes the database schema backs it up to `backups/pre-migrate-<n>.db`
first; rolling back, backups and TLS are in
[docs/hub-deploy.md](docs/hub-deploy.md).

## MCP endpoint

The Hub serves a read-only [MCP](https://modelcontextprotocol.io) endpoint
at `/mcp`, so a coding agent can recall your past sessions mid-task: "how
did I fix the sqlite lock last month?", "what did I work on this week?".
Its tools are `search`, `list_sessions` and `get_transcript`; none of them
change anything.

Claude Code:

```sh
claude mcp add --transport http agent-history http://<hub>:8080/mcp
```

Codex, in `~/.codex/config.toml`:

```toml
[mcp_servers.agent-history]
url = "http://<hub>:8080/mcp"
```

Results link to each session's page in the web UI, built from the address
the agent used. Behind a reverse proxy, set `AGENT_HISTORY_PUBLIC_URL`
(see [docs/hub-deploy.md](docs/hub-deploy.md)).

## Set up the Collector

On each Machine, after [installing](#install), point the Collector at the
Hub:

```sh
agent-history init --hub http://<host>:8080
```

`init` writes `~/.config/agent-history/collector.toml`, registers the
Machine with the Hub, and installs a launchd or systemd user service that
keeps shipping new history in the background. For a Hub running as a user
service on the same Machine, the address is `http://127.0.0.1:7878`. Check
on it with:

```sh
agent-history status
```

### Keep a project off the Hub

Add `exclude` globs to `~/.config/agent-history/collector.toml`. A session
whose starting directory matches, and any sub-agent session it starts,
never leaves the Machine:

```toml
exclude = [
  "/Users/me/src/client-secret/**",
]
```

The Collector reads its config only at start, so run
`agent-history service restart` afterwards. Sessions already shipped stay
on the Hub: exclude a project before its first sync. Every setting, including
per-tool `root` and `enabled`, is in
[docs/spec/collector.md](docs/spec/collector.md#23-config-file).

## Develop

You need Go (see `go.mod`) and [just](https://just.systems).

```sh
just check    # gofmt, go vet, go test
just hub      # run a Hub on :8080 with its data in .data/
just collector # ship this Machine's history to that Hub, beside any installed Collector
just build    # build both binaries into bin/
just screenshots # redo the README screenshots from fake history (needs python3, firefox)
```

`just` lists every recipe. The build-ready design lives in
[docs/spec/](docs/spec/README.md), with the vocabulary in
[GLOSSARY.md](GLOSSARY.md). Releases are cut by pushing a tag; see
[docs/releasing.md](docs/releasing.md).

## License

[MIT](LICENSE)
