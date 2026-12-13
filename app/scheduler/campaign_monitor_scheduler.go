package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amirphl/Yamata-no-Orochi/config"
	"github.com/amirphl/Yamata-no-Orochi/models"
	"github.com/amirphl/Yamata-no-Orochi/repository"
)

const (
	defaultCampaignMonitorLookbackDays = 5
	defaultCampaignMonitorMaxAttempts  = 3
	defaultCampaignMonitorJobTimeout   = 15 * time.Minute
)

// CampaignMonitorConfig controls both daily monitors. Schedule is a 24-hour
// clock time in Asia/Tehran; LookbackDays is shared by their date selection.
type CampaignMonitorConfig struct {
	Schedule            string
	LookbackDays        int
	DeliveryThreshold   float64
	NotificationRetries int
	RetryDelay          time.Duration
	JobTimeout          time.Duration
}

type CampaignDeliveryRateScheduler struct{ *campaignMonitorScheduler }
type CampaignClickIntegrityScheduler struct{ *campaignMonitorScheduler }

type campaignMonitorScheduler struct {
	monitorType string
	repo        repository.CampaignMonitorRepository
	notifier    NotificationSender
	adminCfg    config.AdminConfig
	logger      *log.Logger
	cfg         CampaignMonitorConfig
	location    *time.Location
	now         func() time.Time
	retryDelay  func(int) time.Duration
}

func NewCampaignDeliveryRateScheduler(repo repository.CampaignMonitorRepository, notifier NotificationSender, adminCfg config.AdminConfig, logger *log.Logger, cfg CampaignMonitorConfig) *CampaignDeliveryRateScheduler {
	return &CampaignDeliveryRateScheduler{campaignMonitorScheduler: newCampaignMonitorScheduler(models.CampaignMonitorDeliveryRate, repo, notifier, adminCfg, logger, cfg)}
}

func NewCampaignClickIntegrityScheduler(repo repository.CampaignMonitorRepository, notifier NotificationSender, adminCfg config.AdminConfig, logger *log.Logger, cfg CampaignMonitorConfig) *CampaignClickIntegrityScheduler {
	return &CampaignClickIntegrityScheduler{campaignMonitorScheduler: newCampaignMonitorScheduler(models.CampaignMonitorClickIntegrity, repo, notifier, adminCfg, logger, cfg)}
}

func newCampaignMonitorScheduler(monitorType string, repo repository.CampaignMonitorRepository, notifier NotificationSender, adminCfg config.AdminConfig, logger *log.Logger, cfg CampaignMonitorConfig) *campaignMonitorScheduler {
	if logger == nil {
		logger = log.Default()
	}
	if cfg.LookbackDays <= 0 {
		cfg.LookbackDays = defaultCampaignMonitorLookbackDays
	}
	if cfg.NotificationRetries <= 0 {
		cfg.NotificationRetries = defaultCampaignMonitorMaxAttempts
	}
	if cfg.JobTimeout <= 0 {
		cfg.JobTimeout = defaultCampaignMonitorJobTimeout
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = time.Second
	}
	location, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		location = time.FixedZone("IRST", 3*60*60+30*60)
	}
	return &campaignMonitorScheduler{
		monitorType: monitorType, repo: repo, notifier: notifier, adminCfg: adminCfg,
		logger: logger, cfg: cfg, location: location, now: time.Now,
		retryDelay: func(int) time.Duration { return cfg.RetryDelay },
	}
}

func (s *campaignMonitorScheduler) Start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			next := nextCampaignMonitorRun(s.now(), s.location, s.cfg.Schedule)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return
			case <-timer.C:
				s.runOnce(ctx)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func nextCampaignMonitorRun(now time.Time, location *time.Location, schedule string) time.Time {
	hour, minute, err := parseCampaignMonitorSchedule(schedule)
	if err != nil {
		hour, minute = 14, 0
		if location == nil {
			location = time.Local
		}
	}
	localNow := now.In(location)
	next := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), hour, minute, 0, 0, location)
	if !next.After(localNow) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func parseCampaignMonitorSchedule(value string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("schedule must use HH:MM")
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, err
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, fmt.Errorf("schedule is outside the 24-hour clock")
	}
	return hour, minute, nil
}

