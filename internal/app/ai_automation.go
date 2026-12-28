package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"changeme/internal/errno"
	"changeme/internal/model"
)

const (
	aiAutomationPreferenceKey   = "qterm.aiAutomation.v1"
	aiAutomationDocumentVersion = 1
	aiAutomationIDPrefixTimer   = "aitimer-"
	aiAutomationIDPrefixWatch   = "aiwatch-"
	aiAutomationIDRandomBytes   = 8

	aiAutomationWatchTailBytes = 8 << 10
)

type aiAutomationDocument struct {
	Version int             `json:"version"`
	Timers  []model.AITimer `json:"timers,omitempty"`
}

type aiAutomationState struct {
	mu         sync.Mutex
	loaded     bool
	timers     []model.AITimer
	watches    []model.AITerminalWatch
	watchRegex map[string]*regexp.Regexp
	watchTails map[string]string
	watchHits  []model.AITerminalWatchHit

	watchCursors map[string]int
}

func newAIAutomationID(prefix string) string {
	buf := make([]byte, aiAutomationIDRandomBytes)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return prefix + hex.EncodeToString(buf)
}

func cloneAITimers(timers []model.AITimer) []model.AITimer {
	if len(timers) == 0 {
		return nil
	}
	out := make([]model.AITimer, len(timers))
	copy(out, timers)
	return out
}

func cloneAITerminalWatches(watches []model.AITerminalWatch) []model.AITerminalWatch {
	if len(watches) == 0 {
		return nil
	}
	out := make([]model.AITerminalWatch, len(watches))
	copy(out, watches)
	return out
}

func cloneAITerminalWatchHits(hits []model.AITerminalWatchHit) []model.AITerminalWatchHit {
	if len(hits) == 0 {
		return nil
	}
	out := make([]model.AITerminalWatchHit, len(hits))
	copy(out, hits)
	return out
}

func aiAutomationValidationError(err error) error {
	var validation *model.ValidationError
	if errors.As(err, &validation) {
		return errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", validation.Field+": "+validation.Reason)
	}
	return publicError(err)
}

func normalizeStoredAITimer(timer model.AITimer) (model.AITimer, bool) {
	if strings.TrimSpace(timer.ID) == "" || len(timer.ID) > 80 || timer.FireAt.IsZero() {
		return model.AITimer{}, false
	}
	normalized, err := model.NormalizeAITimerInput(model.AITimerInput{AfterSeconds: 1, Message: timer.Message, Repeat: timer.Repeat})
	if err != nil {
		return model.AITimer{}, false
	}
	timer.Message = normalized.Message
	timer.Repeat = normalized.Repeat
	if timer.Repeat == "" {
		timer.TimeOfDay = ""
	} else if _, err := time.Parse("15:04", timer.TimeOfDay); err != nil {
		timer.TimeOfDay = timer.FireAt.Format("15:04")
	}
	return timer, true
}

func nextAITimerFireAt(timer model.AITimer, now time.Time) time.Time {
	parsed, err := time.ParseInLocation("15:04", timer.TimeOfDay, time.Local)
	if err != nil {
		return now.Add(24 * time.Hour)
	}
	base := now.In(time.Local)
	candidate := time.Date(base.Year(), base.Month(), base.Day(), parsed.Hour(), parsed.Minute(), 0, 0, time.Local)
	for !candidate.After(now) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	if timer.Repeat == model.AITimerRepeatWeekdays {
		for candidate.Weekday() == time.Saturday || candidate.Weekday() == time.Sunday {
			candidate = candidate.AddDate(0, 0, 1)
		}
	}
	return candidate
}

func (s *Service) loadAIAutomationLocked(ctx context.Context) error {
	state := &s.aiAutomation
	if state.loaded {
		return nil
	}
	if s.preferences == nil {
		return errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	state.timers = nil
	if state.watchRegex == nil {
		state.watchRegex = make(map[string]*regexp.Regexp)
	}
	if state.watchTails == nil {
		state.watchTails = make(map[string]string)
	}
	if state.watchCursors == nil {
		state.watchCursors = make(map[string]int)
	}
	raw, ok, err := s.preferences.Get(ctx, aiAutomationPreferenceKey)
	if err != nil {
		return errno.Wrap(errno.CodeStoreFailed, "ai.automation.load_failed", err)
	}
	if ok && strings.TrimSpace(raw) != "" {
		var document aiAutomationDocument
		if err := json.Unmarshal([]byte(raw), &document); err != nil {
			slog.Warn("ai automation document is corrupt; ignoring it", "error", err)
		} else if document.Version != aiAutomationDocumentVersion {
			slog.Warn("ai automation document has an unknown version; ignoring it", "version", document.Version)
		} else {
			for _, timer := range document.Timers {
				if len(state.timers) >= model.MaxAITimers {
					break
				}
				if normalized, valid := normalizeStoredAITimer(timer); valid {
					state.timers = append(state.timers, normalized)
				}
			}
		}
	}
	state.loaded = true
	return nil
}

func (s *Service) saveAIAutomationLocked(ctx context.Context, timers []model.AITimer) error {
	if s.preferences == nil {
		return errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	raw, err := json.Marshal(aiAutomationDocument{Version: aiAutomationDocumentVersion, Timers: timers})
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "ai.automation.save_failed", "")
	}
	if err := s.preferences.Set(ctx, aiAutomationPreferenceKey, string(raw)); err != nil {
		return errno.Wrap(errno.CodeStoreFailed, "ai.automation.save_failed", err)
	}
	return nil
}

