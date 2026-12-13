package services

import (
	"context"
	"testing"
)

func TestBulkNotificationRejectsInvalidRecipients(t *testing.T) {
	service := NewNotificationService(&MockSMSService{}, nil)
	for _, mobiles := range [][]string{nil, {"invalid"}, {"989121234567", "invalid"}} {
		if err := service.SendSMSBulk(context.Background(), mobiles, "test", nil); err == nil {
			t.Fatalf("expected invalid recipients %v to fail", mobiles)
		}
	}
}
