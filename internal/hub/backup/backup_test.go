package backup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tedkulp/agent-history/internal/hub/config"
)

func TestNames(t *testing.T) {
	at := time.Date(2026, 9, 7, 3, 4, 5, 0, time.UTC)
	if got := ScheduledName(at); got != "hub-20260907.db" {
		t.Errorf("ScheduledName = %q", got)
	}
	if got := ManualName(at); got != "hub-20260907-030405.db" {
		t.Errorf("ManualName = %q", got)
	}
}

func TestNext(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	at := config.TimeOfDay{Hour: 3}
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 9, 7, 2, 59, 0, 0, ny), time.Date(2026, 9, 7, 3, 0, 0, 0, ny)},
		{time.Date(2026, 9, 7, 3, 0, 0, 0, ny), time.Date(2026, 9, 8, 3, 0, 0, 0, ny)},
		{time.Date(2026, 9, 7, 23, 0, 0, 0, ny), time.Date(2026, 9, 8, 3, 0, 0, 0, ny)},
		// Across the end of DST the wall-clock time stays 03:00.
		{time.Date(2026, 10, 31, 12, 0, 0, 0, ny), time.Date(2026, 11, 1, 3, 0, 0, 0, ny)},
	}
	for _, c := range cases {
		if got := Next(c.now, at); !got.Equal(c.want) {
			t.Errorf("Next(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func ls(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestPruneKeepsNewestScheduledOnly(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir,
		"hub-20260901.db", "hub-20260902.db", "hub-20260903.db", "hub-20260904.db",
		"hub-20260901-120000.db", "pre-migrate-1.db", "hub-20260905.db.tmp", "other.db")
	removed, err := Prune(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Errorf("removed %v", removed)
	}
	want := []string{"hub-20260901-120000.db", "hub-20260903.db", "hub-20260904.db", "hub-20260905.db.tmp", "other.db", "pre-migrate-1.db"}
	if got := ls(t, dir); !slices.Equal(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
}

// fakeStore writes an empty file per backup, dated by now when set, or
// fails while err is set.
type fakeStore struct {
	mu    sync.Mutex
	err   error
	now   func() time.Time
	calls []string
}

func (f *fakeStore) Backup(_ context.Context, dst string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, filepath.Base(dst))
	if f.err != nil {
		return f.err
	}
	if err := os.WriteFile(dst, nil, 0o644); err != nil {
		return err
	}
	if f.now != nil {
		at := f.now()
		return os.Chtimes(dst, at, at)
	}
	return nil
}

func (f *fakeStore) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeStore) backups() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func TestRunOnceBacksUpThenPrunes(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "hub-20260901.db", "hub-20260902.db", "hub-20260903.db")
	now := time.Date(2026, 9, 4, 3, 0, 0, 0, time.Local)
	s := &Scheduler{Store: &fakeStore{}, Dir: dir, Keep: 2, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	if err := s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := ls(t, dir), []string{"hub-20260903.db", "hub-20260904.db"}; !slices.Equal(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
}

func TestRunOnceWithKeepZeroKeepsTheNewBackup(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "hub-20260901.db")
	now := time.Date(2026, 9, 4, 3, 0, 0, 0, time.Local)
	s := &Scheduler{Store: &fakeStore{}, Dir: dir, Keep: 0, Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }}
	if err := s.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := ls(t, dir), []string{"hub-20260904.db"}; !slices.Equal(got, want) {
		t.Errorf("left %v, want %v", got, want)
	}
}

// fakeClock is an injected clock: each sleep jumps it to the time waited
// for, until it would pass until, when the sleep blocks forever and idle
// closes.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	until  time.Time
	idle   chan struct{}
	waited []time.Duration
	// onWake, when set, runs with the time just reached, before Run sees it.
	onWake func(now time.Time)
}

func newClock(now, until time.Time) *fakeClock {
	return &fakeClock{now: now, until: until, idle: make(chan struct{})}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waited = append(c.waited, d)
	if c.now.Add(d).After(c.until) {
		close(c.idle)
		return nil
	}
	c.now = c.now.Add(d)
	if c.onWake != nil {
		c.onWake(c.now)
	}
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

// run runs s on c until c reaches its until time.
func run(t *testing.T, s *Scheduler, c *fakeClock) {
	t.Helper()
	s.Now, s.Sleep = c.Now, c.Sleep
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	select {
	case <-c.idle:
	case <-done:
		cancel()
		return
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler never went idle")
	}
	cancel()
	<-done
}

// dated writes a scheduled backup with modification time at.
func dated(t *testing.T, dir, name string, at time.Time) {
	t.Helper()
	touch(t, dir, name)
	if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
		t.Fatal(err)
	}
}

