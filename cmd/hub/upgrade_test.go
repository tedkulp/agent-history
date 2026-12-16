package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tedkulp/agent-history/internal/buildinfo"
	"github.com/tedkulp/agent-history/internal/service"
)

// syncBuffer is a log sink safe to read while the watcher writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// installFakeService points HOME and XDG_CONFIG_HOME at a temporary
// directory and writes a Hub service definition there running a script that
// prints version.
func installFakeService(t *testing.T, version string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	exe := filepath.Join(home, "agent-history-hub")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho "+version+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := serviceManager(home)
	d := service.Definition{Exec: exe, Home: home, LogPath: filepath.Join(home, "hub.log")}
	body := service.Hub.Unit(d)
	if m.OS == "darwin" {
		body = service.Hub.Plist(d)
	}
	os.MkdirAll(filepath.Dir(m.Path()), 0o755)
	if err := os.WriteFile(m.Path(), body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func shortUpgradeInterval(t *testing.T) {
	old := upgradeCheckInterval
	upgradeCheckInterval = 20 * time.Millisecond
	t.Cleanup(func() { upgradeCheckInterval = old })
}

func TestServeExitsCleanlyWhenTheServiceBinaryIsUpgraded(t *testing.T) {
	shortUpgradeInterval(t)
	installFakeService(t, "99.0.0")
	data, backups := t.TempDir(), t.TempDir()
	addr := freeAddr(t)
	errc := make(chan error, 1)
	go func() {
		errc <- serve([]string{"--listen", addr, "--data", data, "--backup-dir", backups, "--backup-at", ""})
	}()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("serve returned %v, want nil (exit 0)", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve didn't exit after the service binary's version changed")
	}
	// The shutdown checkpoint ran: the WAL is empty or gone.
	if fi, err := os.Stat(filepath.Join(data, "hub.db-wal")); err == nil && fi.Size() != 0 {
		t.Fatalf("hub.db-wal is %d bytes after shutdown", fi.Size())
	}
}

func TestServeKeepsRunningWhenTheServiceBinaryIsTheSameVersion(t *testing.T) {
	shortUpgradeInterval(t)
	installFakeService(t, buildinfo.Version)
	data, backups := t.TempDir(), t.TempDir()
	addr := freeAddr(t)
	errc := make(chan error, 1)
	go func() {
		errc <- serve([]string{"--listen", addr, "--data", data, "--backup-dir", backups, "--backup-at", ""})
	}()
	waitHealthy(t, addr, errc)
	select {
	case err := <-errc:
		t.Fatalf("serve exited (%v) though the version is unchanged", err)
	case <-time.After(300 * time.Millisecond):
	}
	// Stop it the usual way.
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt)
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestNoUpgradeCheckWithoutAServiceDefinition(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	if check := upgradeCheck(filepath.Join(t.TempDir(), "agent-history-hub.service"), log); check != nil {
		t.Fatal("got a version check with no service definition installed")
	}
}

func TestUpgradeCheckRunsTheDefinitionsExecutable(t *testing.T) {
	installFakeService(t, "1.2.3")
	home, _ := os.UserHomeDir()
	check := upgradeCheck(serviceManager(home).Path(), slog.New(slog.DiscardHandler))
	if check == nil {
		t.Fatal("no check with a definition installed")
	}
	if v, err := check(context.Background()); err != nil || v != "1.2.3" {
		t.Fatalf("check = %q, %v", v, err)
	}
}

func TestWatchUpgradeReturnsOnANewVersion(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	check := func(context.Context) (string, error) { return "2.0.0", nil }
	if !watchUpgrade(context.Background(), log, check, "1.0.0", time.Millisecond, time.Second) {
		t.Fatal("watchUpgrade didn't report the new version")
	}
}

func TestWatchUpgradeWarnsAndCarriesOnWhenTheCheckFails(t *testing.T) {
	for name, check := range map[string]func(context.Context) (string, error){
		"missing file": func(ctx context.Context) (string, error) {
			return service.ExecVersion(ctx, filepath.Join(t.TempDir(), "gone"))
		},
		"timeout": func(ctx context.Context) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		},
		"no output": func(context.Context) (string, error) { return "", nil },
	} {
		t.Run(name, func(t *testing.T) {
			var buf syncBuffer
			log := slog.New(slog.NewTextHandler(&buf, nil))
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if watchUpgrade(ctx, log, check, "1.0.0", 10*time.Millisecond, 10*time.Millisecond) {
				t.Fatal("a failing check asked for a restart")
			}
			got := buf.String()
			if n := strings.Count(got, "level=WARN"); n < 2 {
				t.Fatalf("want a warn per failed check, repeated; logged %q", got)
			}
			if strings.Contains(got, "level=ERROR") {
				t.Fatalf("logged an error: %q", got)
			}
		})
	}
}

func TestWatchUpgradeStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	check := func(context.Context) (string, error) { called = true; return "", errors.New("x") }
	if watchUpgrade(ctx, slog.New(slog.DiscardHandler), check, "1.0.0", time.Millisecond, time.Second) {
		t.Fatal("restart requested after the context ended")
	}
	if called {
		t.Fatal("checked after the context ended")
	}
}
