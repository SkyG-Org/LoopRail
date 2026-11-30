package kinds

import (
	"net"
	"os"
	"path/filepath"
	"sync"
)

// socketBridge listens, for one session, on a unix socket of its own, which
// a tool server of looprail's own dials to reach the run, and serves each
// connection with serve.
type socketBridge struct {
	ln    net.Listener
	dir   string
	serve func(net.Conn)
	wg    sync.WaitGroup

	mu     sync.Mutex
	conns  map[net.Conn]bool
	closed bool
}

// listenBridge listens on a socket in a new folder under the temp folder,
// named with prefix, whose path stays short enough for a socket.
func listenBridge(prefix string, serve func(net.Conn)) (*socketBridge, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	sb := &socketBridge{ln: ln, dir: dir, serve: serve, conns: map[net.Conn]bool{}}
	sb.wg.Add(1)
	go sb.accept()
	return sb, nil
}

func (sb *socketBridge) socket() string { return sb.ln.Addr().String() }

func (sb *socketBridge) accept() {
	defer sb.wg.Done()
	for {
		conn, err := sb.ln.Accept()
		if err != nil {
			return
		}
		sb.mu.Lock()
		if sb.closed {
			sb.mu.Unlock()
			conn.Close()
			return
		}
		sb.conns[conn] = true
		sb.mu.Unlock()
		sb.wg.Add(1)
		go func() {
			defer sb.wg.Done()
			sb.serve(conn)
			sb.mu.Lock()
			delete(sb.conns, conn)
			sb.mu.Unlock()
		}()
	}
}

// close stops listening, drops the connections a tool server that
// outlived its session still holds, waits for the calls in flight, which a
// dropped connection ends, and removes the socket's folder.
func (sb *socketBridge) close() {
	sb.ln.Close()
	sb.mu.Lock()
	sb.closed = true
	for conn := range sb.conns {
		conn.Close()
	}
	sb.mu.Unlock()
	sb.wg.Wait()
	os.RemoveAll(sb.dir)
}
