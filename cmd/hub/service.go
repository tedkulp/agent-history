package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	iofs "io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/tedkulp/agent-history/internal/hub/config"
	"github.com/tedkulp/agent-history/internal/service"
)

// serviceListen is where the service listens unless install is given
// --listen or keeps an installed address: loopback only, so no history
// leaves the Machine (hub.md §2.7).
const serviceListen = "127.0.0.1:7878"

const serviceUsage = "usage: agent-history-hub service install [--exec <path>] [--listen <addr>] [--data <dir>] [--backup-dir <dir>] [--backup-at <HH:MM|off>] [--backup-keep <n>] [--log-level <level>] [--public-url <url>] [--min-collector-version <version>] | uninstall | start | stop | restart | status"

// installHelp heads `service install --help`, above the flags.
const installHelp = `usage: agent-history-hub service install [flags]

Writes the service definition. Each setting except --exec comes from, in order:
its flag; the installed definition's value; the shell's $AGENT_HISTORY_* variable
(not for --listen); the Hub's default. A flag given empty, such as --public-url="",
resets its setting: the installed value is dropped. --backup-at off turns off
scheduled and catch-up backups. Install again to change a setting.

`

// hubSettings are the Hub settings `service install` writes when asked,
// each named as its `serve` flag.
var hubSettings = []struct{ flag, env, usage string }{
	{"backup-at", "AGENT_HISTORY_BACKUP_AT", "daily backup time `HH:MM`, or off for no scheduled or catch-up backups"},
	{"backup-keep", "AGENT_HISTORY_BACKUP_KEEP", "`number` of scheduled backups kept"},
	{"log-level", "AGENT_HISTORY_LOG_LEVEL", "log `level`: debug | info | warn | error"},
	{"public-url", "AGENT_HISTORY_PUBLIC_URL", "base `URL` for links the Hub hands out, such as https://history.example.com"},
	{"min-collector-version", "AGENT_HISTORY_MIN_COLLECTOR_VERSION", "minimum Collector `version` the Hub accepts"},
}

// installFlags are `service install`'s settings, written into the
// definition. There is no config file: install again to change them.
type installFlags struct {
	exe, listen, data, backupDir string
	// cleared holds the flags given with an empty value, by name. They
	// reset their setting to its default instead of keeping the installed
	// one.
	cleared map[string]bool
	// settings holds the hubSettings flags given on the command line, by
	// env var. "" means reset: ignore the installed value.
	settings map[string]string
}

// parseInstallFlags parses `service install`'s arguments.
func parseInstallFlags(args []string) (installFlags, error) {
	set := flag.NewFlagSet("service install", flag.ContinueOnError)
	f := installFlags{cleared: map[string]bool{}, settings: map[string]string{}}
	set.Usage = func() {
		fmt.Fprint(set.Output(), installHelp)
		set.PrintDefaults()
	}
	set.StringVar(&f.exe, "exec", "", "`path` the service runs (default: the mise shim or Homebrew link if installed, else this binary)")
	set.StringVar(&f.listen, "listen", "", "listen `address` (no shell variable; default "+serviceListen+")")
	set.StringVar(&f.data, "data", "", "`directory` holding hub.db ($AGENT_HISTORY_DATA)")
	set.StringVar(&f.backupDir, "backup-dir", "", "backup target `directory` ($AGENT_HISTORY_BACKUP_DIR)")
	values := map[string]*string{}
	for _, s := range hubSettings {
		values[s.flag] = set.String(s.flag, "", s.usage+" ($"+s.env+")")
	}
	if err := set.Parse(args); err != nil {
		return installFlags{}, err
	}
	if set.NArg() > 0 {
		return installFlags{}, fmt.Errorf("service install: unexpected argument %q", set.Arg(0))
	}
	set.Visit(func(fl *flag.Flag) {
		if fl.Value.String() == "" {
			f.cleared[fl.Name] = true
		}
		for _, s := range hubSettings {
			if s.flag == fl.Name {
				f.settings[s.env] = *values[s.flag]
			}
		}
	})
	return f, nil
}

// serviceDefinition is the definition `service install` writes, running exe.
// installed is the environment of the definition already installed, nil
// when there is none. Each setting comes from its flag, else, unless the
// flag was given empty, from installed, else from its default.
func serviceDefinition(lookupEnv func(string) (string, bool), home, exe string, f installFlags, installed map[string]string) (service.Definition, error) {
	getenv := func(k string) string { v, _ := lookupEnv(k); return v }
	// setting is the flag's value, else the installed one unless the flag
	// was given empty. from names where it came from, for errors.
	setting := func(name, value, envKey string) (val, from string) {
		if value != "" || f.cleared[name] {
			return value, "--" + name
		}
		return installed[envKey], "installed " + envKey
	}
	listen, from := setting("listen", f.listen, "AGENT_HISTORY_LISTEN")
	if listen == "" {
		listen = serviceListen
	}
	if _, err := config.HealthURL(listen); err != nil {
		return service.Definition{}, fmt.Errorf("%s: %w", from, err)
	}
	env := service.Hub.DefinitionEnv(getenv)
	env["AGENT_HISTORY_LISTEN"] = listen
	for _, s := range []struct{ name, value, envKey string }{
		{"data", f.data, "AGENT_HISTORY_DATA"},
		{"backup-dir", f.backupDir, "AGENT_HISTORY_BACKUP_DIR"},
	} {
		dir, _ := setting(s.name, s.value, s.envKey)
		// Else the shell's variable, so the service uses the same
		// database as `backup` and `reparse` run from this shell.
		if dir == "" {
			dir = getenv(s.envKey)
		}
		if dir == "" {
			continue
		}
		// The service doesn't start in this directory.
		abs, err := filepath.Abs(dir)
		if err != nil {
			return service.Definition{}, err
		}
		env[s.envKey] = abs
	}
	if err := hubSettingsEnv(env, lookupEnv, installed, f.settings); err != nil {
		return service.Definition{}, err
	}
	return service.Definition{
		Exec:    exe,
		Home:    home,
		LogPath: service.Hub.LogPath(getenv, home),
		Env:     env,
	}, nil
}

