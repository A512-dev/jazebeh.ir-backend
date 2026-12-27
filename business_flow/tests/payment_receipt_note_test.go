package tests

import (
	"context"
	"errors"
	"reflect"
	"testing"

	businessflow "github.com/amirphl/Yamata-no-Orochi/business_flow"
	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

func newReceiptNoteFlow(receipts repository.DepositReceiptRepository, customers repository.CustomerRepository) *businessflow.PaymentFlowImpl {
	return businessflow.NewPaymentFlow(nil, nil, nil, customers, nil, nil, nil, nil, nil, nil, receipts, nil, nil,
		config.AdminConfig{}, config.MessageConfig{}, config.CacheConfig{}, nil, nil,
		config.AtipayConfig{}, config.SystemConfig{}, config.DeploymentConfig{}).(*businessflow.PaymentFlowImpl)
}

type receiptNoteListRepository struct {
	repository.DepositReceiptRepository
	items         []*models.DepositReceipt
	err           error
	countErr      error
	countFilter   models.DepositReceiptFilter
	filter        models.DepositReceiptFilter
	limit, offset int
	order         string
}

func (r *receiptNoteListRepository) List(_ context.Context, filter models.DepositReceiptFilter, limit, offset int, order string) ([]*models.DepositReceipt, error) {
	r.filter, r.limit, r.offset, r.order = filter, limit, offset, order
	return r.items, r.err
}

func (r *receiptNoteListRepository) Count(_ context.Context, filter models.DepositReceiptFilter) (int64, error) {
	r.countFilter = filter
	return int64(len(r.items)), r.countErr
}

type receiptNoteCustomerRepository struct {
	repository.CustomerRepository
	ids []uint
}

func (r *receiptNoteCustomerRepository) FindByIDs(_ context.Context, ids []uint) ([]*models.Customer, error) {
	r.ids = append([]uint(nil), ids...)
	return []*models.Customer{{ID: 42}}, nil
}

func TestListDepositReceiptsMapsNote(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "repository failure"}[fail], func(t *testing.T) {
			repo := &receiptNoteListRepository{items: []*models.DepositReceipt{{Note: "  پرداخت\nدوم "}, {Note: ""}}}
			if fail {
				repo.err = errors.New("list failed")
			}
			flow := newReceiptNoteFlow(repo, nil)
			result, err := flow.ListDepositReceipts(context.Background(), 42, " fa ", 2, 17)
			if fail {
				if err == nil || result != nil {
					t.Fatalf("result=%v error=%v", result, err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if result.Pagination == nil || result.Pagination.Total != 2 || result.Pagination.Page != 2 || result.Pagination.Limit != 17 || result.Pagination.TotalPages != 1 {
					t.Fatalf("pagination = %+v", result.Pagination)
				}
				if len(result.Items) != 2 || result.Items[0].Note != "  پرداخت\nدوم " || result.Items[1].Note != "" {
					t.Fatalf("items = %+v", result.Items)
				}
			}
			if repo.filter.CustomerID == nil || *repo.filter.CustomerID != 42 || repo.filter.Lang == nil || *repo.filter.Lang != "FA" || repo.limit != 17 || repo.offset != 17 || repo.order != "id DESC" {
				t.Fatalf("filter=%+v limit=%d offset=%d order=%q", repo.filter, repo.limit, repo.offset, repo.order)
			}
		})
	}
}

func TestAdminListDepositReceiptsMapsNote(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "repository failure"}[fail], func(t *testing.T) {
			repo := &receiptNoteListRepository{items: []*models.DepositReceipt{{CustomerID: 42, Note: "  پرداخت\nدوم "}, {CustomerID: 42, Note: ""}}}
			if fail {
				repo.err = errors.New("list failed")
			}
			customers := &receiptNoteCustomerRepository{}
			flow := newReceiptNoteFlow(repo, customers)
			customerID, lang := uint(42), "FA"
			filter := models.DepositReceiptFilter{CustomerID: &customerID, Lang: &lang}
			result, err := flow.AdminListDepositReceipts(context.Background(), filter, 17, 9, "id ASC")
			if fail {
				if err == nil || result != nil {
					t.Fatalf("result=%v error=%v", result, err)
				}
				if len(customers.ids) != 0 {
					t.Fatalf("customer lookup after list failure: %v", customers.ids)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Items) != 2 || result.Items[0].Note != "  پرداخت\nدوم " || result.Items[1].Note != "" {
					t.Fatalf("items = %+v", result.Items)
				}
				if !reflect.DeepEqual(customers.ids, []uint{42}) {
					t.Fatalf("customer IDs = %v", customers.ids)
				}
			}
			if !reflect.DeepEqual(repo.filter, filter) || repo.limit != 17 || repo.offset != 9 || repo.order != "id ASC" {
				t.Fatalf("filter=%+v limit=%d offset=%d order=%q", repo.filter, repo.limit, repo.offset, repo.order)
			}
		})
	}
}

func TestCustomerReceiptCountFailure(t *testing.T) {
	repo := &receiptNoteListRepository{countErr: errors.New("count failed")}
	result, err := newReceiptNoteFlow(repo, nil).ListDepositReceipts(context.Background(), 42, "FA", 1, 50)
	if err == nil || result != nil {
		t.Fatalf("result=%v error=%v", result, err)
	}
	if repo.countFilter.CustomerID == nil || *repo.countFilter.CustomerID != 42 || repo.countFilter.Lang == nil || *repo.countFilter.Lang != "FA" {
		t.Fatalf("count filter=%+v", repo.countFilter)
	}
	if repo.limit != 0 {
		t.Fatal("list called after count failure")
	}
}