func day(d, h, m int) time.Time { return time.Date(2026, 9, d, h, m, 0, 0, time.Local) }

func scheduler(dir string, st *fakeStore) *Scheduler {
	return &Scheduler{Store: st, Dir: dir, At: &config.TimeOfDay{Hour: 3}, Keep: 7, Log: slog.New(slog.DiscardHandler)}
}

func TestRunKeepsTheDailySchedule(t *testing.T) {
	dir := t.TempDir()
	dated(t, dir, "hub-20260901.db", day(1, 3, 0))
	c := newClock(day(1, 12, 0), day(3, 12, 0))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260902.db", "hub-20260903.db"}; !slices.Equal(got, want) {
		t.Errorf("backups %v, want %v", got, want)
	}
}

func TestRunCatchesUpAMissedBackupAtStart(t *testing.T) {
	dir := t.TempDir()
	dated(t, dir, "hub-20260901.db", day(1, 3, 0))
	touch(t, dir, "hub-20260903-080000.db", "pre-migrate-4.db") // not scheduled: ignored
	c := newClock(day(3, 9, 0), day(3, 9, 30))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260903.db"}; !slices.Equal(got, want) {
		t.Errorf("backups %v, want %v", got, want)
	}
}

func TestRunCatchesUpWhenThereIsNoBackup(t *testing.T) {
	dir := t.TempDir()
	c := newClock(day(3, 9, 0), day(3, 9, 30))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260903.db"}; !slices.Equal(got, want) {
		t.Errorf("backups %v, want %v", got, want)
	}
}

func TestRunCatchesUpAtTheHourlyCheck(t *testing.T) {
	dir := t.TempDir()
	// An earlier catch-up wrote today's file at 01:00, so both 03:00 runs
	// skip and only the hourly check backs up the next day.
	dated(t, dir, "hub-20260902.db", day(2, 1, 0))
	c := newClock(day(2, 1, 30), day(3, 3, 30))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260903.db"}; !slices.Equal(got, want) {
		t.Fatalf("backups %v, want %v", got, want)
	}
	fi, err := os.Stat(filepath.Join(dir, "hub-20260903.db"))
	if err != nil {
		t.Fatal(err)
	}
	if want := day(3, 1, 30); !fi.ModTime().Equal(want) {
		t.Errorf("written at %v, want %v: the first hourly check more than 24 h on", fi.ModTime(), want)
	}
}

func TestRunRetriesAFailedCatchUpAtTheNextHourlyCheck(t *testing.T) {
	dir := t.TempDir()
	dated(t, dir, "hub-20260901.db", day(1, 3, 0))
	c := newClock(day(3, 9, 0), day(3, 11, 30))
	st := &fakeStore{now: c.Now, err: errors.New("disk on fire")}
	c.onWake = func(time.Time) { st.setErr(nil) } // the disk recovers within the hour
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260903.db", "hub-20260903.db"}; !slices.Equal(got, want) {
		t.Errorf("backups %v, want %v: the failed one retried an hour later", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "hub-20260903.db")); err != nil {
		t.Error("no backup written after the failure")
	}
}

func TestRunNeverBacksUpTwiceOnTheSameDay(t *testing.T) {
	dir := t.TempDir()
	dated(t, dir, "hub-20260901.db", day(1, 0, 30))
	// A catch-up at 01:00 writes today's file, so 03:00 skips.
	c := newClock(day(2, 1, 0), day(2, 23, 59))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got, want := st.backups(), []string{"hub-20260902.db"}; !slices.Equal(got, want) {
		t.Errorf("backups %v, want %v", got, want)
	}
}

func TestRunCatchUpNeverRewritesTodaysFile(t *testing.T) {
	dir := t.TempDir()
	// Today's file is more than 24 h old by its time, as after the wall
	// clock steps back: it still counts as today's backup.
	dated(t, dir, "hub-20260903.db", day(2, 8, 0))
	c := newClock(day(3, 9, 0), day(3, 11, 30))
	st := &fakeStore{now: c.Now}
	run(t, scheduler(dir, st), c)
	if got := st.backups(); len(got) != 0 {
		t.Errorf("backups %v, want none", got)
	}
}

func TestRunWithNoBackupTimeIsDisabled(t *testing.T) {
	dir := t.TempDir()
	c := newClock(day(3, 9, 0), day(5, 9, 0))
	st := &fakeStore{now: c.Now}
	s := scheduler(dir, st)
	s.At = nil
	run(t, s, c)
	if got := st.backups(); len(got) != 0 {
		t.Errorf("backups %v, want none", got)
	}
	if len(c.waited) != 0 {
		t.Errorf("waited %v: a disabled scheduler should return at once", c.waited)
	}
}
