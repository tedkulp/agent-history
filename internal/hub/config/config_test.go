package config

import (
	"log/slog"
	"strings"
	"testing"
)

// env is a lookupEnv over kv, with HOME set to /home/ted unless kv sets it.
func env(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		if !ok && k == "HOME" {
			return "/home/ted", true
		}
		return v, ok
	}
}

func TestDefaults(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{"HOME": "/home/ted"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Listen:              ":8080",
		Data:                "/home/ted/.local/share/agent-history/hub",
		BackupDir:           "/home/ted/.local/share/agent-history/hub/backups",
		BackupAt:            &TimeOfDay{Hour: 3, Minute: 0},
		BackupKeep:          7,
		LogLevel:            slog.LevelInfo,
		MinCollectorVersion: c.MinCollectorVersion,
	}
	if *c.BackupAt != *want.BackupAt {
		t.Errorf("BackupAt = %v, want %v", c.BackupAt, want.BackupAt)
	}
	c.BackupAt, want.BackupAt = nil, nil
	if c != want {
		t.Errorf("got %+v, want %+v", c, want)
	}
	if c.MinCollectorVersion == "" {
		t.Error("MinCollectorVersion is empty; want the compiled-in floor")
	}
}

func TestDataDefaultsToXDGDataHome(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{"HOME": "/home/ted", "XDG_DATA_HOME": "/xdg/data"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Data != "/xdg/data/agent-history/hub" || c.BackupDir != "/xdg/data/agent-history/hub/backups" {
		t.Errorf("Data = %q, BackupDir = %q; want them under /xdg/data/agent-history/hub", c.Data, c.BackupDir)
	}
}

func TestDataEnvWinsOverXDGAndHome(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{
		"HOME":                     "/home/ted",
		"XDG_DATA_HOME":            "/xdg/data",
		"AGENT_HISTORY_DATA":       "/data",
		"AGENT_HISTORY_BACKUP_DIR": "/backups",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Data != "/data" || c.BackupDir != "/backups" {
		t.Errorf("Data = %q, BackupDir = %q; want /data and /backups", c.Data, c.BackupDir)
	}
}

func TestDefaultDataDir(t *testing.T) {
	cases := []struct {
		env        map[string]string
		data, back string
	}{
		{map[string]string{"HOME": "/home/ted"}, "/home/ted/.local/share/agent-history/hub", "/home/ted/.local/share/agent-history/hub/backups"},
		{map[string]string{"HOME": "/home/ted", "XDG_DATA_HOME": "/xdg"}, "/xdg/agent-history/hub", "/xdg/agent-history/hub/backups"},
		{map[string]string{"HOME": "/home/ted", "XDG_DATA_HOME": ""}, "/home/ted/.local/share/agent-history/hub", "/home/ted/.local/share/agent-history/hub/backups"},
		{nil, "", ""},
	}
	for _, tc := range cases {
		getenv := func(k string) string { return tc.env[k] }
		if got := DefaultDataDir(getenv); got != tc.data {
			t.Errorf("DefaultDataDir(%v) = %q, want %q", tc.env, got, tc.data)
		}
		if got := DefaultBackupDir(getenv); got != tc.back {
			t.Errorf("DefaultBackupDir(%v) = %q, want %q", tc.env, got, tc.back)
		}
	}
}

func TestNoHomeAndNoXDGNamesTheSetting(t *testing.T) {
	_, err := Parse(nil, func(string) (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), "AGENT_HISTORY_DATA") || !strings.Contains(err.Error(), "XDG_DATA_HOME") {
		t.Errorf("error %v does not name AGENT_HISTORY_DATA and XDG_DATA_HOME", err)
	}
}

func TestEnvSetsEveryValue(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{
		"AGENT_HISTORY_LISTEN":                "127.0.0.1:9000",
		"AGENT_HISTORY_DATA":                  "/srv/data",
		"AGENT_HISTORY_BACKUP_DIR":            "/srv/backups",
		"AGENT_HISTORY_BACKUP_AT":             "23:45",
		"AGENT_HISTORY_BACKUP_KEEP":           "0",
		"AGENT_HISTORY_LOG_LEVEL":             "debug",
		"AGENT_HISTORY_MIN_COLLECTOR_VERSION": "99.0.0",
		"AGENT_HISTORY_PUBLIC_URL":            "https://history.example.com/",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.Data != "/srv/data" || c.BackupDir != "/srv/backups" ||
		*c.BackupAt != (TimeOfDay{23, 45}) || c.BackupKeep != 0 || c.LogLevel != slog.LevelDebug ||
		c.MinCollectorVersion != "99.0.0" || c.PublicURL != "https://history.example.com" {
		t.Errorf("got %+v (BackupAt %v)", c, c.BackupAt)
	}
}

func TestFlagWinsOverEnv(t *testing.T) {
	c, err := Parse([]string{
		"--listen", ":9999", "--data", "/flag/data", "--backup-dir", "/flag/backups",
		"--backup-at", "04:30", "--backup-keep", "3", "--log-level", "warn",
		"--min-collector-version", "98.0.0",
	}, env(map[string]string{
		"AGENT_HISTORY_LISTEN":                ":1111",
		"AGENT_HISTORY_DATA":                  "/env/data",
		"AGENT_HISTORY_BACKUP_DIR":            "/env/backups",
		"AGENT_HISTORY_BACKUP_AT":             "not a time",
		"AGENT_HISTORY_BACKUP_KEEP":           "-1",
		"AGENT_HISTORY_LOG_LEVEL":             "loud",
		"AGENT_HISTORY_MIN_COLLECTOR_VERSION": "nope",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":9999" || c.Data != "/flag/data" || c.BackupDir != "/flag/backups" ||
		*c.BackupAt != (TimeOfDay{4, 30}) || c.BackupKeep != 3 || c.LogLevel != slog.LevelWarn ||
		c.MinCollectorVersion != "98.0.0" {
		t.Errorf("got %+v (BackupAt %v)", c, c.BackupAt)
	}
}

func TestEmptyBackupAtDisablesScheduledBackups(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{"AGENT_HISTORY_BACKUP_AT": ""}))
	if err != nil {
		t.Fatal(err)
	}
	if c.BackupAt != nil {
		t.Errorf("BackupAt = %v, want nil", c.BackupAt)
	}
}

func TestInvalidValuesNameTheSetting(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"env time", nil, map[string]string{"AGENT_HISTORY_BACKUP_AT": "25:00"}, `AGENT_HISTORY_BACKUP_AT: "25:00"`},
		{"flag time", []string{"--backup-at", "3am"}, nil, `--backup-at: "3am"`},
		{"negative keep", nil, map[string]string{"AGENT_HISTORY_BACKUP_KEEP": "-2"}, `AGENT_HISTORY_BACKUP_KEEP: "-2"`},
		{"non-numeric keep", []string{"--backup-keep", "seven"}, nil, `--backup-keep: "seven"`},
		{"log level", nil, map[string]string{"AGENT_HISTORY_LOG_LEVEL": "loud"}, `AGENT_HISTORY_LOG_LEVEL: "loud"`},
		{"semver", nil, map[string]string{"AGENT_HISTORY_MIN_COLLECTOR_VERSION": "1.2"}, `AGENT_HISTORY_MIN_COLLECTOR_VERSION: minimum Collector version "1.2"`},
		{"listen", nil, map[string]string{"AGENT_HISTORY_LISTEN": "8080"}, `AGENT_HISTORY_LISTEN: "8080"`},
		{"listen port", []string{"--listen", ":http"}, nil, `--listen: ":http"`},
		{"empty data", nil, map[string]string{"AGENT_HISTORY_DATA": ""}, `AGENT_HISTORY_DATA: must not be empty`},
		{"public url", nil, map[string]string{"AGENT_HISTORY_PUBLIC_URL": "history.example.com"}, `AGENT_HISTORY_PUBLIC_URL: "history.example.com"`},
		{"public url scheme", []string{"--public-url", "ftp://h"}, nil, `--public-url: "ftp://h"`},
		{"stray arg", []string{"extra"}, nil, `unexpected argument "extra"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.args, env(tc.env))
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestHealthURL(t *testing.T) {
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/healthz",
		"[::]:9000":      "http://127.0.0.1:9000/healthz",
		"127.0.0.1:7000": "http://127.0.0.1:7000/healthz",
		"10.1.2.3:7000":  "http://10.1.2.3:7000/healthz",
		"[::1]:7000":     "http://[::1]:7000/healthz",
		"localhost:7000": "http://localhost:7000/healthz",
	}
	for listen, want := range cases {
		if got, err := HealthURL(listen); err != nil || got != want {
			t.Errorf("HealthURL(%q) = %q, %v; want %q", listen, got, err, want)
		}
	}
	if _, err := HealthURL("8080"); err == nil {
		t.Error("HealthURL(\"8080\"): no error")
	}
}

func TestLogLevelIgnoresCase(t *testing.T) {
	c, err := Parse([]string{"--log-level", "WARN"}, env(nil))
	if err != nil || c.LogLevel != slog.LevelWarn {
		t.Errorf("got %v, %v; want warn", c.LogLevel, err)
	}
}

func TestEveryInvalidSettingIsReported(t *testing.T) {
	_, err := Parse([]string{"--backup-keep", "-1"}, env(map[string]string{"AGENT_HISTORY_BACKUP_AT": "noon"}))
	if err == nil || !strings.Contains(err.Error(), "--backup-keep") || !strings.Contains(err.Error(), "AGENT_HISTORY_BACKUP_AT") {
		t.Errorf("error %v does not name both settings", err)
	}
}

func TestCheckValidatesOneSettingAsServeDoes(t *testing.T) {
	for _, c := range []struct {
		env, v string
		ok     bool
	}{
		{"AGENT_HISTORY_BACKUP_AT", "04:30", true},
		{"AGENT_HISTORY_BACKUP_AT", "", true},
		{"AGENT_HISTORY_BACKUP_AT", "3am", false},
		{"AGENT_HISTORY_BACKUP_KEEP", "14", true},
		{"AGENT_HISTORY_BACKUP_KEEP", "-1", false},
		{"AGENT_HISTORY_LOG_LEVEL", "DEBUG", true},
		{"AGENT_HISTORY_LOG_LEVEL", "loud", false},
		{"AGENT_HISTORY_PUBLIC_URL", "https://hub.example", true},
		{"AGENT_HISTORY_PUBLIC_URL", "ftp://x", false},
		{"AGENT_HISTORY_MIN_COLLECTOR_VERSION", "0.9.0", true},
		{"AGENT_HISTORY_MIN_COLLECTOR_VERSION", "nine", false},
	} {
		if err := Check(c.env, c.v); (err == nil) != c.ok {
			t.Errorf("Check(%s, %q) = %v, want ok %v", c.env, c.v, err, c.ok)
		}
	}
	if err := Check("AGENT_HISTORY_NOPE", "x"); err == nil {
		t.Error("no error for an unknown setting")
	}
}