func campaignMonitorWindow(now time.Time, location *time.Location, lookbackDays int) (time.Time, time.Time) {
	localNow := now.In(location)
	start := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location).AddDate(0, 0, -lookbackDays)
	return start.UTC(), start.AddDate(0, 0, 1).UTC()
}

func (s *campaignMonitorScheduler) runOnce(parent context.Context) {
	if s.repo == nil || parent.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, s.cfg.JobTimeout)
	defer cancel()
	now := s.now().UTC()
	from, to := campaignMonitorWindow(now, s.location, s.cfg.LookbackDays)
	staleBefore := now.Add(-s.cfg.JobTimeout)

	ambiguous, err := s.repo.ListAmbiguousNotifications(ctx, s.monitorType, staleBefore)
	if err != nil {
		s.logger.Printf("%s monitor: cannot list ambiguous notifications: %v", s.monitorType, err)
	}
	for _, row := range ambiguous {
		s.logger.Printf("%s monitor: evaluation_id=%d campaign_id=%d notification outcome unknown; manual reconciliation required", s.monitorType, row.ID, row.CampaignID)
	}
	s.retryPendingNotifications(ctx)
	candidates, err := s.repo.ListNewCandidates(ctx, s.monitorType, from, to, staleBefore)
	if err != nil {
		s.logger.Printf("%s monitor: list candidates failed window=%s..%s; manual follow-up required: %v", s.monitorType, from, to, err)
		return
	}
	warnings := make([]*models.CampaignMonitorEvaluation, 0)
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		evaluation, discrepancies, deferEvaluation, err := s.evaluate(ctx, candidate, now)
		if err != nil {
			s.logger.Printf("%s monitor: campaign_id=%d processed_campaign_id=%d evaluation failed; manual follow-up required: %v", s.monitorType, candidate.CampaignID, candidate.ProcessedCampaignID, err)
			continue
		}
		if deferEvaluation {
			s.logger.Printf("%s monitor: campaign_id=%d processed_campaign_id=%d deferred: provider status unknown; window=%s..%s; manual follow-up required", s.monitorType, candidate.CampaignID, candidate.ProcessedCampaignID, from, to)
			continue
		}
		claimed, err := s.repo.ClaimEvaluation(ctx, evaluation, discrepancies, staleBefore)
		if err != nil {
			s.logger.Printf("%s monitor: campaign_id=%d claim failed: %v", s.monitorType, candidate.CampaignID, err)
			continue
		}
		if !claimed {
			continue
		}
		if evaluation.NotificationRequired {
			started, err := s.repo.BeginNotification(ctx, evaluation.ID)
			if err != nil {
				s.logger.Printf("%s monitor: evaluation_id=%d notification claim failed: %v", s.monitorType, evaluation.ID, err)
				continue
			}
			if !started {
				continue
			}
			evaluation.NotificationAttempts++
			warnings = append(warnings, evaluation)
			s.logger.Printf("%s monitor: campaign_id=%d processed_campaign_id=%d warning details=%s discrepancies=%d", s.monitorType, candidate.CampaignID, candidate.ProcessedCampaignID, evaluation.Details, evaluation.DiscrepancyCount)
		} else if err := s.repo.CompleteEvaluation(ctx, evaluation.ID, 0, nil); err != nil {
			s.logger.Printf("%s monitor: campaign_id=%d completion failed: %v", s.monitorType, candidate.CampaignID, err)
		}
	}
	if len(warnings) > 0 {
		s.sendNotificationBatch(ctx, warnings)
	}
}

type providerCampaignStatistics struct {
	Sent           *int64 `json:"aggregatedTotalSent"`
	Parts          *int64 `json:"aggregatedTotalParts"`
	DeliveredParts *int64 `json:"aggregatedTotalDeliveredParts"`
	UnknownParts   *int64 `json:"aggregatedTotalUnKnownParts"`
}

