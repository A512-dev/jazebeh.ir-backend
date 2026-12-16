# Repository query operation logging

Repository methods report database operations to the asynchronous query logger
from `internal/querylog`. Each public method that executes a query measures its
execution time and logs an operation label via `querylog.LogQuery` (plus a raw
SQL template as `queryText` where the method already has a literal template).

Conventions shared across all repositories:

- Operation labels use the `RepositoryName.MethodName` form.
- `requestID` is `""` for now.
- GORM-built queries pass an empty `queryText`: GORM v1.30.0 resets
  `Statement.SQL` after a real (non-dry-run) query executes, so reading it after
  `Find`/`First`/`Last`/`Count`/`Updates` returns an empty string.
- Raw SQL (`Exec`/`Raw`) passes its literal `?`-placeholder template when the
  statement is the method's primary query; multi-statement transactional methods
  leave it empty.
- `gorm.ErrRecordNotFound` is an expected missing-row outcome rather than a
  query error, so it is not logged as an error.
- Private helpers and private query builders are not logged; public methods that
  delegate to other public methods rely on the callee's label.

The `internal/querylog` writer enforces the slow/failed-only threshold: fast
successful queries (< 10ms, no error) are dropped before reaching `queries.jsonl`.

## Files covered

### repository/audience_profile_repository.go

- `AudienceProfile.ByID`
- `AudienceProfile.ByIDs`
- `AudienceProfile.ByUIDs`
- `AudienceProfile.SelectCampaignCandidates`
- `AudienceProfile.ByFilter`
- `AudienceProfile.Count`

`ByUID` and `Exists` delegate to `ByFilter`/`Count` and are not logged again.

### repository/campaign_execution_repository.go

Package-level functions, labelled `CampaignExecution.*`:

- `CampaignExecution.LockCampaignForUpdate` (raw template)
- `CampaignExecution.LockBundleForUpdate` (raw template)
- `CampaignExecution.LockWalletForUpdate` (raw template)
- `CampaignExecution.LockBundleForShare` (raw template)
- `CampaignExecution.ReleaseUnpreparedCampaign`
- `CampaignExecution.RecoverStaleCampaignRuns`
- `CampaignExecution.TouchRunningCampaign`
- `CampaignExecution.ListBundleCampaignAllocations`
- `CampaignExecution.ListBundleActiveTestReservations`
- `CampaignExecution.ListBundleActiveExecutionReservations` (raw template)

`ReleaseUnpreparedCampaign`/`RecoverStaleCampaignRuns` log around the shared
private `recoverUndeliveredCampaigns` transaction. `TouchRunningCampaign` logs
only the DB error, not `ErrCampaignExecutionClaimLost`.

### repository/campaign_audience_report_job_repository.go

- `CampaignAudienceReportJob.CreateWithinCustomerLimit`
- `CampaignAudienceReportJob.ByIDForCustomer`
- `CampaignAudienceReportJob.ClaimDue`
- `CampaignAudienceReportJob.UpdateClaimed`
- `CampaignAudienceReportJob.ExpiredOutputPaths`
- `CampaignAudienceReportJob.MarkExpiredOutput`
- `CampaignAudienceReportJob.ReferencedOutputPaths`
- `CampaignAudienceReportJob.PurgeTerminalBefore`

### repository/campaign_repository.go

- `Campaign.TitleExistsInBundle`
- `Campaign.ByID`
- `Campaign.ByCustomerIDAndIDs`
- `Campaign.ByCustomerIDAndBundleIDs`
- `Campaign.Update`
- `Campaign.UpdateStatistics`
- `Campaign.MergeStatistics` (raw template)
- `Campaign.AppendTrackingResults` (raw template)
- `Campaign.UpdateStatus`
- `Campaign.MarkHidden`
- `Campaign.MarkVisible`
- `Campaign.ClickCountsByCustomerIDs`
- `Campaign.AggregateTotalSentByCustomerIDs`
- `Campaign.ByFilter`
- `Campaign.ByFilterForDisplay`
- `Campaign.Count`

