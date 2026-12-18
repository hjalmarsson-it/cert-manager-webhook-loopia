package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestTransportRejectsOtherEndpointsWithoutNetwork(t *testing.T) {
	for _, url := range []string{"http://api.loopia.se/RPCSERV", "https://example.com/RPCSERV", "https://api.loopia.se/other", "https://api.loopia.se/RPCSERV?x=1"} {
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader("fake credentials"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := newLoopiaTransport().RoundTrip(req); err == nil {
			t.Fatalf("accepted unexpected endpoint %q", url)
		}
	}
}
