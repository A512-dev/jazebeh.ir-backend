package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

const persiaFavaBatchSize = 100

var persiaFavaRequestID = regexp.MustCompile(`^[0-9A-Z]{6}$`)

type persiaFavaSMSProvider struct {
	cfg     config.PersiaFavaSMSConfig
	client  *http.Client
	limiter *smsRateLimiter
}

func NewPersiaFavaSMSProvider(cfg ...config.PersiaFavaSMSConfig) SMSProvider {
	var c config.PersiaFavaSMSConfig
	if len(cfg) > 0 {
		c = cfg[0]
	}
	return newPersiaFavaSMSProvider(c, newHTTPClient(persiaFavaTimeout(c)))
}
func NewPersiaFavaSMSProviderWithHTTPSProxy(cfg config.PersiaFavaSMSConfig, proxy string) (SMSProvider, error) {
	c, err := newHTTPClientWithHTTPSProxy(persiaFavaTimeout(cfg), proxy)
	if err != nil {
		return nil, err
	}
	return newPersiaFavaSMSProvider(cfg, c), nil
}
func newPersiaFavaSMSProvider(cfg config.PersiaFavaSMSConfig, c *http.Client) *persiaFavaSMSProvider {
	if c == nil {
		c = newHTTPClient(persiaFavaTimeout(cfg))
	}
	copyClient := *c
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &persiaFavaSMSProvider{cfg: cfg, client: &copyClient, limiter: newSMSRateLimiter(cfg.MaxRequestsPerSecond)}
}
func persiaFavaTimeout(cfg config.PersiaFavaSMSConfig) time.Duration {
	if cfg.Timeout <= 0 {
		return 30 * time.Second
	}
	return cfg.Timeout
}
func (*persiaFavaSMSProvider) Name() models.SMSProvider { return models.SMSProviderPersiaFava }
func (*persiaFavaSMSProvider) MaxBatchSize() int        { return persiaFavaBatchSize }
func (p *persiaFavaSMSProvider) Validate() error {
	if p == nil || !p.cfg.Enabled {
		return errors.New("PersiaFava provider is disabled")
	}
	if strings.TrimSpace(p.cfg.APIKey) == "" {
		return errors.New("PersiaFava API key is not configured")
	}
	u, err := url.Parse(strings.TrimSpace(p.cfg.BaseURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("PersiaFava base URL must be HTTPS without credentials, query or fragment")
	}
	if p.cfg.Timeout <= 0 || p.cfg.MaxRequestsPerSecond <= 0 || p.cfg.HTTPMaxAttempts <= 0 {
		return errors.New("PersiaFava timeout, request rate and attempts must be positive")
	}
	return nil
}

type persiaFavaHTTPError struct{ status int }

func (e *persiaFavaHTTPError) Error() string {
	return fmt.Sprintf("PersiaFava HTTP status %d", e.status)
}
func isPersiaFavaRetryableRead(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var status *persiaFavaHTTPError
	if errors.As(err, &status) {
		return status.status == http.StatusTooManyRequests || status.status >= 500
	}
	var network *url.Error
	return errors.As(err, &network)
}

func (p *persiaFavaSMSProvider) request(ctx context.Context, path string, values url.Values) ([]byte, http.Header, int, error) {
	if err := p.limiter.Wait(ctx); err != nil {
		return nil, nil, 0, err
	}
	values.Set("api_key", p.cfg.APIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.cfg.BaseURL, "/")+"/"+path, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := doSMSSubmission(p.client, req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return body, resp.Header.Clone(), resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, resp.Header.Clone(), resp.StatusCode, &persiaFavaHTTPError{resp.StatusCode}
	}
	return body, resp.Header.Clone(), resp.StatusCode, nil
}

type PersiaFavaBatchSender interface {
	SendPersiaFavaBatch(context.Context, string, []SMSProviderMessage, string) (SMSProviderSendResult, error)
}

func (p *persiaFavaSMSProvider) SendBatch(context.Context, string, []SMSProviderMessage) (SMSProviderSendResult, error) {
	return SMSProviderSendResult{}, errors.New("PersiaFava requires a persisted batch request ID")
}

func (p *persiaFavaSMSProvider) SendPersiaFavaBatch(ctx context.Context, sender string, items []SMSProviderMessage, id string) (SMSProviderSendResult, error) {
	if err := p.Validate(); err != nil {
		return SMSProviderSendResult{}, err
	}
	if len(items) == 0 {
		return SMSProviderSendResult{}, nil
	}
	if len(items) > persiaFavaBatchSize {
		return SMSProviderSendResult{}, errors.New("PersiaFava batch exceeds 100 messages")
	}
	if !persiaFavaRequestID.MatchString(id) || id == "000000" {
		return SMSProviderSendResult{}, errors.New("PersiaFava request unique ID is invalid")
	}
	if strings.TrimSpace(sender) == "" {
		return SMSProviderSendResult{}, errors.New("PersiaFava sender is required")
	}
	form := url.Values{"sender_number": {strings.TrimSpace(sender)}, "request_uniqueid": {id}, "tb_name_in_smsid": {"ok"}, "date": {"0"}, "flash": {"no"}, "onlysend": {"no"}, "show_faktor": {"no"}}
	for _, item := range items {
		form.Add("receiver_number[]", item.Recipient)
		form.Add("note_arr[]", item.Body)
	}
	body, headers, status, err := p.request(ctx, "sms_send", form)
	out := SMSProviderSendResult{ResponseHeaders: headers, AttemptCount: 1}
	if status != 0 {
		raw := string(body)
		out.RawResponse = &raw
		out.HTTPStatusCode = &status
	}
	if err != nil {
		return out, err
	}
	var response struct {
		Result *bool    `json:"result"`
		List   []string `json:"list"`
		Error  string   `json:"error"`
	}
	if err = json.Unmarshal(body, &response); err != nil {
		return out, errors.New("invalid PersiaFava send response")
	}
	if response.Result == nil {
		return out, errors.New("missing PersiaFava send result")
	}
	if !*response.Result {
		return out, fmt.Errorf("%w: PersiaFava: %s", ErrSMSSubmissionRejected, safePersiaFavaError(response.Error))
	}
	if len(response.List) != len(items) {
		return out, errors.New("PersiaFava send response count mismatch; outcome uncertain")
	}
	seen := map[string]bool{}
	for _, v := range response.List {
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 64 || seen[v] {
			return out, errors.New("invalid or duplicate PersiaFava message IDs; outcome uncertain")
		}
		seen[v] = true
	}
	for i, item := range items {
		id := strings.TrimSpace(response.List[i])
		out.Items = append(out.Items, SMSProviderSendItem{TrackingID: item.TrackingID, ProviderMessageID: &id, InternalStatus: models.SMSSendStatusPending, TrackDeliveryStatus: true})
	}
	return out, nil
}
func safePersiaFavaError(s string) string {
	if regexp.MustCompile(`^error_[a-z0-9_]{1,80}$`).MatchString(s) {
		return s
	}
	return "provider returned an error"
}
func (p *persiaFavaSMSProvider) FetchStatus(ctx context.Context, ids []string) (SMSProviderStatusResult, error) {
	return p.fetchStatus(ctx, "sms_deliver_tb_name_in_smsid", "", ids)
}

// FetchOrdinaryStatus is available for future callers; normal jobs use extended IDs.
func (p *persiaFavaSMSProvider) FetchOrdinaryStatus(ctx context.Context, dargah string, ids []string) (SMSProviderStatusResult, error) {
	if strings.TrimSpace(dargah) == "" {
		return SMSProviderStatusResult{}, errors.New("PersiaFava dargah is required")
	}
	return p.fetchStatus(ctx, "sms_deliver", dargah, ids)
}
func (p *persiaFavaSMSProvider) fetchStatus(ctx context.Context, path, dargah string, ids []string) (SMSProviderStatusResult, error) {
	if err := p.Validate(); err != nil {
		return SMSProviderStatusResult{}, err
	}
	if len(ids) == 0 {
		return SMSProviderStatusResult{}, nil
	}
	form := url.Values{}
	if dargah != "" {
		form.Set("dargah", dargah)
	}
	for _, id := range ids {
		form.Add("smsid[]", id)
	}
	var body []byte
	var err error
	for attempt := 0; attempt < p.cfg.HTTPMaxAttempts; attempt++ {
		body, _, _, err = p.request(ctx, path, form)
		if err == nil || !isPersiaFavaRetryableRead(err) || attempt+1 == p.cfg.HTTPMaxAttempts {
			break
		}
		if err = sleepWithContext(ctx, retryBackoffDelay(attempt, time.Second, time.Minute)); err != nil {
			break
		}
	}
	raw := string(body)
	out := SMSProviderStatusResult{RawResponse: &raw}
	if err != nil {
		return out, err
	}
	var response struct {
		Result bool                       `json:"result"`
		List   map[string]json.RawMessage `json:"list"`
		Error  string                     `json:"error"`
	}
	if json.Unmarshal(body, &response) != nil {
		return out, errors.New("invalid PersiaFava status response")
	}
	if !response.Result {
		return out, fmt.Errorf("PersiaFava status rejected: %s", safePersiaFavaError(response.Error))
	}
	for id, v := range response.List {
		var code string
		if json.Unmarshal(v, &code) != nil {
			var n json.Number
			if json.Unmarshal(v, &n) != nil {
				return out, errors.New("invalid PersiaFava status code")
			}
			code = n.String()
		}
		state := persiaFavaStatus(code)
		item := SMSProviderStatusItem{ProviderMessageID: id, ProviderStatusCode: &code, InternalStatus: state, TotalParts: 1, Metadata: json.RawMessage(`{}`)}
		switch state {
		case models.SMSSendStatusSuccessful:
			item.DeliveredParts = 1
		case models.SMSSendStatusUnsuccessful:
			item.UndeliveredParts = 1
		default:
			item.UnknownParts = 1
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
func persiaFavaStatus(code string) models.SMSSendStatus {
	n, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil {
		return models.SMSSendStatusPending
	}
	switch n {
	case 1:
		return models.SMSSendStatusSuccessful
	case 2, 3, 5, 9, 11, 12, 13, 14, 16:
		return models.SMSSendStatusUnsuccessful
	default:
		return models.SMSSendStatusPending
	}
}
