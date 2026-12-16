package upstream

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	client               http.Client
	endpoint, credential string
}

func New(base, credential string, dial, tls time.Duration) *Client {
	proto := new(http.Protocols)
	proto.SetHTTP1(true)
	transport := &http.Transport{
		Protocols: proto, Proxy: nil, DisableCompression: true,
		DialContext:         (&net.Dialer{Timeout: dial}).DialContext,
		TLSHandshakeTimeout: tls, MaxIdleConnsPerHost: 16, IdleConnTimeout: 90 * time.Second,
	}
	return &Client{client: http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		endpoint: strings.TrimRight(base, "/") + "/chat/completions", credential: credential}
}

func (c *Client) Close() { c.client.CloseIdleConnections() }

func (c *Client) Request(ctx context.Context, body []byte, stream bool) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// bytes.Reader 会自动生成 GetBody，清空以禁止在复用连接上重放。
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+c.credential)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("User-Agent", "aits/1")
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	return req, nil
}

func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	return c.client.Do(req.WithContext(ctx))
}
