package usage

import (
	"encoding/json"
	"strings"
)

type Usage struct {
	Prompt, Completion, Total *int64
	Detail                    json.RawMessage
	Oversized                 bool
}

func integer(raw json.RawMessage) *int64 {
	var n *int64
	if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 {
		return nil
	}
	return n
}

// Parse 返回一份完整的用量。调用方仅在有效时整体替换上一份。
func Parse(raw json.RawMessage) (Usage, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return Usage{}, false
	}
	u := Usage{Prompt: integer(fields["prompt_tokens"]), Completion: integer(fields["completion_tokens"]), Total: integer(fields["total_tokens"])}
	if u.Prompt == nil && u.Completion == nil && u.Total == nil {
		return Usage{}, false
	}
	details := make(map[string]map[string]int64)
	for _, parent := range []string{"prompt_tokens_details", "completion_tokens_details"} {
		var items map[string]json.RawMessage
		if json.Unmarshal(fields[parent], &items) != nil {
			continue
		}
		for key, value := range items {
			// PostgreSQL jsonb 不接受 U+0000。
			if n := integer(value); n != nil && !strings.ContainsRune(key, 0) {
				if details[parent] == nil {
					details[parent] = make(map[string]int64)
				}
				details[parent][key] = *n
			}
		}
	}
	if len(details) > 0 {
		encoded, _ := json.Marshal(details)
		if len(encoded) > 16<<10 {
			u.Oversized = true
		} else {
			u.Detail = encoded
		}
	}
	return u, true
}
