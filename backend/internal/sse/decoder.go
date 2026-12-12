// Package sse 校验上游事件。调用者持有网络连接并决定何时写出。
package sse

import (
	"bytes"
	"encoding/json"
	"math"
	"unicode/utf8"

	"github.com/bojinyuan00/aits/backend/internal/usage"
)

type Reason uint8

const (
	Reading Reason = iota
	Done
	Invalid
	UpstreamError
	Truncated
)

type Decoder struct {
	maxLine, maxEvent           int
	line, data                  []byte
	skipLF, hasData, errorEvent bool
	size                        int
	reason                      Reason
	last                        usage.Usage
	count                       int
}

func New(maxLine, maxEvent int) *Decoder {
	return &Decoder{maxLine: maxLine, maxEvent: maxEvent}
}

func (d *Decoder) Reason() Reason            { return d.reason }
func (d *Decoder) Usage() (usage.Usage, int) { return d.last, d.count }

// End 在 EOF 或读取失败时丢弃尚未成帧的字节，不能覆盖已确定的结束原因。
func (d *Decoder) End() Reason {
	if d.reason == Reading {
		d.reason = Truncated
	}
	return d.reason
}

// Next 最多返回一帧和本批尚未消费的字节。只有写出成功后才继续消费。
func (d *Decoder) Next(p []byte) (frame, rest []byte) {
	for len(p) > 0 && d.reason == Reading {
		b := p[0]
		p = p[1:]
		if d.skipLF {
			d.skipLF = false
			if b == '\n' {
				continue
			}
		}
		if b != '\r' && b != '\n' {
			if len(d.line) >= d.maxLine || d.size+len(d.line) >= d.maxEvent {
				d.reason = Invalid
				break
			}
			d.line = append(d.line, b)
			continue
		}
		d.skipLF = b == '\r'
		frame = d.readLine(d.line)
		d.line = d.line[:0]
		if frame != nil {
			return frame, p
		}
	}
	return nil, nil
}

func (d *Decoder) readLine(line []byte) []byte {
	if !utf8.Valid(line) {
		d.reason = Invalid
		return nil
	}
	if len(line) == 0 {
		frame := d.event()
		d.size = 0
		d.data = d.data[:0]
		d.hasData, d.errorEvent = false, false
		return frame
	}
	if line[0] == ':' && d.size == 0 {
		return append(bytes.Clone(line), '\n', '\n')
	}
	// 事件长度按字段与事件内注释的字节总数计算，不计行尾和分隔空行。
	d.size += len(line)
	field, value, _ := bytes.Cut(line, []byte(":"))
	value = bytes.TrimPrefix(value, []byte(" "))
	switch string(field) {
	case "event":
		d.errorEvent = string(value) == "error"
	case "data":
		if d.hasData {
			d.data = append(d.data, '\n')
		}
		d.hasData = true
		d.data = append(d.data, value...)
	}
	return nil
}

func (d *Decoder) event() []byte {
	switch {
	case d.errorEvent:
		d.reason = UpstreamError
		return nil
	case !d.hasData:
		return nil
	case string(d.data) == "[DONE]":
		d.reason = Done
		return []byte("data: [DONE]\n\n")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(d.data, &fields) != nil || fields == nil {
		d.reason = Invalid
		return nil
	}
	if HasError(fields["error"]) {
		d.reason = UpstreamError
		return nil
	}
	if u, ok := usage.Parse(fields["usage"]); ok {
		d.last = u
		if d.count < math.MaxInt32 {
			d.count++
		}
	}
	out := make([]byte, 0, len(d.data)+8)
	for part := range bytes.SplitSeq(d.data, []byte("\n")) {
		out = append(out, "data: "...)
		out = append(out, part...)
		out = append(out, '\n')
	}
	return append(out, '\n')
}

// HasError 按 SDK 的真值规则检查 JSON 对象中的 error 值。
func HasError(raw json.RawMessage) bool {
	var value any
	if len(raw) == 0 {
		return false
	}
	if json.Unmarshal(raw, &value) != nil {
		return true
	}
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != ""
	case []any:
		return len(v) != 0
	case map[string]any:
		return len(v) != 0
	default:
		return true
	}
}