`ByUUID`, `ByCustomerID`, `ByStatus`, `CountByCustomerID`, `CountByStatus`,
`GetPendingApproval`, `GetScheduledCampaigns`, and `Exists` delegate to
`ByFilter`/`Count` and are not logged again.

### repository/campaign_targeting_test_sampling_repository.go

- `CampaignTargetingTestSampling.Save`
- `CampaignTargetingTestSampling.ByID`
- `CampaignTargetingTestSampling.LatestByCampaignID`
- `CampaignTargetingTestSampling.ActiveByCampaignID`
- `CampaignTargetingTestSampling.LatestByInput`
- `CampaignTargetingTestSampling.LatestCalculatedByInput`
- `CampaignTargetingTestSampling.Supersede`
- `CampaignTargetingTestSampling.ClaimPending` (raw template)
- `CampaignTargetingTestSampling.Complete`
- `CampaignTargetingTestSampling.Fail`

### repository/campaign_targeting_test_sample_selection_repository.go

- `CampaignTargetingTestSampleSelection.Save`
- `CampaignTargetingTestSampleSelection.ByID`
- `CampaignTargetingTestSampleSelection.ByCalculationID`
- `CampaignTargetingTestSampleSelection.ReserveForCampaign`
- `CampaignTargetingTestSampleSelection.ActiveReservedForCampaign`
- `CampaignTargetingTestSampleSelection.Materialize`
- `CampaignTargetingTestSampleSelection.ReleaseForCampaign`

### repository/campaign_targeting_execution_reservation_repository.go

- `CampaignTargetingExecutionReservation.ReserveForCampaign`
- `CampaignTargetingExecutionReservation.ActiveReservedForCampaign`
- `CampaignTargetingExecutionReservation.ValidateMaterializedForCampaign`
- `CampaignTargetingExecutionReservation.HasActiveRowsForCampaign`
- `CampaignTargetingExecutionReservation.Materialize`
- `CampaignTargetingExecutionReservation.ReleaseForCampaign`
- `CampaignTargetingExecutionReservation.InvalidateForCampaign`

`ReleaseForCampaign`/`InvalidateForCampaign` log around the shared private
`transitionForCampaign`. Private snapshot builders (`activeSnapshot`,
`committedCalculationSnapshot`) are not logged directly.

### repository/campaign_targeting_execution_calculation_repository.go

- `CampaignTargetingExecutionCalculation.Save`
- `CampaignTargetingExecutionCalculation.ByID`
- `CampaignTargetingExecutionCalculation.LatestByCampaignID`
- `CampaignTargetingExecutionCalculation.LatestByInput`
- `CampaignTargetingExecutionCalculation.ActiveByCampaignID`
- `CampaignTargetingExecutionCalculation.ReadyByInput`
- `CampaignTargetingExecutionCalculation.Members`
- `CampaignTargetingExecutionCalculation.ClaimPending` (raw template)
- `CampaignTargetingExecutionCalculation.Complete`
- `CampaignTargetingExecutionCalculation.Finish`
- `CampaignTargetingExecutionCalculation.Supersede`
- `CampaignTargetingExecutionCalculation.ReadyForUpdate`
- `CampaignTargetingExecutionCalculation.MarkCommitted`

### repository/campaign_targeting_capacity_repository.go

- `CampaignTargetingCapacity.ActiveByCampaignID`
- `CampaignTargetingCapacity.LatestCalculatedByInput`
- `CampaignTargetingCapacity.LatestByInput`
- `CampaignTargetingCapacity.Supersede`
- `CampaignTargetingCapacity.CurrentForPhase`
- `CampaignTargetingCapacity.Save`
- `CampaignTargetingCapacity.ByID`
- `CampaignTargetingCapacity.LatestByCampaignID`
- `CampaignTargetingCapacity.ClaimPending` (raw template)
- `CampaignTargetingCapacity.Complete`
- `CampaignTargetingCapacity.Fail`

### repository/campaign_selected_tag_repository.go

