package app

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/divijg19/peony/internal/core"
	"github.com/divijg19/peony/internal/storage"
)

// Service coordinates Peony lifecycle operations for interactive surfaces.
type Service struct {
	store *storage.Store
}

// OpenDefault opens Peony's configured local store.
func OpenDefault() (*Service, func(), error) {
	store, closeFn, err := storage.OpenDefault()
	if err != nil {
		return nil, nil, err
	}
	return New(store), closeFn, nil
}

// New creates a Service bound to an existing store.
func New(store *storage.Store) *Service {
	return &Service{store: store}
}

// SetSettleDuration applies configuration to future captures and rests.
func (s *Service) SetSettleDuration(duration time.Duration) {
	s.store.SetSettleDuration(duration)
}

// NewForDB creates a Service from a database handle. It is mainly useful in tests.
func NewForDB(db *sql.DB) (*Service, error) {
	st, err := storage.New(db)
	if err != nil {
		return nil, err
	}
	return New(st), nil
}

// BloomThought is the TUI-friendly projection of a thought.
type BloomThought struct {
	Thought core.Thought
	Events  []core.Event
	Ready   bool
}

// BloomFilterKind identifies one of Bloom's focused queue filters.
type BloomFilterKind string

const (
	BloomFilterReady   BloomFilterKind = "ready"
	BloomFilterResting BloomFilterKind = "resting"
	BloomFilterAll     BloomFilterKind = "all"
)

// BloomCounts contains queue counts for Bloom filter tabs.
type BloomCounts struct {
	Ready   int
	Resting int
	All     int
}

// BloomSnapshot is the current browse state for Bloom's focused queue.
type BloomSnapshot struct {
	Thoughts    []BloomThought
	Counts      BloomCounts
	ReadyCount  int
	Filter      BloomFilterKind
	Query       string
	NextReadyAt time.Time
}

// Capture stores a new thought and records its initial event.
func (s *Service) Capture(content string) (int64, error) {
	if s == nil || s.store == nil {
		return -1, fmt.Errorf("capture: service is nil")
	}

	content = strings.TrimSpace(content)
	if content == "" {
		return -1, fmt.Errorf("capture: content is empty")
	}

	return s.store.CaptureThought(content)
}

// ThoughtsByState returns thoughts filtered by lifecycle state and query.
// An empty state means every state, including archived thoughts.
func (s *Service) ThoughtsByState(state core.State, query string) ([]BloomThought, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("thoughts by state: service is nil")
	}

	all, err := s.store.ListSnapshotThoughts(true)
	if err != nil {
		return nil, err
	}

	query = strings.ToLower(strings.TrimSpace(query))
	matchedEvents, err := s.searchEvents(query, true)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	thoughts := make([]BloomThought, 0, len(all))

	for _, thought := range all {
		if state != "" && thought.CurrentState != state {
			continue
		}
		if query != "" && !matchedEvents[thought.ID] && !matchesQuery(thought, query) {
			continue
		}
		thoughts = append(thoughts, BloomThought{Thought: thought, Ready: core.EligibleToSurface(thought, now)})
	}

	sort.SliceStable(thoughts, func(i, j int) bool {
		return bloomLess(thoughts[i], thoughts[j])
	})

	return thoughts, nil
}

// SnapshotBloom returns a filtered, searchable focused-queue projection for Bloom.
func (s *Service) SnapshotBloom(filter BloomFilterKind, query string) (BloomSnapshot, error) {
	if s == nil || s.store == nil {
		return BloomSnapshot{}, fmt.Errorf("snapshot: service is nil")
	}
	if filter == "" {
		filter = BloomFilterReady
	}

	all, err := s.store.ListSnapshotThoughts(false)
	if err != nil {
		return BloomSnapshot{}, err
	}

	query = strings.ToLower(strings.TrimSpace(query))
	matchedEvents, err := s.searchEvents(query, false)
	if err != nil {
		return BloomSnapshot{}, err
	}
	now := time.Now().UTC()
	thoughts := make([]BloomThought, 0, len(all))
	counts := BloomCounts{}
	readyCount := 0
	var nextReadyAt time.Time

	for _, thought := range all {
		item := BloomThought{Thought: thought, Ready: core.EligibleToSurface(thought, now)}
		if item.Ready {
			readyCount++
		}
		category := bloomCategory(item)
		if category == BloomFilterResting && thought.EligibilityAt.After(now) &&
			(nextReadyAt.IsZero() || thought.EligibilityAt.Before(nextReadyAt)) {
			nextReadyAt = thought.EligibilityAt
		}
		if query != "" && !matchedEvents[thought.ID] && !matchesQuery(thought, query) {
			continue
		}

		switch category {
		case BloomFilterReady:
			counts.Ready++
		case BloomFilterResting:
			counts.Resting++
		}
		counts.All++

		if filter == BloomFilterAll || filter == category {
			thoughts = append(thoughts, item)
		}
	}

	sort.SliceStable(thoughts, func(i, j int) bool {
		return bloomLess(thoughts[i], thoughts[j])
	})

	return BloomSnapshot{
		Thoughts:    thoughts,
		Counts:      counts,
		ReadyCount:  readyCount,
		Filter:      filter,
		Query:       query,
		NextReadyAt: nextReadyAt,
	}, nil
}

