package relay

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/bojinyuan00/aits/backend/internal/apierror"
	"github.com/bojinyuan00/aits/backend/internal/sse"
	"github.com/bojinyuan00/aits/backend/internal/store"
	"github.com/bojinyuan00/aits/backend/internal/usage"
)

// 暂用 1 MiB，任务 06 验证解压后的大小边界。
const responseLimit = 1 << 20

func (x *exchange) nonstream(ctx context.Context, body io.Reader) {
	data, err := io.ReadAll(io.LimitReader(body, responseLimit+1))
	if err != nil {
		x.transportError(ctx, err)
		return
	}
	var fields map[string]json.RawMessage
	if len(data) > responseLimit || !utf8.Valid(data) || json.Unmarshal(data, &fields) != nil ||
		len(fields["choices"]) == 0 || fields["choices"][0] != '[' || sse.HasError(fields["error"]) {
		x.end(store.Failed, store.InvalidResponse, string(apierror.Upstream))
		return
	}
	if u, ok := usage.Parse(fields["usage"]); ok {
		x.setUsage(u, 1)
	}
	x.result.Outcome = store.Completed
	if x.send(http.StatusOK, data) {
		x.end(store.Succeeded, store.Completed, "")
	}
}
