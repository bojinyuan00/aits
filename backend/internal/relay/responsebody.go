package relay

import (
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strings"
)

// gzip 解码与 HTTP 传输都可能返回 io.ErrUnexpectedEOF，保留解码之前的读取错误。
type wireBody struct {
	reader io.Reader
	err    error
}

func (b *wireBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		b.err = err
	}
	return n, err
}

type responseBody struct {
	wire       wireBody
	compressed bool
	decoder    *gzip.Reader
}

func newResponseBody(resp *http.Response) *responseBody {
	values := resp.Header.Values("Content-Encoding")
	if len(values) > 1 || (len(values) == 1 && !strings.EqualFold(values[0], "gzip")) {
		return nil
	}
	return &responseBody{wire: wireBody{reader: resp.Body}, compressed: len(values) == 1}
}

// 延迟到首次读取再解析 gzip 头，避免在 SSE 提交或启动错误体计时器前阻塞。
func (b *responseBody) Read(p []byte) (int, error) {
	if !b.compressed {
		return b.wire.Read(p)
	}
	if b.decoder == nil {
		decoder, err := gzip.NewReader(&b.wire)
		if err != nil {
			return 0, err
		}
		b.decoder = decoder
	}
	return b.decoder.Read(p)
}

func (b *responseBody) closeDecoder() {
	if b.decoder != nil {
		_ = b.decoder.Close()
	}
}
