package main

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tedkulp/agent-history/internal/service"
)

func TestServiceDefinitionListensOnLoopbackByDefault(t *testing.T) {
	getenv := func(string) string { return "" }
	d, err := serviceDefinition(getenv, "/home/ted", "/usr/local/bin/agent-history-hub", installFlags{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := service.Definition{
		Exec:    "/usr/local/bin/agent-history-hub",
		Home:    "/home/ted",
		LogPath: "/home/ted/.local/state/agent-history/hub.log",
		Env:     map[string]string{"AGENT_HISTORY_LISTEN": "127.0.0.1:7878"},
	}
	if d.Exec != want.Exec || d.Home != want.Home || d.LogPath != want.LogPath || !maps.Equal(d.Env, want.Env) {
		t.Fatalf("definition %+v, want %+v", d, want)
	}
}

func TestServiceDefinitionCarriesFlagsAndEnv(t *testing.T) {
	env := map[string]string{
		"XDG_STATE_HOME": "/s", "XDG_DATA_HOME": "/d", "XDG_CONFIG_HOME": "/c", "MISE_DATA_DIR": "/m",
		"AGENT_HISTORY_DATA": "/ignored", "PATH": "/bin",
	}
	wd, _ := os.Getwd()
	d, err := serviceDefinition(func(k string) string { return env[k] }, "/home/ted", "/x/agent-history-hub",
		installFlags{listen: "127.0.0.1:9000", data: "hub-data", backupDir: "/b"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"AGENT_HISTORY_LISTEN": "127.0.0.1:9000", "AGENT_HISTORY_DATA": filepath.Join(wd, "hub-data"), "AGENT_HISTORY_BACKUP_DIR": "/b",
		"XDG_STATE_HOME": "/s", "XDG_DATA_HOME": "/d", "XDG_CONFIG_HOME": "/c", "MISE_DATA_DIR": "/m",
	}
	if !maps.Equal(d.Env, want) {
		t.Fatalf("env %v, want %v", d.Env, want)
	}
	if d.LogPath != "/s/agent-history/hub.log" {
		t.Fatalf("log %q", d.LogPath)
	}
}

func TestServiceDefinitionCarriesTheShellsDataAndBackupDirs(t *testing.T) {
	env := map[string]string{"AGENT_HISTORY_DATA": "hub-data", "AGENT_HISTORY_BACKUP_DIR": "/srv/backups"}
	wd, _ := os.Getwd()
	d, err := serviceDefinition(func(k string) string { return env[k] }, "/home/ted", "/x/agent-history-hub", installFlags{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := d.Env["AGENT_HISTORY_DATA"], filepath.Join(wd, "hub-data"); got != want {
		t.Fatalf("AGENT_HISTORY_DATA %q, want %q (made absolute)", got, want)
	}
	if got := d.Env["AGENT_HISTORY_BACKUP_DIR"]; got != "/srv/backups" {
		t.Fatalf("AGENT_HISTORY_BACKUP_DIR %q, want /srv/backups", got)
	}
}

func TestServiceDefinitionRejectsBadListen(t *testing.T) {
	_, err := serviceDefinition(func(string) string { return "" }, "/h", "/x", installFlags{listen: "7878"}, nil)
	if err == nil || !strings.Contains(err.Error(), "--listen") {
		t.Fatalf("err %v, want one naming --listen", err)
	}
}

// installedHubEnv is an installed definition's environment with every
// setting `service install` writes.
var installedHubEnv = map[string]string{
	"HOME": "/home/ted", "AGENT_HISTORY_SERVICE": "1", "XDG_STATE_HOME": "/old-state",
	"AGENT_HISTORY_LISTEN": "0.0.0.0:9000", "AGENT_HISTORY_DATA": "/srv/hub", "AGENT_HISTORY_BACKUP_DIR": "/srv/bk",
}

func TestServiceDefinitionKeepsInstalledSettings(t *testing.T) {
	shell := map[string]string{"AGENT_HISTORY_DATA": "/other", "AGENT_HISTORY_BACKUP_DIR": "/other-bk"}
	for _, tc := range []struct {
		name string
		f    installFlags
		want map[string]string
	}{
		{"no flags keeps all three, over the shell", installFlags{},
			map[string]string{"AGENT_HISTORY_LISTEN": "0.0.0.0:9000", "AGENT_HISTORY_DATA": "/srv/hub", "AGENT_HISTORY_BACKUP_DIR": "/srv/bk"}},
		{"--listen changes only listen", installFlags{listen: "127.0.0.1:8000"},
			map[string]string{"AGENT_HISTORY_LISTEN": "127.0.0.1:8000", "AGENT_HISTORY_DATA": "/srv/hub", "AGENT_HISTORY_BACKUP_DIR": "/srv/bk"}},
		{"empty flags reset to the shell, then the default", installFlags{cleared: map[string]bool{"listen": true, "data": true}},
			map[string]string{"AGENT_HISTORY_LISTEN": "127.0.0.1:7878", "AGENT_HISTORY_DATA": "/other", "AGENT_HISTORY_BACKUP_DIR": "/srv/bk"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := serviceDefinition(func(k string) string { return shell[k] }, "/home/ted", "/x", tc.f, installedHubEnv)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(d.Env, tc.want) {
				t.Fatalf("env %v, want %v", d.Env, tc.want)
			}
		})
	}
	// Without the shell's variable, an empty --data drops it.
	d, err := serviceDefinition(func(string) string { return "" }, "/home/ted", "/x",
		installFlags{cleared: map[string]bool{"data": true}}, installedHubEnv)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := d.Env["AGENT_HISTORY_DATA"]; ok {
		t.Fatalf("AGENT_HISTORY_DATA %q, want none", v)
	}
}

func TestServiceDefinitionRejectsABadInstalledListen(t *testing.T) {
	_, err := serviceDefinition(func(string) string { return "" }, "/h", "/x", installFlags{},
		map[string]string{"AGENT_HISTORY_LISTEN": "7878"})
	if err == nil || !strings.Contains(err.Error(), "AGENT_HISTORY_LISTEN") {
		t.Fatalf("err %v, want one naming AGENT_HISTORY_LISTEN", err)
	}
}

// fakeSystemdManager is a systemd Manager whose commands all succeed.
func fakeSystemdManager(t *testing.T) *service.Manager {
	return &service.Manager{
		Program: service.Hub, OS: "linux", Home: t.TempDir(), User: "ted",
		Getenv: func(string) string { return "" },
		Run:    func(context.Context, string, ...string) ([]byte, error) { return nil, nil },
	}
}

func TestServiceInstallAgainKeepsTheInstalledSettings(t *testing.T) {
	t.Setenv("AGENT_HISTORY_DATA", "")
	t.Setenv("AGENT_HISTORY_BACKUP_DIR", "")
	m := fakeSystemdManager(t)
	ctx := context.Background()
	install := func(args ...string) map[string]string {
		t.Helper()
		if err := serviceInstall(ctx, m, m.Home, append([]string{"--exec", "/x/agent-history-hub"}, args...)); err != nil {
			t.Fatal(err)
		}
		env, err := service.InstalledEnv(m.Path())
		if err != nil {
			t.Fatal(err)
		}
		return env
	}
	check := func(env map[string]string, listen, data, backupDir string) {
		t.Helper()
		for k, want := range map[string]string{"AGENT_HISTORY_LISTEN": listen, "AGENT_HISTORY_DATA": data, "AGENT_HISTORY_BACKUP_DIR": backupDir} {
			if got := env[k]; got != want {
				t.Fatalf("%s %q, want %q", k, got, want)
			}
		}
	}
	check(install("--listen", "0.0.0.0:9000", "--data", "/srv/hub", "--backup-dir", "/srv/bk"), "0.0.0.0:9000", "/srv/hub", "/srv/bk")
	t.Setenv("AGENT_HISTORY_DATA", "/other")
	check(install(), "0.0.0.0:9000", "/srv/hub", "/srv/bk")
	check(install("--listen", "127.0.0.1:8000"), "127.0.0.1:8000", "/srv/hub", "/srv/bk")
	check(install("--data="), "127.0.0.1:8000", "/other", "/srv/bk")
	t.Setenv("AGENT_HISTORY_DATA", "")
	check(install("--data", "", "--listen="), "127.0.0.1:7878", "", "/srv/bk")
}

func TestServiceInstallRefusesAnUnparsableDefinition(t *testing.T) {
	m := fakeSystemdManager(t)
	os.MkdirAll(filepath.Dir(m.Path()), 0o755)
	body := []byte("[Service]\nEnvironment=\"AGENT_HISTORY_DATA=/srv/hub\n")
	os.WriteFile(m.Path(), body, 0o644)
	err := serviceInstall(context.Background(), m, m.Home, []string{"--exec", "/x"})
	if err == nil || !strings.Contains(err.Error(), m.Path()) {
		t.Fatalf("err %v, want one naming %s", err, m.Path())
	}
	if got, _ := os.ReadFile(m.Path()); !bytes.Equal(got, body) {
		t.Fatalf("definition rewritten to %q", got)
	}
}

// fakeLaunchdManager is a launchd Manager whose commands all succeed with "running".
func fakeLaunchdManager(t *testing.T) *service.Manager {
	return &service.Manager{
		Program: service.Hub, OS: "darwin", Home: t.TempDir(), UID: 501,
		Getenv: func(string) string { return "" },
		Run:    func(context.Context, string, ...string) ([]byte, error) { return []byte("running\n"), nil },
	}
}

func TestServiceStatusFlagsAnOutdatedDefinition(t *testing.T) {
	m := fakeLaunchdManager(t)
	out, err := serviceStatus(context.Background(), m)
	if err != nil || out != "running\n" {
		t.Fatalf("nothing installed: %q, %v", out, err)
	}
	os.MkdirAll(filepath.Dir(m.Path()), 0o755)
	os.WriteFile(m.Path(), []byte("<plist></plist>\n"), 0o644)
	out, err = serviceStatus(context.Background(), m)
	if err != nil || out != "running\nservice definition outdated, run `agent-history-hub service install`\n" {
		t.Fatalf("outdated: %q, %v", out, err)
	}
	os.WriteFile(m.Path(), service.Hub.Plist(service.Definition{Exec: "/x", Home: m.Home}), 0o644)
	if out, _ := serviceStatus(context.Background(), m); out != "running\n" {
		t.Fatalf("current: %q", out)
	}
	// An unreadable definition still shows the service manager's report.
	os.Remove(m.Path())
	os.Mkdir(m.Path(), 0o755)
	out, err = serviceStatus(context.Background(), m)
	if err != nil || !strings.HasPrefix(out, "running\nreading the service definition: ") {
		t.Fatalf("unreadable: %q, %v", out, err)
	}
}

func TestServeWarnsAboutAnOutdatedDefinition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-history-hub.service")
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	warnOutdated(log, path)
	if buf.Len() != 0 {
		t.Fatalf("nothing installed: logged %q", buf.String())
	}
	os.WriteFile(path, []byte("[Unit]\nX-AgentHistoryHubTemplate=0\n"), 0o644)
	warnOutdated(log, path)
	if got := buf.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "service definition outdated, run `agent-history-hub service install`") {
		t.Fatalf("logged %q", got)
	}
}