func (s *campaignMonitorScheduler) evaluate(ctx context.Context, candidate *models.CampaignMonitorCandidate, now time.Time) (*models.CampaignMonitorEvaluation, []*models.CampaignClickIntegrityDiscrepancy, bool, error) {
	if candidate == nil {
		return nil, nil, false, fmt.Errorf("candidate is nil")
	}
	evaluation := &models.CampaignMonitorEvaluation{
		MonitorType: s.monitorType, ProcessedCampaignID: candidate.ProcessedCampaignID,
		CampaignID: candidate.CampaignID, Platform: candidate.Platform,
		Status: models.CampaignMonitorEvaluationPending, TotalClicks: candidate.TotalClicks,
		Details: json.RawMessage(`{}`), EvaluatedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	var stats providerCampaignStatistics
	statsErr := json.Unmarshal(candidate.Statistics, &stats)
	if s.monitorType == models.CampaignMonitorDeliveryRate {
		if statsErr != nil {
			return nil, nil, false, fmt.Errorf("decode provider statistics: %w", statsErr)
		}
		if stats.Sent == nil || stats.Parts == nil || stats.DeliveredParts == nil {
			return nil, nil, false, fmt.Errorf("provider statistics are incomplete")
		}
	}
	if stats.Sent != nil {
		evaluation.TotalSent = *stats.Sent
	}
	if stats.Parts != nil {
		evaluation.TotalParts = *stats.Parts
	}
	if stats.DeliveredParts != nil {
		evaluation.TotalDeliveredParts = *stats.DeliveredParts
	}
	if s.monitorType == models.CampaignMonitorDeliveryRate && (evaluation.TotalSent < 0 || evaluation.TotalParts < 0 || evaluation.TotalDeliveredParts < 0 || evaluation.TotalDeliveredParts > evaluation.TotalParts) {
		return nil, nil, false, fmt.Errorf("provider statistics are inconsistent: sent=%d parts=%d delivered=%d", evaluation.TotalSent, evaluation.TotalParts, evaluation.TotalDeliveredParts)
	}

	from, to := campaignMonitorWindow(now, s.location, s.cfg.LookbackDays)
	if s.monitorType == models.CampaignMonitorDeliveryRate {
		if stats.UnknownParts != nil && *stats.UnknownParts > 0 {
			return nil, nil, true, nil
		}
		if candidate.AudienceCount <= 0 || evaluation.TotalSent > candidate.AudienceCount {
			return nil, nil, false, fmt.Errorf("invalid audience count=%d or delivered count=%d", candidate.AudienceCount, evaluation.TotalSent)
		}
		{
			rate := float64(evaluation.TotalSent) / float64(candidate.AudienceCount)
			evaluation.DeliveryRate = &rate
			evaluation.NotificationRequired = rate < s.cfg.DeliveryThreshold
		}
		evaluation.Details = mustCampaignMonitorJSON(map[string]any{
			"total_sent": evaluation.TotalSent, "audience_count": candidate.AudienceCount, "total_parts": evaluation.TotalParts,
			"total_delivered_parts": evaluation.TotalDeliveredParts, "delivery_rate": evaluation.DeliveryRate,
			"threshold": s.cfg.DeliveryThreshold, "window_start": from,
			"window_end": to,
		})
		return evaluation, nil, false, nil
	}

	discrepancies, err := s.repo.ClickDiscrepancies(ctx, candidate.ProcessedCampaignID)
	if err != nil {
		return nil, nil, false, err
	}
	evaluation.DiscrepancyCount = int64(len(discrepancies))
	evaluation.NotificationRequired = len(discrepancies) > 0
	evaluation.Details = mustCampaignMonitorJSON(map[string]any{
		"total_clicks": candidate.TotalClicks, "discrepancy_count": len(discrepancies),
		"total_sent": evaluation.TotalSent, "total_parts": evaluation.TotalParts,
		"total_delivered_parts": evaluation.TotalDeliveredParts,
		"window_start":          from, "window_end": to,
	})
	return evaluation, discrepancies, false, nil
}

func mustCampaignMonitorJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return data
}

