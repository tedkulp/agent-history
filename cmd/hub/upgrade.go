package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	"github.com/tedkulp/agent-history/internal/service"
)

// upgradeCheckInterval spaces the version checks; upgradeCheckTimeout
// bounds one (hub.md §4.12).
var (
	upgradeCheckInterval = 5 * time.Minute
	upgradeCheckTimeout  = 10 * time.Second
)

// upgradeCheck runs `<exec> version` for the binary the installed service
// definition at svcPath runs, so serve can restart into a new version after
// an upgrade replaces it (hub.md §4.12). Without an installed definition
// nothing would start the Hub again, so there is no check.
func upgradeCheck(svcPath string, log *slog.Logger) func(context.Context) (string, error) {
	exe, err := service.InstalledExec(svcPath)
	if errors.Is(err, fs.ErrNotExist) {
		log.Info("no service installed, not checking for new versions")
		return nil
	}
	if err != nil {
		log.Warn("reading the service definition, not checking for new versions", "err", err)
		return nil
	}
	return func(ctx context.Context) (string, error) { return service.ExecVersion(ctx, exe) }
}

// watchUpgrade runs check every interval, each run bounded by timeout, and
// returns true once it reports a version other than self. A failing check is
// logged at warn and tried again next time. It returns false when ctx ends.
func watchUpgrade(ctx context.Context, log *slog.Logger, check func(context.Context) (string, error), self string, interval, timeout time.Duration) bool {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		v, err := check(checkCtx)
		cancel()
		if ctx.Err() != nil {
			return false
		}
		if err == nil && v == "" {
			err = errors.New("printed no version")
		}
		switch {
		case err != nil:
			log.Warn("checking for a new version, retrying later", "err", err, "retry_in", interval)
		case v != self:
			log.Info("new version "+v+" found, restarting", "version", self)
			return true
		}
	}
}
