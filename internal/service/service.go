// Package service writes and controls a per-user service definition for one
// of the project's programs, the Collector or the Hub: a launchd agent on
// macOS, a systemd user unit on Linux (collector.md §4.8, hub.md §2.7). The
// definition runs a stable path, the mise shim, the Homebrew link or the
// binary's own path, never a versioned mise or Homebrew install path, so it
// survives an upgrade.
package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Program is what differs between the Collector's and the Hub's services.
type Program struct {
	// Name is the binary's name, which is also the mise shim's. It names
	// the program in the plist's template comment and in guidance.
	Name string
	// Label is the launchd job label.
	Label string
	// UnitName is the systemd user unit.
	UnitName string
	// Description is the unit's Description.
	Description string
	// Args follow the binary in the definition.
	Args []string
	// TemplateVersion is written into every definition. Bump it whenever
	// the program's templates change, so an outdated installed definition
	// can be reported.
	TemplateVersion int
	// TemplateKey is the unit's X- key holding TemplateVersion.
	TemplateKey string
	// LogName is the log file under the state directory on macOS.
	LogName string
	// PassedEnv are the variables copied into the definition when set,
	// because they move the directories the program uses and a service
	// manager doesn't see the shell's environment.
	PassedEnv []string
	// SetEnv are fixed variables written into every definition.
	SetEnv map[string]string
}

// ServiceEnv is set to "1" in the Hub's definition, so `serve` knows the
// service manager started it and will restart it after an upgrade (hub.md
// §4.12).
const ServiceEnv = "AGENT_HISTORY_SERVICE"

// Collector is the Collector's service (collector.md §4.8).
var Collector = Program{
	Name:            "agent-history",
	Label:           "com.tedkulp.agent-history",
	UnitName:        "agent-history.service",
	Description:     "Agent History Collector",
	Args:            []string{"run"},
	TemplateVersion: 1,
	TemplateKey:     "X-AgentHistoryTemplate",
	LogName:         "collector.log",
	PassedEnv:       []string{"MISE_DATA_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME"},
}

// Hub is the Hub's service (hub.md §2.7), separate from the Collector's so
// both run side by side.
var Hub = Program{
	Name:            "agent-history-hub",
	Label:           "com.tedkulp.agent-history-hub",
	UnitName:        "agent-history-hub.service",
	Description:     "Agent History Hub",
	Args:            []string{"serve"},
	TemplateVersion: 1,
	TemplateKey:     "X-AgentHistoryHubTemplate",
	LogName:         "hub.log",
	PassedEnv:       []string{"MISE_DATA_DIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"},
	SetEnv:          map[string]string{ServiceEnv: "1"},
}

// Definition is what a service definition is rendered from.
type Definition struct {
	// Exec is the absolute path of the binary the service runs.
	Exec string
	Home string
	// LogPath receives stdout and stderr on macOS; systemd uses journald.
	LogPath string
	// Env holds extra variables beyond HOME (see DefinitionEnv).
	Env map[string]string
}

// ShimPath is $MISE_DATA_DIR/shims/<name>, defaulting to
// ~/.local/share/mise/shims/<name>.
func (p Program) ShimPath(getenv func(string) string, home string) string {
	return filepath.Join(miseDataDir(getenv, home), "shims", p.Name)
}

