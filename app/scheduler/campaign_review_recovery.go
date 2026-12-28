package scheduler

import (
	"context"
	"log"
	"time"
)

// StartCampaignReviewRecovery checks immediately on startup and then once per minute.
func StartCampaignReviewRecovery(parent context.Context, recoverReviews func(context.Context, time.Time) error) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := recoverReviews(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				log.Printf("campaign review recovery failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}
