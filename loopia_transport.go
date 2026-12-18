package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// Bound the entire request, including reading its response. Reject redirects
// and unexpected endpoints before forwarding the credential-bearing body.
type loopiaTransport struct{}

func newLoopiaTransport() http.RoundTripper { return loopiaTransport{} }

func (loopiaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Response != nil || req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "api.loopia.se" || req.URL.Path != "/RPCSERV" || req.URL.RawQuery != "" || req.URL.User != nil {
		return nil, errors.New("unexpected Loopia API endpoint")
	}
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	resp, err := http.DefaultTransport.RoundTrip(req.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}
