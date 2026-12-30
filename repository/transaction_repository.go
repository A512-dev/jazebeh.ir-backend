package repository

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/internal/querylog"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

// AgencyCustomerTransactionAggregate is a report row for aggregated transaction amounts by customer under an agency
type AgencyCustomerTransactionAggregate struct {
	CustomerID              uint   `json:"customer_id"`
	RepresentativeFirstName string `json:"representative_first_name"`
	RepresentativeLastName  string `json:"representative_last_name"`
	CompanyName             string `json:"company_name"`
	AgencyShareWithTax      uint64 `json:"agency_share_with_tax"`
}

// AgencyCustomerDiscountAggregate is a report row aggregating by discount for a given customer
type AgencyCustomerDiscountAggregate struct {
	AgencyDiscountID   uint64     `json:"agency_discount_id"`
	AgencyShareWithTax uint64     `json:"agency_share_with_tax"`
	DiscountRate       float64    `json:"discount_rate"`
	ExpiresAt          *time.Time `json:"expires_at"`
	CreatedAt          time.Time  `json:"created_at"`
}

// CustomerShareAggregate is a report row for aggregated shares (agency/system/tax) per customer
type CustomerShareAggregate struct {
	CustomerID         uint   `json:"customer_id"`
	FirstName          string `json:"first_name"`
	LastName           string `json:"last_name"`
	FullName           string `json:"full_name"`
	CompanyName        string `json:"company_name"`
	ReferrerAgencyName string `json:"referrer_agency_name"`
	AccountTypeName    string `json:"account_type_name"`
	IsActive           *bool  `json:"is_active"`
	AgencyShareWithTax uint64 `json:"agency_share_with_tax"`
	SystemShare        uint64 `json:"system_share"`
	TaxShare           uint64 `json:"tax_share"`
}

// TransactionRepositoryImpl implements TransactionRepository interface
type TransactionRepositoryImpl struct {
	*BaseRepository[models.Transaction, models.TransactionFilter]
}

// NewTransactionRepository creates a new transaction repository
func NewTransactionRepository(db *gorm.DB) TransactionRepository {
	return &TransactionRepositoryImpl{
		BaseRepository: NewBaseRepository[models.Transaction, models.TransactionFilter](db),
	}
}

// LockTransactionForUpdate serializes invoice and external-invoice changes for
// one transaction. The caller must provide an active transaction context.
func LockTransactionForUpdate(ctx context.Context, transactionID uint) error {
	tx, err := transactionForLock(ctx)
	if err != nil {
		return err
	}
	start := time.Now()
	err = tx.WithContext(ctx).Exec("SELECT id FROM transactions WHERE id = ? FOR UPDATE", transactionID).Error
	querylog.LogQuery("Transaction.LockTransactionForUpdate", time.Since(start), err, "", "")
	return err
}

// LockTransactionForShare coordinates buyer invoice reads with admin update
// locks while allowing concurrent buyer reads. The caller must provide an
// active transaction context.
func LockTransactionForShare(ctx context.Context, transactionID uint) error {
	tx, err := transactionForLock(ctx)
	if err != nil {
		return err
	}
	start := time.Now()
	err = tx.WithContext(ctx).Exec("SELECT id FROM transactions WHERE id = ? FOR SHARE", transactionID).Error
	querylog.LogQuery("Transaction.LockTransactionForShare", time.Since(start), err, "", "")
	return err
}

// ByID finds a transaction by ID
func (r *TransactionRepositoryImpl) ByID(ctx context.Context, id uint) (*models.Transaction, error) {
	db := r.getDB(ctx)
	var transaction models.Transaction
	start := time.Now()
	err := db.Last(&transaction, id).Error
	querylog.LogQuery("Transaction.ByID", time.Since(start), err, "", "")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &transaction, nil
}

// ByUUID finds a transaction by UUID
func (r *TransactionRepositoryImpl) ByUUID(ctx context.Context, uuid string) (*models.Transaction, error) {
	db := r.getDB(ctx)
	var transaction models.Transaction
	start := time.Now()
	err := db.Where("uuid = ?", uuid).Last(&transaction).Error
	querylog.LogQuery("Transaction.ByUUID", time.Since(start), err, "", "")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &transaction, nil
}

