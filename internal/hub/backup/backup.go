// Package backup names, schedules and prunes the Hub's backup files
// (hub.md §4.8). The copy itself is store.Backup.
package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/tedkulp/agent-history/internal/hub/config"
)

// scheduledGlob matches scheduled backups only: manual backups
// (hub-YYYYMMDD-HHMMSS.db) and pre-migrate-*.db never match it.
const scheduledGlob = "hub-????????.db"

// ScheduledName is the file name of the scheduled backup taken at t.
func ScheduledName(t time.Time) string { return t.Format("hub-20060102.db") }

// ManualName is the file name of an `agent-history-hub backup` taken at t.
func ManualName(t time.Time) string { return t.Format("hub-20060102-150405.db") }

// Next is the first time after now at the wall-clock time at, in now's
// location.
func Next(now time.Time, at config.TimeOfDay) time.Time {
	y, m, d := now.Date()
	next := time.Date(y, m, d, at.Hour, at.Minute, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(y, m, d+1, at.Hour, at.Minute, 0, 0, now.Location())
	}
	return next
}

// Prune deletes all but the newest keep scheduled backups in dir and returns
// the paths it deleted.
func Prune(dir string, keep int) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, scheduledGlob))
	if err != nil {
		return nil, err
	}
	slices.Sort(files) // YYYYMMDD sorts oldest first
	var removed []string
	var errs []error
	for _, f := range files[:max(len(files)-keep, 0)] {
		if err := os.Remove(f); err != nil {
			errs = append(errs, err)
			continue
		}
		removed = append(removed, f)
	}
	return removed, errors.Join(errs...)
}

// Store is the part of the store a backup needs.
type Store interface {
	Backup(ctx context.Context, dst string) error
}

// CheckEvery is how often the Scheduler checks for a missed daily backup.
const CheckEvery = time.Hour

// MaxAge is how old the newest scheduled backup may get before the Scheduler
// catches up.
const MaxAge = 24 * time.Hour

// Scheduler takes the daily backup at At, and catches up a missed one: at
// start and every CheckEvery it backs up now if the newest scheduled backup
// is older than MaxAge, or there is none (hub.md §4.8). Run does one thing
// at a time, so two backups never overlap.
type Scheduler struct {
	Store Store
	Dir   string
	At    *config.TimeOfDay // nil turns off the schedule and the catch-up
	Keep  int
	Log   *slog.Logger
	Now   func() time.Time // time.Now when nil
	// Sleep returns a channel that fires after d; time.After when nil.
	Sleep func(d time.Duration) <-chan time.Time
}

func (s *Scheduler) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Run takes the scheduled and catch-up backups until ctx is done. A failure
// is logged and the next hourly check tries again. With no At it returns at
// once.
func (s *Scheduler) Run(ctx context.Context) {
	if s.At == nil {
		return
	}
	sleep := time.After
	if s.Sleep != nil {
		sleep = s.Sleep
	}
	now := s.now()
	s.catchUp(ctx, now)
	nextSched := Next(now, *s.At)
	nextCheck := now.Add(CheckEvery)
	for {
		now = s.now()
		select {
		case <-ctx.Done():
			return
		case <-sleep(earlier(nextSched, nextCheck).Sub(now)):
		}
		now = s.now()
		// A timer that fires early (the wall clock went back) waits again.
		if !now.Before(nextSched) {
			s.scheduled(ctx, now)
			// From the last scheduled time too, so it can't repeat a day.
			nextSched = Next(later(now, nextSched), *s.At)
		}
		if !now.Before(nextCheck) {
			s.catchUp(ctx, now)
			nextCheck = now.Add(CheckEvery)
		}
	}
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// scheduled takes the backup due at At, unless a catch-up already wrote
// today's file.
func (s *Scheduler) scheduled(ctx context.Context, now time.Time) {
	dst := filepath.Join(s.Dir, ScheduledName(now))
	if _, err := os.Stat(dst); err == nil {
		s.Log.Info("skipped scheduled backup: already written today", "path", dst)
		return
	}
	if err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
		s.Log.Error("scheduled backup failed", "err", err)
	}
}

// catchUp backs up now if the newest scheduled backup is older than MaxAge,
// or there is none.
func (s *Scheduler) catchUp(ctx context.Context, now time.Time) {
	newest, err := s.newest()
	if err != nil {
		s.Log.Error("catch-up backup failed", "err", err)
		return
	}
	if !newest.IsZero() && now.Sub(newest) <= MaxAge {
		return
	}
	s.Log.Info("catching up a missed backup", "last", newest)
	if err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
		s.Log.Error("catch-up backup failed", "err", err)
	}
}

// newest is when the newest scheduled backup was written, or zero if there
// is none.
func (s *Scheduler) newest() (time.Time, error) {
	files, err := filepath.Glob(filepath.Join(s.Dir, scheduledGlob))
	if err != nil {
		return time.Time{}, err
	}
	var newest time.Time
	for _, f := range files {
		fi, err := os.Stat(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return time.Time{}, err
		}
		newest = later(newest, fi.ModTime())
	}
	return newest, nil
}

// RunOnce takes today's scheduled backup, then prunes old ones. The backup
// it just wrote is always kept, even with Keep 0.
func (s *Scheduler) RunOnce(ctx context.Context) error {
	start := time.Now()
	dst := filepath.Join(s.Dir, ScheduledName(s.now()))
	if err := s.Store.Backup(ctx, dst); err != nil {
		return err
	}
	s.Log.Info("wrote backup", "path", dst, "duration", time.Since(start))
	removed, err := Prune(s.Dir, max(s.Keep, 1))
	for _, f := range removed {
		s.Log.Info("pruned backup", "path", f)
	}
	if err != nil {
		return fmt.Errorf("pruning backups: %w", err)
	}
	return nil
}
