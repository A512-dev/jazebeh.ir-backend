package scheduler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/utils"
)

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

func newHTTPClientWithHTTPSProxy(timeout time.Duration, proxyURL string) (*http.Client, error) {
	parsed, err := utils.ParseHTTPProxy(proxyURL)
	if err != nil {
		return nil, err
	}
	if parsed == nil {
		return newHTTPClient(timeout), nil
	}

	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("cannot configure provider proxy on default transport %T", http.DefaultTransport)
	}
	transport := base.Clone()
	transport.Proxy = http.ProxyURL(parsed)

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}, nil
}