// UpdateMetadata updates transaction metadata and updated_at atomically for a given transaction id.
func (r *TransactionRepositoryImpl) UpdateMetadata(ctx context.Context, id uint, metadata []byte, updatedAt time.Time) error {
	db := r.getDB(ctx)
	start := time.Now()
	err := db.Model(&models.Transaction{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"metadata":   metadata,
			"updated_at": updatedAt,
		}).Error
	querylog.LogQuery("Transaction.UpdateMetadata", time.Since(start), err, "", "")
	return err
}

// ByCorrelationID finds transactions by correlation ID
func (r *TransactionRepositoryImpl) ByCorrelationID(ctx context.Context, correlationID uuid.UUID) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction
	start := time.Now()
	err := db.Where("correlation_id = ?", correlationID).Order("created_at DESC").Find(&transactions).Error
	querylog.LogQuery("Transaction.ByCorrelationID", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// ByWalletID finds transactions by wallet ID
func (r *TransactionRepositoryImpl) ByWalletID(ctx context.Context, walletID uint, limit, offset int) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Where("wallet_id = ?", walletID).Order("created_at DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.ByWalletID", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// ByCustomerID finds transactions by customer ID
func (r *TransactionRepositoryImpl) ByCustomerID(ctx context.Context, customerID uint, limit, offset int) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Where("customer_id = ?", customerID).Order("created_at DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.ByCustomerID", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// ByType finds transactions by type
func (r *TransactionRepositoryImpl) ByType(
	ctx context.Context,
	transactionType models.TransactionType,
	limit, offset int,
) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Where("type = ?", transactionType).Order("created_at DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.ByType", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// ByStatus finds transactions by status
func (r *TransactionRepositoryImpl) ByStatus(
	ctx context.Context,
	status models.TransactionStatus,
	limit, offset int,
) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Where("status = ?", status).Order("created_at DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.ByStatus", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// ByExternalReference finds a transaction by external reference
func (r *TransactionRepositoryImpl) ByExternalReference(ctx context.Context, externalReference string) (*models.Transaction, error) {
	db := r.getDB(ctx)
	var transaction models.Transaction
	start := time.Now()
	err := db.Where("external_reference = ?", externalReference).Last(&transaction).Error
	querylog.LogQuery("Transaction.ByExternalReference", time.Since(start), err, "", "")
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &transaction, nil
}

// GetPendingTransactions gets pending transactions
func (r *TransactionRepositoryImpl) GetPendingTransactions(ctx context.Context, limit, offset int) ([]*models.Transaction, error) {
	return r.ByStatus(ctx, models.TransactionStatusPending, limit, offset)
}

// GetCompletedTransactions gets completed transactions
func (r *TransactionRepositoryImpl) GetCompletedTransactions(ctx context.Context, limit, offset int) ([]*models.Transaction, error) {
	return r.ByStatus(ctx, models.TransactionStatusCompleted, limit, offset)
}

// GetAdminListWithCustomer retrieves filtered transactions and preloads full customer records.
func (r *TransactionRepositoryImpl) GetAdminListWithCustomer(
	ctx context.Context,
	filter models.TransactionFilter,
	orderBy string,
	limit, offset int,
) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Model(&models.Transaction{}).
		Select("transactions.*, active_invoice.invoice_id AS transaction_invoice_id, " + transactionReceiptColumns).
		Joins(transactionReceiptJoin).
		Joins("LEFT JOIN (SELECT id AS invoice_id, transaction_id AS invoice_transaction_id FROM transaction_invoices WHERE deleted_at IS NULL) AS active_invoice ON active_invoice.invoice_transaction_id = transactions.id").
		Preload("Customer").
		Preload("Customer.AccountType")
	query = r.applyFilter(query, filter)

	if orderBy != "" {
		query = query.Order(orderBy)
	} else {
		query = query.Order("created_at DESC")
	}
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.GetAdminListWithCustomer", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// LatestCampaignFinalizations returns at most one metadata record per campaign.
// Keep this predicate aligned with idx_transactions_campaign_finalization_latest.
func (r *TransactionRepositoryImpl) LatestCampaignFinalizations(ctx context.Context, campaignIDs []uint) ([]*models.Transaction, error) {
	if len(campaignIDs) == 0 {
		return []*models.Transaction{}, nil
	}
	var rows []*models.Transaction
	start := time.Now()
	err := latestCampaignFinalizationsQuery(r.getDB(ctx), campaignIDs).Scan(&rows).Error
	querylog.LogQuery("Transaction.LatestCampaignFinalizations", time.Since(start), err, "", "")
	return rows, err
}

func latestCampaignFinalizationsQuery(db *gorm.DB, campaignIDs []uint) *gorm.DB {
	ids := make([]string, 0, len(campaignIDs))
	for _, id := range campaignIDs {
		ids = append(ids, strconv.FormatUint(uint64(id), 10))
	}
	// The lateral LIMIT performs one index lookup per requested campaign instead
	// of scanning every historical finalization before deduplicating the results.
	return db.Raw(`
SELECT finalization.metadata
FROM unnest(?::text[]) AS requested(campaign_id)
CROSS JOIN LATERAL (
    SELECT metadata
    FROM transactions
    WHERE metadata->>'campaign_id' = requested.campaign_id
      AND metadata->>'source' = 'campaign_update'
      AND metadata->>'operation' = 'reserve_budget'
      AND type = 'freeze' AND status = 'completed'
      AND deleted_at IS NULL
    ORDER BY id DESC
    LIMIT 1
) AS finalization`, pq.StringArray(ids))
}

// ByFilter retrieves transactions based on filter criteria
func (r *TransactionRepositoryImpl) ByFilter(
	ctx context.Context,
	filter models.TransactionFilter,
	orderBy string,
	limit, offset int,
) ([]*models.Transaction, error) {
	db := r.getDB(ctx)
	var transactions []*models.Transaction

	query := db.Model(&models.Transaction{})
	query = r.applyFilter(query, filter)

	if orderBy != "" {
		query = query.Order(orderBy)
	} else {
		query = query.Order("created_at DESC")
	}
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Find(&transactions).Error
	querylog.LogQuery("Transaction.ByFilter", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

// CampaignBilledPriceFactors returns the pricing factors frozen in the latest
// campaign budget reservation. Keeping ledger selection and metadata decoding
// here prevents business flows from depending on transaction persistence details.
func (r *TransactionRepositoryImpl) CampaignBilledPriceFactors(
	ctx context.Context,
	campaignID uint,
) (*float64, *float64, error) {
	source, operation := "campaign_update", "reserve_budget"
	rows, err := r.ByFilter(ctx, models.TransactionFilter{
		CampaignID: &campaignID,
		Source:     &source,
		Operation:  &operation,
	}, "id DESC", 1, 0)
	if err != nil || len(rows) == 0 || rows[0] == nil {
		return nil, nil, err
	}
	var metadata map[string]any
	if err := json.Unmarshal(rows[0].Metadata, &metadata); err != nil {
		return nil, nil, nil
	}
	line := transactionMetadataFloat(metadata["line_number_price_factor"])
	segment := transactionMetadataFloat(metadata["segment_price_factor"])
	return validTransactionPriceFactor(line), validTransactionPriceFactor(segment), nil
}

func transactionMetadataFloat(value any) *float64 {
	factor, ok := value.(float64)
	if !ok {
		return nil
	}
	return &factor
}

func validTransactionPriceFactor(factor *float64) *float64 {
	if factor == nil || *factor <= 0 || math.IsNaN(*factor) || math.IsInf(*factor, 0) {
		return nil
	}
	return factor
}

// HasCompletedCampaignPartialRefund checks the financial ledger unscoped. A
// soft-deleted transaction still changed the wallet, so it must retain its
// idempotency effect and block a second credit.
func (r *TransactionRepositoryImpl) HasCompletedCampaignPartialRefund(ctx context.Context, customerID, campaignID uint) (bool, error) {
	var count int64
	start := time.Now()
	err := r.getDB(ctx).Unscoped().Model(&models.Transaction{}).
		Where("customer_id = ? AND type = ? AND status = ?", customerID, models.TransactionTypeRefund, models.TransactionStatusCompleted).
		Where("metadata->>'source' = ? AND metadata->>'operation' = ?", "campaign_partial_refund", "partial_undelivered_messages_refund").
		Where("metadata->>'campaign_id' = ?", strconv.FormatUint(uint64(campaignID), 10)).
		Count(&count).Error
	querylog.LogQuery("Transaction.HasCompletedCampaignPartialRefund", time.Since(start), err, "", "")
	return count > 0, err
}

// SaveBatch inserts multiple transactions in a single transaction
func (r *TransactionRepositoryImpl) SaveBatch(ctx context.Context, transactions []*models.Transaction) (err error) {
	if len(transactions) == 0 {
		return nil
	}

	start := time.Now()
	defer func() {
		querylog.LogQuery("Transaction.SaveBatch", time.Since(start), err, "", "")
	}()

	var db *gorm.DB
	var shouldCommit bool
	db, shouldCommit, err = r.getDBForWrite(ctx)
	if err != nil {
		return err
	}

	if shouldCommit {
		defer func() {
			if err != nil {
				db.Rollback()
			} else {
				db.Commit()
			}
		}()
	}

	err = db.CreateInBatches(transactions, 100).Error
	if err != nil {
		return err
	}

	return nil
}

// Count returns the number of transactions matching the filter
func (r *TransactionRepositoryImpl) Count(ctx context.Context, filter models.TransactionFilter) (int64, error) {
	db := r.getDB(ctx)
	var count int64

	query := db.Model(&models.Transaction{})
	query = r.applyFilter(query, filter)

	start := time.Now()
	err := query.Count(&count).Error
	querylog.LogQuery("Transaction.Count", time.Since(start), err, "", "")
	if err != nil {
		return 0, err
	}
	return count, nil
}

// GetHistoryWithMetadata returns transactions for history view filtered by customer/wallet/date
// and restricted to known source/operation pairs used in payment callbacks.
func (r *TransactionRepositoryImpl) GetHistoryWithMetadata(
	ctx context.Context,
	walletID uint,
	customerID uint,
	startDate, endDate *time.Time,
	txType *models.TransactionType,
	status *models.TransactionStatus,
	limit, offset int,
) (transactions []*models.Transaction, total int64, err error) {
	start := time.Now()
	defer func() {
		querylog.LogQuery("Transaction.GetHistoryWithMetadata", time.Since(start), err, "", "")
	}()

	db := r.getDB(ctx)

	query := db.Model(&models.Transaction{}).
		Joins("LEFT JOIN transaction_invoices AS ti ON ti.transaction_id = transactions.id AND ti.deleted_at IS NULL").
		Select("transactions.*, ti.id AS transaction_invoice_id").
		Where("transactions.wallet_id = ?", walletID).
		Where("transactions.customer_id = ?", customerID).
		Where(`((metadata->>'source' = ? AND metadata->>'operation' = ?) OR (metadata->>'source' = ? AND metadata->>'operation' = ?) OR (metadata->>'source' = ? AND metadata->>'operation' = ?) OR (metadata->>'source' = ? AND metadata->>'operation' = ?) OR (metadata->>'source' = ? AND metadata->>'operation' = ?))`,
			models.TransactionSourceIncreaseCustomerFreePlusCredit, "increase_customer_free_plus_credit",
			models.TransactionSourceIncreaseAgencyShareWithTax, "increase_agency_share_with_tax",
			"campaign_partial_refund", "partial_undelivered_messages_refund",
			"admin_campaign_cancel", "cancel_campaign_refund_frozen_missed_approval_deadline",
			"admin_campaign_cancel", "cancel_campaign_refund_spent")

	if startDate != nil {
		query = query.Where("transactions.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("transactions.created_at <= ?", *endDate)
	}
	if txType != nil {
		query = query.Where("transactions.type = ?", *txType)
	}
	if status != nil {
		query = query.Where("transactions.status = ?", *status)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	query = query.Select("transactions.*, ti.id AS transaction_invoice_id, " + transactionReceiptColumns).Joins(transactionReceiptJoin)
	if err := query.Order("transactions.id DESC").Find(&transactions).Error; err != nil {
		return nil, 0, err
	}

	return transactions, total, nil
}

// Exists checks if any transaction matching the filter exists
func (r *TransactionRepositoryImpl) Exists(ctx context.Context, filter models.TransactionFilter) (bool, error) {
	count, err := r.Count(ctx, filter)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// applyFilter applies the filter to the query
func (r *TransactionRepositoryImpl) applyFilter(query *gorm.DB, filter models.TransactionFilter) *gorm.DB {
	if filter.ID != nil {
		query = query.Where("id = ?", *filter.ID)
	}
	if filter.UUID != nil {
		query = query.Where("uuid = ?", *filter.UUID)
	}
	if filter.CorrelationID != nil {
		query = query.Where("correlation_id = ?", *filter.CorrelationID)
	}
	if filter.Type != nil {
		query = query.Where("type = ?", *filter.Type)
	}
	if filter.Status != nil {
		query = query.Where("status = ?", *filter.Status)
	}
	if filter.Amount != nil {
		query = query.Where("amount = ?", *filter.Amount)
	}
	if filter.Currency != nil {
		query = query.Where("currency = ?", *filter.Currency)
	}
	if filter.WalletID != nil {
		query = query.Where("wallet_id = ?", *filter.WalletID)
	}
	if filter.CustomerID != nil {
		query = query.Where("customer_id = ?", *filter.CustomerID)
	}
	if filter.CustomerName != nil {
		name := strings.TrimSpace(*filter.CustomerName)
		if name != "" {
			pattern := "%" + name + "%"
			customerSubQuery := query.Session(&gorm.Session{}).
				Model(&models.Customer{}).
				Select("id").
				Where("representative_first_name ILIKE ? OR representative_last_name ILIKE ? OR company_name ILIKE ?", pattern, pattern, pattern)
			query = query.Where("customer_id IN (?)", customerSubQuery)
		}
	}
	if filter.ExternalReference != nil {
		query = query.Where("external_reference = ?", *filter.ExternalReference)
	}
	if filter.CreatedAfter != nil {
		query = query.Where("created_at > ?", *filter.CreatedAfter)
	}
	if filter.CreatedBefore != nil {
		query = query.Where("created_at < ?", *filter.CreatedBefore)
	}

	if filter.Source != nil {
		query = query.Where("metadata->>'source' = ?", *filter.Source)
	}
	if len(filter.Sources) > 0 {
		query = query.Where("metadata->>'source' IN ?", filter.Sources)
	}
	if filter.Operation != nil {
		query = query.Where("metadata->>'operation' = ?", *filter.Operation)
	}

	if filter.CampaignID != nil {
		query = query.Where("metadata->>'campaign_id' IS NOT NULL").
			Where("(yamata_transaction_campaign_id(metadata->>'campaign_id') = ? OR yamata_transaction_campaign_id(metadata->>'campaign_id') IS NULL)", *filter.CampaignID).
			Where("(metadata->>'campaign_id')::bigint = ?", *filter.CampaignID)
	}
	if len(filter.CampaignIDs) > 0 {
		campaignIDs := make([]string, 0, len(filter.CampaignIDs))
		for _, campaignID := range filter.CampaignIDs {
			if campaignID != 0 {
				campaignIDs = append(campaignIDs, strconv.FormatUint(uint64(campaignID), 10))
			}
		}
		if len(campaignIDs) > 0 {
			query = query.Where("metadata->>'campaign_id' IN ?", campaignIDs)
		}
	}

	return query
}

// AggregateAgencyTransactionsByCustomers aggregates transaction amounts per customer under an agency based on metadata
func (r *TransactionRepositoryImpl) AggregateAgencyTransactionsByCustomers(
	ctx context.Context,
	agencyID uint,
	nameLike string,
	startDate, endDate *time.Time,
	orderBy string,
) ([]*AgencyCustomerTransactionAggregate, error) {
	db := r.getDB(ctx)
	rows := make([]*AgencyCustomerTransactionAggregate, 0)

	allowed := map[string]string{
		"name_asc":   "representative_first_name ASC, representative_last_name ASC",
		"name_desc":  "representative_first_name DESC, representative_last_name DESC",
		"share_desc": "agency_share_with_tax DESC",
		"share_asc":  "agency_share_with_tax ASC",
	}

	order := allowed[orderBy]
	if order == "" {
		order = "agency_share_with_tax DESC"
	}

	query := db.
		Table("transactions t").
		Select("u.id as customer_id, u.representative_first_name as representative_first_name, u.representative_last_name as representative_last_name, u.company_name as company_name, COALESCE(SUM(t.amount),0) as agency_share_with_tax").
		Joins("JOIN customers u ON u.id = (t.metadata->>'customer_id')::bigint").
		Where("t.customer_id = ?", agencyID).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseAgencyShareWithTax).
		Group("u.id, u.representative_first_name, u.representative_last_name, u.company_name").
		Order(order)

	if nameLike != "" {
		pattern := "%" + nameLike + "%"
		query = query.Where(
			"u.representative_first_name like ? OR u.representative_last_name like ? OR u.company_name like ?",
			pattern,
			pattern,
			pattern,
		)
	}

	if startDate != nil {
		query = query.Where("t.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("t.created_at <= ?", *endDate)
	}

	start := time.Now()
	err := query.Scan(&rows).Error
	querylog.LogQuery("Transaction.AggregateAgencyTransactionsByCustomers", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateAgencyTransactionsByDiscounts aggregates transactions by agency_discount_id for a given agency and customer
func (r *TransactionRepositoryImpl) AggregateAgencyTransactionsByDiscounts(
	ctx context.Context,
	agencyID uint,
	customerID uint,
	orderBy string,
) ([]*AgencyCustomerDiscountAggregate, error) {
	db := r.getDB(ctx)
	rows := make([]*AgencyCustomerDiscountAggregate, 0)

	allowed := map[string]string{
		"share_desc": "agency_share_with_tax DESC",
		"share_asc":  "agency_share_with_tax ASC",
		"id_desc":    "agency_discount_id DESC",
		"id_asc":     "agency_discount_id ASC",
	}
	order := allowed[orderBy]
	if order == "" {
		order = "agency_share_with_tax DESC"
	}

	query := db.
		Table("transactions t").
		Select("r.id as agency_discount_id, COALESCE(SUM(t.amount),0) as agency_share_with_tax, r.discount_rate as discount_rate, r.expires_at as expires_at, r.created_at as created_at").
		Joins("JOIN agency_discounts r ON r.id = (t.metadata->>'agency_discount_id')::bigint").
		Where("t.customer_id = ?", agencyID).
		Where("(t.metadata->>'customer_id')::bigint = ?", customerID).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseAgencyShareWithTax).
		Group("r.id, r.discount_rate, r.expires_at, r.created_at").
		Order(order)

	start := time.Now()
	err := query.Scan(&rows).Error
	querylog.LogQuery("Transaction.AggregateAgencyTransactionsByDiscounts", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateCustomerTransactionsByDiscounts aggregates discounts used by a customer across all agencies
func (r *TransactionRepositoryImpl) AggregateCustomerTransactionsByDiscounts(
	ctx context.Context,
	customerID uint,
	orderBy string,
) ([]*AgencyCustomerDiscountAggregate, error) {
	db := r.getDB(ctx)
	rows := make([]*AgencyCustomerDiscountAggregate, 0)

	allowed := map[string]string{
		"share_desc": "agency_share_with_tax DESC",
		"share_asc":  "agency_share_with_tax ASC",
		"id_desc":    "agency_discount_id DESC",
		"id_asc":     "agency_discount_id ASC",
	}
	order := allowed[orderBy]
	if order == "" {
		order = "agency_share_with_tax DESC"
	}

	query := db.
		Table("transactions t").
		Select("r.id as agency_discount_id, COALESCE(SUM(t.amount),0) as agency_share_with_tax, r.discount_rate as discount_rate, r.expires_at as expires_at, r.created_at as created_at").
		Joins("JOIN agency_discounts r ON r.id = (t.metadata->>'agency_discount_id')::bigint").
		Where("(t.metadata->>'customer_id')::bigint = ?", customerID).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseAgencyShareWithTax).
		Group("r.id, r.discount_rate, r.expires_at, r.created_at").
		Order(order)

	start := time.Now()
	err := query.Scan(&rows).Error
	querylog.LogQuery("Transaction.AggregateCustomerTransactionsByDiscounts", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateCustomersShares aggregates agency/system/tax shares for one bounded
// report page. Callers must require a date range before reaching this query.
func (r *TransactionRepositoryImpl) AggregateCustomersShares(
	ctx context.Context,
	startDate, endDate *time.Time,
	limit, offset int,
) ([]*CustomerShareAggregate, error) {
	db := r.getDB(ctx)
	rows := make([]*CustomerShareAggregate, 0)

	agSub := db.
		Table("transactions t").
		Select("(t.metadata->>'customer_id')::bigint AS customer_id, SUM(t.amount) AS agency_total_share_with_tax").
		Where("t.status = ?", models.TransactionStatusCompleted).
		Where("t.type = ?", models.TransactionTypeChargeAgencyShareWithTax).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseAgencyShareWithTax)
	if startDate != nil {
		agSub = agSub.Where("t.created_at >= ?", *startDate)
	}
	if endDate != nil {
		agSub = agSub.Where("t.created_at <= ?", *endDate)
	}
	agSub = agSub.Group("(t.metadata->>'customer_id')::bigint")

	sysSub := db.
		Table("transactions t").
		Select("(t.metadata->>'customer_id')::bigint AS customer_id, SUM(t.amount) AS system_total_share").
		Where("t.status = ?", models.TransactionStatusCompleted).
		Where("t.type = ?", models.TransactionTypeLock).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseRealSystemShare)
	if startDate != nil {
		sysSub = sysSub.Where("t.created_at >= ?", *startDate)
	}
	if endDate != nil {
		sysSub = sysSub.Where("t.created_at <= ?", *endDate)
	}
	sysSub = sysSub.Group("(t.metadata->>'customer_id')::bigint")

	taxSub := db.
		Table("transactions t").
		Select("(t.metadata->>'customer_id')::bigint AS customer_id, SUM(t.amount) AS tax_total_share").
		Where("t.status = ?", models.TransactionStatusCompleted).
		Where("t.type = ?", models.TransactionTypeLock).
		Where("t.metadata->>'source' = ?", models.TransactionSourceIncreaseTaxSystemShare)
	if startDate != nil {
		taxSub = taxSub.Where("t.created_at >= ?", *startDate)
	}
	if endDate != nil {
		taxSub = taxSub.Where("t.created_at <= ?", *endDate)
	}
	taxSub = taxSub.Group("(t.metadata->>'customer_id')::bigint")

	query := db.
		Table("customers c").
		Select("c.id AS customer_id, c.representative_first_name AS first_name, c.representative_last_name AS last_name, (c.representative_first_name || ' ' || c.representative_last_name) AS full_name, COALESCE(c.company_name, '') AS company_name, COALESCE(COALESCE(a.company_name, a.representative_first_name || ' ' || a.representative_last_name), '') AS referrer_agency_name, at.type_name AS account_type_name, c.is_active AS is_active, COALESCE(ag.agency_total_share_with_tax, 0) AS agency_share_with_tax, COALESCE(sys.system_total_share, 0) AS system_share, COALESCE(tax.tax_total_share, 0) AS tax_share").
		Joins("LEFT JOIN customers a ON a.id = c.referrer_agency_id").
		Joins("JOIN account_types at ON at.id = c.account_type_id").
		Joins("LEFT JOIN (?) ag ON ag.customer_id = c.id", agSub).
		Joins("LEFT JOIN (?) sys ON sys.customer_id = c.id", sysSub).
		Joins("LEFT JOIN (?) tax ON tax.customer_id = c.id", taxSub).
		Order("c.id ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	start := time.Now()
	err := query.Scan(&rows).Error
	querylog.LogQuery("Transaction.AggregateCustomersShares", time.Since(start), err, "", "")
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// RemoveCustomerInvoiceAssociation removes only the invoice metadata key under an active transaction.
func RemoveCustomerInvoiceAssociation(ctx context.Context, id uint, updatedAt time.Time) error {
	tx, err := transactionForLock(ctx)
	if err != nil {
		return err
	}
	start := time.Now()
	result := tx.WithContext(ctx).Model(&models.Transaction{}).Where("id = ?", id).Updates(map[string]any{"metadata": gorm.Expr("metadata - 'customer_invoice_uuid'"), "updated_at": updatedAt})
	querylog.LogQuery("Transaction.RemoveCustomerInvoiceAssociation", time.Since(start), result.Error, "", "")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("invoice detach affected unexpected number of rows")
	}
	return nil
}
