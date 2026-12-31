package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/app/dto"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
	"github.com/lib/pq"
)

type stubSMSClient struct {
	getTokenFn    func(ctx context.Context) (string, error)
	fetchStatusFn func(ctx context.Context, token string, ids []string) (PayamStatusFetchResult, error)
}

func TestRunOrderedSMSBatchPipelineBoundsSendsAndProcessesInOrder(t *testing.T) {
	t.Parallel()

	firstRelease := make(chan struct{})
	started := make(chan int, 3)
	done := make(chan error, 1)
	var mu sync.Mutex
	active, maxActive := 0, 0
	processed := make([]int, 0, 3)

	go func() {
		done <- runOrderedSMSBatchPipeline(
			context.Background(), 2, 3,
			func(sequence int) (smsSendBatch, error) { return smsSendBatch{sequence: sequence}, nil },
			func(batch smsSendBatch) (SMSProviderSendResult, error) {
				mu.Lock()
				active++
				if active > maxActive {
					maxActive = active
				}
				mu.Unlock()
				defer func() {
					mu.Lock()
					active--
					mu.Unlock()
				}()
				started <- batch.sequence
				if batch.sequence == 0 {
					<-firstRelease
				}
				if batch.sequence == 1 {
					return SMSProviderSendResult{}, errors.New("transient send failure")
				}
				return SMSProviderSendResult{}, nil
			},
			func(result smsSendBatchResult) error {
				mu.Lock()
				processed = append(processed, result.batch.sequence)
				mu.Unlock()
				return nil
			},
		)
	}()

	seen := map[int]bool{}
	deadline := time.After(time.Second)
	for len(seen) < 2 {
		select {
		case sequence := <-started:
			seen[sequence] = true
		case <-deadline:
			t.Fatalf("timed out waiting for sends; started=%v", seen)
		}
	}
	select {
	case seq := <-started:
		close(firstRelease)
		t.Fatalf("admitted batch %d before the first result was persisted", seq)
	case <-time.After(25 * time.Millisecond):
	}

	mu.Lock()
	if maxActive > 2 {
		t.Fatalf("max concurrent sends=%d, want <=2", maxActive)
	}
	if len(processed) != 0 {
		t.Fatalf("processed before first batch completed: %v", processed)
	}
	mu.Unlock()
	close(firstRelease)
	if err := <-done; err != nil {
		t.Fatalf("pipeline returned an error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got, want := fmt.Sprint(processed), "[0 1 2]"; got != want {
		t.Fatalf("processed batches=%s, want %s", got, want)
	}
}

func (s *stubSMSClient) SendBatch(ctx context.Context, sender string, items []PayamSMSItem) (PayamSMSSendResult, error) {
	return PayamSMSSendResult{}, nil
}

func (s *stubSMSClient) GetToken(ctx context.Context) (string, error) {
	if s.getTokenFn != nil {
		return s.getTokenFn(ctx)
	}
	return "", nil
}

func (s *stubSMSClient) FetchStatus(ctx context.Context, token string, ids []string) (PayamStatusFetchResult, error) {
	if s.fetchStatusFn != nil {
		return s.fetchStatusFn(ctx, token, ids)
	}
	return PayamStatusFetchResult{}, nil
}

type stubSMSCampaignStatusJobRepo struct {
	updated  []*models.CampaignStatusJob
	batched  [][]*models.CampaignStatusJob
	updateFn func(context.Context, *models.CampaignStatusJob) error
}

type payamPublicationJobs struct {
	*stubSMSCampaignStatusJobRepo
	final bool
}

func (s *payamPublicationJobs) DeliveryStatusFinalExceptJob(_ context.Context, campaignID, jobID uint) (bool, error) {
	if campaignID != 77 || jobID != 10 {
		return false, fmt.Errorf("unexpected finality lookup")
	}
	return s.final, nil
}

type payamPublicationResults struct {
	repository.SMSStatusResultRepository
}

func (payamPublicationResults) AggregateByCampaign(context.Context, uint) (*repository.SMSStatusAggregates, error) {
	return &repository.SMSStatusAggregates{AggregatedTotalRecords: 1}, nil
}

type payamPublicationCampaigns struct {
	repository.ProcessedCampaignRepository
}

func (payamPublicationCampaigns) ByID(context.Context, uint) (*models.ProcessedCampaign, error) {
	return &models.ProcessedCampaign{ID: 77, CampaignID: 99, IsCurrent: true}, nil
}

func (payamPublicationCampaigns) UpdateMeta(context.Context, *models.ProcessedCampaign) error {
	return nil
}

type payamPublicationBot struct {
	BotClient
	calls int
	fail  bool
}

func (s *payamPublicationBot) PushCampaignStatistics(ctx context.Context, _ uint, _ map[string]any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.calls++
	if s.fail {
		return errors.New("publication unavailable")
	}
	return nil
}

func TestPayamStatusBatchRequiresExactlyTheRequestedIDs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		items []PayamStatusResponse
		valid bool
	}{
		{"complete unordered", []PayamStatusResponse{{TrackingID: "b"}, {TrackingID: "a"}}, true},
		{"empty", nil, false},
		{"partial", []PayamStatusResponse{{TrackingID: "a"}}, false},
		{"unexpected", []PayamStatusResponse{{TrackingID: "a"}, {TrackingID: "c"}}, false},
		{"duplicate", []PayamStatusResponse{{TrackingID: "a"}, {TrackingID: "a"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePayamStatusBatch([]string{"a", "b"}, tc.items); (err == nil) != tc.valid {
				t.Fatalf("validation error = %v", err)
			}
		})
	}
}

