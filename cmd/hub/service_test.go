package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tedkulp/agent-history/internal/service"
)

func TestServiceDefinitionListensOnLoopbackByDefault(t *testing.T) {
	d, err := serviceDefinition(lookup(nil), "/home/ted", "/usr/local/bin/agent-history-hub", installFlags{}, nil)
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
	d, err := serviceDefinition(lookup(env), "/home/ted", "/x/agent-history-hub",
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
	d, err := serviceDefinition(lookup(env), "/home/ted", "/x/agent-history-hub", installFlags{}, nil)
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
	_, err := serviceDefinition(lookup(nil), "/h", "/x", installFlags{listen: "7878"}, nil)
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
			d, err := serviceDefinition(lookup(shell), "/home/ted", "/x", tc.f, installedHubEnv)
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(d.Env, tc.want) {
				t.Fatalf("env %v, want %v", d.Env, tc.want)
			}
		})
	}
	// Without the shell's variable, an empty --data drops it.
	d, err := serviceDefinition(lookup(nil), "/home/ted", "/x",
		installFlags{cleared: map[string]bool{"data": true}}, installedHubEnv)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := d.Env["AGENT_HISTORY_DATA"]; ok {
		t.Fatalf("AGENT_HISTORY_DATA %q, want none", v)
	}
}

func TestServiceDefinitionRejectsABadInstalledListen(t *testing.T) {
	_, err := serviceDefinition(lookup(nil), "/h", "/x", installFlags{},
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

// lookup is a lookupEnv over env.
func lookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

// parseInstall parses `service install` args into installFlags.
func parseInstall(t *testing.T, args ...string) installFlags {
	t.Helper()
	f, err := parseInstallFlags(args)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// settingsOf is the Hub settings in the definition for args, with installed
// and shell env.
func settingsOf(t *testing.T, installed, shell map[string]string, args ...string) map[string]string {
	t.Helper()
	d, err := serviceDefinition(lookup(shell), "/h", "/x", parseInstall(t, args...), installed)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range hubSettings {
		if v, ok := d.Env[s.env]; ok {
			got[s.env] = v
		}
	}
	return got
}

func TestServiceInstallWritesTheHubSettingsFlags(t *testing.T) {
	min := "99.0.0"
	d, err := serviceDefinition(lookup(nil), "/h", "/x", parseInstall(t,
		"--public-url", "https://hub.example", "--backup-keep", "14", "--log-level", "debug",
		"--min-collector-version", min, "--backup-at", "04:30"), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"AGENT_HISTORY_PUBLIC_URL": "https://hub.example", "AGENT_HISTORY_BACKUP_KEEP": "14",
		"AGENT_HISTORY_LOG_LEVEL": "debug", "AGENT_HISTORY_MIN_COLLECTOR_VERSION": min,
		"AGENT_HISTORY_BACKUP_AT": "04:30",
	}
	dir := t.TempDir()
	for name, b := range map[string][]byte{"a.plist": service.Hub.Plist(d), "a.service": service.Hub.Unit(d)} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		got, err := service.InstalledEnv(p)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s=%q, want %q", name, k, got[k], v)
			}
		}
	}
}

func TestBackupAtOffWritesAnEmptyValue(t *testing.T) {
	for _, off := range []string{"off", "OFF", "Off"} {
		d, err := serviceDefinition(lookup(nil), "/h", "/x", parseInstall(t, "--backup-at", off), nil)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		for name, b := range map[string][]byte{"a.plist": service.Hub.Plist(d), "a.service": service.Hub.Unit(d)} {
			p := filepath.Join(dir, name)
			os.WriteFile(p, b, 0o644)
			got, err := service.InstalledEnv(p)
			if v, ok := got["AGENT_HISTORY_BACKUP_AT"]; err != nil || !ok || v != "" {
				t.Fatalf("%s, --backup-at %s: read back %q, %v, %v; want present and empty", name, off, v, ok, err)
			}
		}
	}
	if !strings.Contains(string(service.Hub.Unit(service.Definition{Env: map[string]string{"AGENT_HISTORY_BACKUP_AT": ""}})), "\nEnvironment=AGENT_HISTORY_BACKUP_AT=\n") {
		t.Fatal("unit lacks Environment=AGENT_HISTORY_BACKUP_AT=")
	}
}

