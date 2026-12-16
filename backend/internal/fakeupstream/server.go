package fakeupstream

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

// Run 将控制端口和模拟上游分开，探针不计入转发次数。
func Run() error {
	var calls atomic.Uint64
	var tls stalledTLS
	control := http.NewServeMux()
	scenarios := records{runs: make(map[string]observation)}
	control.HandleFunc("GET /runs/{id}", scenarios.query)
	control.HandleFunc("GET /tls", tls.stats)
	control.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	control.HandleFunc("GET /calls", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]uint64{"calls": calls.Load()})
	})
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		scenarios.respond(w, r)
	})
	done := make(chan error, 3)
	go func() { done <- tls.serve() }()
	for address, handler := range map[string]http.Handler{":8081": upstream, ":9090": control} {
		server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
		go func() { done <- server.ListenAndServe() }()
	}
	return <-done
}
