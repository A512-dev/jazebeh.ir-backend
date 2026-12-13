package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

type statusJobRepositoryProbe struct {
	repository.CampaignStatusJobRepository
	interleavedPlatforms []string
	updateFn             func(context.Context, *models.CampaignStatusJob) error
}

func (s *statusJobRepositoryProbe) ListDueInterleavedByCampaign(
	_ context.Context,
	platform string,
	_ time.Time,
	_ int,
) ([]*models.CampaignStatusJob, error) {
	s.interleavedPlatforms = append(s.interleavedPlatforms, platform)
	return []*models.CampaignStatusJob{{ID: 9, ProcessedCampaignID: 7}}, nil
}

func (s *statusJobRepositoryProbe) Update(ctx context.Context, job *models.CampaignStatusJob) error {
	if s.updateFn != nil {
		return s.updateFn(ctx, job)
	}
	return nil
}

func TestListDueStatusJobsUsesInterleavedQueryForEveryPlatform(t *testing.T) {
	for _, platform := range []string{
		models.CampaignPlatformSMS,
		models.CampaignPlatformBale,
		models.CampaignPlatformRubika,
		models.CampaignPlatformSPlus,
	} {
		t.Run(platform, func(t *testing.T) {
			repo := &statusJobRepositoryProbe{}
			jobs, err := listDueStatusJobs(t.Context(), repo, platform, time.Now(), numJobsPerTick)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(repo.interleavedPlatforms, []string{platform}) || len(jobs) != 1 {
				t.Fatalf("interleaved platforms=%v jobs=%v", repo.interleavedPlatforms, jobs)
			}
		})
	}
}

func TestMarkStatusJobFailurePersistsAfterProviderContextEnds(t *testing.T) {
	for _, tc := range []struct {
		name         string
		initialRetry int
		terminal     bool
	}{
		{name: "retryable", initialRetry: 0},
		{name: "terminal", initialRetry: statusJobMaxRetry - 1, terminal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			providerErr := errors.New("provider deadline")
			updates := 0
			repo := &statusJobRepositoryProbe{updateFn: func(ctx context.Context, _ *models.CampaignStatusJob) error {
				updates++
				if ctx.Err() != nil {
					return fmt.Errorf("persistence context ended: %w", ctx.Err())
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("persistence context has no independent deadline")
				}
				return nil
			}}
			job := &models.CampaignStatusJob{ID: 10, RetryCount: tc.initialRetry}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			err := markStatusJobFailure(ctx, repo, job, providerErr)
			if !errors.Is(err, providerErr) || updates != 1 {
				t.Fatalf("error=%v updates=%d", err, updates)
			}
			if job.RetryCount != tc.initialRetry+1 || job.Error == nil {
				t.Fatalf("retry=%d error=%v", job.RetryCount, job.Error)
			}
			if (job.ExecutedAt != nil) != tc.terminal {
				t.Fatalf("executed_at=%v terminal=%t", job.ExecutedAt, tc.terminal)
			}
		})
	}
}

func TestProcessStatusJobGroupStopsAfterFailure(t *testing.T) {
	jobs := []*models.CampaignStatusJob{{ID: 1}, {ID: 2}}
	var handled []uint
	processStatusJobGroup(
		context.Background(),
		jobs,
		nil,
		time.Minute,
		"test",
		log.New(io.Discard, "", 0),
		nil,
		func(_ context.Context, job *models.CampaignStatusJob) error {
			handled = append(handled, job.ID)
			if job.ID == 1 {
				return errors.New("retryable failure")
			}
			return nil
		},
	)
	if !reflect.DeepEqual(handled, []uint{1}) {
		t.Fatalf("handled jobs=%v, want only the failed earlier job", handled)
	}
}

