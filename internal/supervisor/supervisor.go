// Package supervisor starts, lists and stops bot servers: one child process per bot (`bot run ...`), each on its own
// port, with its output kept in a log file and an in-memory tail. The bot token goes to the child in its
// environment (BOT_TOKEN), never on its command line, and is not stored: after a server restart, start runners again.
package supervisor

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// ErrNotFound is an unknown runner name.
var ErrNotFound = errors.New("no runner with this name")

// Error is a refused start (bad spec, busy port...). Its message is safe to show.
type Error struct{ msg string }

func (e *Error) Error() string { return e.msg }

func refuse(format string, args ...any) error { return &Error{msg: fmt.Sprintf(format, args...)} }

// Spec is what to run.
type Spec struct {
	Name  string `json:"name"`
	Logic string `json:"logic"` // grok | echo
	Port  int    `json:"port"`
	Token string `json:"token"`
	// Mode is "webhook" (the messenger pushes updates to the bot's port, default) or "poll" (getUpdates).
	Mode string `json:"mode"`
}

// Runner is a supervised bot server (never with its token).
type Runner struct {
	Name      string    `json:"name"`
	Logic     string    `json:"logic"`
	Port      int       `json:"port"`
	Mode      string    `json:"mode"`
	BotID     int64     `json:"bot_id"`
	PID       int       `json:"pid"`
	State     string    `json:"state"` // running | exited | stopped
	ExitCode  int       `json:"exit_code"`
	StartedAt time.Time `json:"started_at"`
	URL       string    `json:"url"`
	LogFile   string    `json:"log_file"`
}

type proc struct {
	Runner
	cmd  *exec.Cmd
	tail []string
	done chan struct{}
}

// Supervisor owns the child processes.
type Supervisor struct {
	// Exe is the binary to run (default: this executable); APIURL is the messenger the bots connect to.
	Exe     string
	APIURL  string
	LogDir  string
	Logics  []string
	mu      sync.Mutex
	runners map[string]*proc
}

// New returns a supervisor writing logs under logDir.
func New(apiURL, logDir string) *Supervisor {
	exe, _ := os.Executable()
	return &Supervisor{Exe: exe, APIURL: apiURL, LogDir: logDir, Logics: []string{"grok", "echo"}, runners: map[string]*proc{}}
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// Start launches a bot server.
func (s *Supervisor) Start(sp Spec) (Runner, error) {
	if !nameRe.MatchString(sp.Name) {
		return Runner{}, refuse("name must be 1-32 characters: a-z, 0-9, _ and -")
	}
	if sp.Logic == "" {
		sp.Logic = "grok"
	}
	if !contains(s.Logics, sp.Logic) {
		return Runner{}, refuse("logic must be one of %v", s.Logics)
	}
	if sp.Mode == "" {
		sp.Mode = "webhook"
	}
	if sp.Mode != "webhook" && sp.Mode != "poll" {
		return Runner{}, refuse("mode must be webhook or poll")
	}
	if sp.Port < 1024 || sp.Port > 65535 {
		return Runner{}, refuse("port must be 1024-65535")
	}
	botID, ok := tokenID(sp.Token)
	if !ok {
		return Runner{}, refuse("token must look like <bot id>:<secret> (get it from BotFather)")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.runners {
		if p.State != "running" {
			continue
		}
		if p.Name == sp.Name {
			return Runner{}, refuse("runner %s is already running", sp.Name)
		}
		if p.Port == sp.Port {
			return Runner{}, refuse("port %d is used by runner %s", sp.Port, p.Name)
		}
	}
	if err := os.MkdirAll(s.LogDir, 0o700); err != nil {
		return Runner{}, err
	}
	logPath := filepath.Join(s.LogDir, sp.Name+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return Runner{}, err
	}
	cmd := exec.Command(s.Exe, "run", "--logic", sp.Logic, "--port", strconv.Itoa(sp.Port), "--api", s.APIURL, "--mode", sp.Mode)
	cmd.Env = append(os.Environ(), "BOT_TOKEN="+sp.Token)
	cmd.SysProcAttr = sysProcAttr()
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return Runner{}, err
	}
	p := &proc{Runner: Runner{Name: sp.Name, Logic: sp.Logic, Port: sp.Port, Mode: sp.Mode, BotID: botID, PID: cmd.Process.Pid, State: "running",
		StartedAt: time.Now().UTC(), URL: "http://127.0.0.1:" + strconv.Itoa(sp.Port), LogFile: logPath}, cmd: cmd, done: make(chan struct{})}
	s.runners[sp.Name] = p
	go s.pump(p, pr, logFile)
	go func() {
		err := cmd.Wait()
		_ = pw.Close()
		s.mu.Lock()
		if p.State == "running" {
			p.State = "exited"
		}
		p.ExitCode = exitCode(err)
		s.mu.Unlock()
		close(p.done)
	}()
	return p.Runner, nil
}

func (s *Supervisor) pump(p *proc, r io.Reader, f *os.File) {
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := redact(sc.Text())
		_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line)
		s.mu.Lock()
		p.tail = append(p.tail, line)
		if len(p.tail) > 500 {
			p.tail = p.tail[len(p.tail)-500:]
		}
		s.mu.Unlock()
	}
}

// List returns every runner, running first.
func (s *Supervisor) List() []Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Runner, 0, len(s.runners))
	for _, p := range s.runners {
		out = append(out, p.Runner)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].State == "running") != (out[j].State == "running") {
			return out[i].State == "running"
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Stop stops a runner (SIGTERM, then SIGKILL after 5 s).
func (s *Supervisor) Stop(name string) (Runner, error) {
	s.mu.Lock()
	p, ok := s.runners[name]
	if !ok {
		s.mu.Unlock()
		return Runner{}, ErrNotFound
	}
	running := p.State == "running"
	if running {
		p.State = "stopped"
	}
	s.mu.Unlock()
	if running {
		_ = terminate(p.cmd.Process)
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return p.Runner, nil
}

// StopAll stops every running child (server shutdown).
func (s *Supervisor) StopAll() {
	for _, r := range s.List() {
		if r.State == "running" {
			_, _ = s.Stop(r.Name)
		}
	}
}

// Logs returns the last n lines (default 100) of a runner's output.
func (s *Supervisor) Logs(name string, n int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.runners[name]
	if !ok {
		return nil, ErrNotFound
	}
	if n <= 0 || n > 500 {
		n = 100
	}
	from := max(len(p.tail)-n, 0)
	return append([]string{}, p.tail[from:]...), nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

var tokenRe = regexp.MustCompile(`^(\d+):[A-Za-z0-9_-]{20,}$`)

func tokenID(tok string) (int64, bool) {
	m := tokenRe.FindStringSubmatch(tok)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	return id, err == nil
}

var anyToken = regexp.MustCompile(`(\d+):[A-Za-z0-9_-]{20,}`)

func redact(s string) string { return anyToken.ReplaceAllString(s, "$1:***") }

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
