package mcp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// blockingReader blocks until the context is done, simulating a stdin nobody
// writes to.
type blockingReader struct {
	ctx context.Context
}

func (r *blockingReader) Read([]byte) (int, error) {
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func TestServeStdioContextCancel(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	ctx, cancel := context.WithCancel(context.Background())
	in := &blockingReader{ctx: ctx}
	out := &bytes.Buffer{}

	done := make(chan error, 1)
	go func() {
		done <- srv.ServeStdio(ctx, in, out)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeStdio did not return after context cancellation")
	}
}

func TestServeStdioEOF(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	if err := srv.ServeStdio(context.Background(), strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatalf("EOF should return nil, got %v", err)
	}
}

func TestServeStdioInvalidJSON(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	out := &bytes.Buffer{}
	err := srv.ServeStdio(context.Background(), strings.NewReader("not json\n"), out)
	if err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("expected JSON parse error, got %v (output %q)", err, out.String())
	}
}

// lockedBuffer is a goroutine-safe writer for streaming stdio output.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Piped input hits EOF right after the last line; the server must still flush
// responses for everything it read (see quietEOFReader).
func TestServeStdioBatchInput(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "echo",
		InputSchema: schemaObject(nil, nil),
	}, func(context.Context, map[string]any) (string, error) { return "hello", nil })

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{}}}`,
		"",
	}, "\n")

	out := &bytes.Buffer{}
	if err := srv.ServeStdio(context.Background(), strings.NewReader(input), out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, `"result"`) || !strings.Contains(got, "hello") {
		t.Fatalf("missing responses in %q", got)
	}
}

func TestServeStdioInitializeAndCall(t *testing.T) {
	srv := NewServer("test", "1.0.0")
	srv.RegisterTool(Tool{
		Name:        "echo",
		InputSchema: schemaObject(nil, nil),
	}, func(context.Context, map[string]any) (string, error) { return "hello", nil })

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{}}}`,
		"",
	}, "\n")

	// Keep stdin open until the tool result arrives: closing it makes the SDK
	// stop reading and discard queued requests.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	out := &lockedBuffer{}

	done := make(chan error, 1)
	go func() { done <- srv.ServeStdio(ctx, pr, out) }()

	if _, err := pw.Write([]byte(input)); err != nil {
		t.Fatalf("write input: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for !strings.Contains(out.String(), "hello") {
		select {
		case <-deadline:
			_ = pw.Close()
			t.Fatalf("missing tool result in %q", out.String())
		case <-time.After(10 * time.Millisecond):
		}
	}

	_ = pw.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeStdio: %v", err)
		}
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("ServeStdio did not return after stdin close")
	}
}