- `CampaignSelectedTag.ListAvailable`
- `CampaignSelectedTag.ListAvailableTagIDs`
- `CampaignSelectedTag.ListSelected`
- `CampaignSelectedTag.Summary`
- `CampaignSelectedTag.Validate`
- `CampaignSelectedTag.Replace`
- `CampaignSelectedTag.Clear`

### repository/campaign_review_repository.go

Three repository types in one file:

- `CampaignReview.LockForUpdate` (raw template)
- `CampaignReview.Create`
- `CampaignReview.ByCampaignID`
- `CampaignReview.Update`
- `CampaignReview.ClaimApproval`
- `CampaignReview.FailApproval`
- `CampaignReview.SummariesByCampaignIDs`
- `CampaignReviewPreviewAttempt.Claim`
- `CampaignReviewPreviewAttempt.ByIdempotencyKey`
- `CampaignReviewPreviewAttempt.Update`
- `CampaignReviewPreviewAttempt.CompletePreparation`
- `CampaignReviewPreviewAttempt.FailPreparation`
- `CampaignReviewPreviewAttempt.ClaimReview`
- `CampaignReviewPreviewAttempt.CompleteReview`
- `CampaignReviewPreviewAttempt.FailReview`
- `CampaignReviewPreviewAttempt.InvalidateReview`
- `CampaignReviewPreviewAttempt.ClaimDelivery`
- `CampaignReviewPreviewAttempt.RecordDelivery`
- `CampaignReviewNotification.Claim`
- `CampaignReviewNotification.ByRecipient`
- `CampaignReviewNotification.Update`

The preview-attempt transition methods log around the shared private
`applyTransition`.

### repository/smart_targeting_audience_repository.go

- `SmartTargetingAudience.CalculateCapacity`
- `SmartTargetingAudience.SelectCandidates`
- `SmartTargetingAudience.CalculateScoreBounds`
- `SmartTargetingAudience.SelectIDsForTag`
- `SmartTargetingAudience.SelectForTag`

Raw CTE SQL is assembled from shared constants and helper builders, so
`queryText` is left empty.

### repository/bundle_audience_selection_repository.go

- `BundleAudienceSelection.ByCampaignID`
- `BundleAudienceSelection.InsertForCampaign`

`ByCampaignID` logs around the private `loadBundleAudienceSelectionByCampaign`.
`InsertForCampaign` is multi-statement and logs the transaction as a whole.

### repository/bundle_repository.go

- `Bundle.ByID`
- `Bundle.Update`
- `Bundle.ByFilter`
- `Bundle.Count`

`ByCustomerID` delegates to `ByFilter` and `Exists` delegates to `Count` and are
not logged again.

### repository/transaction_repository.go

Additional methods:

- `Transaction.GetHistoryWithMetadata`
- `Transaction.AggregateAgencyTransactionsByCustomers`
- `Transaction.AggregateAgencyTransactionsByDiscounts`
- `Transaction.AggregateCustomerTransactionsByDiscounts`
- `Transaction.AggregateCustomersShares`
- `Transaction.RemoveCustomerInvoiceAssociation`

### repository/click_rate_repository.go

- `ClickRate.Health`
- `ClickRate.ProcessClickBatch`
- `ClickRate.Cursor`

### repository/tag_test_performance_repository.go

- `TagTestPerformance.DiscoverPending`
- `TagTestPerformance.ClaimPending` (raw template)
- `TagTestPerformance.RecomputeCampaign`
- `TagTestPerformance.Fail`

## Tests

Each covered file has a focused failure-path test that forces a query error with
a failing GORM connection pool and asserts the operation label and error reach
the log file:

- `repository/audience_profile_repository_test.go`
- `repository/campaign_execution_repository_test.go`
- `repository/campaign_audience_report_job_repository_test.go`
- `repository/querylog_repository_test.go` (campaign, sampling, sample
  selection, execution reservation, execution calculation, capacity, selected
  tag, review, smart targeting audience, bundle audience selection, bundle,
  transaction aggregate, click rate, tag test performance)
