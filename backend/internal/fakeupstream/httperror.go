package fakeupstream

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// C 组混入不应传给客户端的头和正文，错误体附带可识别的用量。
func (s *records) httpCase(w http.ResponseWriter, r *http.Request, id, scenario string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Request-Id", "private-marker")
	h.Set("X-Private", "private-marker")
	h.Set("Set-Cookie", "private-marker")
	h.Set("WWW-Authenticate", "private-marker")
	h.Set("Retry-After-Ms", "7000")
	h.Set("X-Should-Retry", "true")
	h.Set("Retry-After", "42")
	const failure = `{"error":{"message":"private-marker","type":"secret-type","code":"secret-code"},"usage":{"total_tokens":17}}`
	status := http.StatusOK
	body := failure
	switch scenario {
	case "c1_400", "c1_422", "c2_401", "c2_403", "c4_404", "c4_418", "c4_500", "c4_503", "c5_408":
		status, _ = strconv.Atoi(scenario[3:])
	case "c4_empty":
		w.WriteHeader(500)
		return
	case "c6_bad_gzip_body":
		status = 500
		h.Set("Content-Encoding", "gzip")
	case "c6_drip", "c6_drip_gzip":
		s.drip(w, r, id, scenario == "c6_drip_gzip")
		return
	case "c6_slow", "c6_upgrade", "c6_limit_open", "c6_br_open", "c6_bad_open", "c7_media_open", "c8_over_open":
		switch scenario {
		case "c6_br_open":
			h.Set("Content-Encoding", "br")
			w.WriteHeader(500)
		case "c6_bad_open":
			h.Set("Content-Encoding", "gzip")
			w.WriteHeader(500)
			_, _ = w.Write([]byte("not-a-gzip-header"))
		case "c7_media_open":
			h.Set("Content-Type", "text/plain")
			w.WriteHeader(200)
		case "c8_over_open":
			_, _ = w.Write(bytes.Repeat([]byte(" "), (1<<20)+1))
		case "c6_upgrade":
			h.Set("Connection", "Upgrade")
			h.Set("Upgrade", "synthetic")
			w.WriteHeader(101)
		case "c6_limit_open":
			w.WriteHeader(500)
			_, _ = w.Write(bytes.Repeat([]byte("x"), 64<<10))
		default:
			w.WriteHeader(500)
			_, _ = w.Write([]byte("{"))
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		s.state(id, true, false)
		select {
		case <-r.Context().Done():
			s.state(id, false, true)
		case <-time.After(4 * time.Second):
			s.state(id, false, false)
		}
		return
	case "c6_large", "c6_large_gzip":
		status = 500
		body += strings.Repeat(" ", 64<<10)
	case "c7_stream_gzip", "c7_double_gzip":
		h.Set("Content-Type", "text/event-stream")
		body = "data: {\"id\":\"compressed\",\"model\":\"text\",\"object\":\"chat.completion.chunk\",\"created\":1,\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"
	case "c7_json":
		body = `{"choices":[],"usage":{"total_tokens":17}}`
	case "c7_created":
		h.Set("Content-Type", "text/event-stream")
		status = 201
		body = "data: [DONE]\n\n"
	case "c7_empty":
		w.WriteHeader(204)
		return
	case "c8_empty":
		body = ""
	case "c8_array":
		body = "[]"
	case "c8_error":
		body = `{"choices":[],"error":{"message":"private-marker"},"usage":{"total_tokens":17}}`
	case "c8_missing":
		body = `{"usage":{"total_tokens":17}}`
	case "c8_bad_header":
		h.Set("Content-Encoding", "gzip")
		body = `{"choices":[]}`
	case "c8_short_header":
		h.Set("Content-Encoding", "gzip")
		body = "\x1f\x8b\x08\x00\x00"
	case "c8_double_gzip", "c8_deflate_gzip", "c8_checksum_gzip", "c8_short_gzip", "c8_no_tail_gzip", "c8_combined_gzip":
		body = `{"choices":[]}`
	case "c8_duplicate":
		h.Add("Content-Type", "text/plain")
		body = `{"choices":[]}`
	case "c8_choices":
		body = `{"choices":null}`
	case "c8_utf8":
		body = "{\"choices\":[],\"bad\":\"\xff\"}"
	case "c8_malformed":
		body = `{"choices":[]}{}`
	case "c8_media", "c8_encoding", "c8_created":
		body = `{"choices":[]}`
		switch scenario {
		case "c8_media":
			h.Set("Content-Type", "text/plain")
		case "c8_encoding":
			h.Set("Content-Encoding", "br")
		case "c8_created":
			status = 201
		}
	case "c8_exact", "c8_exact_gzip", "c8_over", "c8_over_gzip":
		body = `{"choices":[],"error":false,"model":"text"}`
		size := 1 << 20
		if strings.HasPrefix(scenario, "c8_over") {
			size++
		}
		body += strings.Repeat(" ", size-len(body))
	case "c9_length", "c9_chunked", "c9_length_gzip", "c9_chunked_gzip":
		truncate(w, scenario)
		return
	default:
		values, ok := retryValues(scenario)
		if !ok {
			w.WriteHeader(400)
			return
		}
		status = 429
		h.Del("Retry-After")
		for _, v := range values {
			h.Add("Retry-After", v)
		}
	}
	data := []byte(body)
	if strings.HasSuffix(scenario, "_gzip") {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		_, _ = z.Write(data)
		_ = z.Close()
		data = buf.Bytes()
		if scenario == "c8_checksum_gzip" {
			data[len(data)-8] ^= 1
		}
		h.Set("Content-Encoding", "gzip")
		switch scenario {
		case "c8_short_gzip":
			data = data[:len(data)/2]
		case "c8_no_tail_gzip":
			data = data[:len(data)-8]
		case "c8_combined_gzip":
			h.Set("Content-Encoding", "gzip, br")
		case "c8_double_gzip", "c7_double_gzip":
			h.Add("Content-Encoding", "br")
		case "c8_deflate_gzip":
			// DEFLATE 第一个块使用保留的块类型 11。
			data[10] |= 6
		}
	}
	s.mu.Lock()
	info := s.runs[id]
	info.WireBytes = len(data)
	s.runs[id] = info
	s.mu.Unlock()
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func retryValues(scenario string) ([]string, bool) {
	switch scenario {
	case "c3_128":
		return []string{strings.Repeat("1", 128)}, true
	case "c3_129":
		return []string{strings.Repeat("1", 129)}, true
	case "c3_4096":
		return []string{strings.Repeat("1", 4096)}, true
	case "c3_16384":
		return []string{strings.Repeat("1", 16384)}, true
	case "c3_absent":
		return nil, true
	case "c3_duplicate":
		return []string{"120", "600"}, true
	}
	value, ok := map[string]string{
		"c3_zero": "0", "c3_120": "120", "c3_121": "121", "c3_600": "600", "c3_3601": "3601",
		"c3_future": "Sun, 06 Nov 2050 08:49:37 GMT", "c3_past": "Sun, 06 Nov 1994 08:49:37 GMT",
		"c3_long": "00018446744073709551616", "c3_obsolete": "Sunday, 06-Nov-94 08:49:37 GMT",
		"c3_asctime": "Sun Nov  6 08:49:37 1994",
		"c3_weekday": "Mon, 06 Nov 1994 08:49:37 GMT", "c3_timezone": "Sun, 06 Nov 1994 08:49:37 UTC", "c3_empty": "",
		"c3_invalid": "-1", "c3_fraction": "1.5", "c3_combined": "120, 600",
		"c3_bad_date": "Sun, 06 Nov 1994 08:49:37.5 GMT",
	}[scenario]
	return []string{value}, ok
}

// 未压缩时前半段已是带用量的合法响应。缺少尾部空白或结束块时也必须识别传输失败。
func truncate(w http.ResponseWriter, scenario string) {
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	half := `{"choices":[],"usage":{"total_tokens":17}}`
	_, _ = fmt.Fprint(buf, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n")
	if strings.HasSuffix(scenario, "_gzip") {
		// 与 c8_no_tail_gzip 对照，这里的 HTTP 传输本身也不完整。
		var compressed bytes.Buffer
		z := gzip.NewWriter(&compressed)
		_, _ = z.Write([]byte(half))
		_ = z.Close()
		half = compressed.String()[:compressed.Len()-8]
		_, _ = fmt.Fprint(buf, "Content-Encoding: gzip\r\n")
	}
	if strings.HasPrefix(scenario, "c9_length") {
		_, _ = fmt.Fprintf(buf, "Content-Length: %d\r\n\r\n%s", 2*len(half), half)
	} else {
		_, _ = fmt.Fprintf(buf, "Transfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", len(half), half)
	}
	_ = buf.Flush()
}

func (s *records) drip(w http.ResponseWriter, r *http.Request, id string, compressed bool) {
	var z *gzip.Writer
	if compressed {
		w.Header().Set("Content-Encoding", "gzip")
		z = gzip.NewWriter(w)
		defer func() { _ = z.Close() }()
	}
	w.WriteHeader(500)
	for range 60 {
		var err error
		if compressed {
			_, err = z.Write([]byte("x"))
			if err == nil {
				err = z.Flush()
			}
		} else {
			_, err = w.Write([]byte("x"))
		}
		if err != nil || http.NewResponseController(w).Flush() != nil {
			s.state(id, false, true)
			return
		}
		select {
		case <-r.Context().Done():
			s.state(id, false, true)
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}
