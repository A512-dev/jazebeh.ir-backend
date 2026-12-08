package businessflow

import "testing"

func TestGenerateOTPIgnoresMockFixedCode(t *testing.T) {
	t.Setenv("EXTERNAL_SERVICES_MODE", "mock")
	t.Setenv("MOCK_OTP_CODE", "invalid")
	codes := make(map[string]bool)
	for i := 0; i < 8; i++ {
		code, err := generateOTP()
		if err != nil {
			t.Fatal(err)
		}
		if !isSixDigitCode(code) {
			t.Fatalf("invalid OTP format: %q", code)
		}
		codes[code] = true
	}
	if len(codes) == 1 {
		t.Fatal("all generated OTPs were identical")
	}
}
