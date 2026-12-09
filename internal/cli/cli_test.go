package cli

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestParseMCP(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		want    mcpConfig // logPath checked separately
		wantErr bool
	}{
		{name: "nothing", wantErr: true},
		{name: "flag", args: []string{"-solution", "s"}, want: mcpConfig{solution: "s"}},
		{name: "file flag", args: []string{"-solution-file", "/f"}, want: mcpConfig{solutionFile: "/f"}},
		{name: "both flags", args: []string{"-solution", "s", "-solution-file", "/f"}, wantErr: true},
		{name: "empty flag", args: []string{"-solution", ""}, wantErr: true},
		{name: "env", env: map[string]string{SolutionEnv: "e"}, want: mcpConfig{solution: "e"}},
		{name: "file env", env: map[string]string{SolutionFileEnv: "/e"}, want: mcpConfig{solutionFile: "/e"}},
		{name: "both env", env: map[string]string{SolutionEnv: "e", SolutionFileEnv: "/e"}, wantErr: true},
		{name: "flag beats env", args: []string{"-solution-file", "/f"},
			env: map[string]string{SolutionEnv: "e", SolutionFileEnv: "/e"}, want: mcpConfig{solutionFile: "/f"}},
		{name: "stray arg", args: []string{"-solution", "s", "extra"}, wantErr: true},
		{name: "unknown flag", args: []string{"-nope"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(SolutionEnv, "")
			t.Setenv(SolutionFileEnv, "")
			t.Setenv(LogEnv, "")
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			got, err := parseMCP(tc.args)
			if tc.wantErr {
				if !errors.Is(err, errUsage) {
					t.Fatalf("err = %v, want a usage error", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.solution != tc.want.solution || got.solutionFile != tc.want.solutionFile {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLogPath(t *testing.T) {
	t.Setenv(SolutionEnv, "s")
	t.Setenv(SolutionFileEnv, "")
	t.Setenv(LogEnv, "")
	t.Setenv("XDG_STATE_HOME", "/state")
	for _, tc := range []struct {
		args []string
		env  string
		want string
	}{
		{nil, "", filepath.Join("/state", "notoolbench", "attempts.jsonl")},
		{nil, "/env.jsonl", "/env.jsonl"},
		{[]string{"-log", "/flag.jsonl"}, "/env.jsonl", "/flag.jsonl"},
	} {
		t.Setenv(LogEnv, tc.env)
		c, err := parseMCP(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		if c.logPath != tc.want {
			t.Errorf("args %v env %q: log = %q, want %q", tc.args, tc.env, c.logPath, tc.want)
		}
	}
}

func TestRunExitCodes(t *testing.T) {
	t.Setenv(SolutionEnv, "")
	t.Setenv(SolutionFileEnv, "")
	for _, tc := range []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"version"}, 0},
		{[]string{"bogus"}, 2},
		{[]string{"mcp"}, 2},
		{[]string{"mcp", "-solution", "a", "-solution-file", "b"}, 2},
	} {
		if got := Run(tc.args); got != tc.want {
			t.Errorf("Run(%v) = %d, want %d", tc.args, got, tc.want)
		}
	}
}