// miseDataDir is $MISE_DATA_DIR, defaulting to ~/.local/share/mise.
func miseDataDir(getenv func(string) string, home string) string {
	if dir := getenv("MISE_DATA_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(home, ".local", "share", "mise")
}

// DefaultExec is the path the service runs when none is given: the mise
// shim when it exists, else self, the running binary's own path. The shim
// comes first because under mise self is a versioned install directory that
// an upgrade removes; for the same reason self inside mise's installs
// directory is refused. Under a Homebrew cask self is likewise a versioned
// Caskroom directory, so the cask's <prefix>/bin link is used instead.
func (p Program) DefaultExec(getenv func(string) string, home, self string) (string, error) {
	shim := p.ShimPath(getenv, home)
	if _, err := os.Stat(shim); err == nil {
		return shim, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if within(self, filepath.Join(miseDataDir(getenv, home), "installs")) {
		return "", fmt.Errorf("%s is a versioned mise install that an upgrade removes, and there is no mise shim at %s: pass --exec <path> with a path that stays put", self, shim)
	}
	if link, ok := caskroomLink(self, p.Name); ok {
		if _, err := os.Stat(link); err != nil {
			return "", fmt.Errorf("%s is a versioned Homebrew install that an upgrade removes, and there is no Homebrew link at %s: pass --exec <path> with a path that stays put", self, link)
		}
		return link, nil
	}
	return self, nil
}

// caskName is the Homebrew cask that installs both programs.
const caskName = "agent-history"

// caskroomLink reports whether self, with symlinks resolved, is a binary in
// a versioned Homebrew cask directory, <prefix>/Caskroom/agent-history/<version>/<name>,
// and if so returns the link Homebrew keeps across upgrades, <prefix>/bin/<name>.
func caskroomLink(self, name string) (string, bool) {
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	version := filepath.Dir(self)
	cask := filepath.Dir(version)
	caskroom := filepath.Dir(cask)
	if filepath.Base(self) != name || filepath.Base(cask) != caskName || filepath.Base(caskroom) != "Caskroom" {
		return "", false
	}
	return filepath.Join(filepath.Dir(caskroom), "bin", name), true
}

// ResolveExec is the path the service runs: exe made absolute when given,
// else DefaultExec for the running binary.
func (p Program) ResolveExec(getenv func(string) string, home, exe string) (string, error) {
	if exe != "" {
		return filepath.Abs(exe)
	}
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding this binary: %w; pass --exec <path>", err)
	}
	return p.DefaultExec(getenv, home, self)
}

// LogPath is where launchd sends the program's output on macOS:
// $XDG_STATE_HOME/agent-history/<LogName>, defaulting to
// ~/.local/state/agent-history/<LogName>.
func (p Program) LogPath(getenv func(string) string, home string) string {
	base := getenv("XDG_STATE_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "agent-history", p.LogName)
}

// OutdatedMsg is the warning for an installed definition older than this
// binary's template.
func (p Program) OutdatedMsg() string {
	return "service definition outdated, run `" + p.Name + " service install`"
}

// within reports whether path is inside dir, comparing them with symlinks
// resolved where they exist: os.Executable resolves them on Linux.
func within(path, dir string) bool {
	for _, p := range []*string{&path, &dir} {
		if r, err := filepath.EvalSymlinks(*p); err == nil {
			*p = r
		}
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// DefinitionEnv returns the variables from getenv that the service needs to
// find the same config, state and mise directories as the shell.
func (p Program) DefinitionEnv(getenv func(string) string) map[string]string {
	env := map[string]string{}
	for _, k := range p.PassedEnv {
		if v := getenv(k); v != "" {
			env[k] = v
		}
	}
	return env
}

// envList is HOME followed by d.Env and p.SetEnv in key order; p.SetEnv
// wins over d.Env.
func (p Program) envList(d Definition) [][2]string {
	env := maps.Clone(d.Env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, p.SetEnv)
	list := [][2]string{{"HOME", d.Home}}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		list = append(list, [2]string{k, env[k]})
	}
	return list
}

// Plist renders the launchd agent.
func (p Program) Plist(d Definition) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- %s -->
<plist version="1.0">
<dict>
  <key>Label</key>              <string>%s</string>
  <key>ProgramArguments</key>
  <array>
`, p.plistMarker()+strconv.Itoa(p.TemplateVersion), p.Label)
	for _, arg := range append([]string{d.Exec}, p.Args...) {
		fmt.Fprintf(&b, "    <string>%s</string>\n", xmlEscape(arg))
	}
	b.WriteString(`  </array>
  <key>EnvironmentVariables</key>
  <dict>
`)
	for _, kv := range p.envList(d) {
		fmt.Fprintf(&b, "    <key>%s</key>%s<string>%s</string>\n", kv[0], pad(kv[0], 17), xmlEscape(kv[1]))
	}
	fmt.Fprintf(&b, `  </dict>
  <key>RunAtLoad</key>          <true/>
  <key>KeepAlive</key>          <true/>
  <key>ThrottleInterval</key>   <integer>10</integer>
  <key>StandardOutPath</key>    <string>%s</string>
  <key>StandardErrorPath</key>  <string>%s</string>
</dict>
</plist>
`, xmlEscape(d.LogPath), xmlEscape(d.LogPath))
	return b.Bytes()
}

// pad aligns values after a <key> element for readability.
func pad(key string, width int) string {
	return strings.Repeat(" ", max(1, width-len(key)))
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// Unit renders the systemd user unit.
func (p Program) Unit(d Definition) []byte {
	var b bytes.Buffer
	words := make([]string, 0, 1+len(p.Args))
	for _, w := range append([]string{d.Exec}, p.Args...) {
		words = append(words, strings.ReplaceAll(systemdQuote(w), "$", "$$"))
	}
	fmt.Fprintf(&b, `[Unit]
Description=%s
%s=%d

[Service]
ExecStart=%s
`, p.Description, p.TemplateKey, p.TemplateVersion, strings.Join(words, " "))
	for _, kv := range p.envList(d) {
		fmt.Fprintf(&b, "Environment=%s\n", systemdQuote(kv[0]+"="+kv[1]))
	}
	b.WriteString(`Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`)
	return b.Bytes()
}

// systemdQuote escapes % specifiers and double-quotes s when it holds
// characters systemd would otherwise split on or interpret.
func systemdQuote(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	if !strings.ContainsAny(s, " \t\"'\\;") {
		return s
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// plistMarker precedes the template version in the plist's comment.
func (p Program) plistMarker() string { return p.Name + " service template " }

func (p Program) versionMarker() *regexp.Regexp {
	return regexp.MustCompile(`(?:<!-- ` + regexp.QuoteMeta(p.plistMarker()) + `|^` + regexp.QuoteMeta(p.TemplateKey) + `=)(\d+)`)
}

// InstalledVersion reads the template version of the definition at path. It
// returns 0 for a definition without the program's marker, and an error
// wrapping fs.ErrNotExist when none is installed.
func (p Program) InstalledVersion(path string) (int, error) {
	versionMarker := p.versionMarker()
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if m := versionMarker.FindStringSubmatch(sc.Text()); m != nil {
			return strconv.Atoi(m[1])
		}
	}
	return 0, sc.Err()
}

// Outdated reports whether a service definition is installed at path and,
// if so, whether its template version is older than this binary's, which
// `status` warns about (collector.md §4.8, hub.md §2.7).
func (p Program) Outdated(path string) (installed, outdated bool, err error) {
	v, err := p.InstalledVersion(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, v < p.TemplateVersion, nil
}

// InstalledExec reads the path of the binary the service runs from the
// definition at path. It returns an error wrapping fs.ErrNotExist when
// no definition is installed.
func InstalledExec(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var exe string
	var ok bool
	if strings.HasSuffix(path, ".plist") {
		exe, ok = plistExec(b)
	} else {
		exe, ok = unitExec(b)
	}
	if !ok {
		return "", fmt.Errorf("no program in %s", path)
	}
	return exe, nil
}

// plistExec is the first string of ProgramArguments.
func plistExec(b []byte) (string, bool) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	var inKey, inString, afterKey bool
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				inKey, afterKey = true, false
				text.Reset()
			case "string":
				inString = afterKey
				text.Reset()
			}
		case xml.CharData:
			if inKey || inString {
				text.Write(t)
			}
		case xml.EndElement:
			switch {
			case inKey:
				inKey = false
				afterKey = text.String() == "ProgramArguments"
			case inString:
				return text.String(), true
			}
		}
	}
}

// unitExec is the first word of ExecStart, undoing Unit's quoting.
func unitExec(b []byte) (string, bool) {
	for line := range strings.Lines(string(b)) {
		v, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "ExecStart=")
		if !ok {
			continue
		}
		word, _, ok := systemdUnquote(v)
		if !ok {
			return "", false
		}
		word = strings.ReplaceAll(word, "$$", "$")
		return strings.ReplaceAll(word, "%%", "%"), word != ""
	}
	return "", false
}

// systemdUnquote splits off the first word of v, undoing systemdQuote's
// double quotes and backslashes but not its %% escape. ok is false for an
// unterminated quote.
func systemdUnquote(v string) (word, rest string, ok bool) {
	q, quoted := strings.CutPrefix(v, `"`)
	if !quoted {
		word, rest, _ = strings.Cut(v, " ")
		return word, strings.TrimLeft(rest, " "), true
	}
	var w strings.Builder
	for i := 0; i < len(q); i++ {
		switch c := q[i]; {
		case c == '\\' && i+1 < len(q):
			i++
			w.WriteByte(q[i])
		case c == '"':
			return w.String(), strings.TrimLeft(q[i+1:], " "), true
		default:
			w.WriteByte(c)
		}
	}
	return "", "", false
}

// InstalledEnv reads the variables the definition at path sets, as Unit's
// Environment= lines or Plist's EnvironmentVariables write them, so a new
// install can keep the installed settings. It returns an error wrapping
// fs.ErrNotExist when no definition is installed, and an error naming path
// when the definition can't be parsed.
func InstalledEnv(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var env map[string]string
	if strings.HasSuffix(path, ".plist") {
		env, err = plistEnv(b)
	} else {
		env, err = unitEnv(b)
	}
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return env, nil
}

// plistEnv is the EnvironmentVariables dict's keys and strings.
func plistEnv(b []byte) (map[string]string, error) {
	env := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(b))
	// depth counts open elements; envDepth is the EnvironmentVariables
	// dict's, 0 outside it.
	var depth, envDepth int
	var text strings.Builder
	var lastKey string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if depth != 0 {
				return nil, errors.New("unexpected end of plist")
			}
			return env, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			text.Reset()
			if t.Name.Local == "dict" && envDepth == 0 && lastKey == "EnvironmentVariables" && depth > 2 {
				envDepth = depth
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			switch {
			case depth == envDepth:
				envDepth = 0
				lastKey = ""
			case t.Name.Local == "key":
				lastKey = text.String()
			case t.Name.Local == "string" && envDepth != 0 && depth == envDepth+1:
				env[lastKey] = text.String()
			}
			depth--
		}
	}
}

