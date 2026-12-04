// Copyright Armada Contributors

package cluster

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newTestQUICTransport(t *testing.T) (*QUICTransport, string) {
	t.Helper()
	tr, err := NewQUICTransport("127.0.0.1:0", nil, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, tr.Shutdown()) })
	return tr, tr.udpConn.LocalAddr().String()
}

// serveEcho answers every relay stream: it reads a 4-byte request, writes a
// 4-byte reply and closes the stream, as memberlist's push-pull handler does.
func serveEcho(t *testing.T, tr *QUICTransport) {
	t.Helper()
	go func() {
		for {
			select {
			case c := <-tr.StreamCh():
				go func(c net.Conn) {
					defer c.Close()
					_ = c.SetDeadline(time.Now().Add(5 * time.Second))
					req := make([]byte, 4)
					if _, err := io.ReadFull(c, req); err != nil {
						return
					}
					_, _ = c.Write([]byte("pong"))
				}(c)
			case <-t.Context().Done():
				return
			}
		}
	}()
}

func (t *QUICTransport) pooledConns() int {
	t.connMu.Lock()
	defer t.connMu.Unlock()
	return len(t.connPool)
}

func (t *QUICTransport) acceptedConns() int {
	n := 0
	t.activeConns.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

func TestQUICTransport_DialTimeoutReusesThePooledConnection(t *testing.T) {
	client, _ := newTestQUICTransport(t)
	server, serverAddr := newTestQUICTransport(t)
	serveEcho(t, server)

	// More streams than quic-go's default limit of 100 concurrent incoming
	// streams: they only succeed if closing a stream frees its slot. Every
	// other stream is closed without reading the reply, like memberlist's
	// SendReliable.
	for i := range 250 {
		c, err := client.DialTimeout(serverAddr, 5*time.Second)
		require.NoError(t, err, "stream %d", i)
		require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
		_, err = c.Write([]byte("ping"))
		require.NoError(t, err, "stream %d", i)
		if i%2 == 0 {
			reply := make([]byte, 4)
			_, err = io.ReadFull(c, reply)
			require.NoError(t, err, "stream %d", i)
			require.Equal(t, "pong", string(reply))
		}
		require.NoError(t, c.Close())
	}

	require.Eventually(t, func() bool { return server.acceptedConns() == 1 }, 5*time.Second, 10*time.Millisecond,
		"server holds %d connections", server.acceptedConns())
	require.Equal(t, 1, client.pooledConns())
}

func TestQUICTransport_DialTimeoutRedialsAClosedConnection(t *testing.T) {
	client, _ := newTestQUICTransport(t)
	server, serverAddr := newTestQUICTransport(t)
	serveEcho(t, server)

	c, err := client.DialTimeout(serverAddr, 5*time.Second)
	require.NoError(t, err)
	require.NoError(t, c.Close())
	old := c.(*quicStreamConn).conn
	require.NoError(t, old.CloseWithError(0, ""))

	c, err = client.DialTimeout(serverAddr, 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	require.NotSame(t, old, c.(*quicStreamConn).conn)

	require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	_, err = c.Write([]byte("ping"))
	require.NoError(t, err)
	reply := make([]byte, 4)
	_, err = io.ReadFull(c, reply)
	require.NoError(t, err)
	require.Equal(t, "pong", string(reply))
}
