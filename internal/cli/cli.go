// Package cli is the notoolbench command line.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/xen0bit/notoolbench/internal/buildinfo"
	"github.com/xen0bit/notoolbench/internal/mcpserver"
)

const usage = `notoolbench - checks answers to a tool-less reasoning benchmark over MCP

  notoolbench mcp [-solution S | -solution-file PATH] [-log PATH]
                                MCP over stdio with one tool, solve
  notoolbench version

The solution comes from exactly one of -solution or -solution-file; with
neither flag, from exactly one of $NOTOOLBENCH_SOLUTION or
$NOTOOLBENCH_SOLUTION_FILE. A solution file is read on every solve call, so
the benchmark can change without restarting the client; one trailing newline
is dropped. Prefer the file or the env var: a -solution flag shows in ps.

Every attempt is appended to -log (default $NOTOOLBENCH_LOG, else
$XDG_STATE_HOME/notoolbench/attempts.jsonl), recording the solution's sha256
but never the solution itself.
`

// Environment variables.
const (
	SolutionEnv     = "NOTOOLBENCH_SOLUTION"
	SolutionFileEnv = "NOTOOLBENCH_SOLUTION_FILE"
	LogEnv          = "NOTOOLBENCH_LOG"
)

// Run executes the command line and returns the exit code.
func Run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	ctx, cleanup := shutdownContext()
	defer cleanup()
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "version", "-version", "--version":
		fmt.Println(buildinfo.String())
		return 0
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return 0
	case "mcp":
		err = runMCP(ctx, rest)
	default:
		fmt.Fprintf(os.Stderr, "notoolbench: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "notoolbench %s: %v\n", cmd, err)
		return 2
	default:
		fmt.Fprintf(os.Stderr, "notoolbench %s: %v\n", cmd, err)
		return 1
	}
}

var errUsage = errors.New("usage")

func usageErr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, a...))
}

// mcpConfig is runMCP's parsed command line, split out so the source rules
// can be tested without starting a server.
type mcpConfig struct {
	solution     string
	solutionFile string
	logPath      string
}

func parseMCP(args []string) (mcpConfig, error) {
	fs := flag.NewFlagSet("notoolbench mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var c mcpConfig
	fs.StringVar(&c.solution, "solution", "", "the correct `answer` (visible in ps; prefer -solution-file)")
	fs.StringVar(&c.solutionFile, "solution-file", "", "read the answer from `path` on every solve call")
	fs.StringVar(&c.logPath, "log", "", "append attempts to this JSONL `path`")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fs.Usage()
			return c, err
		}
		return c, usageErr("%v", err)
	}
	if fs.NArg() > 0 {
		return c, usageErr("unexpected argument %q", fs.Arg(0))
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	// Flags override the environment as a pair, so a stray env var never
	// fights an explicit flag; within either, exactly one source is allowed.
	switch {
	case set["solution"] && set["solution-file"]:
		return c, usageErr("give -solution or -solution-file, not both")
	case set["solution"] || set["solution-file"]:
	default:
		c.solution, c.solutionFile = os.Getenv(SolutionEnv), os.Getenv(SolutionFileEnv)
		switch {
		case c.solution != "" && c.solutionFile != "":
			return c, usageErr("set %s or %s, not both", SolutionEnv, SolutionFileEnv)
		case c.solution == "" && c.solutionFile == "":
			return c, usageErr("no solution: pass -solution-file PATH or -solution S, or set %s or %s",
				SolutionFileEnv, SolutionEnv)
		}
	}
	if c.solutionFile == "" && c.solution == "" {
		return c, usageErr("the solution is empty")
	}
	if !set["log"] {
		c.logPath = os.Getenv(LogEnv)
	}
	if c.logPath == "" {
		c.logPath = defaultLog()
	}
	return c, nil
}

func runMCP(ctx context.Context, args []string) error {
	c, err := parseMCP(args)
	if err != nil {
		return err
	}
	logger := mcpserver.NewLogger(slog.LevelWarn)
	sol := mcpserver.Fixed(c.solution)
	if c.solutionFile != "" {
		abs, err := filepath.Abs(c.solutionFile)
		if err != nil {
			return err
		}
		sol = mcpserver.FromFile(abs, logger)
	}
	attempts, err := mcpserver.OpenAttemptLog(c.logPath)
	if err != nil {
		return err
	}
	return mcpserver.Serve(ctx, mcpserver.Options{
		Version:  buildinfo.Version,
		Logger:   logger,
		Solution: sol,
		Attempts: attempts,
	})
}

// defaultLog is $XDG_STATE_HOME/notoolbench/attempts.jsonl, falling back to
// ~/.local/state as the XDG spec says.
func defaultLog() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "notoolbench", "attempts.jsonl")
}

// shutdownGrace is how long a clean shutdown may take after a signal before
// the process exits anyway.
const shutdownGrace = 5 * time.Second

// shutdownContext is cancelled by the first SIGINT or SIGTERM. Shutdown must
// not be able to hang: after the first signal the default handling is
// restored, so a second signal kills the process, and if the command has not
// returned within shutdownGrace the process exits regardless.
func shutdownContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-sigc:
			signal.Stop(sigc)
			cancel()
			select {
			case <-done:
			case <-time.After(shutdownGrace):
				fmt.Fprintln(os.Stderr, "notoolbench: shutdown did not finish in time; exiting")
				os.Exit(1)
			}
		case <-done:
		}
	}()
	return ctx, func() {
		signal.Stop(sigc)
		close(done)
		cancel()
	}
}