func TestOrderedCampaignBatchPipelineDefaultsToOneAndPreservesResultOrder(t *testing.T) {
	var mu sync.Mutex
	active, maxActive := 0, 0
	var processed []int
	err := runOrderedCampaignBatchPipeline(
		context.Background(),
		0,
		3,
		0,
		func(sequence int) (int, error) { return sequence, nil },
		func(batch int) (int, error) {
			mu.Lock()
			active++
			maxActive = max(maxActive, active)
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
			return batch * 10, nil
		},
		func(sequence int, _ int, result int, err error) error {
			if err != nil {
				t.Errorf("send %d: %v", sequence, err)
			}
			processed = append(processed, result)
			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if maxActive != 1 || !reflect.DeepEqual(processed, []int{0, 10, 20}) {
		t.Fatalf("max active=%d processed=%v", maxActive, processed)
	}
}

func TestImmediateSendStatusPartsUsesFinalSendOutcomes(t *testing.T) {
	total, delivered, undelivered, unknown := immediateSendStatusParts("successful", 1)
	if total != 1 || delivered != 1 || undelivered != 0 || unknown != 0 {
		t.Fatalf("successful parts=%d/%d/%d/%d", total, delivered, undelivered, unknown)
	}
	total, delivered, undelivered, unknown = immediateSendStatusParts("unsuccessful", 0)
	if total != 1 || delivered != 0 || undelivered != 1 || unknown != 0 {
		t.Fatalf("unsuccessful parts=%d/%d/%d/%d", total, delivered, undelivered, unknown)
	}
	total, delivered, undelivered, unknown = immediateSendStatusParts("pending", 0)
	if total != 1 || delivered != 0 || undelivered != 0 || unknown != 1 {
		t.Fatalf("pending parts=%d/%d/%d/%d", total, delivered, undelivered, unknown)
	}
}

func TestImmediateStatusResultBuildersPreserveProviderOutcomes(t *testing.T) {
	serverID := "server-1"
	errorCode := "701"
	description := "receiver unavailable"

	bale := buildImmediateBaleStatusResults(11, 12, []repository.SentBaleSendResultUpdate{{
		TrackingID: "bale-1", Status: models.BaleSendStatusSuccessful, PartsDelivered: 1, ServerID: &serverID,
	}})
	if len(bale) != 1 || bale[0].ProcessedCampaignID != 11 || bale[0].JobID != 12 ||
		*bale[0].TotalDeliveredParts != 1 || *bale[0].TotalUndeliveredParts != 0 || bale[0].ServerID != &serverID {
		t.Fatalf("Bale immediate row=%+v", bale)
	}

	rubika := buildImmediateRubikaStatusResults(21, 22, []repository.SentRubikaSendResultUpdate{{
		TrackingID: "rubika-1", Status: models.RubikaSendStatusUnsuccessful, ErrorCode: &errorCode, Description: &description,
	}})
	if len(rubika) != 1 || *rubika[0].TotalUndeliveredParts != 1 ||
		rubika[0].ProviderStatusCode == nil || *rubika[0].ProviderStatusCode != 701 {
		t.Fatalf("Rubika immediate row=%+v", rubika)
	}

	splus := buildImmediateSplusStatusResults(31, 32, []repository.SentSplusSendResultUpdate{{
		TrackingID: "splus-1", Status: models.SplusSendStatusUnsuccessful, ErrorCode: &errorCode, Description: &description,
	}})
	if len(splus) != 1 || *splus[0].TotalUndeliveredParts != 1 ||
		splus[0].ProviderStatusCode == nil || *splus[0].ProviderStatusCode != 701 {
		t.Fatalf("Splus immediate row=%+v", splus)
	}
}

func TestMissingStatusResponseIDsReturnsStableUniqueShortfall(t *testing.T) {
	missing := missingStatusResponseIDs([]string{"b", "a", "b", "", "c"}, []string{"a", "unexpected"})
	if !reflect.DeepEqual(missing, []string{"b", "c"}) {
		t.Fatalf("missing IDs=%v, want [b c]", missing)
	}
}

func TestMarkStatusJobFailureDoesNotMutateJobWhenUpdateFails(t *testing.T) {
	persistErr := errors.New("database unavailable")
	repo := &statusJobRepositoryProbe{updateFn: func(context.Context, *models.CampaignStatusJob) error {
		return persistErr
	}}
	job := &models.CampaignStatusJob{ID: 10, TrackingIDs: []string{"tracking-1"}}

	err := markStatusJobFailure(context.Background(), repo, job, errors.New("provider unavailable"))
	if !errors.Is(err, persistErr) {
		t.Fatalf("error=%v, want persistence failure", err)
	}
	if job.RetryCount != 0 || job.Error != nil || job.ExecutedAt != nil {
		t.Fatalf("job mutated after failed update: retry=%d error=%v executed=%v", job.RetryCount, job.Error, job.ExecutedAt)
	}
}

func TestOrderedCampaignBatchPipelineStopsAdmissionAfterProcessFailure(t *testing.T) {
	firstRelease := make(chan struct{})
	started := make(chan int, 4)
	done := make(chan error, 1)
	processErr := errors.New("result persistence failed")
	processed := make([]int, 0, 2)

	go func() {
		done <- runOrderedCampaignBatchPipeline(
			context.Background(),
			2,
			4,
			0,
			func(sequence int) (int, error) { return sequence, nil },
			func(batch int) (int, error) {
				started <- batch
				if batch == 0 {
					<-firstRelease
				}
				return batch, nil
			},
			func(sequence int, _ int, _ int, _ error) error {
				processed = append(processed, sequence)
				if sequence == 0 {
					return processErr
				}
				return nil
			},
		)
	}()

	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("initial admission window did not start")
		}
	}
	select {
	case sequence := <-started:
		close(firstRelease)
		t.Fatalf("batch %d admitted before the first result was processed", sequence)
	case <-time.After(25 * time.Millisecond):
	}
	close(firstRelease)

	if err := <-done; !errors.Is(err, processErr) {
		t.Fatalf("pipeline error=%v, want process failure", err)
	}
	select {
	case sequence := <-started:
		t.Fatalf("batch %d admitted after process failure", sequence)
	default:
	}
	if !reflect.DeepEqual(processed, []int{0, 1}) {
		t.Fatalf("processed batches=%v, want admitted batches drained in order", processed)
	}
}

