package scheduler

import (
	"net/http"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
)

func TestCampaignSchedulersConfigureHTTPSProxy(t *testing.T) {
	const proxyURL = "http://proxy.example:8080"

	sms := &SMSCampaignScheduler{}
	if err := sms.ConfigureHTTPSProxy(config.PayamSMSConfig{}, config.CandooSMSConfig{}, proxyURL); err != nil {
		t.Fatal(err)
	}
	assertCampaignSchedulerProxy(t, sms.smsClient.(*httpPayamSMSClient).client)
	candoo, err := sms.providers.Provider(models.SMSProviderCandoo)
	if err != nil {
		t.Fatal(err)
	}
	assertCampaignSchedulerProxy(t, candoo.(*candooSMSProvider).client)

	bale := &BaleCampaignScheduler{}
	if err := bale.ConfigureHTTPSProxy(proxyURL); err != nil {
		t.Fatal(err)
	}
	assertCampaignSchedulerProxy(t, bale.baleClient.(*httpBaleClient).client)

	rubika := &RubikaCampaignScheduler{}
	if err := rubika.ConfigureHTTPSProxy(proxyURL); err != nil {
		t.Fatal(err)
	}
	assertCampaignSchedulerProxy(t, rubika.rubikaClient.(*httpRubikaClient).client)

	splus := &SplusCampaignScheduler{}
	if err := splus.ConfigureHTTPSProxy(proxyURL); err != nil {
		t.Fatal(err)
	}
	assertCampaignSchedulerProxy(t, splus.splusClient.(*httpSplusClient).client)
}

func TestCampaignSchedulersAllowNullHTTPSProxy(t *testing.T) {
	sms := &SMSCampaignScheduler{}
	if err := sms.ConfigureHTTPSProxy(config.PayamSMSConfig{}, config.CandooSMSConfig{}, "null"); err != nil {
		t.Fatal(err)
	}
	if sms.smsClient == nil || sms.providers == nil {
		t.Fatal("null proxy must leave usable direct SMS clients")
	}

	if err := (&BaleCampaignScheduler{}).ConfigureHTTPSProxy("null"); err != nil {
		t.Fatal(err)
	}
	if err := (&RubikaCampaignScheduler{}).ConfigureHTTPSProxy("null"); err != nil {
		t.Fatal(err)
	}
	if err := (&SplusCampaignScheduler{}).ConfigureHTTPSProxy("null"); err != nil {
		t.Fatal(err)
	}
}

func TestCampaignSchedulersRejectInvalidHTTPSProxy(t *testing.T) {
	if err := (&SMSCampaignScheduler{}).ConfigureHTTPSProxy(config.PayamSMSConfig{}, config.CandooSMSConfig{}, "://invalid"); err == nil {
		t.Fatal("SMS scheduler accepted an invalid proxy")
	}
	if err := (&BaleCampaignScheduler{}).ConfigureHTTPSProxy("://invalid"); err == nil {
		t.Fatal("Bale scheduler accepted an invalid proxy")
	}
	if err := (&RubikaCampaignScheduler{}).ConfigureHTTPSProxy("://invalid"); err == nil {
		t.Fatal("Rubika scheduler accepted an invalid proxy")
	}
	if err := (&SplusCampaignScheduler{}).ConfigureHTTPSProxy("://invalid"); err == nil {
		t.Fatal("Splus scheduler accepted an invalid proxy")
	}
}

func TestCampaignSchedulersRejectProxyWithoutReplacingClients(t *testing.T) {
	payam := newHTTPPayamSMSClient(config.PayamSMSConfig{})
	providers := NewSMSProviderRegistry(newPayamSMSProvider(payam), NewCandooSMSProvider(config.CandooSMSConfig{}))
	sms := &SMSCampaignScheduler{smsClient: payam, providers: providers}
	if err := sms.ConfigureHTTPSProxy(config.PayamSMSConfig{}, config.CandooSMSConfig{}, "://invalid"); err == nil {
		t.Fatal("SMS scheduler accepted an invalid proxy")
	}
	if sms.smsClient != payam || sms.providers != providers {
		t.Fatal("SMS proxy failure replaced existing clients")
	}

	bale := &BaleCampaignScheduler{baleClient: newHTTPBaleClient(config.BaleConfig{})}
	baleClient := bale.baleClient
	if err := bale.ConfigureHTTPSProxy("://invalid"); err == nil || bale.baleClient != baleClient {
		t.Fatal("Bale proxy failure replaced the existing client")
	}

	rubika := &RubikaCampaignScheduler{rubikaClient: newHTTPRubikaClient(config.RubikaConfig{})}
	rubikaClient := rubika.rubikaClient
	if err := rubika.ConfigureHTTPSProxy("://invalid"); err == nil || rubika.rubikaClient != rubikaClient {
		t.Fatal("Rubika proxy failure replaced the existing client")
	}

	splus := &SplusCampaignScheduler{splusClient: newHTTPSplusClient(config.SplusConfig{})}
	splusClient := splus.splusClient
	if err := splus.ConfigureHTTPSProxy("://invalid"); err == nil || splus.splusClient != splusClient {
		t.Fatal("Splus proxy failure replaced the existing client")
	}
}

func assertCampaignSchedulerProxy(t *testing.T, client *http.Client) {
	t.Helper()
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
