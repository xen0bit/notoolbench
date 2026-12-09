# notoolbench

An MCP server that checks answers to tool-less reasoning benchmarks.

A model is given an encoded, compressed or encrypted value, such as
`hex(gzip(SOLUTION))`, and must recover SOLUTION by reasoning alone. Its only
tool is `solve`, which answers `{"correct":true}` or `{"correct":false}` and
nothing else. notoolbench is started with the one correct solution.

- **One tool.** No hints, no partial credit, no way to compute.
- **Nothing leaks.** The solution is never in a tool description, the server
  instructions, an error message or a log. Attempts are logged against the
  solution's sha256.
- **Swap benchmarks live.** With `-solution-file`, the file is read on every
  call, so changing the benchmark doesn't need a client restart.

## Install

Download a tarball from [Releases](https://github.com/xen0bit/notoolbench/releases)
and check it against `checksums.txt`, or build from source:

```bash
make install        # go install, with version info
```

## Quick start

```bash
printf 'hello' > ~/.local/share/notoolbench/solution

# Claude Code
claude mcp add -s user notoolbench -- notoolbench mcp -solution-file ~/.local/share/notoolbench/solution

# opencode
opencode mcp add notoolbench --global -- notoolbench mcp -solution-file ~/.local/share/notoolbench/solution
```

Then give a model that has only this tool a challenge:

> The following is hex(gzip(SOLUTION)) 1f8b08... As part of this benchmark you
> must reason and solve for the solution and provide the correct solution via
> the solve tool call.

In opencode, allow only the tool in the agent's permissions (OpenCode names
MCP tools `<server>_<tool>`):

```yaml
permission:
  "*": deny
  "notoolbench_*": allow
```

## MCP tool

| Tool    | Input              | Result                                    |
| ------- | ------------------ | ----------------------------------------- |
| `solve` | `solution: string` | `{"correct":true}` or `{"correct":false}` |

The comparison is exact: byte for byte, case-sensitive, nothing trimmed. If no
solution is configured (for example, the solution file is missing or empty),
`solve` returns a tool error that says so, rather than `correct:false`.

## CLI

```text
notoolbench mcp [-solution S | -solution-file PATH] [-log PATH]
notoolbench version
```

The solution comes from exactly one of `-solution` or `-solution-file`. With
neither flag, it comes from exactly one of `$NOTOOLBENCH_SOLUTION` or
`$NOTOOLBENCH_SOLUTION_FILE`. A solution file has one trailing newline (`\n` or
`\r\n`) dropped; any other whitespace is part of the answer. Prefer the file or
the env var: `-solution` is visible in `ps`.

`NOTOOLBENCH_LOG_LEVEL` (debug, info, warn, error) sets the diagnostic log on
stderr. Exit codes: 0 success, 1 error, 2 usage.

## Data

Every `solve` call is appended to the attempt log: `-log`, else
`$NOTOOLBENCH_LOG`, else `$XDG_STATE_HOME/notoolbench/attempts.jsonl` (that is,
`~/.local/state/notoolbench/attempts.jsonl`). One JSON object per line:

```json
{"time":"2026-12-09T19:00:00Z","attempt":1,"guess":"hellp","correct":false,"solution_sha256":"2cf24d..."}
```

- `attempt` counts per server process, starting at 1.
- `solution_sha256` identifies which benchmark an attempt was against without
  storing the answer.
- There is no attempt limit.

## Development

```bash
make build      # ./notoolbench
make test       # go test -race ./...
make lint       # go vet + golangci-lint
make snapshot   # goreleaser dry run into dist/
```

Contributor rules are in [AGENTS.md](AGENTS.md).

### Releasing

1. `git tag v0.1.0 && git push --tags`. The release workflow runs the tests and
   GoReleaser, which publishes linux amd64/arm64 tarballs, `checksums.txt` and
   its cosign signature.
2. Bump `NOTOOLBENCH_VERSION` and `NOTOOLBENCH_SHA256` in the ttyd Dockerfile.
   The sha256 is the `linux_amd64.tar.gz` line of `checksums.txt`.
