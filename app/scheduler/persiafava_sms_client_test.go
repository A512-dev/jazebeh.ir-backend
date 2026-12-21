package scheduler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestPersiaFavaLiveBlockedAndMockCorrelatesStatus(t *testing.T) {
	ctx := context.Background()
	p := NewPersiaFavaSMSProvider()
	if p.(SMSProviderReadinessChecker).Validate() == nil {
		t.Fatal("live provider must be unavailable")
	}
	if _, err := p.SendBatch(ctx, "sender", nil); err == nil {
		t.Fatal("live send must fail")
	}
	mock := NewMockPersiaFavaSMSProvider()
	result, err := mock.SendBatch(ctx, "sender", []SMSProviderMessage{{TrackingID: "track"}})
	if err != nil || len(result.Items) != 1 || result.Items[0].ProviderMessageID == nil {
		t.Fatalf("mock send = %+v, %v", result, err)
	}
	id := *result.Items[0].ProviderMessageID
	statuses, err := mock.FetchStatus(ctx, []string{id})
	if err != nil || len(statuses.Items) != 1 || externalSMSStatusResponseID(models.SMSProviderPersiaFava, statuses.Items[0]) != id {
		t.Fatalf("mock status = %+v, %v", statuses, err)
	}
}

func TestPersiaFavaStandardColorAndStatusSchedule(t *testing.T) {
	c := dto.BotGetCampaignResponse{Platform: models.CampaignPlatformSMS, TargetingMethod: models.CampaignAudienceTargetingStandard}
	for selection, want := range map[models.SmartTargetingColorSelection]string{models.SmartTargetingColorBlack: "black", models.SmartTargetingColorWhiteThenPink: "white"} {
		got := audienceSelectionAllowedColors(c, models.SMSProviderPersiaFava, selection)
		if len(got) == 0 || got[0] != want {
			t.Fatalf("color %q = %v", selection, got)
		}
	}
	repo := &stubSMSCampaignStatusJobRepo{}
	s := &SMSCampaignScheduler{jobRepo: repo}
	if err := s.scheduleStatusCheckJobs(context.Background(), 42, models.SMSProviderPersiaFava, []string{"track"}); err != nil {
		t.Fatal(err)
	}
	jobs := repo.batched[0]
	if len(jobs) != 6 || jobs[5].ScheduledAt.Sub(jobs[5].CreatedAt) != 18*time.Hour {
		t.Fatalf("wrong schedule: %+v", jobs)
	}
}

type persiaRoundTripper func(*http.Request) (*http.Response, error)

func (f persiaRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func testPersiaProvider(t *testing.T, fn persiaRoundTripper) *persiaFavaSMSProvider {
	t.Helper()
	return newPersiaFavaSMSProvider(config.PersiaFavaSMSConfig{Enabled: true, BaseURL: "https://provider.example/webservice/rest/", APIKey: "secret", Timeout: time.Second, MaxRequestsPerSecond: 100000, HTTPMaxAttempts: 3}, &http.Client{Transport: fn})
}
func TestPersiaFavaSendCorrelatesAndRejectsAmbiguousResults(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantErr    bool
	}{
		{"complete", `{"result":true,"list":["id1","id2"]}`, false},
		{"partial", `{"result":true,"list":["id1"]}`, true},
		{"duplicate", `{"result":true,"list":["id1","id1"]}`, true},
		{"invalid", `not-json`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			p := testPersiaProvider(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != "/webservice/rest/sms_send" {
					t.Fatal(r.URL)
				}
				if err := r.ParseForm(); err != nil {
					t.Fatal(err)
				}
				if r.Form.Get("api_key") != "secret" || r.Form.Get("request_uniqueid") != "000001" || r.Form.Get("tb_name_in_smsid") != "ok" || !reflect.DeepEqual(r.Form["receiver_number[]"], []string{"alice", "bob"}) {
					t.Fatalf("wrong form: %+v", r.Form)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			got, err := p.SendBatch(context.Background(), "sender", []SMSProviderMessage{{TrackingID: "a", Recipient: "alice", RequestUniqueID: "000001"}, {TrackingID: "b", Recipient: "bob", RequestUniqueID: "000001"}})
			if (err != nil) != tc.wantErr || calls != 1 {
				t.Fatalf("got %+v %v calls=%d", got, err, calls)
			}
			if tc.wantErr && len(got.Items) != 0 {
				t.Fatal("ambiguous response assigned IDs")
			}
			if !tc.wantErr && (*got.Items[0].ProviderMessageID != "id1" || *got.Items[1].ProviderMessageID != "id2") {
				t.Fatal("incorrect correlation")
			}
		})
	}
}
func TestPersiaFavaStatusAndBalance(t *testing.T) {
	p := testPersiaProvider(t, func(r *http.Request) (*http.Response, error) {
		body := `{"result":true,"list":{"id1":"1","id2":"5","id3":"999"}}`
		if strings.HasSuffix(r.URL.Path, "user_info") {
			body = `{"result":true,"list":{"cash":"12345"}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	statuses, err := p.FetchStatus(context.Background(), []string{"id1", "id2", "id3"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]models.SMSSendStatus{}
	for _, x := range statuses.Items {
		got[x.ProviderMessageID] = x.InternalStatus
	}
	if got["id1"] != models.SMSSendStatusSuccessful || got["id2"] != models.SMSSendStatusUnsuccessful || got["id3"] != models.SMSSendStatusPending {
		t.Fatal(got)
	}
	b, err := (&persiaFavaBalanceClient{p}).FetchBalance(context.Background())
	if err != nil || b != 12345 {
		t.Fatalf("balance %d %v", b, err)
	}
}

func TestPersiaFavaNeverRetriesAmbiguousSend(t *testing.T) {
	calls := 0
	p := testPersiaProvider(t, func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("timeout") })
	_, err := p.SendBatch(context.Background(), "sender", []SMSProviderMessage{{TrackingID: "a", Recipient: "alice", RequestUniqueID: "000001"}})
	if err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
func TestPersiaFavaOrdinaryStatusUsesDargah(t *testing.T) {
	p := testPersiaProvider(t, func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/sms_deliver") {
			t.Fatal(r.URL)
		}
		_ = r.ParseForm()
		if r.Form.Get("dargah") != "3000" {
			t.Fatal("missing dargah")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"result":true,"list":{"id":"1"}}`))}, nil
	})
	if _, err := p.FetchOrdinaryStatus(context.Background(), "3000", []string{"id"}); err != nil {
		t.Fatal(err)
	}
}
func TestPersiaFavaStatusMapping(t *testing.T) {
	for _, code := range []string{"2", "3", "5", "9", "11", "12", "13", "14", "16"} {
		if persiaFavaStatus(code) != models.SMSSendStatusUnsuccessful {
			t.Fatal(code)
		}
	}
	for _, code := range []string{"-1", "0", "4", "8", "10", "17", "not-a-number", "999"} {
		if persiaFavaStatus(code) != models.SMSSendStatusPending {
			t.Fatal(code)
		}
	}
	if persiaFavaStatus("1") != models.SMSSendStatusSuccessful {
		t.Fatal("1")
	}
}

func TestPersiaFavaRejectsInvalidBalances(t *testing.T) {
	for _, body := range []string{`{"result":true,"list":{"cash":"-1"}}`, `{"result":true,"list":{"cash":"9223372036854775808"}}`, `{"result":true,"list":{}}`, `{"result":false}`} {
		p := testPersiaProvider(t, func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if _, err := (&persiaFavaBalanceClient{p}).FetchBalance(context.Background()); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}
