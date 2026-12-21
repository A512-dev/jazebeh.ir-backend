package models

import "testing"

func TestSmartTargetingAllowedColorsUsesSMSProvider(t *testing.T) {
	payam := SmartTargetingAllowedColors(CampaignPlatformSMS, SmartTargetingColorWhiteThenPink)
	if len(payam) != 2 || payam[0] != "white" || payam[1] != "pink" {
		t.Fatalf("PayamSMS colors = %v, want [white pink]", payam)
	}

	candoo := SmartTargetingAllowedColors(CampaignPlatformSMS, SmartTargetingColorBlack)
	if len(candoo) != 1 || candoo[0] != "black" {
		t.Fatalf("Candoo Smart Targeting colors = %v, want [black]", candoo)
	}
	if colors := SmartTargetingAllowedColors(CampaignPlatformBale, SmartTargetingColorWhiteThenPink); len(colors) != 0 {
		t.Fatalf("non-SMS colors = %v, want no restriction", colors)
	}
}

func TestSMSDeliveryAllowedColorsKeepsStandardCandooUnrestricted(t *testing.T) {
	payam := SMSDeliveryAllowedColors(CampaignPlatformSMS, SMSProviderPayamSMS)
	if len(payam) != 2 || payam[0] != "white" || payam[1] != "pink" {
		t.Fatalf("PayamSMS standard delivery colors = %v, want [white pink]", payam)
	}
	if colors := SMSDeliveryAllowedColors(CampaignPlatformSMS, SMSProviderCandoo); len(colors) != 0 {
		t.Fatalf("Candoo standard delivery colors = %v, want no restriction", colors)
	}
}

func TestPersiaFavaLineProviderAndUsageDefault(t *testing.T) {
	if !IsValidSMSProvider(SMSProviderPersiaFava) {
		t.Fatal("PersiaFava must be a valid SMS provider")
	}
	if got := DefaultLineNumberUsageType(SMSProviderPersiaFava); got != LineNumberUsageOwnUsers {
		t.Fatalf("usage = %q, want own_users", got)
	}
}