func TestMatchCampaignResponsesNeverUsesMixedPositionalFallback(t *testing.T) {
	type response struct{ key string }
	requests := []string{"a", "b"}
	requestKey := func(value string) string { return value }
	responseKey := func(value response) string { return value.key }

	mixed := matchCampaignResponses(requests, []response{{key: "b"}, {}}, requestKey, responseKey)
	if mixed[0] != nil || mixed[1] == nil || mixed[1].key != "b" {
		t.Fatalf("mixed matches=%v", mixed)
	}

	positional := matchCampaignResponses(requests, []response{{key: ""}, {key: ""}}, requestKey, responseKey)
	if positional[0] == nil || positional[1] == nil {
		t.Fatalf("complete unkeyed responses did not use positional fallback: %v", positional)
	}

	partial := matchCampaignResponses(requests, []response{{key: ""}}, requestKey, responseKey)
	if partial[0] != nil || partial[1] != nil {
		t.Fatalf("partial unkeyed responses were misattributed: %v", partial)
	}
}

type publicationCampaignRepositoryProbe struct {
	repository.ProcessedCampaignRepository
}

func (publicationCampaignRepositoryProbe) ByID(context.Context, uint) (*models.ProcessedCampaign, error) {
	return &models.ProcessedCampaign{ID: 77, CampaignID: 99, IsCurrent: true}, nil
}

type publicationBotClientProbe struct {
	BotClient
	calls int
	fail  bool
}

func (s *publicationBotClientProbe) PushCampaignStatistics(context.Context, uint, map[string]any) error {
	s.calls++
	if s.fail {
		return errors.New("publication unavailable")
	}
	return nil
}

func TestPublishStatusJobRetriesFailedPublicationWithEmptyCursor(t *testing.T) {
	updates := 0
	jobs := &statusJobRepositoryProbe{updateFn: func(ctx context.Context, _ *models.CampaignStatusJob) error {
		updates++
		return ctx.Err()
	}}
	bot := &publicationBotClientProbe{fail: true}
	job := &models.CampaignStatusJob{ID: 10, ProcessedCampaignID: 77}
	update := func(context.Context, uint) (map[string]any, error) {
		return map[string]any{"aggregatedTotalSent": int64(1)}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := publishStatusJob(ctx, jobs, publicationCampaignRepositoryProbe{}, bot, job, update); err == nil {
		t.Fatal("expected publication failure")
	}
	if job.RetryCount != 1 || job.ExecutedAt != nil {
		t.Fatalf("failed publication: retry=%d executed=%v", job.RetryCount, job.ExecutedAt)
	}

	bot.fail = false
	if err := publishStatusJob(context.Background(), jobs, publicationCampaignRepositoryProbe{}, bot, job, update); err != nil {
		t.Fatal(err)
	}
	if bot.calls != 2 || updates != 2 || job.ExecutedAt == nil || job.Error != nil {
		t.Fatalf("publication retry: calls=%d updates=%d executed=%v error=%v", bot.calls, updates, job.ExecutedAt, job.Error)
	}
}

func TestShouldPublishPreparedStatisticsRequiresFinalZeroDelivery(t *testing.T) {
	stats := map[string]any{"aggregatedTotalSent": int64(0), "aggregatedTotalUnKnownParts": int64(0)}
	for _, final := range []bool{false, true} {
		repo := &deliveryStatusFinalRepositoryStub{final: final}
		publish, err := shouldPublishPreparedCampaignStatistics(context.Background(), repo, 77, stats, 3)
		if err != nil || publish != final {
			t.Fatalf("final=%t publish=%t err=%v", final, publish, err)
		}
	}
	stats["aggregatedTotalUnKnownParts"] = int64(1)
	publish, err := shouldPublishPreparedCampaignStatistics(context.Background(), &deliveryStatusFinalRepositoryStub{final: true}, 77, stats, 3)
	if err != nil || publish {
		t.Fatalf("unknown delivery parts must not publish final zero: publish=%t err=%v", publish, err)
	}
}
