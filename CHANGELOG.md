# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
One version covers the Collector and the Hub together (see
[docs/releasing.md](docs/releasing.md)).

## [Unreleased]

## [0.14.2] - 2026-12-18

### Fixed

- The Homebrew cask is published: 0.14.1's release stopped before writing it, so `brew install --cask tedkulp/tap/agent-history` found nothing.

## [0.14.1] - 2026-12-18

### Added

- A Homebrew cask installs both binaries: `brew install --cask tedkulp/tap/agent-history`. `init` and `service install` point the service at Homebrew's `bin/` link, so `brew upgrade` doesn't break it.

## [0.14.0] - 2026-12-18

### Added

- The Hub binary `agent-history-hub` now ships in the release archives for macOS and Linux, next to `agent-history`.
- The Hub catches up a missed daily backup within an hour of waking or starting.
- `agent-history-hub service install` runs the Hub as a launchd or systemd user service, listening on `127.0.0.1:7878`. Its flags also set the backup time (or `--backup-at off`), backup retention, log level, public URL and minimum Collector version, and a re-install keeps them.
- A Hub running as a service restarts itself after its binary is upgraded.

### Changed

- Outside the Docker image, the Hub's default data and backup directories are now under `~/.local/share/agent-history/hub` (or `$XDG_DATA_HOME/agent-history/hub`), for `serve`, `backup` and `reparse` alike. The image still uses `/data` and `/backups`.

### Fixed

- `agent-history-hub backup` and `reparse` stop with an error when there is no `hub.db` in the data directory, instead of creating an empty one.
- Claude Code's `api-request-route` and `call-started` lines no longer raise unknown-type Parse warnings.

## [0.13.4] - 2026-11-27

### Fixed

- Claude Code's `data-flow-incomplete` line no longer raises an unknown-type Parse warning.

## [0.13.3] - 2026-11-21

### Fixed

- Claude Code's `data-flow-records` line no longer raises an unknown-type Parse warning.
- Claude Code's `session-owner` line no longer raises an unknown-type Parse warning.
- Claude Code's `derived-from` line no longer raises an unknown-type Parse warning.
- Codex's `additional_tools` response items (the tool definitions offered to the model) no longer raise an unknown-type Parse warning.

## [0.13.2] - 2026-11-02

### Fixed

- Claude Code's `tools-used` line no longer raises an unknown-type Parse warning.

## [0.13.1] - 2026-10-23

### Fixed

- A forked Claude Code Session's fork note no longer raises a `task-notification` Parse warning or shows as raw tags; it is a compact "⑂ Forked from another session" marker that opens to the note.

## [0.13.0] - 2026-10-20

### Added

- Every web page's header shows the Hub's version and build date on the right (`dev` for a dev build).
- A Session's Transcript header shows its own token total (e.g. `1.2M tokens`), with each Usage field's exact count on hover, updated live.

## [0.12.1] - 2026-10-16

### Fixed

- Claude Code's `api-request`, `api-request-shape` and `api-request-blob` lines no longer raise unknown-type Parse warnings.
- Claude Code's `agents_killed` system line no longer raises an unknown-type Parse warning.
- A Hermes Session's last activity no longer jumps to when Hermes restarted and closed it; existing Hermes Sessions re-parse with the corrected time.

## [0.12.0] - 2026-10-14

### Added

