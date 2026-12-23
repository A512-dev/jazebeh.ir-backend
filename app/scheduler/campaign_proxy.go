package scheduler

import (
	"fmt"

	"github.com/amirphl/Yamata-no-Orochi/config"
)

// ConfigureHTTPSProxy sets the messaging provider transports before the scheduler starts.
func (s *SMSCampaignScheduler) ConfigureHTTPSProxy(
	payamSMSCfg config.PayamSMSConfig,
	candooSMSCfg config.CandooSMSConfig,
	proxyURL string,
	persiaCfg ...config.PersiaFavaSMSConfig,
) error {
	if _, mocked := s.smsClient.(*mockPayamSMSClient); mocked {
		return nil
	}

	payamClient, err := NewPayamSMSClientWithHTTPSProxy(payamSMSCfg, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize PayamSMS campaign client proxy: %w", err)
	}
	candooProvider, err := NewCandooSMSProviderWithHTTPSProxy(candooSMSCfg, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize Candoo campaign client proxy: %w", err)
	}
	var pc config.PersiaFavaSMSConfig
	if len(persiaCfg) > 0 {
		pc = persiaCfg[0]
	}
	persiaProvider, err := NewPersiaFavaSMSProviderWithHTTPSProxy(pc, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize PersiaFava campaign client proxy: %w", err)
	}
	s.smsClient = payamClient
	s.providers = NewSMSProviderRegistry(newPayamSMSProvider(payamClient), candooProvider, persiaProvider)
	return nil
}

// ConfigureHTTPSProxy sets the messaging provider transport before the scheduler starts.
func (s *BaleCampaignScheduler) ConfigureHTTPSProxy(proxyURL string) error {
	if _, mocked := s.baleClient.(*mockBaleClient); mocked {
		return nil
	}

	client, err := NewBaleClientWithHTTPSProxy(s.baleCfg, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize Bale campaign client proxy: %w", err)
	}
	s.baleClient = client
	return nil
}

// ConfigureHTTPSProxy sets the messaging provider transport before the scheduler starts.
func (s *RubikaCampaignScheduler) ConfigureHTTPSProxy(proxyURL string) error {
	if _, mocked := s.rubikaClient.(*mockRubikaClient); mocked {
		return nil
	}

	client, err := NewRubikaClientWithHTTPSProxy(s.rubikaCfg, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize Rubika campaign client proxy: %w", err)
	}
	s.rubikaClient = client
	return nil
}

// ConfigureHTTPSProxy sets the messaging provider transport before the scheduler starts.
func (s *SplusCampaignScheduler) ConfigureHTTPSProxy(proxyURL string) error {
	if _, mocked := s.splusClient.(*mockSplusClient); mocked {
		return nil
	}

	client, err := NewSplusClientWithHTTPSProxy(s.splusCfg, proxyURL)
	if err != nil {
		return fmt.Errorf("initialize Splus campaign client proxy: %w", err)
	}
	s.splusClient = client
	return nil
}
