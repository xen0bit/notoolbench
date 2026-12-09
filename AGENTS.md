# notoolbench

An MCP server with one tool, `solve`, that tells a model whether its answer to
a tool-less reasoning benchmark is correct. See README.md for usage.

## Layout

| Path                                | What                                                        |
| ----------------------------------- | ----------------------------------------------------------- |
| `cmd/notoolbench/main.go`           | entrypoint: `os.Exit(cli.Run(os.Args[1:]))`                 |
| `internal/cli/`                     | flag parsing, solution source rules, signal handling        |
| `internal/mcpserver/server.go`      | server, instructions, stdio transport                       |
| `internal/mcpserver/solve.go`       | solution sources, attempt log, the `solve` tool             |
| `internal/buildinfo/`               | version stamped in with `-ldflags -X`                       |

## Rules every change follows

- **The solution never leaks.** Not in a tool description, the server
  instructions, an error message, the attempt log or the stderr log. The
  attempt log stores the solution's sha256; errors name the condition, never
  the path or the value. Tests check this.
- **The model learns only correct or not.** `solve` returns exactly
  `{"correct":true}` or `{"correct":false}`. No hints, distances or partial
  matches. A wrong answer is not a tool error; a missing solution is.
- **Results are text only.** Some clients drop `structuredContent`.
- **No tool touches the filesystem or network** beyond reading the configured
  solution file and appending to the attempt log.
- **stdout is the protocol.** Diagnostics go to stderr through slog.
- Tool description, server instructions and the README tool table change
  together.

## Build and test

```bash
make test                                   # everything, with -race
go test ./internal/mcpserver/ -run File     # focused
make lint
```

Tests use the standard library only. MCP tests drive the server over
`mcp.NewInMemoryTransports()` with the `connect` and `call` helpers in
`internal/mcpserver/server_test.go`.

## CI and release

`.github/workflows/ci.yml` runs tests (Go 1.27 and latest), gofmt, vet,
golangci-lint, govulncheck and a GoReleaser snapshot. Pushing a `v*` tag runs
`.github/workflows/release.yml`.
