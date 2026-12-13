package businessflow

import (
	"context"
	"testing"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type recordingAgencyDiscountRepository struct {
	repository.AgencyDiscountRepository
	saved []models.AgencyDiscount
}

func (r *recordingAgencyDiscountRepository) Save(_ context.Context, discount *models.AgencyDiscount) error {
	r.saved = append(r.saved, *discount)
	return nil
}

func TestCreateDefaultDiscountUsesZeroForEveryAccountType(t *testing.T) {
	accountTypes := []string{
		models.AccountTypeIndividual,
		models.AccountTypeIndependentCompany,
		models.AccountTypeMarketingAgency,
	}

	for _, accountType := range accountTypes {
		t.Run(accountType, func(t *testing.T) {
			repo := &recordingAgencyDiscountRepository{}
			flow := &SignupFlowImpl{agencyDiscountRepo: repo}
			agencyID := uint(42)
			customer := &models.Customer{
				ID:               7,
				ReferrerAgencyID: &agencyID,
				AccountType:      models.AccountType{TypeName: accountType},
			}

			if err := flow.createDefaultDiscount(context.Background(), customer); err != nil {
				t.Fatalf("create default discount: %v", err)
			}
			if len(repo.saved) != 1 {
				t.Fatalf("saved discounts = %d, want 1", len(repo.saved))
			}
			if repo.saved[0].DiscountRate != 0 {
				t.Fatalf("discount rate = %v, want 0", repo.saved[0].DiscountRate)
			}
		})
	}
}

func TestCreateDefaultDiscountSkipsCustomerWithoutReferrer(t *testing.T) {
	repo := &recordingAgencyDiscountRepository{}
	flow := &SignupFlowImpl{agencyDiscountRepo: repo}

	if err := flow.createDefaultDiscount(context.Background(), &models.Customer{}); err != nil {
		t.Fatalf("create default discount: %v", err)
	}
	if len(repo.saved) != 0 {
		t.Fatalf("saved discounts = %d, want 0", len(repo.saved))
	}
}
