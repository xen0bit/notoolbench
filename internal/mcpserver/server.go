// Package mcpserver exposes one benchmark answer over the Model Context
// Protocol, on stdio. There is a single tool, solve, which tells the caller
// whether its answer is the expected solution and nothing more.
//
// # What must not leak
//
// The point of the benchmark is that the model derives the answer by
// reasoning alone, so the solution never appears in a tool description, the
// server instructions, an error message, the attempt log or the diagnostic
// log. The attempt log identifies the benchmark by the solution's sha256.
package mcpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// LogLevelEnv sets the diagnostic log level: debug, info, warn or error.
const LogLevelEnv = "NOTOOLBENCH_LOG_LEVEL"

// NewLogger builds a logger on stderr; over stdio, stdout is the wire.
func NewLogger(level slog.Level) *slog.Logger {
	switch strings.ToLower(os.Getenv(LogLevelEnv)) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

const instructions = `One tool. Submit your answer with solve; it returns only whether it is correct.`

// Options configures the server.
type Options struct {
	Version  string
	Logger   *slog.Logger
	Solution Solution
	// Attempts records every solve call; nil records nothing.
	Attempts *AttemptLog
}

// NewServer builds the MCP server.
func NewServer(opts Options) *mcp.Server {
	if opts.Logger == nil {
		opts.Logger = NewLogger(slog.LevelWarn)
	}
	server := mcp.NewServer(&mcp.Implementation{
		Name:        "notoolbench",
		Title:       "notoolbench",
		Description: "Checks answers to a tool-less reasoning benchmark.",
		Version:     opts.Version,
	}, &mcp.ServerOptions{
		Instructions: instructions,
		Logger:       opts.Logger,
	})
	t := &tools{log: opts.Logger, solution: opts.Solution, attempts: opts.Attempts}
	t.register(server)
	return server
}

// Serve runs the server over stdio until the client disconnects.
func Serve(ctx context.Context, opts Options) error {
	// The stdio transport blocks reading stdin and does not notice ctx being
	// cancelled, so a SIGTERM would leave the process waiting for a client
	// that may never close the pipe. Run it aside and return on whichever
	// comes first.
	errc := make(chan error, 1)
	go func() { errc <- NewServer(opts).Run(ctx, &mcp.StdioTransport{}) }()
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
		return nil
	}
	// The client closing stdin is how a stdio session ends: not an error.
	if err != nil && (errors.Is(err, io.EOF) || strings.Contains(err.Error(), "EOF") || errors.Is(err, context.Canceled)) {
		return nil
	}
	return err
}
