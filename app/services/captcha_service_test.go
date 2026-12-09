package services

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCaptchaChallengeConsumedOnFirstVerification(t *testing.T) {
	t.Parallel()
	store := newMemoryStore(time.Minute)
	service := &captchaServiceImpl{store: store}
	store.Set("challenge", storeEntry{targetAngle: 90, expiresAt: time.Now().Add(time.Minute)})

	const requestCount = 32
	start := make(chan struct{})
	var successes atomic.Int64
	var wg sync.WaitGroup
	for range requestCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if service.VerifyRotate(context.Background(), "challenge", 270) {
				successes.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("captcha verified %d times, want 1", got)
	}
	if service.VerifyRotate(context.Background(), "challenge", 270) {
		t.Fatal("consumed captcha verified again")
	}
}

func TestCaptchaFailedVerificationConsumesChallenge(t *testing.T) {
	t.Parallel()
	store := newMemoryStore(time.Minute)
	service := &captchaServiceImpl{store: store}
	store.Set("challenge", storeEntry{targetAngle: 90, expiresAt: time.Now().Add(time.Minute)})

	if service.VerifyRotate(context.Background(), "challenge", 91) {
		t.Fatal("invalid angle should not verify")
	}
	if service.VerifyRotate(context.Background(), "challenge", 270) {
		t.Fatal("failed verification must consume the challenge")
	}
}
