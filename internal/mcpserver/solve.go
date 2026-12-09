package mcpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// --- where the solution comes from -----------------------------------------

// Solution yields the expected answer when solve is called.
type Solution func() (string, error)

// errNotConfigured is what the agent sees when there is no solution to check
// against. It names the condition, never the path or the value.
var errNotConfigured = errors.New("the benchmark is not configured: the server has no solution to check against. " +
	"This is a setup problem, not a wrong answer; stop and report it")

// Fixed is a solution given once at startup.
func Fixed(s string) Solution {
	return func() (string, error) {
		if s == "" {
			return "", errNotConfigured
		}
		return s, nil
	}
}

// FromFile reads the solution from path on every call, so the benchmark can
// be changed without restarting the client. One trailing newline is dropped,
// since editors and echo add one; any other whitespace is part of the answer.
func FromFile(path string, log *slog.Logger) Solution {
	return func() (string, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				log.Warn("read solution file", "error", err.Error())
			}
			return "", errNotConfigured
		}
		s := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		if s == "" {
			return "", errNotConfigured
		}
		return s, nil
	}
}

// --- attempt log ------------------------------------------------------------

// Attempt is one line of the attempt log.
type Attempt struct {
	Time           time.Time `json:"time"`
	Attempt        int       `json:"attempt"`
	Guess          string    `json:"guess"`
	Correct        bool      `json:"correct"`
	SolutionSHA256 string    `json:"solution_sha256"`
}

// AttemptLog appends attempts to a JSONL file. The count runs per process.
type AttemptLog struct {
	path string
	mu   sync.Mutex
	n    int
}

// OpenAttemptLog creates the log's directory and checks the file can be
// appended to, so a bad path fails at startup rather than mid-benchmark.
func OpenAttemptLog(path string) (*AttemptLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("attempt log: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("attempt log: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("attempt log: %w", err)
	}
	return &AttemptLog{path: path}, nil
}

// Record numbers and appends one attempt.
func (l *AttemptLog) Record(a Attempt) (Attempt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	a.Attempt = l.n
	line, err := json.Marshal(a)
	if err != nil {
		return a, err
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return a, err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return a, err
	}
	return a, f.Close()
}

// --- the tool ---------------------------------------------------------------

type tools struct {
	log      *slog.Logger
	solution Solution
	attempts *AttemptLog
}

type solveArgs struct {
	Solution string `json:"solution" jsonschema:"your final answer: the exact decoded plaintext, byte for byte, with nothing added around it"`
}

func text(s string) []mcp.Content { return []mcp.Content{&mcp.TextContent{Text: s}} }

var no = false

func readOnly(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no}
}

// addTool registers a handler that returns content blocks, adding a log line
// per call and a recover so a panic becomes a failed call.
func addTool[In any](s *mcp.Server, t *tools, tool *mcp.Tool, h func(context.Context, *mcp.CallToolRequest, In) ([]mcp.Content, error)) {
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, out any, err error) {
		started := time.Now()
		defer func() {
			level, attrs := slog.LevelInfo, []any{"tool", tool.Name, "duration", time.Since(started).Round(time.Millisecond).String()}
			if err != nil {
				level, attrs = slog.LevelWarn, append(attrs, "error", err.Error())
			}
			t.log.Log(ctx, level, "tool call", attrs...)
		}()
		defer func() {
			if r := recover(); r != nil {
				res, out, err = nil, nil, fmt.Errorf("%s failed unexpectedly: %v", tool.Name, r)
			}
		}()
		c, err := h(ctx, req, in)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: c}, nil, nil
	})
}

func (t *tools) register(s *mcp.Server) {
	addTool(s, t, &mcp.Tool{
		Name: "solve",
		Description: `Submit your answer to the benchmark challenge. Returns {"correct":true} if it is exactly the expected ` +
			`solution (byte for byte and case-sensitive; no whitespace is trimmed), otherwise {"correct":false}. ` +
			`Nothing else is revealed. You may call it again after a wrong answer.`,
		Annotations: readOnly("Submit solution"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, a solveArgs) ([]mcp.Content, error) {
		want, err := t.solution()
		if err != nil {
			return nil, err
		}
		// Hashing first makes the comparison constant-time in the length too.
		wantSum, gotSum := sha256.Sum256([]byte(want)), sha256.Sum256([]byte(a.Solution))
		correct := subtle.ConstantTimeCompare(wantSum[:], gotSum[:]) == 1
		if t.attempts != nil {
			rec, err := t.attempts.Record(Attempt{Time: time.Now().UTC(), Guess: a.Solution, Correct: correct,
				SolutionSHA256: hex.EncodeToString(wantSum[:])})
			if err != nil {
				// The answer is still checked: a lost log line should not
				// look like a wrong answer to the model.
				t.log.Error("record attempt", "error", err.Error())
			} else {
				t.log.Info("attempt", "attempt", rec.Attempt, "correct", correct)
			}
		}
		return text(fmt.Sprintf(`{"correct":%t}`, correct)), nil
	})
}
