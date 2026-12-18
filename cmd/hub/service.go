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

const serviceUsage = "usage: agent-history-hub service install [--exec <path>] [--listen <addr>] [--data <dir>] [--backup-dir <dir>] | uninstall | start | stop | restart | status"

// installFlags are `service install`'s settings, written into the
// definition. There is no config file: install again to change them.
type installFlags struct {
	exe, listen, data, backupDir string
	// cleared holds the flags given with an empty value, by name. They
	// reset their setting to its default instead of keeping the installed
	// one.
	cleared map[string]bool
}

// serviceDefinition is the definition `service install` writes, running exe.
// installed is the environment of the definition already installed, nil
// when there is none. Each setting comes from its flag, else, unless the
// flag was given empty, from installed, else from its default.
func serviceDefinition(getenv func(string) string, home, exe string, f installFlags, installed map[string]string) (service.Definition, error) {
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
	return service.Definition{
		Exec:    exe,
		Home:    home,
		LogPath: service.Hub.LogPath(getenv, home),
		Env:     env,
	}, nil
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
	fs := flag.NewFlagSet("service install", flag.ContinueOnError)
	var f installFlags
	fs.StringVar(&f.exe, "exec", "", "path the service runs (default: the mise shim if installed, else this binary)")
	fs.StringVar(&f.listen, "listen", "", "listen address written into the service (default: the installed one, else "+serviceListen+"; empty: "+serviceListen+")")
	fs.StringVar(&f.data, "data", "", "directory holding hub.db (default: the installed one, else $AGENT_HISTORY_DATA, else the Hub's default; empty: the default without the installed one)")
	fs.StringVar(&f.backupDir, "backup-dir", "", "backup target directory (default: the installed one, else $AGENT_HISTORY_BACKUP_DIR, else the Hub's default; empty: the default without the installed one)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("service install: unexpected argument %q", fs.Arg(0))
	}
	f.cleared = map[string]bool{}
	fs.Visit(func(fl *flag.Flag) {
		if fl.Value.String() == "" {
			f.cleared[fl.Name] = true
		}
	})
	installed, err := installedEnv(m.Path())
	if err != nil {
		return err
	}
	exe, err := service.Hub.ResolveExec(os.Getenv, home, f.exe)
	if err != nil {
		return err
	}
	d, err := serviceDefinition(os.Getenv, home, exe, f, installed)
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