func TestHubSettingsPrecedence(t *testing.T) {
	const k = "AGENT_HISTORY_PUBLIC_URL"
	installed := map[string]string{k: "https://installed.example", "AGENT_HISTORY_BACKUP_AT": ""}
	shell := map[string]string{k: "https://shell.example", "AGENT_HISTORY_BACKUP_AT": "05:00"}
	for _, c := range []struct {
		name             string
		installed, shell map[string]string
		args             []string
		want             map[string]string
	}{
		{"nothing", nil, nil, nil, map[string]string{}},
		{"shell only", nil, shell, nil, shell},
		{"shell set but empty", nil, map[string]string{"AGENT_HISTORY_BACKUP_AT": ""}, nil, map[string]string{"AGENT_HISTORY_BACKUP_AT": ""}},
		{"installed kept on a plain re-install", installed, nil, nil, installed},
		{"installed beats shell", installed, shell, nil, installed},
		{"flag beats both", installed, shell, []string{"--public-url", "https://flag.example", "--backup-at", "06:00"},
			map[string]string{k: "https://flag.example", "AGENT_HISTORY_BACKUP_AT": "06:00"}},
		{"empty flag resets", installed, nil, []string{"--public-url="}, map[string]string{"AGENT_HISTORY_BACKUP_AT": ""}},
		{"empty flag resets to the shell", installed, shell, []string{"--public-url=", "--backup-at", ""},
			map[string]string{k: "https://shell.example", "AGENT_HISTORY_BACKUP_AT": "05:00"}},
	} {
		if got := settingsOf(t, c.installed, c.shell, c.args...); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestInvalidHubSettingsNameTheirSource(t *testing.T) {
	for _, c := range []struct {
		installed, shell map[string]string
		args             []string
		want             string
	}{
		{nil, nil, []string{"--backup-at", "3am"}, "--backup-at: "},
		{nil, nil, []string{"--backup-keep", "-1"}, "--backup-keep: "},
		{nil, nil, []string{"--log-level", "loud"}, "--log-level: "},
		{nil, nil, []string{"--public-url", "ftp://x"}, "--public-url: "},
		{nil, nil, []string{"--min-collector-version", "nine"}, "--min-collector-version: "},
		{map[string]string{"AGENT_HISTORY_BACKUP_KEEP": "-1"}, nil, nil, "installed AGENT_HISTORY_BACKUP_KEEP: "},
		{nil, map[string]string{"AGENT_HISTORY_LOG_LEVEL": "loud"}, nil, "AGENT_HISTORY_LOG_LEVEL: "},
	} {
		_, err := serviceDefinition(lookup(c.shell), "/h", "/x", parseInstall(t, c.args...), c.installed)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%v %v %v: err %v, want one starting %q", c.installed, c.shell, c.args, err, c.want)
		}
	}
}

func TestServiceInstallKeepsHubSettingsAndWritesNothingInvalid(t *testing.T) {
	for _, k := range []string{"MISE_DATA_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "AGENT_HISTORY_DATA", "AGENT_HISTORY_BACKUP_DIR"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	for _, s := range hubSettings {
		t.Setenv(s.env, "")
		os.Unsetenv(s.env)
	}
	m := fakeLaunchdManager(t)
	ctx := context.Background()
	install := func(args ...string) error {
		return serviceInstall(ctx, m, m.Home, append([]string{"--exec", "/x/agent-history-hub"}, args...))
	}
	if err := install("--backup-keep", "-1"); err == nil {
		t.Fatal("no error for --backup-keep -1")
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an invalid install wrote %s: %v", m.Path(), err)
	}
	if err := install("--backup-at", "off", "--public-url", "https://hub.example"); err != nil {
		t.Fatal(err)
	}
	if err := install(); err != nil {
		t.Fatal(err)
	}
	got, err := service.InstalledEnv(m.Path())
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got["AGENT_HISTORY_BACKUP_AT"]; !ok || v != "" || got["AGENT_HISTORY_PUBLIC_URL"] != "https://hub.example" {
		t.Fatalf("after a plain re-install: %v", got)
	}
	if err := install("--public-url="); err != nil {
		t.Fatal(err)
	}
	if v, ok := mustInstalledEnv(t, m.Path())["AGENT_HISTORY_PUBLIC_URL"]; ok {
		t.Fatalf("--public-url= kept %q", v)
	}
	before, _ := os.ReadFile(m.Path())
	if err := install("--log-level", "loud"); err == nil {
		t.Fatal("no error for --log-level loud")
	}
	if after, _ := os.ReadFile(m.Path()); !bytes.Equal(before, after) {
		t.Fatal("an invalid re-install changed the definition")
	}
}

// mustInstalledEnv is service.InstalledEnv, failing t on an error.
func mustInstalledEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	env, err := service.InstalledEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	return env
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
