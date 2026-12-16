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

func streamUsage(scenario string) []string {
	const first = `{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5,"prompt_tokens_details":{"cached_tokens":1}}`
	switch scenario {
	case "a2", "a3", "a4", "d11", "d13", "headers_first", "pressure":
		return []string{`{"prompt_tokens":7,"completion_tokens":0,"total_tokens":7,"prompt_tokens_details":{"cached_tokens":0,"bad":-1},"completion_tokens_details":{"reasoning_tokens":2},"private":{"bad":1}}`}
	case "d4", "d5", "d14", "a5", "a6", "partial", "bad_event":
		return []string{}
	case "a10_same":
		return []string{first, first}
	case "a10_increasing":
		return []string{first, `{"prompt_tokens":6,"completion_tokens":4,"total_tokens":10,"completion_tokens_details":{"reasoning_tokens":0}}`}
	case "a12":
		return []string{first, `{"total_tokens":9}`}
	case "a13":
		return []string{first, `{}`, singleUsage("a11_all_bad")}
	}
	if value := singleUsage(scenario); value != "" {
		return []string{value}
	}
	return nil
}

func (s *records) stream(w http.ResponseWriter, r *http.Request, id, scenario string) {
	const base = `{"id":"fake-stream","model":"text","object":"chat.completion.chunk","created":1,`
	suffix := `,"usage":null}` + "\n\n"
	if scenario == "a5" {
		suffix = "}\n\n"
	}
	first := "data: " + base + `"choices":[{"index":0,"delta":{"role":"assistant","content":"你"},"finish_reason":null}]` + suffix
	second := "data: " + base + `"choices":[{"index":0,"delta":{"content":"好"},"finish_reason":"stop"}]` + suffix
	const done = "data: [DONE]\n\n"
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Request-Id", "synthetic-stream-id")
	w.Header().Set("X-Private", "private-marker")
	switch scenario {
	case "d1", "d15":
		s.silent(r, id)
		return
	case "d16":
		if http.NewResponseController(w).Flush() == nil {
			s.silent(r, id)
		}
		return
	case "d5":
		// 总时长包括等头，刻意把起点与首帧拉开。
		if !pause(r, 600*time.Millisecond) {
			return
		}
	case "d4":
		if http.NewResponseController(w).Flush() != nil || !pause(r, 600*time.Millisecond) {
			return
		}
	}
	if scenario == "wrong_type" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		return
	}
	if scenario == "wrong_status" {
		w.WriteHeader(201)
		return
	}
	// 空切片表示已知的无用量场景，nil 表示场景名有误，必须在写出首帧前拒绝。
	usages := streamUsage(scenario)
	if usages == nil {
		w.WriteHeader(http.StatusBadRequest)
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
	case "a4":
		for range 17 {
			if !pause(r, time.Second) || !send(": keep-alive\n") {
				return
			}
		}
	case "d4":
		s.silent(r, id)
		return
	case "d5":
		if pause(r, 500*time.Millisecond) {
			s.repeat(w, r, id, first, 500*time.Millisecond)
		}
		return
	case "d14":
		s.repeat(w, r, id, "d", 100*time.Millisecond)
		return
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
	if scenario != "a4" && !send(second) {
		return
	}
	for _, value := range usages {
		if !send("data: " + base + `"choices":[],"usage":` + value + "}\n\n") {
			return
		}
	}
	if !send(done) {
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
