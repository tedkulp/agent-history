# The Hub binary ships in the Collector's release archive

To run a Hub natively as a per-user service (on a work laptop whose history must not leave the Machine), the Hub needs a darwin and linux binary that people can install. We decided to put `agent-history-hub` inside the existing `agent-history_<os>_<arch>.tar.gz` next to `agent-history`, rather than publish a separate archive or merge the two programs. mise's `github:` backend makes a shim for every executable in the archive, so `mise use -g github:tedkulp/agent-history` gives both binaries with no extra config, and every Machine that runs only a Collector carries an unused Hub binary on purpose.

## Considered Options

- **Separate `agent-history-hub_<os>_<arch>.tar.gz` in the same release**: keeps Collector installs lean, and mise's auto-pick still chooses the Collector archive. But every Hub user has to add a `[tool_alias]` with `matching = "hub"` to their mise config, and two entries for the same `github:` repo with different `matching` values don't work.
- **Fold the Hub into the Collector binary (`agent-history hub serve`)**: one binary and one service package. But the Collector would carry every parser and the web UI, and the Docker image, healthcheck and docs would all change.

## Consequences

- The Hub and the Collector are two services (`com.tedkulp.agent-history-hub` / `agent-history-hub.service` next to the Collector's), sharing one service-definition package.
- Both files need their exec bit set in the archive, and must sit in the same directory, so mise shims both.
- The Docker image is unchanged: it still copies the linux Hub binary.
