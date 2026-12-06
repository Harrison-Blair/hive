package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"time"
)

var (
	// modelsTimeout bounds one model discovery, from the start of the CLI to
	// the last reply. A test can shorten it.
	modelsTimeout = 10 * time.Second
	// exitWait bounds the wait for the exit of the CLI after the last reply.
	exitWait = time.Second
)

// errLimit marks a discovery that reached modelsTimeout.
var errLimit = errors.New("no model list")

// exchange is the JSON stream of one running discovery CLI: hive writes
// requests to its input and reads JSON values from its output.
type exchange struct {
	ctx      context.Context
	input    io.Writer
	messages <-chan message
}

// message is one JSON value of the output, or the error that ended the read.
type message struct {
	raw json.RawMessage
	err error
}

// send writes v as one JSON line.
func (e *exchange) send(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := e.input.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write the request: %w", err)
	}
	return nil
}

// await returns the first message that match accepts. It ignores each other
// message. It fails at the end of the output, on a value that is not JSON,
// and at the limit of the discovery. An error never holds reply data.
func (e *exchange) await(match func(json.RawMessage) bool) (json.RawMessage, error) {
	for {
		select {
		case <-e.ctx.Done():
			return nil, errLimit
		case m := <-e.messages:
			switch {
			case errors.Is(m.err, io.EOF):
				return nil, errors.New("exited before the reply")
			case m.err != nil:
				return nil, errors.New("the reply is not valid JSON")
			case match(m.raw):
				return m.raw, nil
			}
		}
	}
}

// discover starts binary with args in the working directory and the
// environment of hive, and lets talk do the exchange. The CLI has
// modelsTimeout from its start to give the last reply. After talk, it closes
// the input of the CLI, waits at most exitWait for its exit, and then stops
// it. So one discovery takes at most modelsTimeout plus exitWait. A complete
// reply is the result, also when the CLI fails after it. It writes one log
// event "external process" with the number of rows.
func discover(ctx context.Context, logger *slog.Logger, binary string, args []string, talk func(*exchange) ([]string, error)) ([]string, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	rows, err := run(ctx, binary, args, talk)
	// The exchange decides the cause: a reply that came before the limit
	// stays the result or the cause, also when the stop passes the limit.
	if errors.Is(err, errLimit) {
		err = fmt.Errorf("no model list within %s", modelsTimeout)
	}
	if err != nil {
		rows, err = nil, fmt.Errorf("%s: %w", binary, err)
	}
	logProcess(logger, binary, args, started, len(rows), err)
	return rows, err
}

func run(ctx context.Context, binary string, args []string, talk func(*exchange) ([]string, error)) ([]string, error) {
	cmd := exec.Command(binary, args...)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// hive owns the read end, so it can end the read when a child of the CLI
	// still holds the write end.
	output, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = writer
	err = cmd.Start()
	_ = writer.Close()
	if err != nil {
		_ = output.Close()
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	messages := make(chan message)
	done := make(chan struct{})
	go read(output, messages, done)
	rows, err := talk(&exchange{ctx: ctx, input: input, messages: messages})
	stop(cmd, input, output, exited, !errors.Is(err, errLimit))
	close(done)
	return rows, err
}

// stop ends the CLI of one discovery. When graceful, it closes the input and
// waits at most exitWait for the exit. Then it kills the CLI process and
// closes the read end of the output.
func stop(cmd *exec.Cmd, input io.Closer, output io.Closer, exited <-chan struct{}, graceful bool) {
	if graceful {
		_ = input.Close()
		select {
		case <-exited:
		case <-time.After(exitWait):
		}
	}
	_ = cmd.Process.Kill()
	<-exited
	_ = output.Close()
}

// read decodes JSON values from output until an error, and sends each one,
// and then the error, until done closes.
func read(output io.Reader, messages chan<- message, done <-chan struct{}) {
	decoder := json.NewDecoder(output)
	for {
		var m message
		m.err = decoder.Decode(&m.raw)
		select {
		case messages <- m:
		case <-done:
			return
		}
		if m.err != nil {
			return
		}
	}
}

// logProcess writes the event "external process" of one discovery.
func logProcess(logger *slog.Logger, binary string, args []string, started time.Time, rows int, err error) {
	if logger == nil {
		return
	}
	attrs := []any{"binary", binary, "args", args, "duration_ms", time.Since(started).Milliseconds(), "rows", rows}
	if err != nil {
		logger.Error("external process", append(attrs, "error", err.Error())...)
		return
	}
	logger.Debug("external process", attrs...)
}
