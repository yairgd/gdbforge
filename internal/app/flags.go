package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/yairgd/gdbforge/internal/gdb"
)

// Backend kinds selected with -g (default gdb).
const (
	BackendGDB = "gdb"
	BackendDLV = "dlv"
	BackendPY  = "py"
)

// SessionConfig holds CLI options for a debugger session.
//
// Usage (cgdb-style):
//
//	gdbforge [gdbforge options] [--] [debugger options]
//
// Examples:
//
//	gdbforge -g gdb
//	gdbforge ./hello
//	gdbforge -g dlv ./hello
//	gdbforge -d /usr/bin/gdb ./hello a b
//	gdbforge -d /usr/bin/gdb -- -nx -x r5_debug.gdb ./zephyr.elf
//	gdbforge -g dlv -d /usr/local/bin/dlv ./hello
//	gdbforge -g py script.py
//	gdbforge -g py -- -m pytest tests/x.py::test_foo
//	gdbforge -g py --call pkg.mod:func
type SessionConfig struct {
	// Kind is the backend: gdb, dlv or py (from -g).
	Kind string
	// GDBPath is the debugger binary path (from -d). Name kept for GDB-era call sites.
	GDBPath string
	// GDBArgs are arguments after the debugger binary.
	// For gdb: injected after --interpreter=mi2 (cgdb-style "[gdb options]").
	// For dlv: program and args after `dlv exec --`.
	GDBArgs []string
	// StartupRun holds `-x` scripts and run-control `-ex` commands lifted out of GDBArgs
	// (gdb only); they are sent once the UI is up (see gdb.SplitStartupRun).
	StartupRun []string
	// Connect is host:port of an already-listening headless dlv (-connect, dlv only).
	// No program is needed; dlv exec is not run locally.
	Connect string
	// Call is "pkg.mod:func" from --call (py only); the script argument is not required then.
	Call string
	// Prog is a best-effort display hint (last non-flag arg); may be empty.
	Prog string
	// ProgArgs is kept for tests/legacy callers; unused when GDBArgs is set
	// via -- pass-through. Prefer GDBArgs.
	ProgArgs []string
	// InferiorTTY, if set, routes program stdio to that path (external
	// terminal) instead of the in-app IO pane. Also GDBFORGE_INFERIOR_TTY.
	InferiorTTY string
	// LogFile, if set, appends structured logs to that path (-log / --log).
	// Empty means no file logging (default).
	LogFile string
	// Serve, if set, is a loopback address that serves the Remote services over REST and
	// MCP (-serve); ServeToken is the bearer token it requires (-serve-token or GDBFORGE_TOKEN).
	Serve, ServeToken string
}

func splitDashDash(args []string) (before, after []string, found bool) {
	for i, a := range args {
		if a == "--" {
			return append([]string{}, args[:i]...), append([]string{}, args[i+1:]...), true
		}
	}
	return args, nil, false
}

func inferProg(gdbArgs []string) string {
	for i := len(gdbArgs) - 1; i >= 0; i-- {
		a := gdbArgs[i]
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		// Skip values of common option pairs (-x FILE, -ex CMD, …) when the
		// previous token is a flag that takes an argument.
		if i > 0 {
			prev := gdbArgs[i-1]
			switch prev {
			case "-x", "-ex", "-iex", "-ix", "-e", "-se", "-s", "-symbols",
				"-readnow", "-r", "-d", "-cd", "-tty", "-b", "-l", "-w":
				continue
			}
			if strings.HasPrefix(prev, "-x=") || strings.HasPrefix(prev, "-ex=") {
				continue
			}
		}
		return a
	}
	return ""
}

func normalizeKind(k string) (string, error) {
	k = strings.ToLower(strings.TrimSpace(k))
	switch k {
	case BackendGDB, BackendDLV, BackendPY:
		return k, nil
	case "":
		return BackendGDB, nil
	default:
		return "", fmt.Errorf("unknown backend %q (want gdb, dlv or py)", k)
	}
}

// ParseFlags turns argv (without the program name) into a SessionConfig.
// It returns flag.ErrHelp for -h/-help so the caller can exit quietly.
func ParseFlags(args []string) (SessionConfig, error) {
	cfg, err := parseFlags(args)
	if err == nil && cfg.IsGDB() {
		cfg.GDBArgs, cfg.StartupRun = gdb.SplitStartupRun(cfg.GDBArgs)
	}
	return cfg, err
}

