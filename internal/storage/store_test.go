package storage

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/divijg19/peony/internal/core"
)

func openTestStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "peony.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	st, err := New(db)
	if err != nil {
		_ = db.Close()
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return st, db
}

func thoughtForEdit(t *testing.T, st *Store, id int64) core.Thought {
	t.Helper()
	thought, _, err := st.GetThought(id)
	if err != nil {
		t.Fatal(err)
	}
	return thought
}

func TestOpenInitializesAndReopensPeonyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peony.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(`INSERT INTO app_state (key, value, updated_at) VALUES ('example', 'saved', ?)`, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var tables string
	if err := db.QueryRow(`SELECT group_concat(name, ',' ORDER BY name)
		FROM sqlite_schema WHERE type = 'table' AND name NOT GLOB 'sqlite_*'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != "app_state,events,thoughts" {
		t.Fatalf("database tables = %q, want only app_state,events,thoughts", tables)
	}

	var id int
	if err := db.QueryRow(`PRAGMA application_id`).Scan(&id); err != nil || id != applicationID {
		t.Fatalf("application ID = %#x, err = %v; want %#x", id, err, applicationID)
	}
	var value string
	if err := db.QueryRow(`SELECT value FROM app_state WHERE key = 'example'`).Scan(&value); err != nil || value != "saved" {
		t.Fatalf("reopened value = %q, err = %v; want saved", value, err)
	}
}

func TestListTendThoughtsHonorsEligibilityAndTerminalStates(t *testing.T) {
	st, _ := openTestStore(t)
	st.SetSettleDuration(time.Hour)

	waitingID, err := st.CaptureThought("not ready")
	if err != nil {
		t.Fatalf("create waiting: %v", err)
	}
	if _, err := st.CaptureThought("ready"); err != nil {
		t.Fatalf("create ready: %v", err)
	}
	if _, err := st.CaptureThought("terminal"); err != nil {
		t.Fatalf("create terminal: %v", err)
	}

	past := formatTimestamp(time.Now().Add(-time.Minute))
	_, err = st.db.Exec(`UPDATE thoughts SET eligibility_at = ? WHERE content = ?`, past, "ready")
	if err != nil {
		t.Fatalf("make ready: %v", err)
	}
	_, err = st.db.Exec(`UPDATE thoughts SET current_state = ?, eligibility_at = ? WHERE content = ?`, string(core.StateEvolved), past, "terminal")
	if err != nil {
		t.Fatalf("make terminal: %v", err)
	}

	thoughts, err := st.ListTendThoughtsByPagination(10, 0)
	if err != nil {
		t.Fatalf("list tend: %v", err)
	}
	if len(thoughts) != 1 || thoughts[0].Content != "ready" {
		t.Fatalf("eligible thoughts = %+v, want only ready", thoughts)
	}
	if _, err := st.GetTendThought(waitingID); err == nil {
		t.Fatal("GetTendThought returned a waiting thought")
	}
}

func TestStrictTendResolutionAndTerminalGuards(t *testing.T) {
	st, _ := openTestStore(t)
	st.SetSettleDuration(0)

	id, err := st.CaptureThought("resolve me")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.TransitionPostTendResolutionStrict(id, core.StateResting, nil); err == nil {
		t.Fatal("post-tend transition succeeded before thought was tended")
	}
	draft := thoughtForEdit(t, st, id)
	if err := st.TendThought(draft, "resolve me", nil); err != nil {
		t.Fatalf("mark tended: %v", err)
	}
	if err := st.TransitionPostTendResolutionStrict(id, core.StateArchived, nil); err != nil {
		t.Fatalf("transition to archived: %v", err)
	}
	if err := st.TendThought(draft, "resolve me", nil); err == nil || !strings.Contains(err.Error(), "no longer eligible") {
		t.Fatalf("tend terminal error = %v, want eligibility guard", err)
	}
	if err := st.Evolve(id); err == nil || !strings.Contains(err.Error(), "terminal state") {
		t.Fatalf("evolve terminal error = %v, want terminal state guard", err)
	}
	if err := st.Archive(id); err == nil || !strings.Contains(err.Error(), "terminal state") {
		t.Fatalf("archive terminal error = %v, want terminal state guard", err)
	}
}

func TestReleasePreservesRemainingIDsAndEvents(t *testing.T) {
	st, _ := openTestStore(t)
	st.SetSettleDuration(0)

	firstID, err := st.CaptureThought("first")
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	secondID, err := st.CaptureThought("second")
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	note := "kept after release"
	if err := st.TendThought(thoughtForEdit(t, st, secondID), "second", &note); err != nil {
		t.Fatalf("mark second tended: %v", err)
	}

	if err := st.Release(firstID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := st.Release(firstID); err == nil {
		t.Fatal("retry found a thought under the released ID")
	}

	thought, events, err := st.GetThought(secondID)
	if err != nil {
		t.Fatalf("get remaining thought: %v", err)
	}
	if thought.Content != "second" {
		t.Fatalf("remaining content = %q, want second", thought.Content)
	}
	if len(events) != 2 {
		t.Fatalf("event count = %d, want 2", len(events))
	}
	for _, event := range events {
		if event.ThoughtID != secondID {
			t.Fatalf("event thought ID = %d, want %d", event.ThoughtID, secondID)
		}
	}
	if last := events[len(events)-1]; last.Note == nil || *last.Note != note {
		t.Fatalf("event note = %#v, want %q", last.Note, note)
	}

	var removedEvents int
	if err := st.db.QueryRow(`SELECT count(*) FROM events WHERE thought_id = ?`, firstID).Scan(&removedEvents); err != nil || removedEvents != 0 {
		t.Fatalf("events for released thought = %d, err = %v; want zero events", removedEvents, err)
	}
	if err := st.Release(secondID); err != nil {
		t.Fatalf("release last thought: %v", err)
	}
	thirdID, err := st.CaptureThought("third")
	if err != nil || thirdID <= secondID {
		t.Fatalf("capture after emptying store = (%d, %v), want ID above %d", thirdID, err, secondID)
	}
}

func TestOpenConcurrentWithLiteralURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "thoughts#100%.db")
	t.Run("concurrent opens", func(t *testing.T) {
		for range 8 {
			t.Run("open", func(t *testing.T) {
				t.Parallel()
				db, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				if _, err := db.Exec(`INSERT INTO events (thought_id, kind, at) VALUES (1, 'captured', 'test')`); err == nil {
					t.Fatal("SQLite accepted an event without a parent thought")
				}
			})
		}
	})
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("database directory = %v, err = %v; want only %s", entries, err, path)
	}
}

func TestOpenCreatesPrivateDatabase(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	path := filepath.Join(dir, "peony.db")

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat db: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("db permissions = %o, want 600", got)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat db dir: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("db dir permissions = %o, want 700", got)
	}
}

func TestDatabaseFileInspectionPreservesWriterLock(t *testing.T) {
	const childPath = "PEONY_TEST_WRITER_DB"
	if path := os.Getenv(childPath); path != "" {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`BEGIN IMMEDIATE`); err == nil || !strings.Contains(err.Error(), "database is locked") {
			t.Fatalf("competing writer: got %v, want database is locked", err)
		}
		return
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("POSIX file locking regression")
	}
	path := filepath.Join(t.TempDir(), "peony.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	if err := ensureDatabaseFile(path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDatabaseFileInspectionPreservesWriterLock$")
	cmd.Env = append(os.Environ(), childPath+"="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("SQLite write lock check failed: %v\n%s", err, output)
	}
}

func TestDefaultDBPathHonorsXDGDataHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)

	path, err := DefaultDBPath()
	if err != nil {
		t.Fatalf("DefaultDBPath: %v", err)
	}
	want := filepath.Join(dir, "peony", "peony.db")
	if path != want {
		t.Fatalf("DefaultDBPath() = %q, want %q", path, want)
	}
}

func TestOpenRejectsUnsupportedDatabasesWithoutRewriting(t *testing.T) {
	for _, fixture := range []struct {
		name string
		sql  string
	}{
		{"older Peony file", `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY);
			INSERT INTO schema_migrations VALUES (3);
			CREATE TABLE thoughts (content TEXT, created_at TEXT);
			INSERT INTO thoughts VALUES ('hold onto this', '2026-12-10T09:08:07Z');`},
		{"another application", `PRAGMA application_id = 99;`},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "peony.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(fixture.sql); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}

			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if opened, err := Open(path); err == nil {
				opened.Close()
				t.Fatal("opened unsupported database")
			} else if !strings.Contains(err.Error(), "unsupported database format") {
				t.Fatalf("Open() = %v, want unsupported-format error", err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("Open rewrote the rejected database")
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o640 {
				t.Fatalf("Open changed rejected database permissions to %o", info.Mode().Perm())
			}
		})
	}
}

func TestCaptureThoughtRecordsInitialEvent(t *testing.T) {
	st, _ := openTestStore(t)

	id, err := st.CaptureThought("  keep me  ")
	if err != nil {
		t.Fatalf("CaptureThought: %v", err)
	}
	thought, events, err := st.GetThought(id)
	if err != nil {
		t.Fatalf("GetThought: %v", err)
	}
	if thought.Content != "keep me" || thought.CurrentState != core.StateCaptured {
		t.Fatalf("thought = %+v, want trimmed captured thought", thought)
	}
	if len(events) != 1 || events[0].Kind != "captured" || events[0].NextState == nil || *events[0].NextState != core.StateCaptured {
		t.Fatalf("events = %+v, want one captured event", events)
	}
}

func TestTendThoughtUpdatesContentAndState(t *testing.T) {
	st, _ := openTestStore(t)
	st.SetSettleDuration(0)

	id, err := st.CaptureThought("rough edge")
	if err != nil {
		t.Fatalf("CaptureThought: %v", err)
	}
	note := "softened"
	draft := thoughtForEdit(t, st, id)
	if err := st.TendThought(draft, "  smoother edge  ", &note); err != nil {
		t.Fatalf("TendThought: %v", err)
	}
	if err := st.TendThought(draft, "stale edit", nil); err == nil {
		t.Fatal("retry tended the same thought twice")
	}
	if err := st.UpdateThoughtContent(draft, "stale draft"); err == nil {
		t.Fatal("saved draft over a thought that had already been tended")
	}

	thought, events, err := st.GetThought(id)
	if err != nil {
		t.Fatalf("GetThought: %v", err)
	}
	if thought.Content != "smoother edge" || thought.CurrentState != core.StateTended || thought.TendCounter != 1 || thought.LastTendedAt == nil {
		t.Fatalf("thought = %+v, want tended with revised content", thought)
	}
	if len(events) != 2 {
		t.Fatalf("event count = %d, want 2", len(events))
	}
	last := events[len(events)-1]
	if last.Kind != "state_change" || last.PreviousState == nil || *last.PreviousState != core.StateCaptured || last.NextState == nil || *last.NextState != core.StateTended {
		t.Fatalf("last event = %+v, want captured -> tended", last)
	}
	if last.Note == nil || *last.Note != note {
		t.Fatalf("last event note = %#v, want %q", last.Note, note)
	}
}

func TestTendRejectsStaleEditorSnapshotWhileThoughtIsStillEligible(t *testing.T) {
	st, _ := openTestStore(t)
	st.SetSettleDuration(0)
	id, err := st.CaptureThought("original")
	if err != nil {
		t.Fatal(err)
	}
	draft := thoughtForEdit(t, st, id)
	if err := st.UpdateThoughtContent(draft, "newer draft"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateThoughtContent(draft, "stale draft"); err == nil {
		t.Fatal("stale draft overwrote the newer draft")
	}
	if err := st.TendThought(draft, "stale tend", nil); err == nil {
		t.Fatal("stale tend overwrote the newer draft")
	}
	thought, events, err := st.GetThought(id)
	if err != nil || thought.Content != "newer draft" || thought.TendCounter != 0 || len(events) != 1 {
		t.Fatalf("after stale writes: thought=%+v, events=%+v, err=%v", thought, events, err)
	}
}

func TestDidCountTendChangePersistsOnlyChanges(t *testing.T) {
	st, _ := openTestStore(t)

	if !st.DidCountTendChange(2) {
		t.Fatal("first count should be treated as a change")
	}
	if st.DidCountTendChange(2) {
		t.Fatal("same count should not be treated as a change")
	}
	if !st.DidCountTendChange(3) {
		t.Fatal("new count should be treated as a change")
	}
}
