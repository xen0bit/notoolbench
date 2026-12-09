// Command notoolbench is an MCP server for tool-less reasoning benchmarks: it
// knows the one correct answer to a challenge and exposes a single tool,
// solve, that says whether a submitted answer is it.
package main

import (
	"os"

	"github.com/xen0bit/notoolbench/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