func TestPayamPublicationRetriesWithEmptyCursorAfterDeadline(t *testing.T) {
	jobs := &payamPublicationJobs{stubSMSCampaignStatusJobRepo: &stubSMSCampaignStatusJobRepo{}, final: true}
	bot := &payamPublicationBot{fail: true}
	s := &SMSCampaignScheduler{jobRepo: jobs, resRepo: payamPublicationResults{}, pcRepo: payamPublicationCampaigns{}, botClient: bot}
	job := &models.CampaignStatusJob{ID: 10, ProcessedCampaignID: 77, TrackingIDs: pq.StringArray{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.handleStatusJob(ctx, job, ""); err == nil || job.ExecutedAt != nil || job.RetryCount != 1 {
		t.Fatalf("failed publication: err=%v executed=%v retries=%d", err, job.ExecutedAt, job.RetryCount)
	}
	bot.fail = false
	if err := s.handleStatusJob(context.Background(), job, ""); err != nil {
		t.Fatal(err)
	}
	if bot.calls != 2 || job.ExecutedAt == nil || job.Error != nil {
		t.Fatalf("publication retry: calls=%d executed=%v error=%v", bot.calls, job.ExecutedAt, job.Error)
	}
}

func TestSMSStatusGroupStopsAfterRetryableFailure(t *testing.T) {
	jobs := &stubSMSCampaignStatusJobRepo{}
	client := &stubSMSClient{getTokenFn: func(context.Context) (string, error) { return "token", nil }, fetchStatusFn: func(context.Context, string, []string) (PayamStatusFetchResult, error) {
		return PayamStatusFetchResult{}, errors.New("provider unavailable")
	}}
	s := &SMSCampaignScheduler{jobRepo: jobs, smsClient: client, logger: log.New(io.Discard, "", 0)}
	first := &models.CampaignStatusJob{ID: 1, ProcessedCampaignID: 77, TrackingIDs: pq.StringArray{"a"}}
	second := &models.CampaignStatusJob{ID: 2, ProcessedCampaignID: 77, TrackingIDs: pq.StringArray{"b"}}
	s.processSMSStatusJobGroup(context.Background(), []*models.CampaignStatusJob{first, second})
	if first.RetryCount != 1 || second.RetryCount != 0 || len(jobs.updated) != 1 {
		t.Fatalf("later job ran before retry: first=%d second=%d updates=%d", first.RetryCount, second.RetryCount, len(jobs.updated))
	}
}

func TestSMSStatusGroupStopsWhenTerminalFailureCannotBePersisted(t *testing.T) {
	jobs := &stubSMSCampaignStatusJobRepo{updateFn: func(context.Context, *models.CampaignStatusJob) error { return errors.New("database unavailable") }}
	client := &stubSMSClient{getTokenFn: func(context.Context) (string, error) { return "token", nil }, fetchStatusFn: func(context.Context, string, []string) (PayamStatusFetchResult, error) {
		return PayamStatusFetchResult{}, errors.New("provider unavailable")
	}}
	s := &SMSCampaignScheduler{jobRepo: jobs, smsClient: client, logger: log.New(io.Discard, "", 0)}
	first := &models.CampaignStatusJob{ID: 1, ProcessedCampaignID: 77, RetryCount: 2, TrackingIDs: pq.StringArray{"a"}}
	second := &models.CampaignStatusJob{ID: 2, ProcessedCampaignID: 77, TrackingIDs: pq.StringArray{"b"}}
	s.processSMSStatusJobGroup(context.Background(), []*models.CampaignStatusJob{first, second})
	if second.RetryCount != 0 {
		t.Fatal("later job ran after terminal failure could not be persisted")
	}
}

type interleavedSMSCampaignStatusJobRepo struct {
	*stubSMSCampaignStatusJobRepo
	called bool
}

func (s *interleavedSMSCampaignStatusJobRepo) ListDueInterleavedByCampaign(
	_ context.Context,
	platform string,
	_ time.Time,
	limit int,
) ([]*models.CampaignStatusJob, error) {
	s.called = true
	if platform != models.CampaignPlatformSMS || limit != 1000 {
		return nil, fmt.Errorf("unexpected interleaved query: platform=%q limit=%d", platform, limit)
	}
	return []*models.CampaignStatusJob{{ID: 9, ProcessedCampaignID: 7}}, nil
}

type stubSMSAudienceProfileRepo struct {
	selectCandidatesFn func(context.Context, models.AudienceProfileFilter, []int64, int) ([]*models.AudienceProfile, error)
	byUIDsFn           func(context.Context, []string) ([]*models.AudienceProfile, error)
}

func TestAudienceSelectionAllowedColorsSeparatesSmartCandooFromStandardCandoo(t *testing.T) {
	smart := dto.BotGetCampaignResponse{Platform: models.CampaignPlatformSMS, TargetingMethod: models.CampaignAudienceTargetingSmart}
	if colors := audienceSelectionAllowedColors(smart, models.SMSProviderCandoo, models.SmartTargetingColorBlack); len(colors) != 1 || colors[0] != "black" {
		t.Fatalf("Smart Targeting Candoo colors = %v, want [black]", colors)
	}
	if colors := audienceSelectionAllowedColors(smart, models.SMSProviderPayamSMS, models.SmartTargetingColorBlack); len(colors) != 1 || colors[0] != "black" {
		t.Fatalf("PayamSMS with black selection = %v", colors)
	}
	if colors := audienceSelectionAllowedColors(smart, models.SMSProviderCandoo, models.SmartTargetingColorWhiteThenPink); len(colors) != 2 || colors[0] != "white" || colors[1] != "pink" {
		t.Fatalf("Candoo with white/pink selection = %v", colors)
	}
	standard := dto.BotGetCampaignResponse{Platform: models.CampaignPlatformSMS, TargetingMethod: models.CampaignAudienceTargetingStandard}
	if colors := audienceSelectionAllowedColors(standard, models.SMSProviderCandoo, models.SmartTargetingColorBlack); len(colors) != 0 {
		t.Fatalf("standard Candoo colors = %v, want unrestricted", colors)
	}
	if colors := audienceSelectionAllowedColors(standard, models.SMSProviderPayamSMS, models.SmartTargetingColorBlack); len(colors) != 2 || colors[0] != "white" ||
		colors[1] != "pink" {
		t.Fatalf("standard PayamSMS colors = %v, want [white pink]", colors)
	}
}

func (s *stubSMSAudienceProfileRepo) ByFilter(
	context.Context,
	models.AudienceProfileFilter,
	string,
	int,
	int,
) ([]*models.AudienceProfile, error) {
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) Save(context.Context, *models.AudienceProfile) error {
	return nil
}

func (s *stubSMSAudienceProfileRepo) SaveBatch(context.Context, []*models.AudienceProfile) error {
	return nil
}

func (s *stubSMSAudienceProfileRepo) Count(context.Context, models.AudienceProfileFilter) (int64, error) {
	return 0, nil
}

func (s *stubSMSAudienceProfileRepo) Exists(context.Context, models.AudienceProfileFilter) (bool, error) {
	return false, nil
}

func (s *stubSMSAudienceProfileRepo) ByID(context.Context, uint) (*models.AudienceProfile, error) {
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) ByIDs(context.Context, []int64) ([]*models.AudienceProfile, error) {
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) DeliverableByIDs(context.Context, []int64) ([]*models.AudienceProfile, error) {
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) ByUID(context.Context, string) (*models.AudienceProfile, error) {
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) ByUIDs(ctx context.Context, uids []string) ([]*models.AudienceProfile, error) {
	if s.byUIDsFn != nil {
		return s.byUIDsFn(ctx, uids)
	}
	return nil, nil
}

func (s *stubSMSAudienceProfileRepo) SelectCampaignCandidates(
	ctx context.Context,
	filter models.AudienceProfileFilter,
	excludeIDs []int64,
	limit int,
) ([]*models.AudienceProfile, error) {
	return s.selectCandidatesFn(ctx, filter, excludeIDs, limit)
}

var _ repository.AudienceProfileRepository = (*stubSMSAudienceProfileRepo)(nil)

func (s *stubSMSCampaignStatusJobRepo) ByFilter(
	ctx context.Context,
	filter any,
	orderBy string,
	limit, offset int,
) ([]*models.CampaignStatusJob, error) {
	return nil, nil
}

func (s *stubSMSCampaignStatusJobRepo) Save(ctx context.Context, entity *models.CampaignStatusJob) error {
	return nil
}

func (s *stubSMSCampaignStatusJobRepo) SaveBatch(ctx context.Context, entities []*models.CampaignStatusJob) error {
	batch := make([]*models.CampaignStatusJob, len(entities))
	for i, entity := range entities {
		clone := *entity
		batch[i] = &clone
	}
	s.batched = append(s.batched, batch)
	return nil
}

func (s *stubSMSCampaignStatusJobRepo) Count(ctx context.Context, filter any) (int64, error) {
	return 0, nil
}

func (s *stubSMSCampaignStatusJobRepo) Exists(ctx context.Context, filter any) (bool, error) {
	return false, nil
}

func (s *stubSMSCampaignStatusJobRepo) ByID(ctx context.Context, id uint) (*models.CampaignStatusJob, error) {
	return nil, nil
}

func (s *stubSMSCampaignStatusJobRepo) ListDue(
	ctx context.Context,
	platform string,
	now time.Time,
	limit int,
) ([]*models.CampaignStatusJob, error) {
	return nil, nil
}

func (s *stubSMSCampaignStatusJobRepo) Update(ctx context.Context, job *models.CampaignStatusJob) error {
	if s.updateFn != nil {
		if err := s.updateFn(ctx, job); err != nil {
			return err
		}
	}
	clone := *job
	s.updated = append(s.updated, &clone)
	return nil
}

func TestScheduleStatusCheckJobsSchedulesCandooFinalCheckAt18Hours(t *testing.T) {
	repo := &stubSMSCampaignStatusJobRepo{}
	scheduler := &SMSCampaignScheduler{jobRepo: repo}

	if err := scheduler.scheduleStatusCheckJobs(context.Background(), 42, models.SMSProviderCandoo, []string{"tracking-id"}); err != nil {
		t.Fatalf("schedule Candoo status checks: %v", err)
	}
	if len(repo.batched) != 1 {
		t.Fatalf("Candoo status job batches = %d, want 1", len(repo.batched))
	}
	if got := len(repo.batched[0]); got != 6 {
		t.Fatalf("Candoo status jobs = %d, want 6", got)
	}
	if got := repo.batched[0][5].ScheduledAt.Sub(repo.batched[0][5].CreatedAt); got != 18*time.Hour {
		t.Fatalf("Candoo final status job delay = %s, want 18h", got)
	}
}

func TestScheduleStatusCheckJobsKeeps88HourPayamSMSCheck(t *testing.T) {
	repo := &stubSMSCampaignStatusJobRepo{}
	scheduler := &SMSCampaignScheduler{jobRepo: repo}

	if err := scheduler.scheduleStatusCheckJobs(context.Background(), 42, models.SMSProviderPayamSMS, []string{"tracking-id"}); err != nil {
		t.Fatalf("schedule PayamSMS status checks: %v", err)
	}
	if len(repo.batched) != 1 {
		t.Fatalf("PayamSMS status job batches = %d, want 1", len(repo.batched))
	}
	if got := len(repo.batched[0]); got != 6 {
		t.Fatalf("PayamSMS status jobs = %d, want 6", got)
	}
	if got := repo.batched[0][5].ScheduledAt.Sub(repo.batched[0][5].CreatedAt); got != 88*time.Hour {
		t.Fatalf("PayamSMS final status job delay = %s, want 88h", got)
	}
}

func TestGroupSMSStatusJobsByCampaignPreservesCampaignAndJobOrder(t *testing.T) {
	jobs := []*models.CampaignStatusJob{
		{ID: 10, ProcessedCampaignID: 2},
		{ID: 11, ProcessedCampaignID: 1},
		{ID: 12, ProcessedCampaignID: 2},
		{ID: 13, ProcessedCampaignID: 3},
		{ID: 14, ProcessedCampaignID: 1},
	}

	groups := groupSMSStatusJobsByCampaign(jobs)
	if len(groups) != 3 {
		t.Fatalf("groups = %d, want 3", len(groups))
	}
	got := [][]uint{{groups[0][0].ID, groups[0][1].ID}, {groups[1][0].ID, groups[1][1].ID}, {groups[2][0].ID}}
	want := [][]uint{{10, 12}, {11, 14}, {13}}
	for i := range want {
		if len(got[i]) != len(want[i]) {
			t.Fatalf("group %d = %v, want %v", i, got[i], want[i])
		}
		for j := range want[i] {
			if got[i][j] != want[i][j] {
				t.Fatalf("group %d = %v, want %v", i, got[i], want[i])
			}
		}
	}
}

func TestRunSMSStatusJobGroupsBoundsConcurrencyAndWaitsAtBarrier(t *testing.T) {
	groups := [][]*models.CampaignStatusJob{
		{{ProcessedCampaignID: 1}},
		{{ProcessedCampaignID: 2}},
		{{ProcessedCampaignID: 3}},
	}
	started := make(chan uint, len(groups))
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runSMSStatusJobGroups(context.Background(), groups, 2, func(group []*models.CampaignStatusJob) {
			started <- group[0].ProcessedCampaignID
			<-release
		})
		close(done)
	}()

	<-started
	<-started
	select {
	case id := <-started:
		t.Fatalf("third group %d started before a worker was released", id)
	default:
	}
	select {
	case <-done:
		t.Fatal("batch returned before all groups reached the barrier")
	default:
	}

	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("batch did not finish after all groups were released")
	}
}

