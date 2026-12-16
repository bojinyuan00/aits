package fakeupstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"
	"time"
)

func pause(r *http.Request, d time.Duration) bool {
	select {
	case <-r.Context().Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (s *records) silent(r *http.Request, id string) {
	s.state(id, true, false)
	cancelled := !pause(r, 15*time.Second)
	s.state(id, false, cancelled)
}

// 即使被测端未按时关闭，也限制假上游的连接和写入次数。
func (s *records) repeat(w http.ResponseWriter, r *http.Request, id, part string, d time.Duration) {
	ctrl := http.NewResponseController(w)
	_ = ctrl.SetWriteDeadline(time.Now().Add(35 * time.Second))
	for range 80 {
		if _, err := io.WriteString(w, part); err != nil || ctrl.Flush() != nil {
			s.state(id, false, true)
			return
		}
		s.mu.Lock()
		info := s.runs[id]
		info.Writes++
		s.runs[id] = info
		s.mu.Unlock()
		if !pause(r, d) {
			s.state(id, false, true)
			return
		}
	}
}

// D3a 没有 HTTP 请求或 run_id，串行比较独立端口的计数。
type stalledTLS struct {
	accepted, hello, closed atomic.Uint64
}

func (s *stalledTLS) stats(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]uint64{"accepted": s.accepted.Load(), "hello": s.hello.Load(), "closed": s.closed.Load()})
}

func (s *stalledTLS) serve() error {
	l, err := new(net.ListenConfig).Listen(context.Background(), "tcp", ":8082")
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		s.accepted.Add(1)
		go s.hold(c)
	}
}

func (s *stalledTLS) hold(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var prefix [6]byte
	if _, err := io.ReadFull(c, prefix[:]); err != nil || prefix[0] != 22 || prefix[5] != 1 {
		return
	}
	s.hello.Add(1)
	if _, err := io.Copy(io.Discard, c); err == nil || errors.Is(err, syscall.ECONNRESET) {
		s.closed.Add(1)
	}
}
