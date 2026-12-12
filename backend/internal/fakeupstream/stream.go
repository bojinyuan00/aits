package fakeupstream

import (
	"net/http"
	"strings"
	"time"
)

func (s *records) state(id string, waiting, cancelled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := s.runs[id]
	info.Waiting, info.Cancelled = waiting, cancelled
	s.runs[id] = info
}

func (s *records) stream(w http.ResponseWriter, r *http.Request, id, scenario string) {
	const base = `{"id":"fake-stream","model":"text","object":"chat.completion.chunk","created":1,`
	const first = "data: " + base + `"choices":[{"index":0,"delta":{"role":"assistant","content":"你"},"finish_reason":null}],"usage":null}` + "\n\n"
	const second = "data: " + base + `"choices":[{"index":0,"delta":{"content":"好"},"finish_reason":"stop"}],"usage":null}` + "\n\n"
	const tokens = "data: " + base + `"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":0,"total_tokens":7,"prompt_tokens_details":{"cached_tokens":0,"bad":-1},"completion_tokens_details":{"reasoning_tokens":2},"private":{"bad":1}}}` + "\n\n"
	const done = "data: [DONE]\n\n"
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Request-Id", "synthetic-stream-id")
	if scenario == "wrong_type" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		return
	}
	if scenario == "wrong_status" {
		w.WriteHeader(201)
		return
	}
	if scenario == "headers_first" {
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		s.state(id, true, false)
		select {
		case <-time.After(2 * time.Second):
			s.state(id, false, false)
		case <-r.Context().Done():
			return
		}
	}
	send := func(data string) bool {
		_, err := w.Write([]byte(data))
		return err == nil && http.NewResponseController(w).Flush() == nil
	}
	if scenario == "d13" {
		if !send(": keepalive\r\n\r\nevent: empty\r\n\r\nid: hidden\nretry: 45\nevent: thread.run.created\n: hidden\n") {
			return
		}
	}
	if !send(first) {
		return
	}
	switch scenario {
	case "a3":
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
			return
		}
	case "pressure":
		// 有界的完整事件，足以填满 Docker、Nginx 和两端的写缓冲区。
		packet := "data: " + base + `"choices":[],"padding":"` + strings.Repeat("a", 256<<10) + "\"}\n\n"
		for range 256 {
			if !send(packet) {
				s.state(id, false, true)
				return
			}
		}
	case "partial":
		send("data: {\"private\":")
		return
	case "bad_event":
		send("event: error\ndata: private-marker\n\n")
		return
	}
	if !send(second) || !send(tokens) || !send(done) {
		return
	}
	if scenario == "d11" {
		s.state(id, true, false)
		select {
		case <-r.Context().Done():
			s.state(id, false, true)
		case <-time.After(12 * time.Second):
			s.state(id, false, false)
		}
	}
}