func TestGetPayamStatusTokenCachesForFiveMinutes(t *testing.T) {
	calls := 0
	s := &SMSCampaignScheduler{smsClient: &stubSMSClient{getTokenFn: func(context.Context) (string, error) {
		calls++
		return fmt.Sprintf("token-%d", calls), nil
	}}}

	first, err := s.getPayamStatusToken(context.Background())
	if err != nil || first != "token-1" {
		t.Fatalf("first token = %q, %v", first, err)
	}
	second, err := s.getPayamStatusToken(context.Background())
	if err != nil || second != "token-1" || calls != 1 {
		t.Fatalf("cached token = %q, calls=%d, err=%v; want token-1/1/nil", second, calls, err)
	}

	s.payamStatusTokenIssuedAt = time.Now().UTC().Add(-smsStatusJobTokenTTL)
	third, err := s.getPayamStatusToken(context.Background())
	if err != nil || third != "token-2" || calls != 2 {
		t.Fatalf("refreshed token = %q, calls=%d, err=%v; want token-2/2/nil", third, calls, err)
	}
}

func TestListDueSMSStatusJobsUsesInterleavedRepositoryQuery(t *testing.T) {
	repo := &interleavedSMSCampaignStatusJobRepo{stubSMSCampaignStatusJobRepo: &stubSMSCampaignStatusJobRepo{}}
	s := &SMSCampaignScheduler{jobRepo: repo}
	jobs, err := s.listDueSMSStatusJobs(context.Background(), time.Now(), 1000)
	if err != nil {
		t.Fatalf("list due SMS status jobs: %v", err)
	}
	if !repo.called || len(jobs) != 1 || jobs[0].ProcessedCampaignID != 7 {
		t.Fatalf("interleaved query called=%v jobs=%v", repo.called, jobs)
	}
}

