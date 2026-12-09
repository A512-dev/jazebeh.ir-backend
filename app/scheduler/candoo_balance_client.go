package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

const candooBalancePath = "/api/v3.0.1/balance"

// CandooBalanceClient is the minimal provider API needed by the balance monitor.
type CandooBalanceClient interface {
	FetchBalance(ctx context.Context) (int64, error)
}

type httpCandooBalanceClient struct {
	cfg        config.CandooSMSConfig
	client     *http.Client
	limiter    *smsRateLimiter
	retryDelay func(int) time.Duration
}

func NewCandooBalanceClient(cfg config.CandooSMSConfig) CandooBalanceClient {
	return newHTTPCandooBalanceClientWithClient(cfg, newHTTPClient(candooTimeout(cfg)))
}

func NewCandooBalanceClientWithHTTPSProxy(cfg config.CandooSMSConfig, proxyURL string) (CandooBalanceClient, error) {
	client, err := newHTTPClientWithHTTPSProxy(candooTimeout(cfg), proxyURL)
	if err != nil {
		return nil, err
	}
	return newHTTPCandooBalanceClientWithClient(cfg, client), nil
}

func newHTTPCandooBalanceClientWithClient(cfg config.CandooSMSConfig, client *http.Client) *httpCandooBalanceClient {
	if client == nil {
		client = newHTTPClient(candooTimeout(cfg))
	}
	return &httpCandooBalanceClient{
		cfg:     cfg,
		client:  client,
		limiter: newSMSRateLimiter(cfg.MaxRequestsPerSecond),
		retryDelay: func(attempt int) time.Duration {
			return retryBackoffDelay(attempt, candooRetryBaseDelay, candooRetryMaxDelay)
		},
	}
}

// FetchBalance returns the Candoo account balance in Rials.
func (c *httpCandooBalanceClient) FetchBalance(ctx context.Context) (int64, error) {
	if strings.TrimSpace(c.cfg.APIKey) == "" {
		return 0, errors.New("Candoo API key is not configured")
	}
	maxAttempts := c.cfg.HTTPMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := c.limiter.Wait(ctx); err != nil {
			return 0, err
		}
		balance, err := c.fetchBalanceOnce(ctx)
		if err == nil || !isCandooBalanceRetryableError(err) || attempt+1 >= maxAttempts {
			return balance, err
		}
		delay := retryBackoffDelay(attempt, candooRetryBaseDelay, candooRetryMaxDelay)
		if c.retryDelay != nil {
			delay = c.retryDelay(attempt)
		}
		if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
			return 0, sleepErr
		}
	}
	return 0, errors.New("Candoo balance retry loop ended unexpectedly")
}

func (c *httpCandooBalanceClient) fetchBalanceOnce(ctx context.Context) (int64, error) {
	baseURL := strings.TrimSpace(c.cfg.BaseURL)
	if baseURL == "" {
		baseURL = "https://api.candoosms.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, candooURL(baseURL, candooBalancePath), nil)
	if err != nil {
		return 0, fmt.Errorf("create Candoo balance request: %w", err)
	}
	req.Header.Set("x-api-key", c.cfg.APIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return 0, fmt.Errorf("read Candoo balance response: %w", readErr)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return 0, &candooHTTPStatusError{operation: "balance", statusCode: resp.StatusCode, body: string(body)}
	}

	balance, err := strconv.ParseInt(strings.TrimSpace(string(body)), 10, 64)
	if err != nil || balance < 0 {
		return 0, fmt.Errorf("invalid Candoo balance response %q", strings.TrimSpace(string(body)))
	}
	return balance, nil
}

func isCandooBalanceRetryableError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var statusErr *candooHTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.statusCode == http.StatusTooManyRequests || statusErr.statusCode >= http.StatusInternalServerError
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}