func (s *Service) createAITimer(ctx context.Context, input model.AITimerInput) (model.AITimer, error) {
	if s == nil {
		return model.AITimer{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	normalized, err := model.NormalizeAITimerInput(input)
	if err != nil {
		return model.AITimer{}, aiAutomationValidationError(err)
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return model.AITimer{}, err
	}
	if len(state.timers) >= model.MaxAITimers {
		return model.AITimer{}, errno.New(errno.CodeInvalidArg, "ai.timer.too_many", "")
	}
	id := newAIAutomationID(aiAutomationIDPrefixTimer)
	if id == "" {
		return model.AITimer{}, errno.New(errno.CodeStoreFailed, "ai.automation.save_failed", "")
	}
	timer := model.AITimer{
		ID:      id,
		Message: normalized.Message,
		FireAt:  time.Now().Add(time.Duration(normalized.AfterSeconds) * time.Second),
		Repeat:  normalized.Repeat,
	}
	if timer.Repeat != "" {
		timer.TimeOfDay = timer.FireAt.Format("15:04")
	}
	next := append(cloneAITimers(state.timers), timer)
	if err := s.saveAIAutomationLocked(ctx, next); err != nil {
		return model.AITimer{}, err
	}
	state.timers = next
	return timer, nil
}

func (s *Service) listAITimers(ctx context.Context) ([]model.AITimer, error) {
	if s == nil {
		return nil, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return nil, err
	}
	out := cloneAITimers(state.timers)
	sort.SliceStable(out, func(i, j int) bool { return out[i].FireAt.Before(out[j].FireAt) })
	if out == nil {
		out = []model.AITimer{}
	}
	return out, nil
}

func (s *Service) cancelAITimer(ctx context.Context, id string) error {
	if s == nil {
		return errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "id: 不能为空")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return err
	}
	kept := make([]model.AITimer, 0, len(state.timers))
	found := false
	for _, timer := range state.timers {
		if timer.ID == id {
			found = true
			continue
		}
		kept = append(kept, timer)
	}
	if !found {
		return errno.New(errno.CodeNotFound, "ai.timer.not_found", "")
	}
	if err := s.saveAIAutomationLocked(ctx, kept); err != nil {
		return err
	}
	state.timers = kept
	return nil
}

func (s *Service) createAITerminalWatch(ctx context.Context, input model.AITerminalWatchInput) (model.AITerminalWatch, error) {
	if s == nil {
		return model.AITerminalWatch{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	normalized, err := model.NormalizeAITerminalWatchInput(input)
	if err != nil {
		return model.AITerminalWatch{}, aiAutomationValidationError(err)
	}
	compiled, err := regexp.Compile(normalized.Pattern)
	if err != nil {
		return model.AITerminalWatch{}, errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "pattern: 不是合法的正则表达式")
	}

	hostID, hostName, hostAddress := s.aiTerminalWatchHost(ctx, normalized.SessionID)
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.watchRegex == nil {
		state.watchRegex = make(map[string]*regexp.Regexp)
	}
	if state.watchTails == nil {
		state.watchTails = make(map[string]string)
	}
	if len(state.watches) >= model.MaxAITerminalWatches {
		return model.AITerminalWatch{}, errno.New(errno.CodeInvalidArg, "ai.watch.too_many", "")
	}
	id := newAIAutomationID(aiAutomationIDPrefixWatch)
	if id == "" {
		return model.AITerminalWatch{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	watch := model.AITerminalWatch{
		ID:          id,
		SessionID:   normalized.SessionID,
		Pattern:     normalized.Pattern,
		Label:       normalized.Label,
		CreatedAt:   time.Now(),
		HostID:      hostID,
		HostName:    hostName,
		HostAddress: hostAddress,
		Continuous:  normalized.Continuous,
	}

	state.watches = append(state.watches, watch)
	state.watchRegex[id] = compiled
	delete(state.watchTails, normalized.SessionID)

	for _, existing := range state.watches {
		if existing.SessionID == normalized.SessionID {
			delete(state.watchCursors, existing.ID)
		}
	}
	return watch, nil
}

func (s *Service) aiTerminalWatchHost(ctx context.Context, sessionID string) (hostID, hostName, hostAddress string) {
	if s.sessions == nil {
		return "", "", ""
	}
	session, err := s.sessions.GetSession(ctx, sessionID)
	if err != nil || strings.TrimSpace(session.HostID) == "" {
		return "", "", ""
	}
	hostID = strings.TrimSpace(session.HostID)
	if s.hosts == nil {
		return hostID, "", ""
	}
	records, err := s.hosts.ListHosts()
	if err != nil {
		return hostID, "", ""
	}
	name, address := aiTerminalWatchHostIdentity(hostID, records)
	return hostID, name, address
}

func aiTerminalWatchHostIdentity(hostID string, records []model.Host) (hostName, hostAddress string) {
	for _, host := range records {
		if host.ID != hostID {
			continue
		}
		return strings.TrimSpace(host.Name), strings.TrimSpace(host.Address)
	}
	return "", ""
}

func (s *Service) listAITerminalWatches() []model.AITerminalWatch {
	if s == nil {
		return nil
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	return cloneAITerminalWatches(state.watches)
}

func (s *Service) cancelAITerminalWatch(id string) error {
	if s == nil {
		return errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "id: 不能为空")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	kept := make([]model.AITerminalWatch, 0, len(state.watches))
	found := false
	var removed model.AITerminalWatch
	for _, watch := range state.watches {
		if watch.ID == id {
			found = true
			removed = watch
			continue
		}
		kept = append(kept, watch)
	}
	if !found {
		return errno.New(errno.CodeNotFound, "ai.watch.not_found", "")
	}
	state.watches = kept
	delete(state.watchRegex, id)
	delete(state.watchCursors, id)
	stillTracked := false
	for _, watch := range kept {
		if watch.SessionID == removed.SessionID {
			stillTracked = true
			break
		}
	}
	if !stillTracked {
		delete(state.watchTails, removed.SessionID)
	}
	return nil
}

func (s *Service) observeTerminalOutput(sessionID string, data []byte) {
	if s == nil || sessionID == "" || len(data) == 0 {
		return
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.watches) == 0 {
		return
	}
	tracked := false
	for _, watch := range state.watches {
		if watch.SessionID == sessionID {
			tracked = true
			break
		}
	}
	if !tracked {
		return
	}
	if state.watchTails == nil {
		state.watchTails = make(map[string]string)
	}
	if state.watchCursors == nil {
		state.watchCursors = make(map[string]int)
	}
	combined := state.watchTails[sessionID] + string(data)
	dropped := 0
	tail := combined
	if len(tail) > aiAutomationWatchTailBytes {
		dropped = len(tail) - aiAutomationWatchTailBytes
		tail = tail[dropped:]
	}
	state.watchTails[sessionID] = tail
	matched := make(map[string]struct{})
	now := time.Now()
	for _, watch := range state.watches {
		if watch.SessionID != sessionID {
			continue
		}
		compiled := state.watchRegex[watch.ID]
		if compiled == nil {
			var err error
			compiled, err = regexp.Compile(watch.Pattern)
			if err != nil {
				continue
			}
			if state.watchRegex == nil {
				state.watchRegex = make(map[string]*regexp.Regexp)
			}
			state.watchRegex[watch.ID] = compiled
		}
		if watch.Continuous {
			cursor := state.watchCursors[watch.ID] - dropped
			if cursor < 0 {
				cursor = 0
			}
			if cursor > len(tail) {
				cursor = len(tail)
			}
			state.watchCursors[watch.ID] = cursor
			matches := compiled.FindAllStringIndex(tail[cursor:], -1)
			lastEnd := -1
			for _, match := range matches {

				if len(match) < 2 || match[1] <= match[0] {
					continue
				}
				lastEnd = match[1]
			}
			if lastEnd > 0 {
				state.watchCursors[watch.ID] = cursor + lastEnd
				state.watchHits = append(state.watchHits, model.AITerminalWatchHit{Watch: watch, At: now})
			}
			continue
		}
		if compiled.MatchString(tail) {
			matched[watch.ID] = struct{}{}
			state.watchHits = append(state.watchHits, model.AITerminalWatchHit{Watch: watch, At: now})
		}
	}
	if len(matched) == 0 {
		return
	}
	kept := make([]model.AITerminalWatch, 0, len(state.watches)-len(matched))
	stillTracked := false
	for _, watch := range state.watches {
		if _, ok := matched[watch.ID]; ok {
			delete(state.watchRegex, watch.ID)
			delete(state.watchCursors, watch.ID)
			continue
		}
		kept = append(kept, watch)
		if watch.SessionID == sessionID {
			stillTracked = true
		}
	}
	state.watches = kept
	if !stillTracked {
		delete(state.watchTails, sessionID)
		for _, watch := range state.watches {
			if watch.SessionID == sessionID {
				delete(state.watchCursors, watch.ID)
			}
		}
	}
}

func (s *Service) AIAutomationPoll() (model.AIAutomationDue, error) {
	due := model.AIAutomationDue{}
	if s == nil {
		return due, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	ctx := context.Background()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return due, err
	}
	now := time.Now()
	for _, timer := range state.timers {
		if !timer.FireAt.After(now) {
			due.Timers = append(due.Timers, timer)
		}
	}
	if len(due.Timers) > 0 {
		sort.SliceStable(due.Timers, func(i, j int) bool { return due.Timers[i].FireAt.Before(due.Timers[j].FireAt) })
	}
	due.Watches = cloneAITerminalWatchHits(state.watchHits)
	state.watchHits = nil
	return due, nil
}

func (s *Service) AIAutomationSnapshot() (model.AIAutomationSnapshot, error) {
	snapshot := model.AIAutomationSnapshot{Timers: []model.AITimer{}, Watches: []model.AITerminalWatch{}}
	if s == nil {
		return snapshot, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := s.loadAIAutomationLocked(context.Background()); err != nil {
		return snapshot, err
	}
	snapshot.Timers = cloneAITimers(state.timers)
	if snapshot.Timers == nil {
		snapshot.Timers = []model.AITimer{}
	}
	sort.SliceStable(snapshot.Timers, func(i, j int) bool {
		return snapshot.Timers[i].FireAt.Before(snapshot.Timers[j].FireAt)
	})
	snapshot.Watches = cloneAITerminalWatches(state.watches)
	if snapshot.Watches == nil {
		snapshot.Watches = []model.AITerminalWatch{}
	}
	sort.SliceStable(snapshot.Watches, func(i, j int) bool {
		return snapshot.Watches[i].CreatedAt.Before(snapshot.Watches[j].CreatedAt)
	})
	return snapshot, nil
}

func (s *Service) AICancelTimer(id string) error {
	return s.cancelAITimer(context.Background(), id)
}

func (s *Service) AICancelTerminalWatch(id string) error {
	return s.cancelAITerminalWatch(id)
}

func (s *Service) AICreateTimer(input model.AITimerInput) (model.AITimer, error) {
	if s == nil {
		return model.AITimer{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	return s.createAITimer(context.Background(), input)
}

func (s *Service) AIAutomationDismissTimer(id string) (model.AITimer, error) {
	if s == nil {
		return model.AITimer{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return model.AITimer{}, errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "id: 不能为空")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	ctx := context.Background()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return model.AITimer{}, err
	}
	next := cloneAITimers(state.timers)
	var updated model.AITimer
	for i := range next {
		if next[i].ID != id {
			continue
		}
		if next[i].Repeat == "" {
			next = append(next[:i], next[i+1:]...)
			updated = model.AITimer{}
		} else {
			next[i].FireAt = nextAITimerFireAt(next[i], time.Now())
			updated = next[i]
		}
		break
	}
	if err := s.saveAIAutomationLocked(ctx, next); err != nil {
		return model.AITimer{}, err
	}
	state.timers = next
	return updated, nil
}

func (s *Service) AIAutomationSnoozeTimer(id string, minutes int) (model.AITimer, error) {
	if s == nil {
		return model.AITimer{}, errno.New(errno.CodeStoreFailed, "ai.automation.unavailable", "")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return model.AITimer{}, errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "id: 不能为空")
	}
	if minutes < 1 || minutes > model.MaxAITimerSnoozeMinutes {
		return model.AITimer{}, errno.New(errno.CodeInvalidArg, "ai.automation.invalid_args", "minutes: 必须在 1 到 1440 之间")
	}
	state := &s.aiAutomation
	state.mu.Lock()
	defer state.mu.Unlock()
	ctx := context.Background()
	if err := s.loadAIAutomationLocked(ctx); err != nil {
		return model.AITimer{}, err
	}
	next := cloneAITimers(state.timers)
	var updated model.AITimer
	found := false
	for i := range next {
		if next[i].ID != id {
			continue
		}
		next[i].FireAt = time.Now().Add(time.Duration(minutes) * time.Minute)
		updated = next[i]
		found = true
		break
	}
	if !found {
		return model.AITimer{}, errno.New(errno.CodeInvalidArg, "ai.timer.not_found", "")
	}
	if err := s.saveAIAutomationLocked(ctx, next); err != nil {
		return model.AITimer{}, err
	}
	state.timers = next
	return updated, nil
}