// unitEnv is the variables of the Environment= lines, undoing Unit's
// quoting.
func unitEnv(b []byte) (map[string]string, error) {
	env := map[string]string{}
	for line := range strings.Lines(string(b)) {
		v, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "Environment=")
		if !ok {
			continue
		}
		for v != "" {
			var word string
			if word, v, ok = systemdUnquote(v); !ok {
				return nil, fmt.Errorf("unterminated quote in %q", line)
			}
			k, val, ok := strings.Cut(strings.ReplaceAll(word, "%%", "%"), "=")
			if !ok {
				return nil, fmt.Errorf("no = in %q", line)
			}
			env[k] = val
		}
	}
	return env, nil
}

// ExecVersion runs `<exe> version` and returns what it prints.
func ExecVersion(ctx context.Context, exe string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, "version")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s version: %w: %s", exe, err, msg)
		}
		return "", fmt.Errorf("%s version: %w", exe, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// VersionCheck runs `<exec> version` for the binary the installed service
// definition at path runs, so a running program can restart into a new
// version after an upgrade replaces that binary (collector.md §4.9, hub.md
// §4.12). Without an installed definition nothing would start the program
// again, so it returns nil: there is no check. An unreadable definition
// logs a warn and also returns nil.
func VersionCheck(path string, log *slog.Logger) func(context.Context) (string, error) {
	exe, err := InstalledExec(path)
	if errors.Is(err, fs.ErrNotExist) {
		log.Info("no service installed, not checking for new versions")
		return nil
	}
	if err != nil {
		log.Warn("reading the service definition, not checking for new versions", "err", err)
		return nil
	}
	return func(ctx context.Context) (string, error) { return ExecVersion(ctx, exe) }
}

// RunFunc runs a command and returns its combined output.
type RunFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs commands for real.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Manager installs and controls the service on one OS.
type Manager struct {
	Program Program
	// OS is runtime.GOOS: "darwin" or "linux".
	OS     string
	Home   string
	UID    int
	User   string
	Getenv func(string) string
	Run    RunFunc
}

// NewManager is the Manager for program p on this OS, for the current user.
func NewManager(p Program, getenv func(string) string, home string) *Manager {
	name := getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return &Manager{
		Program: p,
		OS:      runtime.GOOS,
		Home:    home,
		UID:     os.Getuid(),
		User:    name,
		Getenv:  getenv,
		Run:     Exec,
	}
}

// Path is where the service definition lives.
func (m *Manager) Path() string {
	if m.OS == "darwin" {
		return filepath.Join(m.Home, "Library", "LaunchAgents", m.Program.Label+".plist")
	}
	base := m.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(m.Home, ".config")
	}
	return filepath.Join(base, "systemd", "user", m.Program.UnitName)
}

