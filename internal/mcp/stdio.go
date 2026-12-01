package mcp

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// When stdin closes, the SDK closes the connection immediately and drops any
// messages still buffered by the line decoder. Piped input (printf ... | run-mcp)
// hits this every time, so EOF is delayed until the session has been quiet for a
// moment, letting already-read requests finish writing their responses.
const (
	eofQuietPeriod = 250 * time.Millisecond
	eofMaxDrain    = 30 * time.Second
)

// ServeStdio runs the MCP server over the provided streams using
// newline-delimited JSON-RPC.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	stream := &stdioStream{}
	transport := &sdkmcp.IOTransport{
		Reader: io.NopCloser(&quietEOFReader{r: in, stream: stream}),
		Writer: stream.writer(out),
	}
	err := s.sdk.Run(ctx, transport)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, io.EOF):
		return nil
	default:
		return err
	}
}

type stdioStream struct {
	lastActivity atomic.Int64
}

func (s *stdioStream) touch() {
	s.lastActivity.Store(time.Now().UnixNano())
}

func (s *stdioStream) writer(w io.Writer) io.WriteCloser {
	return &activityWriter{w: w, stream: s}
}

// waitQuiet blocks until no read or write activity has occurred for quiet, or
// until max has elapsed.
func (s *stdioStream) waitQuiet(quiet, max time.Duration) {
	deadline := time.Now().Add(max)
	for {
		last := time.Unix(0, s.lastActivity.Load())
		if time.Since(last) >= quiet || !time.Now().Before(deadline) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type quietEOFReader struct {
	r      io.Reader
	stream *stdioStream
}

func (q *quietEOFReader) Read(p []byte) (int, error) {
	n, err := q.r.Read(p)
	if n > 0 {
		q.stream.touch()
	}
	if err == io.EOF {
		q.stream.waitQuiet(eofQuietPeriod, eofMaxDrain)
	}
	return n, err
}

type activityWriter struct {
	w      io.Writer
	stream *stdioStream
}

func (a *activityWriter) Write(p []byte) (int, error) {
	n, err := a.w.Write(p)
	if n > 0 {
		a.stream.touch()
	}
	return n, err
}

func (a *activityWriter) Close() error { return nil }
