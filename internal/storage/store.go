package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/divijg19/peony/internal/config"
	"github.com/divijg19/peony/internal/core"
)

// Store provides SQLite-backed persistence for thoughts and events.
type Store struct {
	db             *sql.DB
	settleDuration atomic.Int64
}

const (
	appStateKeyLastTendReadyCount = "last_tend_ready_count"
	// timestampLayout is fixed-width so TEXT timestamps sort chronologically.
	timestampLayout = "2006-01-02T15:04:05.000000000Z"
)

// execer is the subset of *sql.DB and *sql.Tx used by store helpers.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func nowTimestamp() string {
	return formatTimestamp(time.Now().UTC())
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(timestampLayout)
}

func parseTimestamp(value string) (time.Time, error) {
	return time.Parse(timestampLayout, value)
}

// New returns a Store bound to an existing database handle.
func New(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("db is nil")
	}
	store := &Store{db: db}
	store.SetSettleDuration(config.DefaultSettleDuration)
	return store, nil
}

// SetSettleDuration sets the wait for future captures and rests.
func (s *Store) SetSettleDuration(duration time.Duration) {
	s.settleDuration.Store(int64(duration))
}

// CaptureThought inserts a thought and its initial event in one transaction.
func (s *Store) CaptureThought(content string) (int64, error) {
	if s == nil {
		return -1, fmt.Errorf("capture thought: store is nil")
	}
	if s.db == nil {
		return -1, fmt.Errorf("capture thought: db is nil")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return -1, fmt.Errorf("capture thought: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	id, err := insertThought(tx, content, time.Duration(s.settleDuration.Load()))
	if err != nil {
		return -1, err
	}

	next := core.StateCaptured
	if err := insertEvent(tx, id, "captured", nil, &next, nil); err != nil {
		return -1, err
	}

	if err := tx.Commit(); err != nil {
		return -1, fmt.Errorf("capture thought: commit: %w", err)
	}
	return id, nil
}

func insertThought(exec execer, content string, settleDuration time.Duration) (int64, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return -1, fmt.Errorf("insert thought: content is empty")
	}

	nowTime := time.Now().UTC()
	now := formatTimestamp(nowTime)
	eligibilityAt := formatTimestamp(nowTime.Add(settleDuration))
	state := core.StateCaptured
	sqlString := `INSERT INTO thoughts (content, current_state, tend_counter, created_at, updated_at, last_tended_at, eligibility_at, valence, energy)
	             VALUES (?, ?, 0, ?, ?, NULL, ?, NULL, NULL)`
	result, err := exec.Exec(sqlString, content, string(state), now, now, eligibilityAt)
	if err != nil {
		return -1, fmt.Errorf("insert thought: insert: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return -1, fmt.Errorf("insert thought: last insert id: %w", err)
	}
	return id, nil
}

func insertEvent(exec execer, thoughtID int64, kind string, previousState, nextState *core.State, note *string) error {
	if thoughtID <= 0 {
		return fmt.Errorf("insert event: invalid thought ID")
	}
	if kind == "" {
		return fmt.Errorf("insert event: kind is empty")
	}
	now := nowTimestamp()

	var previousStateValue any
	if previousState != nil {
		previousStateValue = string(*previousState)
	}

	var nextStateValue any
	if nextState != nil {
		nextStateValue = string(*nextState)
	}

	var noteValue any
	if note != nil && strings.TrimSpace(*note) != "" {
		noteValue = *note
	}

	sqlString := `INSERT INTO events (thought_id, kind, at, previous_state, next_state, note) VALUES (?, ?, ?, ?, ?, ?)`
	if _, err := exec.Exec(sqlString, thoughtID, kind, now, previousStateValue, nextStateValue, noteValue); err != nil {
		return fmt.Errorf("insert event: insert: %w", err)
	}
	return nil
}

const selectThought = `SELECT id, content, current_state, tend_counter, created_at, updated_at, last_tended_at, eligibility_at, valence, energy FROM thoughts`

func scanThought(row interface{ Scan(...any) error }) (core.Thought, error) {
	var thought core.Thought
	var createdAtStr, updatedAtStr string
	var lastTendedAtStr sql.NullString
	var valence sql.NullInt64
	var energy sql.NullInt64
	var eligibilityAtStr string

	err := row.Scan(&thought.ID, &thought.Content, &thought.CurrentState, &thought.TendCounter, &createdAtStr, &updatedAtStr, &lastTendedAtStr, &eligibilityAtStr, &valence, &energy)
	if err != nil {
		return core.Thought{}, err
	}

	thought.CreatedAt, err = parseTimestamp(createdAtStr)
	if err != nil {
		return core.Thought{}, fmt.Errorf("parse created_at: %w", err)
	}
	thought.UpdatedAt, err = parseTimestamp(updatedAtStr)
	if err != nil {
		return core.Thought{}, fmt.Errorf("parse updated_at: %w", err)
	}

	thought.EligibilityAt, err = parseTimestamp(eligibilityAtStr)
	if err != nil {
		return core.Thought{}, fmt.Errorf("parse eligibility_at: %w", err)
	}

	if lastTendedAtStr.Valid {
		var t time.Time
		t, err = parseTimestamp(lastTendedAtStr.String)
		if err != nil {
			return core.Thought{}, fmt.Errorf("parse last_tended_at: %w", err)
		}
		thought.LastTendedAt = &t
	}

	if valence.Valid {
		v := int(valence.Int64)
		thought.Valence = &v
	}

	if energy.Valid {
		e := int(energy.Int64)
		thought.Energy = &e
	}
	return thought, nil
}

// GetThought returns the thought snapshot and its ordered event history.
func (s *Store) GetThought(id int64) (core.Thought, []core.Event, error) {
	if s == nil || s.db == nil {
		return core.Thought{}, nil, fmt.Errorf("get thought: missing store")
	}
	if id <= 0 {
		return core.Thought{}, nil, fmt.Errorf("get thought: invalid thought ID")
	}
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return core.Thought{}, nil, fmt.Errorf("read thought snapshot: %w", err)
	}
	defer tx.Rollback()
	thought, err := scanThought(tx.QueryRow(selectThought+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return core.Thought{}, nil, fmt.Errorf("get thought: not found")
	}
	if err != nil {
		return core.Thought{}, nil, fmt.Errorf("get thought: %w", err)
	}
	events, err := thoughtEvents(tx, id)
	if err != nil {
		return core.Thought{}, nil, err
	}
	return thought, events, nil
}

// ThoughtEvents returns the history for a thought in chronological order.
func (s *Store) ThoughtEvents(id int64) ([]core.Event, error) {
	return thoughtEvents(s.db, id)
}

func thoughtEvents(db execer, id int64) ([]core.Event, error) {
	sqlEvents := `SELECT id, thought_id, kind, at, previous_state, next_state, note FROM events WHERE thought_id = ? ORDER BY at ASC, id ASC`
	rows, err := db.Query(sqlEvents, id)
	if err != nil {
		return nil, fmt.Errorf("query thought events: %w", err)
	}
	defer rows.Close()

	events := make([]core.Event, 0)
	for rows.Next() {
		var event core.Event
		var atStr string
		var previousStateStr sql.NullString
		var nextStateStr sql.NullString
		var noteStr sql.NullString

		err = rows.Scan(&event.ID, &event.ThoughtID, &event.Kind, &atStr, &previousStateStr, &nextStateStr, &noteStr)
		if err != nil {
			return nil, fmt.Errorf("scan thought event: %w", err)
		}

		event.At, err = parseTimestamp(atStr)
		if err != nil {
			return nil, fmt.Errorf("parse thought event timestamp: %w", err)
		}
		if previousStateStr.Valid {
			ps := core.State(previousStateStr.String)
			event.PreviousState = &ps
		}
		if nextStateStr.Valid {
			ns := core.State(nextStateStr.String)
			event.NextState = &ns
		}

		if noteStr.Valid {
			n := noteStr.String
			event.Note = &n
		}

		events = append(events, event)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("read thought events: %w", err)
	}

	return events, nil
}

// GetTendThought returns a thought only if it is currently eligible for tending.
func (s *Store) GetTendThought(id int64) (core.Thought, error) {
	if s == nil || s.db == nil {
		return core.Thought{}, fmt.Errorf("get thought: missing store")
	}
	if id <= 0 {
		return core.Thought{}, fmt.Errorf("get thought: invalid thought ID")
	}

	thought, err := scanThought(s.db.QueryRow(
		selectThought+` WHERE id = ? AND current_state IN (?, ?) AND eligibility_at <= ?`,
		id, core.StateCaptured, core.StateResting, nowTimestamp(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return core.Thought{}, fmt.Errorf("thought #%d does not exist or is not ready to tend", id)
	}
	if err != nil {
		return core.Thought{}, fmt.Errorf("get tend thought: %w", err)
	}
	return thought, nil
}

// ListThoughtsByPagination returns a page of thoughts ordered by updated time and ID.
func (s *Store) ListThoughtsByPagination(limit, offset int) ([]core.Thought, error) {
	return s.listThoughtPage(limit, offset, ` ORDER BY updated_at ASC, id ASC`)
}

// ListSnapshotThoughts reads full thought snapshots without their event histories.
func (s *Store) ListSnapshotThoughts(includeArchived bool) ([]core.Thought, error) {
	return s.queryThoughts(` WHERE ? OR current_state <> ?`, includeArchived, core.StateArchived)
}

func (s *Store) queryThoughts(clause string, args ...any) ([]core.Thought, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("list thoughts: missing store")
	}
	rows, err := s.db.Query(selectThought+clause, args...)
	if err != nil {
		return nil, fmt.Errorf("query thoughts: %w", err)
	}
	defer rows.Close()

	var thoughts []core.Thought
	for rows.Next() {
		thought, err := scanThought(rows)
		if err != nil {
			return nil, fmt.Errorf("scan thought: %w", err)
		}
		thoughts = append(thoughts, thought)
	}
	return thoughts, rows.Err()
}

func (s *Store) listThoughtPage(limit, offset int, clause string, args ...any) ([]core.Thought, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("list thoughts: limit must be > 0")
	}
	if offset < 0 {
		return nil, fmt.Errorf("list thoughts: offset must be >= 0")
	}
	return s.queryThoughts(clause+` LIMIT ? OFFSET ?`, append(args, limit, offset)...)
}

// SearchEventThoughtIDs finds thought IDs with a matching event kind or note.
func (s *Store) SearchEventThoughtIDs(query string, includeArchived bool) (map[int64]bool, error) {
	rows, err := s.db.Query(
		`SELECT thought_id, kind, note FROM events JOIN thoughts ON thoughts.id = events.thought_id
		 WHERE ? OR current_state <> ?`,
		includeArchived, core.StateArchived,
	)
	if err != nil {
		return nil, fmt.Errorf("query events for search: %w", err)
	}
	defer rows.Close()
	matches := make(map[int64]bool)
	for rows.Next() {
		var id int64
		var kind string
		var note sql.NullString
		if err := rows.Scan(&id, &kind, &note); err != nil {
			return nil, fmt.Errorf("scan search event: %w", err)
		}
		if strings.Contains(strings.ToLower(kind), query) || (note.Valid && strings.Contains(strings.ToLower(note.String), query)) {
			matches[id] = true
		}
	}
	return matches, rows.Err()
}

// ListTendThoughtsByPagination returns a page of thoughts eligible for tending ordered by eligibility time and ID.
func (s *Store) ListTendThoughtsByPagination(limit, offset int) ([]core.Thought, error) {
	return s.listThoughtPage(limit, offset,
		` WHERE current_state IN (?, ?) AND eligibility_at <= ? ORDER BY eligibility_at ASC, id ASC`,
		core.StateCaptured, core.StateResting, nowTimestamp(),
	)
}

func (s *Store) FilterViewByPagination(limit, offset int, state core.State) ([]core.Thought, error) {
	return s.listThoughtPage(limit, offset, ` WHERE current_state = ? ORDER BY id ASC`, state)
}

// UpdateThoughtContent saves a draft edit while the thought is eligible to tend.
func (s *Store) UpdateThoughtContent(expected core.Thought, content string) error {
	if s == nil {
		return fmt.Errorf("update thought content: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("update thought content: db is nil")
	}
	if expected.ID <= 0 {
		return fmt.Errorf("update thought content: invalid thought ID")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("update thought content: content is empty")
	}

	now := nowTimestamp()
	result, err := s.db.Exec(
		`UPDATE thoughts SET content = ?, updated_at = ?
		 WHERE id = ? AND current_state IN (?, ?) AND eligibility_at <= ?
		   AND current_state = ? AND updated_at = ? AND content = ?`,
		content,
		now,
		expected.ID,
		core.StateCaptured,
		core.StateResting,
		now,
		expected.CurrentState,
		formatTimestamp(expected.UpdatedAt),
		expected.Content,
	)
	if err != nil {
		return fmt.Errorf("update thought content: update: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update thought content: rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("update thought content: thought #%d changed or is no longer eligible to tend", expected.ID)
	}

	return nil
}

// TendThought updates an eligible thought, marks it tended, and records its event.
func (s *Store) TendThought(expected core.Thought, content string, note *string) error {
	if s == nil {
		return fmt.Errorf("tend thought: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("tend thought: db is nil")
	}
	id := expected.ID
	if id <= 0 {
		return fmt.Errorf("tend thought: invalid thought ID")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("tend thought: content is empty")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("tend thought: begin tx: %w", err)
	}
	defer tx.Rollback()

	var prev core.State
	var eligibilityAt, updatedAt, previousContent string
	row := tx.QueryRow(`SELECT current_state, eligibility_at, updated_at, content FROM thoughts WHERE id = ?`, id)
	if err := row.Scan(&prev, &eligibilityAt, &updatedAt, &previousContent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("tend thought: not found")
		}
		return fmt.Errorf("tend thought: read eligibility: %w", err)
	}

	now := nowTimestamp()
	if (prev != core.StateCaptured && prev != core.StateResting) || eligibilityAt > now {
		return fmt.Errorf("tend thought: thought #%d is no longer eligible to tend (%s)", id, prev)
	}
	if prev != expected.CurrentState || updatedAt != formatTimestamp(expected.UpdatedAt) || previousContent != expected.Content {
		return fmt.Errorf("tend thought: thought #%d changed while you were editing", id)
	}

	next := core.StateTended
	if _, err := tx.Exec(
		`UPDATE thoughts
		 SET content = ?,
		     current_state = ?,
		     tend_counter = tend_counter + 1,
		     last_tended_at = ?,
		     updated_at = ?
		 WHERE id = ?`,
		content, next, now, now, id,
	); err != nil {
		return fmt.Errorf("tend thought: update thought: %w", err)
	}

	if err := insertEvent(tx, id, "state_change", &prev, &next, note); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("tend thought: commit: %w", err)
	}
	return nil
}

// TransitionPostTendResolutionStrict transitions a tended thought into resting or a terminal state and appends exactly one event.
func (s *Store) TransitionPostTendResolutionStrict(id int64, next core.State, note *string) error {
	if s == nil {
		return fmt.Errorf("post-tend transition: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("post-tend transition: db is nil")
	}
	if id <= 0 {
		return fmt.Errorf("post-tend transition: invalid thought ID")
	}

	if next != core.StateResting && next != core.StateEvolved && next != core.StateArchived {
		return fmt.Errorf("post-tend transition: invalid next state %q", next)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("post-tend transition: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var prevStateStr string
	row := tx.QueryRow(`SELECT current_state FROM thoughts WHERE id = ?`, id)
	if err := row.Scan(&prevStateStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("post-tend transition: not found")
		}
		return fmt.Errorf("post-tend transition: read current_state: %w", err)
	}

	prev := core.State(prevStateStr)
	if prev != core.StateTended {
		return fmt.Errorf("post-tend transition: thought is not in tended state (currently %s)", prev)
	}

	nowTime := time.Now().UTC()
	now := formatTimestamp(nowTime)

	if next == core.StateResting {
		eligibilityAt := formatTimestamp(nowTime.Add(time.Duration(s.settleDuration.Load())))
		_, err = tx.Exec(
			`UPDATE thoughts
			 SET current_state = ?,
			     updated_at = ?,
			     eligibility_at = ?
			 WHERE id = ?`,
			string(next),
			now,
			eligibilityAt,
			id,
		)
		if err != nil {
			return fmt.Errorf("post-tend transition: update thoughts (rest): %w", err)
		}
	} else {
		_, err = tx.Exec(
			`UPDATE thoughts
			 SET current_state = ?,
			     updated_at = ?
			 WHERE id = ?`,
			string(next),
			now,
			id,
		)
		if err != nil {
			return fmt.Errorf("post-tend transition: update thoughts: %w", err)
		}
	}

	if err := insertEvent(tx, id, "state_change", &prev, &next, note); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("post-tend transition: commit: %w", err)
	}

	return nil
}

func (s *Store) Evolve(id int64) error {
	if s == nil {
		return fmt.Errorf("evolve: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("evolve: db is nil")
	}
	if id <= 0 {
		return fmt.Errorf("evolve: invalid thought ID")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("evolve: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var prevStateStr string
	row := tx.QueryRow(`SELECT current_state FROM thoughts WHERE id = ?`, id)
	if err := row.Scan(&prevStateStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("evolve: not found")
		}
		return fmt.Errorf("evolve: read current_state: %w", err)
	}

	prev := core.State(prevStateStr)
	if prev == core.StateEvolved || prev == core.StateArchived {
		return fmt.Errorf("evolve: thought is in terminal state (%s)", prev)
	}

	now := nowTimestamp()
	state := core.StateEvolved

	sqlQuery := `UPDATE thoughts
		 		 SET current_state = ?,
		     		updated_at = ?
		 		 WHERE id = ?`
	res, err := tx.Exec(sqlQuery, state, now, id)

	if err != nil {
		return fmt.Errorf("evolve: update thoughts: %w", err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("evolve: rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("evolve: not found")
	}

	if err := insertEvent(tx, id, "state_change", &prev, &state, nil); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("evolve: commit: %w", err)
	}
	return nil
}

// Archive marks a thought as archived and appends a state-change event.
func (s *Store) Archive(id int64) error {
	if s == nil {
		return fmt.Errorf("archive: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("archive: db is nil")
	}
	if id <= 0 {
		return fmt.Errorf("archive: invalid thought ID")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("archive: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var prevStateStr string
	row := tx.QueryRow(`SELECT current_state FROM thoughts WHERE id = ?`, id)
	if err := row.Scan(&prevStateStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("archive: not found")
		}
		return fmt.Errorf("archive: read current_state: %w", err)
	}

	prev := core.State(prevStateStr)
	if prev == core.StateEvolved || prev == core.StateArchived {
		return fmt.Errorf("archive: thought is in terminal state (%s)", prev)
	}

	now := nowTimestamp()
	state := core.StateArchived

	res, err := tx.Exec(
		`UPDATE thoughts
		 SET current_state = ?,
		     updated_at = ?
		 WHERE id = ?`,
		string(state),
		now,
		id,
	)
	if err != nil {
		return fmt.Errorf("archive: update thoughts: %w", err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("archive: rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("archive: not found")
	}

	if err := insertEvent(tx, id, "state_change", &prev, &state, nil); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: commit: %w", err)
	}
	return nil
}

// Release permanently deletes a thought and its events in a single transaction.
func (s *Store) Release(id int64) error {
	if s == nil {
		return fmt.Errorf("release thought: store is nil")
	}
	if s.db == nil {
		return fmt.Errorf("release thought: db is nil")
	}
	if id <= 0 {
		return fmt.Errorf("release thought: invalid thought ID")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("release thought: begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec(`DELETE FROM events WHERE thought_id = ?`, id)
	if err != nil {
		return fmt.Errorf("release thought: delete events: %w", err)
	}

	res, err := tx.Exec(`DELETE FROM thoughts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("release thought: delete thought: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("release thought: rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("release thought: not found")
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("release thought: commit: %w", err)
	}
	return nil
}

// CountTendReady returns the number of thoughts currently eligible for tending.
func (s *Store) CountTendReady() (int, error) {
	if s == nil {
		return 0, fmt.Errorf("count tend ready: store is nil")
	}
	if s.db == nil {
		return 0, fmt.Errorf("count tend ready: db is nil")
	}

	nowStr := nowTimestamp()
	var n int
	err := s.db.QueryRow(
		`SELECT COUNT(*)
		 FROM thoughts
		 WHERE current_state IN (?, ?)
		   AND eligibility_at <= ?`,
		string(core.StateCaptured),
		string(core.StateResting),
		nowStr,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count tend ready: query: %w", err)
	}
	return n, nil
}

// DidCountTendChange returns true when the supplied count differs from the last persisted value.
// It updates the persisted value on change.
func (s *Store) DidCountTendChange(newCount int) bool {
	if s == nil || s.db == nil {
		return false
	}
	if newCount < 0 {
		return false
	}

	result, err := s.db.Exec(
		`INSERT INTO app_state(key, value, updated_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		 WHERE app_state.value <> excluded.value`,
		appStateKeyLastTendReadyCount,
		strconv.Itoa(newCount),
		nowTimestamp(),
	)
	if err != nil {
		return false
	}
	changed, err := result.RowsAffected()
	return err == nil && changed > 0
}
