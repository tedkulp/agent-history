package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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
// --listen: loopback only, so no history leaves the Machine (hub.md §2.7).
const serviceListen = "127.0.0.1:7878"

const outdatedMsg = "service definition outdated, run `agent-history-hub service install`"

const serviceUsage = "usage: agent-history-hub service install [--exec <path>] [--listen <addr>] [--data <dir>] [--backup-dir <dir>] | uninstall | start | stop | restart | status"

// installFlags are `service install`'s settings, written into the
// definition. There is no config file: install again to change them.
type installFlags struct {
	exe, listen, data, backupDir string
}

// serviceDefinition is the definition `service install` writes, running exe.
func serviceDefinition(getenv func(string) string, home, exe string, f installFlags) (service.Definition, error) {
	listen := f.listen
	if listen == "" {
		listen = serviceListen
	}
	if _, err := config.HealthURL(listen); err != nil {
		return service.Definition{}, fmt.Errorf("--listen: %w", err)
	}
	env := service.Hub.DefinitionEnv(getenv)
	env["AGENT_HISTORY_LISTEN"] = listen
	for k, dir := range map[string]string{"AGENT_HISTORY_DATA": f.data, "AGENT_HISTORY_BACKUP_DIR": f.backupDir} {
		if dir == "" {
			continue
		}
		// The service doesn't start in this directory.
		abs, err := filepath.Abs(dir)
		if err != nil {
			return service.Definition{}, err
		}
		env[k] = abs
	}
	return service.Definition{
		Exec:    exe,
		Home:    home,
		LogPath: filepath.Join(stateDir(getenv, home), "hub.log"),
		Env:     env,
	}, nil
}

// stateDir is $XDG_STATE_HOME/agent-history, else ~/.local/state/agent-history,
// shared with the Collector.
func stateDir(getenv func(string) string, home string) string {
	base := getenv("XDG_STATE_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "agent-history")
}

// serviceStatus is the service manager's report, plus a line when the
// installed definition is older than this binary's template.
func serviceStatus(ctx context.Context, m *service.Manager) (string, error) {
	out, err := m.Status(ctx)
	if err != nil {
		return "", err
	}
	out = strings.TrimRight(out, "\n") + "\n"
	if installed, outdated, err := service.Hub.Outdated(m.Path()); err != nil {
		return "", err
	} else if installed && outdated {
		out += outdatedMsg + "\n"
	}
	return out, nil
}

// warnOutdated logs at warn when the definition at path is older than this
// binary's template. serve never rewrites it itself.
func warnOutdated(log *slog.Logger, path string) {
	if installed, outdated, err := service.Hub.Outdated(path); err == nil && installed && outdated {
		log.Warn(outdatedMsg)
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

// serviceInstall writes the definition, (re)starts the service and, on
// Linux, keeps it running after logout.
func serviceInstall(ctx context.Context, m *service.Manager, home string, args []string) error {
	fs := flag.NewFlagSet("service install", flag.ContinueOnError)
	var f installFlags
	fs.StringVar(&f.exe, "exec", "", "path the service runs (default: the mise shim if installed, else this binary)")
	fs.StringVar(&f.listen, "listen", serviceListen, "listen address written into the service")
	fs.StringVar(&f.data, "data", "", "directory holding hub.db (default: the Hub's default)")
	fs.StringVar(&f.backupDir, "backup-dir", "", "backup target directory (default: the Hub's default)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("service install: unexpected argument %q", fs.Arg(0))
	}
	exe, err := service.Hub.ResolveExec(os.Getenv, home, f.exe)
	if err != nil {
		return err
	}
	d, err := serviceDefinition(os.Getenv, home, exe, f)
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