- A Usage page (`/usage`, linked from every page's header) totals tokens across Sessions over the last 7, 30 or 90 days or all time: one tile per Usage field, a daily chart stacked by Usage field, and a breakdown by Source, Machine, Project or model with its own daily chart of the top 5 and the rest as "Other".
- Hermes Sessions report Usage, from Hermes's per-Session token totals.

## [0.11.0] - 2026-10-11

### Changed

- Web search lists the matching Sessions, 20 per page, each with its hit count and its 3 best hits; "+N more" loads the rest in place. Facets count Sessions instead of hits.

## [0.10.0] - 2026-10-10

### Added

- Hermes Agent is a Source: the Collector ships its `cli` and `desktop` Sessions, with their Child Sessions, from `~/.hermes/state.db` (or `$HERMES_HOME`), and the Hub shows them like any other Source.

## [0.9.0] - 2026-10-09

### Changed

- Slash commands other than Housekeeping ones (`/clear`, `/model`, …) show in the Transcript as user Messages: the command name as a chip, its arguments as Markdown. Markers that wrap over several lines are rounded rectangles instead of stretched pills.

## [0.8.0] - 2026-10-09

### Added

- A read-only MCP endpoint at `/mcp` on the Hub lets coding agents such as Claude Code and Codex search past Sessions, list recent ones and read their Transcripts. `AGENT_HISTORY_PUBLIC_URL` sets the base of the web links it returns.

## [0.7.0] - 2026-10-08

### Changed

- Clicking an image in a Transcript opens it full size in an overlay on the page instead of a new tab. Ctrl/Cmd-click or middle-click still opens a new tab.

## [0.6.0] - 2026-10-07

### Added

- A "Hide tool calls" toggle in the Transcript header hides every Tool call, and Messages holding only Tool calls. The choice is remembered in the browser for every Session; a link or search hit to a hidden Tool call still shows just that one.

## [0.5.1] - 2026-09-30

### Fixed

- Claude Code's `continued-in` line (a Session carrying on in another one) no longer raises an unknown-type Parse warning or shows an unknown Part.
- The oldest opencode Sessions, whose session file has no directory, take their Project from their Messages' working directory instead of going to "No project" with a `missing_field` warning.

## [0.5.0] - 2026-09-30

### Added

- An oh-my-pi Tool call shows its intent on its row ("Reading the spec"), with what it acts on beneath it, like a described Claude Code or opencode call.
- A Claude Code `/loop` wakeup or scheduled task firing shows in the Transcript as a pill ("⏰ Claude resuming /loop wakeup"), with the prompt it resumed with behind a toggle.

## [0.4.0] - 2026-09-29

### Added

- A Tool call with a description (Claude Code, opencode) shows the description on its row, with what it acts on (its command, file, pattern or URL) in monospace beneath it.

### Fixed

- Claude Code's Remote Control status line ("/remote-control is active") no longer raises an unknown-type Parse warning.

## [0.3.0] - 2026-09-28

### Added

- Every push to `main` publishes the Hub image as `ghcr.io/tedkulp/agent-history-hub:dev`, for trying unreleased changes. A dev Hub accepts any Collector version.

### Changed

- A Session with no Source title and no typed prompt before its first slash command is titled by that command (`/implement-next 42`) instead of its id. Housekeeping commands such as `/clear`, `/resume` or `/model` are skipped. Claude Code and oh-my-pi Sessions pick this up when they re-parse.
- The "Re-parsing N Sessions…" banner counts down every 3 s instead of only on reload, and says "Re-parse finished · reload" when it's done.
- The feed updates in place instead of showing the "↑ N Sessions updated" pill: a Session parsed from live data moves to the top (or appears there), and the rows you're looking at stay put.

## [0.2.0] - 2026-09-28

### Added

- opencode support: the Collector ships opencode history from `~/.local/share/opencode` (or `XDG_DATA_HOME`, and `OPENCODE_DB` for the database, written by re-running `agent-history init`): each Session exported from opencode's database, read-only without blocking opencode, plus any leftover pre-2026 JSON files. The Hub shows it as Transcripts with Child Sessions, preferring the database when a Session is in both.
- oh-my-pi support: the Collector ships oh-my-pi history from `~/.omp/agent` (or `PI_CODING_AGENT_DIR`, `OMP_PROFILE` or `XDG_DATA_HOME`, written by re-running `agent-history init`), including archived Sessions, and the Hub shows it as Transcripts following the latest branch, with sub-agents as Child Sessions.
- Codex support: the Collector ships Codex history from `~/.codex` (or `CODEX_HOME`, written by re-running `agent-history init`), and the Hub shows it as Transcripts with Child Sessions.
- A forked Session shows "forked from …" in its Transcript header, linking to the Session it came from.
- A Transcript shows a "↑ Top" link once you scroll past its header; it returns to the top and focuses the heading without adding a browser history entry.
- Background task and sub-agent notifications (`<task-notification>`) show in the Transcript as a compact marker with status, summary and usage, linked to the tool call that started the task, instead of raw text in a user bubble. Existing Sessions pick this up when they re-parse.

### Changed

- The sample `compose.yaml` pins the Hub image to its minor version (`v0.2`) instead of `latest`, so `docker compose pull` takes patch releases but not a new minor version.
- Jumping within a Transcript (outline prompts, Tool call and Child Session links) no longer adds a browser history entry per click, so Back leaves the page. The address bar still shows the anchor.

## [0.1.0] - 2026-09-27

### Added

- Collector: ships Claude Code history raw to the Hub, live, with a local
  cache, file watching, debounce, periodic rescans and recovery after a Hub
  outage.
- Collector: `init`, `set-name`, `status` and `sync` commands, a TOML config,
  excluding Sessions by starting directory, and running as a per-user
  launchd or systemd service.
- Collector: install by downloading the release archive into `~/.local/bin`,
  or with mise. The service runs the mise shim when it exists, otherwise the
  binary you ran; `--exec <path>` picks another.
- Collector: reports Layout drift (unclaimed and known-ignored paths),
  restarts itself after an upgrade, and rotates its log on macOS.
- Hub: ingestion API with chunking, replaced records and error codes, and a
  minimum Collector version (`426` for an older Collector). Ingest answers
  `503` while the database stays locked and `507` when the disk is full.
- Hub: a search-first home feed of Sessions from every Machine, with
  Machine, Source, Project and "has warnings" chips and paging. It shows
  "↑ N Sessions updated" when listed Sessions get live data.
- Hub: full-text search across every Transcript, with facets and the
  matching Message highlighted.
- Hub: Transcript pages with tool calls, diffs, images, branches, markers,
  Child Sessions, Parse warnings and `!` shell commands. An open page
  updates in place as its Session gets live data.
- Hub: re-parses Sessions when a parser changes, shows parse failures, and
  reports Machine health.
- Hub: backups before each schema migration, daily scheduled backups
  (`AGENT_HISTORY_BACKUP_AT`, pruned to `BACKUP_KEEP`), and
  `agent-history-hub backup` on demand.
- Hub: clean shutdown on SIGTERM or SIGINT, draining HTTP for up to 10 s and
  checkpointing the database.
- Hub container image, compose file, healthcheck and environment config.
- Release pipeline: CI, GoReleaser archives for the Collector and a
  multi-arch Hub image, published from a version tag.

[Unreleased]: https://github.com/tedkulp/agent-history/compare/v0.14.2...HEAD
[0.14.2]: https://github.com/tedkulp/agent-history/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/tedkulp/agent-history/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/tedkulp/agent-history/compare/v0.13.4...v0.14.0
[0.13.4]: https://github.com/tedkulp/agent-history/compare/v0.13.3...v0.13.4
[0.13.3]: https://github.com/tedkulp/agent-history/compare/v0.13.2...v0.13.3
[0.13.2]: https://github.com/tedkulp/agent-history/compare/v0.13.1...v0.13.2
[0.13.1]: https://github.com/tedkulp/agent-history/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/tedkulp/agent-history/compare/v0.12.1...v0.13.0
[0.12.1]: https://github.com/tedkulp/agent-history/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/tedkulp/agent-history/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/tedkulp/agent-history/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/tedkulp/agent-history/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/tedkulp/agent-history/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/tedkulp/agent-history/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/tedkulp/agent-history/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/tedkulp/agent-history/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/tedkulp/agent-history/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/tedkulp/agent-history/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/tedkulp/agent-history/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/tedkulp/agent-history/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/tedkulp/agent-history/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/tedkulp/agent-history/releases/tag/v0.1.0