func (m *Manager) supported() error {
	if m.OS != "darwin" && m.OS != "linux" {
		return fmt.Errorf("services are not supported on %s", m.OS)
	}
	return nil
}

// cmd runs a command, folding its output into the error.
func (m *Manager) cmd(ctx context.Context, name string, args ...string) error {
	out, err := m.Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return nil
}

func (m *Manager) domain() string { return "gui/" + strconv.Itoa(m.UID) }
func (m *Manager) target() string { return m.domain() + "/" + m.Program.Label }

func (m *Manager) systemctl(ctx context.Context, args ...string) error {
	return m.cmd(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

// Install writes the definition and (re)loads it, starting the service. It
// is idempotent: a second install rewrites the file and reloads.
func (m *Manager) Install(ctx context.Context, d Definition) error {
	if err := m.supported(); err != nil {
		return err
	}
	var body []byte
	if m.OS == "darwin" {
		// launchd opens the log itself and doesn't create its directory.
		if err := os.MkdirAll(filepath.Dir(d.LogPath), 0o700); err != nil {
			return err
		}
		body = m.Program.Plist(d)
	} else {
		body = m.Program.Unit(d)
	}
	if err := os.MkdirAll(filepath.Dir(m.Path()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(m.Path(), body, 0o644); err != nil {
		return err
	}
	if m.OS == "darwin" {
		// Unloading fails when the job isn't loaded, which is fine.
		m.Run(ctx, "launchctl", "bootout", m.target())
		return m.bootstrap(ctx)
	}
	if err := m.systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	if err := m.systemctl(ctx, "enable", m.Program.UnitName); err != nil {
		return err
	}
	// restart rather than `enable --now`, which leaves an already running
	// service on the old definition.
	return m.systemctl(ctx, "restart", m.Program.UnitName)
}

// bootstrapRetryDelay spaces bootstrap attempts: launchd finishes a bootout
// asynchronously, and bootstrapping too soon fails with an I/O error.
var bootstrapRetryDelay = 500 * time.Millisecond

func (m *Manager) bootstrap(ctx context.Context) error {
	var err error
	for i := range 5 {
		if err = m.cmd(ctx, "launchctl", "bootstrap", m.domain(), m.Path()); err == nil || i == 4 {
			break
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(bootstrapRetryDelay):
		}
	}
	return err
}

// installed fails with guidance when there is no definition to control.
func (m *Manager) installed() error {
	if err := m.supported(); err != nil {
		return err
	}
	if _, err := os.Stat(m.Path()); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("service not installed: run `%s service install`", m.Program.Name)
	} else if err != nil {
		return err
	}
	return nil
}

// loaded reports whether launchd has the job.
func (m *Manager) loaded(ctx context.Context) bool {
	_, err := m.Run(ctx, "launchctl", "print", m.target())
	return err == nil
}

// Uninstall stops the service and removes its definition. Config and state
// are kept. Uninstalling when nothing is installed is not an error.
func (m *Manager) Uninstall(ctx context.Context) error {
	if err := m.supported(); err != nil {
		return err
	}
	// Stopping fails when the service isn't loaded, which is fine.
	if m.OS == "darwin" {
		m.Run(ctx, "launchctl", "bootout", m.target())
	} else {
		m.Run(ctx, "systemctl", "--user", "disable", "--now", m.Program.UnitName)
	}
	if err := os.Remove(m.Path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if m.OS == "linux" {
		return m.systemctl(ctx, "daemon-reload")
	}
	return nil
}

// Start starts the installed service.
func (m *Manager) Start(ctx context.Context) error {
	if err := m.installed(); err != nil {
		return err
	}
	if m.OS == "linux" {
		return m.systemctl(ctx, "start", m.Program.UnitName)
	}
	if m.loaded(ctx) {
		return m.cmd(ctx, "launchctl", "kickstart", m.target())
	}
	return m.bootstrap(ctx)
}

// Stop stops the service until the next Start, login or boot.
func (m *Manager) Stop(ctx context.Context) error {
	if err := m.supported(); err != nil {
		return err
	}
	if m.OS == "linux" {
		return m.systemctl(ctx, "stop", m.Program.UnitName)
	}
	return m.cmd(ctx, "launchctl", "bootout", m.target())
}

// Restart restarts the service, starting it if it isn't running.
func (m *Manager) Restart(ctx context.Context) error {
	if err := m.installed(); err != nil {
		return err
	}
	if m.OS == "linux" {
		return m.systemctl(ctx, "restart", m.Program.UnitName)
	}
	if !m.loaded(ctx) {
		return m.bootstrap(ctx)
	}
	return m.cmd(ctx, "launchctl", "kickstart", "-k", m.target())
}

// Status returns the service manager's report. A stopped or missing service
// is reported in the output, not as an error.
func (m *Manager) Status(ctx context.Context) (string, error) {
	if err := m.supported(); err != nil {
		return "", err
	}
	var out []byte
	var err error
	if m.OS == "linux" {
		out, err = m.Run(ctx, "systemctl", "--user", "status", m.Program.UnitName)
	} else {
		out, err = m.Run(ctx, "launchctl", "print", m.target())
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			return "service not loaded", nil
		}
	}
	var exitErr *exec.ExitError
	if err != nil && len(out) == 0 && !errors.As(err, &exitErr) {
		return "", err
	}
	return string(out), nil
}

// EnableLinger keeps the user's systemd instance, and so the service,
// running after logout (Linux only).
func (m *Manager) EnableLinger(ctx context.Context) error {
	return m.cmd(ctx, "loginctl", "enable-linger", m.User)
}
