package sse_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bojinyuan00/aits/backend/internal/sse"
)

const done = "data: [DONE]\n\n"

func decode(t *testing.T, d *sse.Decoder, input string, step int) string {
	t.Helper()
	var output bytes.Buffer
	for start := 0; start < len(input); start += step {
		for p := []byte(input[start:min(len(input), start+step)]); len(p) > 0; {
			frame, rest := d.Next(p)
			if len(rest) >= len(p) {
				t.Fatal("未消费输入")
			}
			output.Write(frame)
			p = rest
		}
	}
	return output.String()
}

func TestFraming(t *testing.T) {
	const obj = "data: {\"text\":\"你好\"}\n\n"
	for _, tc := range []struct {
		name, input, want string
		reason            sse.Reason
	}{
		{"行尾与跨批", obj + obj + done, obj + obj + done, sse.Done},
		{"多行", "data: {\ndata:\"a\": 1\ndata: }\n\n" + done, "data: {\ndata: \"a\": 1\ndata: }\n\n" + done, sse.Done},
		{"注释", ": hello\n: second\nevent: thread.run.created\n: lost\nid: 1\nretry: 5\nextra\n" + obj + done, ": hello\n\n: second\n\n" + obj + done, sse.Done},
		{"无数据", "event: hi\n\nretry: 1\n: hidden\n\nid: 3\n\n\n" + done, done, sse.Done},
		{"截断", obj + "data: {", obj, sse.Truncated},
		{"未等到空行", obj + "data: [DONE]\n", obj, sse.Truncated},
		{"结束后忽略", done + "data: \xff\n\n", done, sse.Done},
		{"仅错误名", "event:error\n\n", "", sse.UpstreamError},
		{"末个事件名生效", "event:error\nevent:message\n" + obj + done, obj + done, sse.Done},
		{"错误优先于数据", "event: error\ndata: [DONE]\n\n", "", sse.UpstreamError},
		{"错误优先于解析", "event:error\ndata:broken\n\n", "", sse.UpstreamError},
		{"校验优先于错误", "event:error\n: \xff\n\n", "", sse.Invalid},
		{"空数据", "data:\n\n", "", sse.Invalid},
		{"非对象", "data: null\n\n", "", sse.Invalid},
		{"数组", "data: []\n\n", "", sse.Invalid},
		{"完整事件中的残缺对象", "data: {\n\n", "", sse.Invalid},
		{"非精确结束", "data: [DONE] \n\n", "", sse.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r", "\r\n"} {
				input := strings.ReplaceAll(tc.input, "\n", eol)
				for _, step := range []int{1, 2, 7, len(input)} {
					d := sse.New(1024, 1024)
					got := decode(t, d, input, step)
					if d.End() != tc.reason || got != tc.want {
						t.Fatalf("step=%d eol=%q reason=%v output=%q", step, eol, d.Reason(), got)
					}
				}
			}
		})
	}
}

func TestCommentFlushedBeforeBlank(t *testing.T) {
	d := sse.New(50, 50)
	if got := decode(t, d, ": hi\r", 1); got != ": hi\n\n" || d.Reason() != sse.Reading {
		t.Fatal(got)
	}
	if got := decode(t, d, "\ndata: {}\n", 1); got != "" {
		t.Fatal(got)
	}
}

func TestInvalidBytes(t *testing.T) {
	for _, bad := range []string{"\xff", "\x80", "\xc0\x80", "\xe2\x82", "\xed\xa0\x80", "\xf4\x90\x80\x80"} {
		for _, prefix := range []string{":", "event:", "unknown:", "data: {\"x\":\""} {
			d := sse.New(100, 100)
			if got := decode(t, d, prefix+bad+"\"}\n\n", 1); got != "" || d.End() != sse.Invalid {
				t.Fatalf("%q %q", prefix, bad)
			}
		}
	}
}

func TestLimits(t *testing.T) {
	const limit = 1 << 20
	for _, over := range []int{0, 1} {
		for _, event := range []bool{false, true} {
			d := sse.New(limit, 2*limit)
			pre := "data: "
			extra := 0
			if event {
				d = sse.New(limit, limit)
				pre = "id: 1234\ndata: "
				extra = 1
			}
			input := pre + strings.Repeat(" ", limit+over-len(pre)+extra-2) + "{}\n\n" + done
			got := decode(t, d, input, 8191)
			if over == 0 && (d.End() != sse.Done || !strings.HasSuffix(got, done)) || over == 1 && (got != "" || d.End() != sse.Invalid) {
				t.Fatalf("event=%t over=%d reason=%v", event, over, d.Reason())
			}
		}
	}
}

func TestErrorTruth(t *testing.T) {
	for _, tc := range []struct {
		values []string
		reason sse.Reason
	}{
		{[]string{"true", "1", "-1", `"bad"`, `{"code":1}`, "[0]"}, sse.UpstreamError},
		{[]string{"false", "0", "0.0", "null", `""`, "{}", "[]"}, sse.Done},
	} {
		for _, v := range tc.values {
			d := sse.New(100, 100)
			decode(t, d, `data: {"error":`+v+"}\n\n"+done, 1)
			if d.End() != tc.reason {
				t.Fatal(v)
			}
		}
	}
}

func TestMixedUsage(t *testing.T) {
	for _, invalid := range []string{"-1", "1.5", "1e2", "9223372036854775808"} {
		d := sse.New(1024, 1024)
		decode(t, d, `data: {"usage":{"prompt_tokens":`+invalid+`,"completion_tokens":0,"total_tokens":7}}`+"\n\n"+done, 1)
		u, n := d.Usage()
		if d.End() != sse.Done || n != 1 || u.Prompt != nil || u.Completion == nil ||
			*u.Completion != 0 || u.Total == nil || *u.Total != 7 {
			t.Fatalf("invalid=%s count=%d usage=%+v", invalid, n, u)
		}
	}
}

func TestUsage(t *testing.T) {
	d := sse.New(1<<20, 1<<20)
	feed := func(v string) { decode(t, d, `data: {"usage":`+v+"}\n\n", 17) }
	feed(`{"prompt_tokens":9007199254740993,"completion_tokens":0,"total_tokens":9223372036854775807,"prompt_tokens_details":{"cached_tokens":0,"bad":1.5},"private":{"x":1}}`)
	for _, v := range []string{"null", "{}", "[]", `{"prompt_tokens":-1,"completion_tokens":2.5,"total_tokens":9223372036854775808}`, `{"prompt_tokens":"1","total_tokens":true,"completion_tokens":null}`} {
		feed(v)
	}
	u, n := d.Usage()
	if n != 1 || *u.Prompt != 9007199254740993 || *u.Completion != 0 || *u.Total != 9223372036854775807 ||
		string(u.Detail) != `{"prompt_tokens_details":{"cached_tokens":0}}` {
		t.Fatalf("%d %+v", n, u)
	}
	feed(`{"total_tokens":0,"prompt_tokens_details":{"` + strings.Repeat("x", 16384) + `":1}}`)
	decode(t, d, "data: {\"usage\":{\"total_tokens\":9},\"error\":true}\n\n", 1)
	u, n = d.Usage()
	if d.End() != sse.UpstreamError || n != 2 || u.Prompt != nil || u.Completion != nil || *u.Total != 0 || u.Detail != nil || !u.Oversized {
		t.Fatalf("%d %+v", n, u)
	}
}
