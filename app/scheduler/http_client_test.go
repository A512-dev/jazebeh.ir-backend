package scheduler

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewHTTPClientWithHTTPSProxyAllowsMissingValue(t *testing.T) {
	for _, proxyURL := range []string{"", "  ", "null", "NULL"} {
		client, err := newHTTPClientWithHTTPSProxy(time.Second, proxyURL)
		if err != nil {
			t.Errorf("newHTTPClientWithHTTPSProxy(%q) error = %v", proxyURL, err)
			continue
		}
		if client == nil || client.Timeout != time.Second {
			t.Errorf("newHTTPClientWithHTTPSProxy(%q) client = %+v", proxyURL, client)
		}
		if client.Transport != nil {
			t.Errorf("newHTTPClientWithHTTPSProxy(%q) should retain the default transport", proxyURL)
		}
	}
}

func TestNewHTTPClientWithHTTPSProxyConfiguresTransport(t *testing.T) {
	client, err := newHTTPClientWithHTTPSProxy(time.Second, " http://proxy.example:8080 ")
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		t.Fatalf("client transport = %T, want proxy-aware HTTP transport", client.Transport)
	}
	request, err := http.NewRequest(http.MethodGet, "https://provider.example/resource", nil)
	if err != nil {
		t.Fatal(err)
	}
	proxyURL, err := transport.Proxy(request)
	if err != nil {
		t.Fatal(err)
	}
	if proxyURL == nil || proxyURL.String() != "http://proxy.example:8080" {
		t.Fatalf("transport proxy = %v, want configured proxy", proxyURL)
	}
}

func TestNewHTTPClientWithHTTPSProxyRejectsInvalidValue(t *testing.T) {
	for _, proxyURL := range []string{"://invalid", "proxy.example:8080", "ftp://proxy.example:21"} {
		if _, err := newHTTPClientWithHTTPSProxy(time.Second, proxyURL); err == nil {
			t.Errorf("newHTTPClientWithHTTPSProxy(%q) unexpectedly succeeded", proxyURL)
		}
	}
}

func TestNewHTTPClientWithHTTPSProxyRoutesRequest(t *testing.T) {
	var requestReachedProxy atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requestReachedProxy.Store(true)
		if req.URL.String() != "http://provider.example/resource" {
			t.Errorf("proxy request URL = %q, want absolute provider URL", req.URL.String())
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()

	client, err := newHTTPClientWithHTTPSProxy(time.Second, proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Get("http://provider.example/resource")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if !requestReachedProxy.Load() || response.StatusCode != http.StatusNoContent {
		t.Fatalf("proxy request reached = %v, status = %d", requestReachedProxy.Load(), response.StatusCode)
	}
}

func TestNewHTTPClientWithNullHTTPSProxySendsDirectRequest(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	client, err := newHTTPClientWithHTTPSProxy(time.Second, "null")
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Get(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("direct response status = %d", response.StatusCode)
	}
}