func (s *campaignMonitorScheduler) retryPendingNotifications(ctx context.Context) {
	rows, err := s.repo.PendingNotifications(ctx, s.monitorType, s.cfg.NotificationRetries, s.now().UTC().Add(-s.cfg.JobTimeout))
	if err != nil {
		s.logger.Printf("%s monitor: list notification retries failed: %v", s.monitorType, err)
		return
	}
	byAttempt := make(map[int][]*models.CampaignMonitorEvaluation)
	for _, row := range rows {
		byAttempt[row.NotificationAttempts] = append(byAttempt[row.NotificationAttempts], row)
	}
	attempts := make([]int, 0, len(byAttempt))
	for attempt := range byAttempt {
		attempts = append(attempts, attempt)
	}
	sort.Ints(attempts)
	for _, attempt := range attempts {
		s.sendNotificationBatch(ctx, byAttempt[attempt])
	}
}

func (s *campaignMonitorScheduler) sendNotificationBatch(ctx context.Context, rows []*models.CampaignMonitorEvaluation) {
	if len(rows) == 0 {
		return
	}
	message := s.warningMessage(rows)
	var notifyErr error
	preflightFailure := false
	if s.notifier == nil {
		preflightFailure = true
		notifyErr = fmt.Errorf("notification service is not configured")
	} else if len(s.adminCfg.ActiveMobiles()) == 0 {
		preflightFailure = true
		notifyErr = fmt.Errorf("no active administrator mobiles are configured")
	} else {
		notifyErr = s.notifier.SendSMSBulk(ctx, s.adminCfg.ActiveMobiles(), message, nil)
	}

	for _, row := range rows {
		attempts := row.NotificationAttempts
		if notifyErr == nil {
			now := s.now().UTC()
			if err := s.repo.CompleteEvaluation(ctx, row.ID, attempts, &now); err != nil {
				s.logger.Printf("%s monitor: evaluation_id=%d notification completion failed: %v", s.monitorType, row.ID, err)
			}
			continue
		}
		if !preflightFailure {
			s.logger.Printf("%s monitor: evaluation_id=%d notification outcome ambiguous; manual reconciliation required: %v", s.monitorType, row.ID, notifyErr)
			if err := s.repo.MarkAmbiguousNotification(ctx, row.ID, notifyErr.Error()); err != nil {
				s.logger.Printf("%s monitor: evaluation_id=%d cannot persist notification error: %v", s.monitorType, row.ID, err)
			}
			continue
		}
		if err := s.repo.FailNotification(ctx, row.ID, attempts, notifyErr.Error()); err != nil {
			s.logger.Printf("%s monitor: evaluation_id=%d notification failure persistence failed: %v", s.monitorType, row.ID, err)
		}
	}
	if notifyErr != nil {
		s.logger.Printf("%s monitor: batched warning failed evaluations=%d: %v", s.monitorType, len(rows), notifyErr)
	}
}

func (s *campaignMonitorScheduler) warningMessage(rows []*models.CampaignMonitorEvaluation) string {
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		if i == 20 {
			ids = append(ids, "...")
			break
		}
		ids = append(ids, strconv.FormatUint(uint64(row.CampaignID), 10))
	}
	if s.monitorType == models.CampaignMonitorDeliveryRate {
		return fmt.Sprintf("WARNING: %d campaigns are below %.0f%% delivery. Campaign IDs: %s. See monitoring records.", len(rows), s.cfg.DeliveryThreshold*100, strings.Join(ids, ","))
	}
	return fmt.Sprintf("WARNING: %d campaigns have untraceable clicks. Campaign IDs: %s. See monitoring records.", len(rows), strings.Join(ids, ","))
}