// hubSettingsEnv adds each of hubSettings to env: the flag when given
// non-empty, else the installed value unless the flag was given empty, else
// the shell's variable when set (even empty), else nothing. Every value is
// checked as `serve` checks it; the error names where it came from.
func hubSettingsEnv(env map[string]string, lookupEnv func(string) (string, bool), installed, given map[string]string) error {
	var errs []error
	for _, s := range hubSettings {
		v, isGiven := given[s.env]
		source := "--" + s.flag
		switch iv, inInstalled := installed[s.env]; {
		case isGiven && v != "":
			// The Hub reads an empty AGENT_HISTORY_BACKUP_AT as no backups.
			if s.flag == "backup-at" && strings.EqualFold(v, "off") {
				v = ""
			}
		case !isGiven && inInstalled:
			v, source = iv, "installed "+s.env
		default:
			var set bool
			if v, set = lookupEnv(s.env); !set {
				continue
			}
			source = s.env
		}
		if err := config.Check(s.env, v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", source, err))
			continue
		}
		env[s.env] = v
	}
	return errors.Join(errs...)
}

// serviceStatus is the service manager's report, plus a line when the
// installed definition is older than this binary's template, or can't be
// read.
func serviceStatus(ctx context.Context, m *service.Manager) (string, error) {
	out, err := m.Status(ctx)
	if err != nil {
		return "", err
	}
	out = strings.TrimRight(out, "\n") + "\n"
	switch installed, outdated, err := service.Hub.Outdated(m.Path()); {
	case err != nil:
		out += fmt.Sprintf("reading the service definition: %v\n", err)
	case installed && outdated:
		out += service.Hub.OutdatedMsg() + "\n"
	}
	return out, nil
}

// warnOutdated logs at warn when the definition at path is older than this
// binary's template. serve never rewrites it itself.
func warnOutdated(log *slog.Logger, path string) {
	if installed, outdated, err := service.Hub.Outdated(path); err == nil && installed && outdated {
		log.Warn(service.Hub.OutdatedMsg())
	}
}

// serviceManager is the Hub's service Manager for the current user.
func serviceManager(home string) *service.Manager {
	return service.NewManager(service.Hub, os.Getenv, home)
}

// serviceCmd runs `agent-history-hub service …` (hub.md §2.7).
func serviceCmd(args []string) error {
	if len(args) == 0 {
		return errors.New(serviceUsage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	m := serviceManager(home)
	sub, rest := args[0], args[1:]
	if sub != "install" && len(rest) > 0 {
		return fmt.Errorf("service %s: unexpected argument %q", sub, rest[0])
	}
	switch sub {
	case "install":
		return serviceInstall(ctx, m, home, rest)
	case "uninstall":
		return m.Uninstall(ctx)
	case "start":
		return m.Start(ctx)
	case "stop":
		return m.Stop(ctx)
	case "restart":
		return m.Restart(ctx)
	case "status":
		out, err := serviceStatus(ctx, m)
		if err != nil {
			return err
		}
		fmt.Print(out)
		return nil
	default:
		return errors.New(serviceUsage)
	}
}

// installedEnv is the environment of the definition installed at path, nil
// when there is none. A definition that can't be read is an error, so its
// settings are never silently replaced by defaults.
func installedEnv(path string) (map[string]string, error) {
	env, err := service.InstalledEnv(path)
	if errors.Is(err, iofs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the installed service definition: %w", err)
	}
	return env, nil
}

// serviceInstall writes the definition, (re)starts the service and, on
// Linux, keeps it running after logout.
func serviceInstall(ctx context.Context, m *service.Manager, home string, args []string) error {
	f, err := parseInstallFlags(args)
	if err != nil {
		return err
	}
	installed, err := installedEnv(m.Path())
	if err != nil {
		return err
	}
	exe, err := service.Hub.ResolveExec(os.Getenv, home, f.exe)
	if err != nil {
		return err
	}
	d, err := serviceDefinition(os.LookupEnv, home, exe, f, installed)
	if err != nil {
		return err
	}
	if err := m.Install(ctx, d); err != nil {
		return err
	}
	fmt.Printf("installed and started %s, listening on %s\n", m.Path(), d.Env["AGENT_HISTORY_LISTEN"])
	if runtime.GOOS == "linux" {
		if err := m.EnableLinger(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "agent-history-hub: %v\nTo keep the service running after logout, run:\n  loginctl enable-linger %s\n", err, m.User)
		}
	}
	return nil
}
