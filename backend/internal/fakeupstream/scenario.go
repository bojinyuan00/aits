package fakeupstream

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

type observation struct {
	GzipAccepted bool            `json:"gzip_accepted"`
	Writes       int             `json:"writes,omitempty"`
	WireBytes    int             `json:"wire_bytes,omitempty"`
	IncludeUsage bool            `json:"include_usage"`
	StreamAccept bool            `json:"stream_accept"`
	Cancelled    bool            `json:"cancelled"`
	Waiting      bool            `json:"waiting"`
	Calls        int             `json:"calls"`
	Model        string          `json:"model"`
	Extension    json.RawMessage `json:"extension"`
	Headers      []string        `json:"headers"`
	CredentialOK bool            `json:"credential_ok"`
	Protocol     string          `json:"protocol"`
}

type records struct {
	mu   sync.Mutex
	runs map[string]observation
}

func (s *records) query(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	value := s.runs[r.PathValue("id")]
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (s *records) respond(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Stream  bool
		Options struct {
			Include bool `json:"include_usage"`
		} `json:"stream_options"`
		Model     string
		Extension json.RawMessage
		Messages  []struct{ Content string }
	}
	var command struct {
		Scenario string
		RunID    string `json:"run_id"`
	}
	if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
		w.WriteHeader(404)
		return
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<20)).Decode(&input) != nil || len(input.Messages) == 0 ||
		json.Unmarshal([]byte(input.Messages[len(input.Messages)-1].Content), &command) != nil || command.RunID == "" {
		w.WriteHeader(400)
		return
	}
	info := observation{GzipAccepted: r.Header.Get("Accept-Encoding") == "gzip", IncludeUsage: input.Options.Include, StreamAccept: r.Header.Get("Accept") == "text/event-stream", Model: input.Model, Extension: input.Extension, Protocol: r.Proto,
		CredentialOK: r.Header.Get("Authorization") == "Bearer synthetic-only"}
	for key := range r.Header {
		info.Headers = append(info.Headers, key)
	}
	s.mu.Lock()
	info.Calls = s.runs[command.RunID].Calls + 1
	s.runs[command.RunID] = info
	s.mu.Unlock()
	if strings.HasPrefix(command.Scenario, "c") {
		s.httpCase(w, r, command.RunID, command.Scenario)
		return
	}
	// 临近非流式总期限才给出错误状态，让剩余时间短于错误体读取预算。
	if !input.Stream && command.Scenario == "d2_late" {
		if pause(r, 2800*time.Millisecond) {
			w.WriteHeader(http.StatusInternalServerError)
			if _, err := w.Write([]byte("{")); err == nil && http.NewResponseController(w).Flush() == nil {
				s.silent(r, command.RunID)
			}
		}
		return
	}
	if !input.Stream && command.Scenario == "d2" {
		if pause(r, 600*time.Millisecond) {
			w.Header().Set("Content-Type", "application/json")
			s.repeat(w, r, command.RunID, " ", 100*time.Millisecond)
		}
		return
	}
	if input.Stream {
		s.stream(w, r, command.RunID, command.Scenario)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-Id", "upstream-test-id")
	w.Header().Set("X-Private", "private-marker")
	const base = `{"id":"fake-completion","object":"chat.completion","created":1,"model":"text","choices":[{"index":0,"message":{"role":"assistant","content":"synthetic answer"},"finish_reason":"stop"}]`
	var extra string
	switch command.Scenario {
	case "a1":
		extra = `,"usage":{"prompt_tokens":7,"completion_tokens":0,"total_tokens":7,"prompt_tokens_details":{"cached_tokens":0,"other":5,"nested":{"x":1},"list":[3],"fraction":0.5,"negative":-1},"completion_tokens_details":{"reasoning_tokens":2,"text":"2","exp":1e2},"private":{"bad":1}}`
	case "a1_empty":
		extra = `,"usage":{"prompt_tokens":9007199254740993,"completion_tokens":null,"total_tokens":0,"prompt_tokens_details":{"bad":false}}`
	case "a7":
	case "a6_nonstream":
		extra = `,"usage":null`
	default:
		value := singleUsage(command.Scenario)
		if value == "" {
			w.WriteHeader(400)
			return
		}
		extra = `,"usage":` + value
	}
	_, _ = w.Write([]byte(base + extra + "}"))
}

// 用原始 JSON 保留指数、小数和越界整数，两种响应共用相同的输入。
func singleUsage(scenario string) string {
	const prefix = `{"prompt_tokens":9007199254740993,"total_tokens":9223372036854775807,"completion_tokens":`
	switch scenario {
	case "a8":
		return `{"prompt_tokens":7,"completion_tokens":0,"total_tokens":7}`
	case "a9":
		return `{"prompt_tokens":7}`
	case "a11_negative":
		return prefix + `-1}`
	case "a11_string":
		return prefix + `"2"}`
	case "a11_fraction":
		return prefix + `1.5}`
	case "a11_exponent":
		return prefix + `1e2}`
	case "a11_overflow":
		return prefix + `9223372036854775808}`
	case "a11_null":
		return prefix + `null}`
	case "a11_all_bad":
		return `{"prompt_tokens":-1,"completion_tokens":"2","total_tokens":1.5,"prompt_tokens_details":{"cached_tokens":99}}`
	}
	return ""
}