func parseFlags(args []string) (SessionConfig, error) {
	before, after, passThrough := splitDashDash(args)

	fs := flag.NewFlagSet("gdbforge", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	kind := fs.String("g", BackendGDB, "backend kind: gdb, dlv or py")
	connect := fs.String("connect", "", "dlv backend: connect to a headless dlv at host:port (no local program)")
	call := fs.String("call", "", "py backend: debug pkg.mod:func instead of a script")
	// Empty default: filled from -g when -d is omitted.
	debuggerPath := fs.String("d", "", "path to the debugger binary (default: matches -g)")
	inferiorTTY := fs.String("inferior-tty", "", "external pts for program stdio, or external to open a new terminal (or GDBFORGE_INFERIOR_TTY)")
	logFile := fs.String("log", "", "append structured logs to file (default: no file logging)")
	serve := fs.String("serve", "", "serve debugger services over REST and MCP on this loopback address, e.g. 127.0.0.1:7777")
	serveToken := fs.String("serve-token", "", "bearer token required by -serve (or GDBFORGE_TOKEN)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gdbforge [gdbforge options] [--] [debugger options]\n\n")
		fmt.Fprintf(os.Stderr, "gdbforge Options:\n")
		fmt.Fprintf(os.Stderr, "  -g kind           Backend: gdb, dlv or py (default \"gdb\")\n")
		fmt.Fprintf(os.Stderr, "  -call mod:func    With -g py: debug pkg.mod:func instead of a script\n")
		fmt.Fprintf(os.Stderr, "  -connect addr     With -g dlv: attach to a headless dlv at host:port (no local program needed)\n")
		fmt.Fprintf(os.Stderr, "  -d path           Debugger binary (default: gdb, dlv or python3 matching -g)\n")
		fmt.Fprintf(os.Stderr, "  -inferior-tty pts External terminal slave for program stdio (TUI apps);\n")
		fmt.Fprintf(os.Stderr, "                    \"external\" opens a new terminal (dlv: headless dlv runs there)\n")
		fmt.Fprintf(os.Stderr, "  -log file         Append structured logs to file (off by default)\n")
		fmt.Fprintf(os.Stderr, "  -serve addr       Serve debugger services over REST and MCP on a loopback address (off by default)\n")
		fmt.Fprintf(os.Stderr, "  -serve-token tok  Bearer token that -serve requires (or GDBFORGE_TOKEN)\n")
		fmt.Fprintf(os.Stderr, "  help -mcp         How to let an AI agent drive gdbforge (-serve), with the prompt to give it\n")
		fmt.Fprintf(os.Stderr, "  -version          Print version and exit\n")
		fmt.Fprintf(os.Stderr, "  -h, --help        Print help and exit\n")
		fmt.Fprintf(os.Stderr, "  --                End of gdbforge options; rest passed to the debugger\n\n")
		// Handled in main before this FlagSet ever runs, like -version, because
		// everything after the script name has to reach the script untouched.
		fmt.Fprintf(os.Stderr, "Bundled scripts:\n")
		fmt.Fprintf(os.Stderr, "  --list-scripts               List bundled scripts and their descriptions\n")
		fmt.Fprintf(os.Stderr, "  --run-script NAME [ARGS...]  Run a bundled script without starting the TUI\n\n")
		fmt.Fprintf(os.Stderr, "Examples:\n")
		fmt.Fprintf(os.Stderr, "  gdbforge --list-scripts\n")
		fmt.Fprintf(os.Stderr, "  gdbforge --run-script zynqmp-park-el3.sh --help\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g gdb              # start without a program (attach/kernel debug)\n")
		fmt.Fprintf(os.Stderr, "  gdbforge ./hello\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g dlv ./hello\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g dlv              # start without a program, then :lua remotedlv ./app\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g dlv -connect 192.168.20.50:2345   # dlv already running on the board\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g py script.py\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g py -- -m pytest tests/x.py::test_foo\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g py --call pkg.mod:func\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -inferior-tty external -- ./hello             # TUI program in its own terminal\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g dlv -inferior-tty external -- ./hello-go   # Go TUI program\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -d /usr/bin/gdb ./hello a b\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -g dlv -d /usr/local/bin/dlv ./pkg\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -d /usr/bin/gdb -- -nx -x ./r5_debug.gdb ./zephyr.elf\n")
		fmt.Fprintf(os.Stderr, "  gdbforge --log gdbforge.log ./hello\n")
		fmt.Fprintf(os.Stderr, "  GDBFORGE_INFERIOR_TTY=/dev/pts/3 gdbforge ./my_tui\n")
		fmt.Fprintf(os.Stderr, "  gdbforge -serve 127.0.0.1:7777 -serve-token T ./hello   # REST /api + MCP /mcp;\n")
		fmt.Fprintf(os.Stderr, "                                     # clients send: Authorization: Bearer T\n")
		fmt.Fprintf(os.Stderr, "  GDBFORGE_TOKEN=T gdbforge -serve 127.0.0.1:7777 ./hello   # token from the environment\n")
	}

	if err := fs.Parse(before); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return SessionConfig{}, err
		}
		fs.Usage()
		return SessionConfig{}, err
	}

	backend, err := normalizeKind(*kind)
	if err != nil {
		fs.Usage()
		return SessionConfig{}, err
	}

	path := strings.TrimSpace(*debuggerPath)
	if path == "" {
		path = backend
		if backend == BackendPY {
			path = "python3"
		}
	}

	cfg := SessionConfig{Kind: backend, GDBPath: path}
	cfg.InferiorTTY = strings.TrimSpace(*inferiorTTY)
	if cfg.InferiorTTY == "" {
		cfg.InferiorTTY = strings.TrimSpace(os.Getenv("GDBFORGE_INFERIOR_TTY"))
	}
	cfg.LogFile = strings.TrimSpace(*logFile)
	cfg.Serve = strings.TrimSpace(*serve)
	cfg.ServeToken = strings.TrimSpace(*serveToken)
	if cfg.ServeToken == "" {
		cfg.ServeToken = strings.TrimSpace(os.Getenv("GDBFORGE_TOKEN"))
	}
	if cfg.Serve != "" && cfg.ServeToken == "" {
		fs.Usage()
		return SessionConfig{}, errors.New("-serve needs a token (-serve-token or GDBFORGE_TOKEN)")
	}

	cfg.Connect = strings.TrimSpace(*connect)
	if cfg.Connect != "" {
		if backend != BackendDLV {
			fs.Usage()
			return SessionConfig{}, errors.New("-connect needs -g dlv")
		}
		// A program is optional: it only names the local binary for display.
		if rest := fs.Args(); len(rest) > 0 && !passThrough {
			cfg.Prog = rest[0]
		}
		return cfg, nil
	}

	cfg.Call = strings.TrimSpace(*call)
	if cfg.Call != "" {
		if backend != BackendPY {
			fs.Usage()
			return SessionConfig{}, errors.New("--call needs -g py")
		}
		return cfg, nil
	}

	if passThrough {
		if len(after) == 0 {
			fs.Usage()
			return SessionConfig{}, errors.New("missing debugger options after --")
		}
		cfg.GDBArgs = after
		cfg.Prog = inferProg(after)
		return cfg, nil
	}

	rest := fs.Args()
	if len(rest) == 0 {
		if backend != BackendPY {
			// A program is optional for attach workflows: kgdb, gdbserver,
			// core files, targets configured from the GDB console/Lua, and
			// for dlv a later dlv_connect (e.g. :lua remotedlv).
			return cfg, nil
		}
		fs.Usage()
		if backend == BackendPY {
			return SessionConfig{}, errors.New("missing script (required for py)")
		}
	}
	cfg.Prog = rest[0]
	if len(rest) > 1 {
		cfg.ProgArgs = append([]string{}, rest[1:]...)
		if backend != BackendGDB {
			// dlv exec -- prog args...
			cfg.GDBArgs = append([]string{rest[0]}, rest[1:]...)
		} else {
			cfg.GDBArgs = append([]string{"--args", rest[0]}, rest[1:]...)
		}
	} else {
		cfg.GDBArgs = []string{rest[0]}
	}
	return cfg, nil
}

func (c SessionConfig) IsDLV() bool {
	return c.Kind == BackendDLV
}

func (c SessionConfig) IsPY() bool {
	return c.Kind == BackendPY
}

func (c SessionConfig) IsGDB() bool {
	return c.Kind == BackendGDB || c.Kind == ""
}
