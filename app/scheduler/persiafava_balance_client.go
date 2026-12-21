package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

type PersiaFavaBalanceClient interface {
	FetchBalance(context.Context) (int64, error)
}
type persiaFavaBalanceClient struct{ provider *persiaFavaSMSProvider }

func NewPersiaFavaBalanceClient(cfg config.PersiaFavaSMSConfig) PersiaFavaBalanceClient {
	return &persiaFavaBalanceClient{NewPersiaFavaSMSProvider(cfg).(*persiaFavaSMSProvider)}
}
func NewPersiaFavaBalanceClientWithHTTPSProxy(cfg config.PersiaFavaSMSConfig, proxy string) (PersiaFavaBalanceClient, error) {
	p, e := NewPersiaFavaSMSProviderWithHTTPSProxy(cfg, proxy)
	if e != nil {
		return nil, e
	}
	return &persiaFavaBalanceClient{p.(*persiaFavaSMSProvider)}, nil
}
func (c *persiaFavaBalanceClient) FetchBalance(ctx context.Context) (int64, error) {
	p := c.provider
	cfg := p.cfg
	cfg.Enabled = true
	copyProvider := *p
	copyProvider.cfg = cfg
	if err := copyProvider.Validate(); err != nil {
		return 0, err
	}
	var body []byte
	var err error
	for n := 0; n < cfg.HTTPMaxAttempts; n++ {
		body, _, _, err = p.request(ctx, "user_info", url.Values{})
		if err == nil || !isPersiaFavaRetryableRead(err) || n+1 == cfg.HTTPMaxAttempts {
			break
		}
		if err = sleepWithContext(ctx, retryBackoffDelay(n, time.Second, time.Minute)); err != nil {
			break
		}
	}
	if err != nil {
		return 0, err
	}
	var response struct {
		Result bool `json:"result"`
		List   struct {
			Cash string `json:"cash"`
		} `json:"list"`
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil || !response.Result {
		return 0, errors.New("invalid or rejected PersiaFava balance response")
	}
	balance, e := strconv.ParseInt(strings.TrimSpace(response.List.Cash), 10, 64)
	if e != nil || balance < 0 {
		return 0, fmt.Errorf("invalid PersiaFava balance")
	}
	return balance, nil
}