// Thought returns one thought with its event history.
func (s *Service) Thought(id int64) (BloomThought, error) {
	if s == nil || s.store == nil {
		return BloomThought{}, fmt.Errorf("thought: service is nil")
	}
	thought, events, err := s.store.GetThought(id)
	if err != nil {
		return BloomThought{}, err
	}
	return BloomThought{
		Thought: thought,
		Events:  events,
		Ready:   core.EligibleToSurface(thought, time.Now().UTC()),
	}, nil
}

// TendReady returns thoughts eligible for tending.
func (s *Service) TendReady(limit int) ([]core.Thought, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("tend ready: service is nil")
	}
	if limit <= 0 {
		limit = 10
	}
	return s.store.ListTendThoughtsByPagination(limit, 0)
}

// ThoughtEvents loads just the selected thought's history for Bloom's detail pane.
func (s *Service) ThoughtEvents(id int64) ([]core.Event, error) {
	return s.store.ThoughtEvents(id)
}

func (s *Service) searchEvents(query string, includeArchived bool) (map[int64]bool, error) {
	if query == "" {
		return nil, nil
	}
	return s.store.SearchEventThoughtIDs(query, includeArchived)
}

func matchesQuery(thought core.Thought, query string) bool {
	return strings.Contains(strings.ToLower(thought.Content), query) ||
		strings.Contains(strings.ToLower(string(thought.CurrentState)), query) ||
		strings.Contains(strconv.FormatInt(thought.ID, 10), query)
}

// Tend updates content, marks the thought as tended, and stores an optional note.
func (s *Service) Tend(expected core.Thought, content string, note *string) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("tend: service is nil")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("tend: content is empty")
	}
	if note != nil {
		trimmed := strings.TrimSpace(*note)
		if trimmed == "" {
			note = nil
		} else {
			note = &trimmed
		}
	}
	return s.store.TendThought(expected, content, note)
}

// Rest returns a tended thought to resting.
func (s *Service) Rest(id int64, note *string) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("rest: service is nil")
	}
	return s.store.TransitionPostTendResolutionStrict(id, core.StateResting, normalizeNote(note))
}

// Evolve marks a thought as evolved.
func (s *Service) Evolve(id int64) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("evolve: service is nil")
	}
	return s.store.Evolve(id)
}

// Archive marks a thought as archived.
func (s *Service) Archive(id int64) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("archive: service is nil")
	}
	return s.store.Archive(id)
}

// ReleasePermanent permanently deletes a thought and its history.
func (s *Service) ReleasePermanent(id int64) error {
	if s == nil || s.store == nil {
		return fmt.Errorf("release: service is nil")
	}
	return s.store.Release(id)
}

func normalizeNote(note *string) *string {
	if note == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*note)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func bloomCategory(item BloomThought) BloomFilterKind {
	switch {
	case item.Ready || item.Thought.CurrentState == core.StateTended:
		return BloomFilterReady
	case item.Thought.CurrentState == core.StateCaptured || item.Thought.CurrentState == core.StateResting:
		return BloomFilterResting
	default:
		return BloomFilterAll
	}
}

func bloomLess(left BloomThought, right BloomThought) bool {
	leftRank := bloomRank(left)
	rightRank := bloomRank(right)
	if leftRank != rightRank {
		return leftRank < rightRank
	}
	if left.Ready && right.Ready && !left.Thought.EligibilityAt.Equal(right.Thought.EligibilityAt) {
		return left.Thought.EligibilityAt.Before(right.Thought.EligibilityAt)
	}
	if !left.Thought.UpdatedAt.Equal(right.Thought.UpdatedAt) {
		return left.Thought.UpdatedAt.After(right.Thought.UpdatedAt)
	}
	return left.Thought.ID < right.Thought.ID
}

func bloomRank(item BloomThought) int {
	switch {
	case item.Ready:
		return 0
	case item.Thought.CurrentState == core.StateTended:
		return 1
	case item.Thought.CurrentState == core.StateCaptured || item.Thought.CurrentState == core.StateResting:
		return 2
	default:
		return 3
	}
}
