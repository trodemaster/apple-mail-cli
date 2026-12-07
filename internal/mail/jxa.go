package mail

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// JXA scripts in js/ define `function main(P)`. RunJXA appends the shared
// library (lib.js) and a run handler that parses P from argv[0] and wraps the
// return value or thrown error in a small JSON envelope. Parameters travel as
// a JSON argument, never as text spliced into the script, so names containing
// quotes or backslashes can't break (or inject into) the script.

//go:embed js/lib.js
var jsLib string

const jsRunHandler = `
function run(argv) {
	try {
		const P = argv.length > 0 ? JSON.parse(argv[0]) : {};
		return JSON.stringify({ ok: true, data: main(P) });
	} catch (e) {
		return JSON.stringify({ ok: false, error: String((e && e.message) || e) });
	}
}
`

// Prefixes for lines a script writes to stderr with console.log.
const (
	rowPrefix      = "amail-row: "
	progressPrefix = "amail-progress: "
)

// ErrTimeout is returned (wrapped) when osascript is killed at its deadline.
var ErrTimeout = errors.New("timed out")

// JXAOptions controls one osascript run.
type JXAOptions struct {
	// Timeout kills the osascript child when exceeded. Zero means 5 minutes.
	Timeout time.Duration
	// OnProgress receives "amail-progress:" lines as they arrive.
	OnProgress func(string)
}

// JXAResult is the outcome of a script run.
type JXAResult struct {
	// Data is the raw JSON the script's main() returned. Empty on timeout.
	Data json.RawMessage
	// Rows holds every "amail-row:" line the script emitted, in order. Scripts
	// stream rows so a run killed at its deadline still has partial results.
	Rows []json.RawMessage
	// TimedOut is true if the child was killed at the deadline.
	TimedOut bool
}

type jxaEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
}

// RunJXA runs script (which must define main(P)) with params as P.
// A script-level error (thrown inside main) is returned as an error.
// On timeout, the returned result has TimedOut set and any streamed rows,
// and the error wraps ErrTimeout.
func RunJXA(script string, params any, opts JXAOptions) (*JXAResult, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}
	arg, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode params: %w", err)
	}
	full := jsLib + "\n" + script + "\n" + jsRunHandler

	ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", full, string(arg))
	cmd.WaitDelay = 2 * time.Second

	var stdout, stderrText bytes.Buffer
	cmd.Stdout = &stdout
	pr, pw := io.Pipe()
	cmd.Stderr = pw

	res := &JXAResult{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, rowPrefix):
				res.Rows = append(res.Rows, json.RawMessage(strings.TrimPrefix(line, rowPrefix)))
			case strings.HasPrefix(line, progressPrefix):
				if opts.OnProgress != nil {
					opts.OnProgress(strings.TrimPrefix(line, progressPrefix))
				}
			default:
				stderrText.WriteString(line)
				stderrText.WriteByte('\n')
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()

	runErr := cmd.Run()
	pw.Close()
	wg.Wait()

	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		return res, fmt.Errorf("osascript %w after %s", ErrTimeout, opts.Timeout)
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderrText.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return res, fmt.Errorf("osascript: %s", explainOSAError(msg))
	}

	var env jxaEnvelope
	out := bytes.TrimSpace(stdout.Bytes())
	if err := json.Unmarshal(out, &env); err != nil {
		return res, fmt.Errorf("unexpected osascript output: %s", truncateForError(string(out)))
	}
	if !env.OK {
		return res, errors.New(env.Error)
	}
	res.Data = env.Data
	return res, nil
}

// RunJXAInto runs a script and decodes its main() result into out.
func RunJXAInto(script string, params any, timeout time.Duration, out any) error {
	res, err := RunJXA(script, params, JXAOptions{Timeout: timeout})
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(res.Data, out); err != nil {
		return fmt.Errorf("decode result: %w (raw: %s)", err, truncateForError(string(res.Data)))
	}
	return nil
}

func decodeInto(data json.RawMessage, out any) error {
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode result: %w (raw: %s)", err, truncateForError(string(data)))
	}
	return nil
}

// explainOSAError adds a hint to errors that mean Apple Events were refused.
func explainOSAError(msg string) string {
	if strings.Contains(msg, "-10004") || strings.Contains(msg, "-1743") ||
		strings.Contains(msg, "Connection Invalid") || strings.Contains(msg, "Not authorized") {
		return msg + " (Apple Events to Mail were refused: check System Settings > Privacy & Security > Automation, or run outside any sandbox)"
	}
	if strings.Contains(msg, "-600") {
		return msg + " (Mail.app is not running)"
	}
	return msg
}

func truncateForError(s string) string {
	if len(s) > 500 {
		return s[:500] + "…"
	}
	return s
}
