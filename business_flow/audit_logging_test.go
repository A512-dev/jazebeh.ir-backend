package businessflow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/amirphl/Yamata-no-Orochi/utils"
)

type adminAuditTestRepository struct {
	repository.AuditLogRepository
	saved *models.AuditLog
	err   error
}

func (r *adminAuditTestRepository) Save(_ context.Context, audit *models.AuditLog) error {
	r.saved = audit
	return r.err
}

func TestLogAdminActionRecordsContextAndReturnsSaveError(t *testing.T) {
	saveErr := errors.New("audit unavailable")
	repo := &adminAuditTestRepository{err: saveErr}
	ctx := context.WithValue(context.Background(), utils.AdminIDKey, uint(7))
	ctx = context.WithValue(ctx, utils.RequestIDKey, "request-1")
	ctx = context.WithValue(ctx, utils.IPAddressKey, "127.0.0.1")
	ctx = context.WithValue(ctx, utils.EndpointKey, "/endpoint")
	operationErr := errors.New("operation failed")
	err := logAdminAction(ctx, repo, models.AuditActionAdminDetachInvoiceFromTransaction, "Detach", false, nil, map[string]any{"detached": false}, operationErr)
	if !errors.Is(err, saveErr) {
		t.Fatalf("save error = %v", err)
	}
	audit := repo.saved
	if audit == nil || audit.RequestID == nil || *audit.RequestID != "request-1" || audit.IPAddress == nil || *audit.IPAddress != "127.0.0.1" || audit.Success == nil || *audit.Success || audit.ErrorMessage == nil || *audit.ErrorMessage != operationErr.Error() {
		t.Fatalf("audit = %+v", audit)
	}
	var metadata map[string]any
	if err := json.Unmarshal(audit.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["admin_id"] != float64(7) || metadata["endpoint"] != "/endpoint" || metadata["error"] != operationErr.Error() || metadata["detached"] != false {
		t.Fatalf("metadata = %v", metadata)
	}
}
