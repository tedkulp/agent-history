package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var hubDef = Definition{
	Exec:    "/Users/ted/.local/share/mise/shims/agent-history-hub",
	Home:    "/Users/ted",
	LogPath: "/Users/ted/.local/state/agent-history/hub.log",
	Env:     map[string]string{"AGENT_HISTORY_LISTEN": "127.0.0.1:7878"},
}

// hubEnvDef is a Hub definition with every optional variable set.
var hubEnvDef = Definition{
	Exec:    "/home/ted/my tools/agent-history-hub",
	Home:    "/home/ted",
	LogPath: "/home/ted/state/agent-history/hub.log",
	Env: map[string]string{
		"AGENT_HISTORY_LISTEN":     "127.0.0.1:9000",
		"AGENT_HISTORY_DATA":       "/srv/hub data",
		"AGENT_HISTORY_BACKUP_DIR": "/srv/backups",
		"MISE_DATA_DIR":            "/opt/mise",
		"XDG_CONFIG_HOME":          "/home/ted/cfg",
		"XDG_DATA_HOME":            "/home/ted/data",
		"XDG_STATE_HOME":           "/home/ted/state",
	},
}

func TestHubPlistGolden(t *testing.T) {
	golden(t, "hub/default.plist", Hub.Plist(hubDef))
	golden(t, "hub/env.plist", Hub.Plist(hubEnvDef))
}

func TestHubUnitGolden(t *testing.T) {
	golden(t, "hub/default.service", Hub.Unit(hubDef))
	golden(t, "hub/env.service", Hub.Unit(hubEnvDef))
}

func TestHubDefinitionEnvPassesXDGDataHome(t *testing.T) {
	env := map[string]string{"XDG_DATA_HOME": "/d", "XDG_STATE_HOME": "/s", "PATH": "/bin"}
	got := Hub.DefinitionEnv(func(k string) string { return env[k] })
	if len(got) != 2 || got["XDG_DATA_HOME"] != "/d" || got["XDG_STATE_HOME"] != "/s" {
		t.Fatalf("env %v: want XDG_DATA_HOME and XDG_STATE_HOME only", got)
	}
	if got := Collector.DefinitionEnv(func(k string) string { return env[k] }); got["XDG_DATA_HOME"] != "" {
		t.Fatalf("Collector env %v: want no XDG_DATA_HOME", got)
	}
}

func TestHubServiceSitsNextToTheCollectors(t *testing.T) {
	for _, tc := range []struct{ goos, want string }{
		{"darwin", "Library/LaunchAgents/com.tedkulp.agent-history-hub.plist"},
		{"linux", ".config/systemd/user/agent-history-hub.service"},
	} {
		m, f := newManager(t, tc.goos)
		m.Program = Hub
		if want := filepath.Join(m.Home, tc.want); m.Path() != want {
			t.Fatalf("%s: path %q, want %q", tc.goos, m.Path(), want)
		}
		d := hubDef
		d.LogPath = filepath.Join(m.Home, "state", "hub.log")
		if err := m.Install(context.Background(), d); err != nil {
			t.Fatal(err)
		}
		if tc.goos == "darwin" {
			wantCmds(t, f,
				"launchctl bootout gui/501/com.tedkulp.agent-history-hub",
				"launchctl bootstrap gui/501 "+m.Path())
		} else {
			wantCmds(t, f,
				"systemctl --user daemon-reload",
				"systemctl --user enable agent-history-hub.service",
				"systemctl --user restart agent-history-hub.service")
		}
		os.Remove(m.Path())
		if err := m.Start(context.Background()); err == nil || err.Error() != "service not installed: run `agent-history-hub service install`" {
			t.Fatalf("%s: start before install: %v", tc.goos, err)
		}
	}
}

func TestHubTemplateVersionIsItsOwn(t *testing.T) {
	dir := t.TempDir()
	for name, b := range map[string][]byte{"a.plist": Hub.Plist(hubDef), "a.service": Hub.Unit(hubDef)} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		if v, err := Hub.InstalledVersion(p); err != nil || v != Hub.TemplateVersion {
			t.Fatalf("%s: version %d, %v; want %d", name, v, err, Hub.TemplateVersion)
		}
		// The Collector's marker is not the Hub's, nor the other way round.
		if v, err := Collector.InstalledVersion(p); err != nil || v != 0 {
			t.Fatalf("%s read as the Collector's: version %d, %v; want 0", name, v, err)
		}
	}
	p := filepath.Join(dir, "collector.service")
	os.WriteFile(p, Collector.Unit(tedDef), 0o644)
	if _, outdated, err := Hub.Outdated(p); err != nil || !outdated {
		t.Fatalf("Collector unit read as the Hub's: outdated=%v, %v; want outdated", outdated, err)
	}
}

func TestHubDefaultExecUsesItsShim(t *testing.T) {
	home := t.TempDir()
	getenv := func(string) string { return "" }
	shim := filepath.Join(home, ".local", "share", "mise", "shims", "agent-history-hub")
	if got := Hub.ShimPath(getenv, home); got != shim {
		t.Fatalf("shim %q, want %q", got, shim)
	}
	// The Collector's shim alone doesn't count.
	os.MkdirAll(filepath.Dir(shim), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(shim), "agent-history"), nil, 0o755)
	versioned := filepath.Join(home, ".local", "share", "mise", "installs", "github-tedkulp-agent-history", "0.14.0", "agent-history-hub")
	if _, err := Hub.DefaultExec(getenv, home, versioned); err == nil {
		t.Fatal("versioned path with only the Collector's shim: want an error")
	}
	os.WriteFile(shim, nil, 0o755)
	if got, err := Hub.DefaultExec(getenv, home, versioned); err != nil || got != shim {
		t.Fatalf("with shim: %q, %v; want %q", got, err, shim)
	}
}

func TestLogPath(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	if got := Hub.LogPath(getenv, "/Users/ted"); got != "/Users/ted/.local/state/agent-history/hub.log" {
		t.Fatalf("default hub log %q", got)
	}
	env["XDG_STATE_HOME"] = "/s"
	if got := Collector.LogPath(getenv, "/Users/ted"); got != "/s/agent-history/collector.log" {
		t.Fatalf("collector log under XDG_STATE_HOME %q", got)
	}
}

func TestHubDefinitionsMarkTheProcessAsStartedByTheService(t *testing.T) {
	marker := ServiceEnv + "=1"
	if got := string(Hub.Unit(hubDef)); !strings.Contains(got, "Environment="+marker+"\n") {
		t.Fatalf("unit lacks %s:\n%s", marker, got)
	}
	if got := string(Hub.Plist(hubDef)); !strings.Contains(got, "<key>"+ServiceEnv+"</key>") {
		t.Fatalf("plist lacks %s:\n%s", ServiceEnv, got)
	}
	if got := string(Collector.Unit(tedDef)); strings.Contains(got, ServiceEnv) {
		t.Fatalf("Collector unit carries %s:\n%s", ServiceEnv, got)
	}
}
