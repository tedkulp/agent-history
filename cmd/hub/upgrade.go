package main

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// upgradeCheckInterval spaces the version checks (hub.md §4.12); tests
// shorten it.
var upgradeCheckInterval = 5 * time.Minute

// upgradeCheckTimeout bounds one version check.
const upgradeCheckTimeout = 10 * time.Second

// watchUpgrade runs check, from service.VersionCheck, every interval, each run bounded by timeout, and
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