func TestDispatchPendingSMSCampaignsSerializesSameBundle(t *testing.T) {
	t.Parallel()

	parent, cancel := context.WithCancel(context.Background())
	defer cancel()

	bundleID := uint(42)
	otherBundleID := uint(77)
	started := make(chan uint, 3)
	releaseFirst := make(chan struct{})

	s := &SMSCampaignScheduler{
		logger: log.New(io.Discard, "", 0),
	}

	pending := []dto.BotGetCampaignResponse{
		{ID: 1, CustomerID: 10, BundleID: &bundleID},
		{ID: 2, CustomerID: 10, BundleID: &bundleID},
		{ID: 3, CustomerID: 10, BundleID: &otherBundleID},
	}

	s.dispatchPendingSMSCampaigns(parent, "token-1", pending, func(ctx context.Context, token string, c dto.BotGetCampaignResponse) error {
		if token != "token-1" {
			t.Errorf("unexpected token: %q", token)
		}
		started <- c.ID
		if c.ID == 1 {
			select {
			case <-releaseFirst:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})

	seen := map[uint]bool{}
	deadline := time.After(time.Second)
	for !(seen[1] && seen[3]) {
		select {
		case id := <-started:
			if id == 2 {
				t.Fatalf("campaign 2 started before prior campaign in the same bundle completed")
			}
			seen[id] = true
		case <-deadline:
			t.Fatalf("timed out waiting for first campaign in each bundle to start; seen=%v", seen)
		}
	}

	close(releaseFirst)

	select {
	case id := <-started:
		if id != 2 {
			t.Fatalf("expected campaign 2 to start after releasing campaign 1, got campaign %d", id)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for second campaign in same bundle to start")
	}
}

func TestSelectTagAudiencesPushesLimitAndExclusionsIntoRepository(t *testing.T) {
	t.Parallel()

	phone1 := "09120000001"
	phone2 := "09120000002"
	phone3 := "09120000003"
	excluded := make(map[int64]struct{}, 50_000)
	for i := int64(1); i <= 50_000; i++ {
		excluded[i] = struct{}{}
	}

	call := 0
	audRepo := &stubSMSAudienceProfileRepo{
		selectCandidatesFn: func(_ context.Context, filter models.AudienceProfileFilter, excludeIDs []int64, limit int) ([]*models.AudienceProfile, error) {
			call++
			if len(excludeIDs) != len(excluded) {
				t.Fatalf("exclusion count = %d, want %d", len(excludeIDs), len(excluded))
			}
			if filter.Color == nil {
				t.Fatal("standard SMS candidate query must filter audience color")
			}
			switch call {
			case 1:
				if *filter.Color != "white" || limit != 3 {
					t.Fatalf("first query color=%q limit=%d, want white/3", *filter.Color, limit)
				}
				return []*models.AudienceProfile{{ID: 60_002, UID: "u2", PhoneNumber: &phone2}}, nil
			case 2:
				if *filter.Color != "pink" || limit != 2 {
					t.Fatalf("second query color=%q limit=%d, want pink/2", *filter.Color, limit)
				}
				return []*models.AudienceProfile{
					{ID: 60_001, UID: "u1", PhoneNumber: &phone1},
					{ID: 60_003, UID: "u3", PhoneNumber: &phone3},
				}, nil
			default:
				t.Fatalf("unexpected candidate query %d", call)
				return nil, nil
			}
		},
	}
	s := &SMSCampaignScheduler{audRepo: audRepo, logger: log.New(io.Discard, "", 0)}
	tags := pq.Int32Array{10, 20}

	phones, ids, uids, err := s.selectTagAudiences(context.Background(), 99, tags, 3, excluded, nil, nil, []string{"white", "pink"})
	if err != nil {
		t.Fatalf("select tag audiences: %v", err)
	}
	if call != 2 {
		t.Fatalf("candidate query calls = %d, want 2", call)
	}
	if got, want := strings.Join(phones, ","), strings.Join([]string{phone2, phone1, phone3}, ","); got != want {
		t.Fatalf("phones = %q, want %q", got, want)
	}
	if got, want := fmt.Sprint(ids), fmt.Sprint([]int64{60_002, 60_001, 60_003}); got != want {
		t.Fatalf("ids = %s, want %s", got, want)
	}
	if got, want := strings.Join(uids, ","), "u2,u1,u3"; got != want {
		t.Fatalf("uids = %q, want %q", got, want)
	}
}

func TestSelectTagAudiencesDoesNotFilterCandooCandidatesByColor(t *testing.T) {
	phone := "09120000001"
	call := 0
	audRepo := &stubSMSAudienceProfileRepo{
		selectCandidatesFn: func(_ context.Context, filter models.AudienceProfileFilter, _ []int64, limit int) ([]*models.AudienceProfile, error) {
			call++
			if filter.Color != nil || limit != 1 {
				t.Fatalf("Candoo candidate query color=%v limit=%d, want unrestricted/1", filter.Color, limit)
			}
			return []*models.AudienceProfile{{ID: 7, UID: "u7", PhoneNumber: &phone}}, nil
		},
	}
	s := &SMSCampaignScheduler{audRepo: audRepo, logger: log.New(io.Discard, "", 0)}
	phones, ids, uids, err := s.selectTagAudiences(context.Background(), 99, pq.Int32Array{10}, 1, nil, nil, nil, nil)
	if err != nil || call != 1 || len(phones) != 1 || len(ids) != 1 || len(uids) != 1 {
		t.Fatalf("Candoo audience selection = (%v, %v, %v, calls=%d, err=%v)", phones, ids, uids, call, err)
	}
}

func TestSMSHandleStatusJobFetchFailureKeepsJobRetryable(t *testing.T) {
	t.Parallel()

	jobRepo := &stubSMSCampaignStatusJobRepo{}
	clientErr := errors.New("temporary status provider failure")
	s := &SMSCampaignScheduler{
		jobRepo: jobRepo,
		smsClient: &stubSMSClient{
			fetchStatusFn: func(ctx context.Context, token string, ids []string) (PayamStatusFetchResult, error) {
				if token != "token-1" {
					t.Fatalf("unexpected token: %q", token)
				}
				if len(ids) != 1 || ids[0] != "trk-1" {
					t.Fatalf("unexpected ids: %#v", ids)
				}
				raw := `{"error":"temporarily unavailable"}`
				return PayamStatusFetchResult{RawResponse: &raw}, clientErr
			},
		},
	}

	job := &models.CampaignStatusJob{
		ID:                  10,
		ProcessedCampaignID: 77,
		TrackingIDs:         []string{"trk-1"},
		RetryCount:          0,
	}

	err := s.handleStatusJob(context.Background(), job, "token-1")
	if err == nil {
		t.Fatalf("expected error")
	}
	if !strings.Contains(err.Error(), clientErr.Error()) {
		t.Fatalf("expected provider error in return, got: %v", err)
	}
	if job.RetryCount != 1 {
		t.Fatalf("expected retry_count=1, got=%d", job.RetryCount)
	}
	if job.ExecutedAt != nil {
		t.Fatalf("expected executed_at to remain nil before max retries")
	}
	if len(jobRepo.updated) != 1 {
		t.Fatalf("expected one job update, got=%d", len(jobRepo.updated))
	}
	if job.RawProviderResponse == nil || *job.RawProviderResponse != `{"error":"temporarily unavailable"}` {
		t.Fatalf("expected raw provider response to be retained, got=%v", job.RawProviderResponse)
	}
}

func TestSMSHandleStatusJobFetchFailurePersistsAfterDeadline(t *testing.T) {
	t.Parallel()

	jobRepo := &stubSMSCampaignStatusJobRepo{
		updateFn: func(ctx context.Context, _ *models.CampaignStatusJob) error {
			if err := ctx.Err(); err != nil {
				t.Fatalf("retry-state persistence received expired context: %v", err)
			}
			return nil
		},
	}
	s := &SMSCampaignScheduler{
		jobRepo: jobRepo,
		smsClient: &stubSMSClient{
			fetchStatusFn: func(context.Context, string, []string) (PayamStatusFetchResult, error) {
				return PayamStatusFetchResult{}, context.DeadlineExceeded
			},
		},
	}
	job := &models.CampaignStatusJob{ID: 13, ProcessedCampaignID: 90, TrackingIDs: []string{"trk-3"}}
	expiredCtx, cancel := context.WithCancel(context.Background())
	cancel()

	err := s.handleStatusJob(expiredCtx, job, "token-3")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected provider deadline error, got %v", err)
	}
	if job.RetryCount != 1 || len(jobRepo.updated) != 1 {
		t.Fatalf("failed retry state was not persisted: retry_count=%d updates=%d", job.RetryCount, len(jobRepo.updated))
	}
}

func TestSMSStatusJobFailureLogIdentifiesProviderStageAndDeadline(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer
	jobRepo := &stubSMSCampaignStatusJobRepo{}
	s := &SMSCampaignScheduler{
		jobRepo:                         jobRepo,
		logger:                          log.New(&logs, "", 0),
		payamStatusToken:                "cached-token",
		payamStatusTokenIssuedAt:        time.Now().UTC(),
		statusJobMaxConcurrentCampaigns: 1,
		smsClient: &stubSMSClient{
			fetchStatusFn: func(context.Context, string, []string) (PayamStatusFetchResult, error) {
				return PayamStatusFetchResult{}, context.DeadlineExceeded
			},
		},
	}
	provider := models.SMSProviderPayamSMS
	job := &models.CampaignStatusJob{
		ID:                  12,
		ProcessedCampaignID: 89,
		Platform:            models.CampaignPlatformSMS,
		TrackingIDs:         []string{"trk-1", "trk-2"},
		Provider:            &provider,
	}

	s.processSMSStatusJobGroup(context.Background(), []*models.CampaignStatusJob{job})

	output := logs.String()
	for _, want := range []string{
		"job_id=12",
		"processed_campaign_id=89",
		"provider=\"payamsms\"",
		"tracking_id_count=2",
		"deadline_exceeded=true",
		"fetch PayamSMS delivery status tracking_id_count=2",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("failure log missing %q: %s", want, output)
		}
	}
}

func TestSMSHandleStatusJobFetchFailureMarksExecutedAtOnMaxRetry(t *testing.T) {
	t.Parallel()

	jobRepo := &stubSMSCampaignStatusJobRepo{}
	s := &SMSCampaignScheduler{
		jobRepo: jobRepo,
		smsClient: &stubSMSClient{
			fetchStatusFn: func(ctx context.Context, token string, ids []string) (PayamStatusFetchResult, error) {
				return PayamStatusFetchResult{}, errors.New("provider still down")
			},
		},
	}

	job := &models.CampaignStatusJob{
		ID:                  11,
		ProcessedCampaignID: 88,
		TrackingIDs:         []string{"trk-2"},
		RetryCount:          smsStatusJobMaxRetry - 1,
	}

	err := s.handleStatusJob(context.Background(), job, "token-2")
	if err == nil {
		t.Fatalf("expected error")
	}
	if job.RetryCount != smsStatusJobMaxRetry {
		t.Fatalf("expected retry_count=%d, got=%d", smsStatusJobMaxRetry, job.RetryCount)
	}
	if job.ExecutedAt == nil {
		t.Fatalf("expected executed_at to be set at retry limit")
	}
	if len(jobRepo.updated) != 1 {
		t.Fatalf("expected one job update, got=%d", len(jobRepo.updated))
	}
}

func TestBuildSMSProviderUpdateMissingResponse(t *testing.T) {
	t.Parallel()

	update := buildSMSProviderUpdate("trk-3", nil, nil)
	if update.TrackingID != "trk-3" {
		t.Fatalf("unexpected tracking id: %q", update.TrackingID)
	}
	if update.ErrorCode == nil || *update.ErrorCode != "MISSING_SEND_RESPONSE" {
		t.Fatalf("expected missing response error code, got=%v", update.ErrorCode)
	}
	if update.Description == nil || !strings.Contains(*update.Description, "trk-3") {
		t.Fatalf("expected missing response description to include tracking id, got=%v", update.Description)
	}
}

func TestBuildPayamSMSSendResponsePreservesFailureDetails(t *testing.T) {
	t.Parallel()

	statusCode := http.StatusBadGateway
	body := `{"error":"upstream unavailable"}`
	sendErr := errors.New("payamsms sendMultiple http status: 502")
	row, err := buildPayamSMSSendResponse(
		77,
		[]PayamSMSItem{{TrackingID: " tracking-1 "}, {TrackingID: "tracking-2"}},
		PayamSMSSendResult{
			RawResponse:     &body,
			ResponseHeaders: http.Header{"X-Request-Id": []string{"request-1"}},
			HTTPStatusCode:  &statusCode,
			AttemptCount:    5,
		},
		sendErr,
	)
	if err != nil {
		t.Fatalf("buildPayamSMSSendResponse returned an error: %v", err)
	}
	if row.ProcessedCampaignID != 77 || len(row.TrackingIDs) != 2 || row.TrackingIDs[0] != "tracking-1" {
		t.Fatalf("campaign/tracking correlation mismatch: %+v", row)
	}
	if row.HTTPStatusCode == nil || *row.HTTPStatusCode != http.StatusBadGateway {
		t.Fatalf("HTTP status mismatch: %v", row.HTTPStatusCode)
	}
	if row.ResponseBody == nil || *row.ResponseBody != body {
		t.Fatalf("response body mismatch: %v", row.ResponseBody)
	}
	if row.Error == nil || *row.Error != sendErr.Error() || row.AttemptCount != 5 {
		t.Fatalf("error/attempt details mismatch: error=%v attempts=%d", row.Error, row.AttemptCount)
	}
	var headers http.Header
	if err := json.Unmarshal(row.ResponseHeaders, &headers); err != nil {
		t.Fatalf("unmarshal response headers: %v", err)
	}
	if got := headers.Get("X-Request-Id"); got != "request-1" {
		t.Fatalf("response headers mismatch: %q", got)
	}
}

func TestBuildPayamSMSSendResponseRecordsFailureWithoutHTTPResponse(t *testing.T) {
	t.Parallel()

	sendErr := errors.New("connection refused")
	row, err := buildPayamSMSSendResponse(
		88,
		[]PayamSMSItem{{TrackingID: "tracking-3"}},
		PayamSMSSendResult{},
		sendErr,
	)
	if err != nil {
		t.Fatalf("buildPayamSMSSendResponse returned an error: %v", err)
	}
	if row.ResponseBody != nil || row.HTTPStatusCode != nil {
		t.Fatalf("transport failure unexpectedly has HTTP details: %+v", row)
	}
	if row.Error == nil || *row.Error != sendErr.Error() {
		t.Fatalf("transport error mismatch: %v", row.Error)
	}
	if string(row.ResponseHeaders) != `{}` {
		t.Fatalf("empty response headers should be stored as an object, got=%s", row.ResponseHeaders)
	}
}

func TestStatusCheckOffsetsByEnvironment(t *testing.T) {
	provider := []time.Duration{time.Minute}
	for _, env := range []string{"development", "staging", "production", ""} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("APP_ENV", env)
			want := provider
			if env == "development" || env == "staging" {
				want = []time.Duration{15 * time.Second, 30 * time.Second}
			}
			if got := statusCheckOffsets(provider); !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}
