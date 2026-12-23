// Package businessflow contains use cases for user-facing line numbers
package businessflow

import (
	"context"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

// LineNumberFlow defines user-facing operations for line numbers for customers
type LineNumberFlow interface {
	ListActiveLineNumbers(ctx context.Context, customerID uint, metadata *ClientMetadata) (*dto.ListActiveLineNumbersResponse, error)
}

type LineNumberFlowImpl struct {
	lineRepo repository.LineNumberRepository
}

func NewLineNumberFlow(lineRepo repository.LineNumberRepository) LineNumberFlow {
	return &LineNumberFlowImpl{lineRepo: lineRepo}
}

// ListActiveLineNumbers returns active line numbers assigned to the customer.
func (f *LineNumberFlowImpl) ListActiveLineNumbers(
	ctx context.Context,
	customerID uint,
	metadata *ClientMetadata,
) (*dto.ListActiveLineNumbersResponse, error) {
	if customerID == 0 {
		return nil, NewBusinessError(
			"LIST_ACTIVE_LINE_NUMBERS_FAILED",
			"Failed to list active line numbers",
			ErrCustomerNotFound,
		)
	}

	rows, err := f.lineRepo.ListActiveByCustomerID(ctx, customerID)
	if err != nil {
		return nil, NewBusinessError("LIST_ACTIVE_LINE_NUMBERS_FAILED", "Failed to list active line numbers", err)
	}

	items := make([]dto.ActiveLineNumberItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, dto.ActiveLineNumberItem{
			LineNumber:  r.LineNumber,
			UsageType:   string(r.UsageType),
			PriceFactor: r.PriceFactor,
		})
	}

	return &dto.ListActiveLineNumbersResponse{
		Message: "Active line numbers retrieved successfully",
		Items:   items,
	}, nil
}
