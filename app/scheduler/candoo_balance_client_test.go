package scheduler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

func TestCandooFetchBalanceUsesAPIKeyAndParsesPlainResponse(t *testing.T) {
	t.Parallel()
	client := newHTTPCandooBalanceClientWithClient(config.CandooSMSConfig{
		BaseURL:              "https://candoo.example",
		APIKey:               "test-key",
		MaxRequestsPerSecond: 1000,
		HTTPMaxAttempts:      1,
	}, &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != candooBalancePath {
			t.Fatalf("request = %s %s, want POST %s", req.Method, req.URL.Path, candooBalancePath)
		}
		if got := req.Header.Get("x-api-key"); got != "test-key" {
			t.Fatalf("x-api-key = %q, want test-key", got)
		}
		return payamTestResponse(req, http.StatusOK, "9910195278\n"), nil
	})})

	balance, err := client.FetchBalance(context.Background())
	if err != nil {
		t.Fatalf("FetchBalance() error = %v", err)
	}
	if balance != 9_910_195_278 {
		t.Fatalf("FetchBalance() = %d, want 9910195278", balance)
	}
}

func TestCandooFetchBalanceRetriesTransientFailures(t *testing.T) {
	t.Parallel()
	calls := 0
	client := newHTTPCandooBalanceClientWithClient(config.CandooSMSConfig{
		BaseURL:              "https://candoo.example",
		APIKey:               "test-key",
		MaxRequestsPerSecond: 1000,
		HTTPMaxAttempts:      3,
	}, &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return payamTestResponse(req, http.StatusServiceUnavailable, "unavailable"), nil
		case 2:
			return payamTestResponse(req, http.StatusTooManyRequests, "slow down"), nil
		default:
			return payamTestResponse(req, http.StatusOK, "1000"), nil
		}
	})})
	client.retryDelay = func(int) time.Duration { return 0 }

	balance, err := client.FetchBalance(context.Background())
	if err != nil {
		t.Fatalf("FetchBalance() error = %v", err)
	}
	if balance != 1000 || calls != 3 {
		t.Fatalf("FetchBalance() = %d after %d calls, want 1000 after 3 calls", balance, calls)
	}
}

func TestCandooFetchBalanceRejectsMalformedResponseWithoutRetry(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"", `{"balance":1000}`, "-1"} {
		t.Run(body, func(t *testing.T) {
			calls := 0
			client := newHTTPCandooBalanceClientWithClient(config.CandooSMSConfig{
				BaseURL:              "https://candoo.example",
				APIKey:               "test-key",
				MaxRequestsPerSecond: 1000,
				HTTPMaxAttempts:      3,
			}, &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				return payamTestResponse(req, http.StatusOK, body), nil
			})})

			if _, err := client.FetchBalance(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid Candoo balance response") {
				t.Fatalf("FetchBalance() error = %v, want malformed balance failure", err)
			}
			if calls != 1 {
				t.Fatalf("FetchBalance() made %d calls, want 1", calls)
			}
		})
	}
}

func TestCandooFetchBalanceRequiresAPIKey(t *testing.T) {
	t.Parallel()
	client := newHTTPCandooBalanceClientWithClient(config.CandooSMSConfig{}, &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatal("request sent without an API key")
		return nil, nil
	})})
	if _, err := client.FetchBalance(context.Background()); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("FetchBalance() error = %v, want missing API key failure", err)
	}
}
