package mcpserver

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, opts Options) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	opts.Version, opts.Logger = "test", slog.New(slog.DiscardHandler)
	server := NewServer(opts)
	ct, stt := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, stt, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call invokes a tool and returns its text, failing the test on a tool
// error unless wantErr is set.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, wantErr bool) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	out := strings.Join(parts, "\n")
	if res.IsError != wantErr {
		t.Fatalf("%s: IsError=%v, want %v: %s", name, res.IsError, wantErr, out)
	}
	return out
}

func solve(t *testing.T, cs *mcp.ClientSession, guess string) bool {
	t.Helper()
	out := call(t, cs, "solve", map[string]any{"solution": guess}, false)
	var r struct {
		Correct *bool `json:"correct"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Correct == nil {
		t.Fatalf("solve(%q): not {\"correct\":bool}: %s", guess, out)
	}
	return *r.Correct
}

func TestOnlySolve(t *testing.T) {
	cs := connect(t, Options{Solution: Fixed("hello")})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "solve" {
		var names []string
		for _, tl := range res.Tools {
			names = append(names, tl.Name)
		}
		t.Fatalf("tools = %v, want [solve]", names)
	}
	if strings.Contains(res.Tools[0].Description, "hello") {
		t.Fatal("tool description leaks the solution")
	}
}

func TestFixed(t *testing.T) {
	cs := connect(t, Options{Solution: Fixed("hello world")})
	for guess, want := range map[string]bool{
		"hello world":   true,
		"hello World":   false,
		"hello world\n": false,
		" hello world":  false,
		"hello":         false,
		"":              false,
	} {
		if got := solve(t, cs, guess); got != want {
			t.Errorf("solve(%q) = %v, want %v", guess, got, want)
		}
	}
}

func TestFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "solution")
	cs := connect(t, Options{Solution: FromFile(path, slog.New(slog.DiscardHandler))})

	// Missing: a tool error that does not name the path.
	if out := call(t, cs, "solve", map[string]any{"solution": "x"}, true); strings.Contains(out, path) {
		t.Fatalf("error leaks the solution path: %s", out)
	}

	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("first\n") // one trailing newline is dropped
	if !solve(t, cs, "first") || solve(t, cs, "first\n") {
		t.Fatal("trailing newline not handled")
	}
	write("second\r\n")
	if !solve(t, cs, "second") || solve(t, cs, "first") {
		t.Fatal("file not re-read between calls")
	}
	write("  spaced\n\n") // only one newline goes; the rest is the answer
	if !solve(t, cs, "  spaced\n") {
		t.Fatal("whitespace beyond one trailing newline was trimmed")
	}
	write("\n")
	call(t, cs, "solve", map[string]any{"solution": ""}, true)
}

func TestAttemptLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "attempts.jsonl")
	log, err := OpenAttemptLog(path)
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, Options{Solution: Fixed("secret"), Attempts: log})
	solve(t, cs, "guess")
	solve(t, cs, "secret")

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sum := sha256.Sum256([]byte("secret"))
	wantSum := hex.EncodeToString(sum[:])
	var got []Attempt
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.Contains(sc.Text(), `"guess":"guess"`) && strings.Contains(sc.Text(), "secret") {
			t.Fatalf("wrong attempt's line contains the solution: %s", sc.Text())
		}
		var a Attempt
		if err := json.Unmarshal(sc.Bytes(), &a); err != nil {
			t.Fatalf("bad line %q: %v", sc.Text(), err)
		}
		got = append(got, a)
	}
	if len(got) != 2 {
		t.Fatalf("got %d lines, want 2", len(got))
	}
	for i, want := range []Attempt{{Attempt: 1, Guess: "guess"}, {Attempt: 2, Guess: "secret", Correct: true}} {
		a := got[i]
		if a.Attempt != want.Attempt || a.Guess != want.Guess || a.Correct != want.Correct ||
			a.SolutionSHA256 != wantSum || a.Time.IsZero() {
			t.Errorf("line %d = %+v", i+1, a)
		}
	}
}
