package pluginhost

import (
	"io"
	"net"
	"time"
)

// pipeConn is the stdio transport as a net.Conn: reads come from the plugin's
// stdout, writes go to its stdin, after the token (spec 0223 D7).
type pipeConn struct {
	r io.ReadCloser
	w io.WriteCloser
}

func (c pipeConn) Read(b []byte) (int, error)  { return c.r.Read(b) }
func (c pipeConn) Write(b []byte) (int, error) { return c.w.Write(b) }

// Close closes the plugin's stdin, which ends the plugin (D11).
func (c pipeConn) Close() error {
	werr := c.w.Close()
	rerr := c.r.Close()

	if werr != nil {
		return werr
	}

	return rerr
}

func (pipeConn) LocalAddr() net.Addr  { return stdioAddr{} }
func (pipeConn) RemoteAddr() net.Addr { return stdioAddr{} }

// Pipes take no deadline. gRPC's keepalive finds a plugin that stops
// answering instead (D40).
func (pipeConn) SetDeadline(time.Time) error      { return nil }
func (pipeConn) SetReadDeadline(time.Time) error  { return nil }
func (pipeConn) SetWriteDeadline(time.Time) error { return nil }

type stdioAddr struct{}

func (stdioAddr) Network() string { return "stdio" }
func (stdioAddr) String() string  { return "stdio" }
