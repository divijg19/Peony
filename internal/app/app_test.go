package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/divijg19/peony/internal/core"
	"github.com/divijg19/peony/internal/storage"
)

func newTestService(t testing.TB) *Service {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "peony.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	service, err := NewForDB(db)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	service.SetSettleDuration(0)
	return service
}

func TestSnapshotSearchMatchesEventNotesWithoutLoadingHistories(t *testing.T) {
	service := newTestService(t)
	id, err := service.Capture("draft content")
	if err != nil {
		t.Fatal(err)
	}
	item, err := service.Thought(id)
	if err != nil {
		t.Fatal(err)
	}
	note := "Décision"
	if err := service.Tend(item.Thought, item.Thought.Content, &note); err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.SnapshotBloom(BloomFilterAll, "DÉCISION")
	if err != nil || len(snapshot.Thoughts) != 1 || snapshot.Thoughts[0].Thought.ID != id || len(snapshot.Thoughts[0].Events) != 0 {
		t.Fatalf("note search: snapshot=%+v, err=%v", snapshot, err)
	}
	events, err := service.ThoughtEvents(id)
	if err != nil || len(events) != 2 || events[1].Note == nil || *events[1].Note != note {
		t.Fatalf("selected history: events=%+v, err=%v", events, err)
	}
}

func BenchmarkBloomSnapshot(b *testing.B) {
	service := newTestService(b)
	for range 500 {
		if _, err := service.Capture("notes for a future decision"); err != nil {
			b.Fatal(err)
		}
	}
	for _, query := range []string{"", "decision"} {
		name := query
		if name == "" {
			name = "queue"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := service.SnapshotBloom(BloomFilterAll, query); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestCaptureSnapshotAndSearch(t *testing.T) {
	service := newTestService(t)

	firstID, err := service.Capture("  learn softer terminal design  ")
	if err != nil {
		t.Fatalf("capture first: %v", err)
	}
	if firstID != 1 {
		t.Fatalf("first id = %d, want 1", firstID)
	}
	if _, err := service.Capture("plan a small release"); err != nil {
		t.Fatalf("capture second: %v", err)
	}

	snapshot, err := service.SnapshotBloom(BloomFilterAll, "soft")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.ReadyCount != 2 {
		t.Fatalf("ready count = %d, want 2", snapshot.ReadyCount)
	}
	if len(snapshot.Thoughts) != 1 {
		t.Fatalf("filtered thoughts = %d, want 1", len(snapshot.Thoughts))
	}
	if snapshot.Thoughts[0].Thought.Content != "learn softer terminal design" {
		t.Fatalf("content was not trimmed: %q", snapshot.Thoughts[0].Thought.Content)
	}
	if !snapshot.Thoughts[0].Ready {
		t.Fatal("captured thought should be ready when settle duration is zero")
	}
}

func TestSnapshotBloomFocusedQueueFiltersAndCounts(t *testing.T) {
	service := newTestService(t)
	readyID, err := service.Capture("ready item")
	if err != nil {
		t.Fatalf("capture ready: %v", err)
	}
	tendedID, err := service.Capture("tended item")
	if err != nil {
		t.Fatalf("capture tended: %v", err)
	}
	tended, err := service.Thought(tendedID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Tend(tended.Thought, "tended item", nil); err != nil {
		t.Fatalf("tend: %v", err)
	}

	service.SetSettleDuration(time.Hour)
	restingID, err := service.Capture("resting item")
	service.SetSettleDuration(0)
	if err != nil {
		t.Fatalf("capture resting: %v", err)
	}

	evolvedID, err := service.Capture("evolved item")
	if err != nil {
		t.Fatalf("capture evolved: %v", err)
	}
	if err := service.Evolve(evolvedID); err != nil {
		t.Fatalf("evolve: %v", err)
	}

	archivedID, err := service.Capture("archived item")
	if err != nil {
		t.Fatalf("capture archived: %v", err)
	}
	if err := service.Archive(archivedID); err != nil {
		t.Fatalf("archive: %v", err)
	}

	snapshot, err := service.SnapshotBloom(BloomFilterReady, "")
	if err != nil {
		t.Fatalf("snapshot ready: %v", err)
	}
	if snapshot.Counts.Ready != 2 || snapshot.Counts.Resting != 1 || snapshot.Counts.All != 4 {
		t.Fatalf("counts = %+v, want ready/resting/all 2/1/4", snapshot.Counts)
	}
	if len(snapshot.Thoughts) != 2 || snapshot.Thoughts[0].Thought.ID != readyID || snapshot.Thoughts[1].Thought.ID != tendedID {
		t.Fatalf("ready queue = %+v, want ready then tended", snapshot.Thoughts)
	}

	snapshot, err = service.SnapshotBloom(BloomFilterResting, "")
	if err != nil {
		t.Fatalf("snapshot resting: %v", err)
	}
	if len(snapshot.Thoughts) != 1 || snapshot.Thoughts[0].Thought.ID != restingID {
		t.Fatalf("resting queue = %+v", snapshot.Thoughts)
	}

	snapshot, err = service.SnapshotBloom(BloomFilterAll, "evolved")
	if err != nil {
		t.Fatalf("snapshot all evolved search: %v", err)
	}
	if len(snapshot.Thoughts) != 1 || snapshot.Thoughts[0].Thought.ID != evolvedID {
		t.Fatalf("evolved search = %+v", snapshot.Thoughts)
	}

	snapshot, err = service.SnapshotBloom(BloomFilterAll, "archived")
	if err != nil {
		t.Fatalf("snapshot all archived search: %v", err)
	}
	if len(snapshot.Thoughts) != 0 {
		t.Fatalf("archived thoughts should be hidden from Bloom search, got %+v", snapshot.Thoughts)
	}
}

func TestTendRestEvolveArchiveAndRelease(t *testing.T) {
	service := newTestService(t)

	firstID, err := service.Capture("first thought")
	if err != nil {
		t.Fatalf("capture first: %v", err)
	}
	secondID, err := service.Capture("second thought")
	if err != nil {
		t.Fatalf("capture second: %v", err)
	}
	thirdID, err := service.Capture("third thought")
	if err != nil {
		t.Fatalf("capture third: %v", err)
	}

	note := "made it clearer"
	first, err := service.Thought(firstID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Tend(first.Thought, "first thought, revised", &note); err != nil {
		t.Fatalf("tend: %v", err)
	}
	snapshot, err := service.ThoughtsByState(core.StateTended, "")
	if err != nil {
		t.Fatalf("snapshot tended: %v", err)
	}
	if len(snapshot) != 1 || snapshot[0].Thought.Content != "first thought, revised" {
		t.Fatalf("unexpected tended snapshot: %+v", snapshot)
	}

	if err := service.Rest(firstID, nil); err != nil {
		t.Fatalf("rest: %v", err)
	}
	snapshot, err = service.ThoughtsByState(core.StateResting, "")
	if err != nil {
		t.Fatalf("snapshot resting: %v", err)
	}
	if len(snapshot) != 1 || snapshot[0].Thought.ID != firstID {
		t.Fatalf("rested thought missing: %+v", snapshot)
	}

	if err := service.Evolve(secondID); err != nil {
		t.Fatalf("evolve: %v", err)
	}
	if err := service.Archive(thirdID); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if err := service.ReleasePermanent(secondID); err != nil {
		t.Fatalf("release permanent: %v", err)
	}

	snapshot, err = service.ThoughtsByState("", "")
	if err != nil {
		t.Fatalf("snapshot all: %v", err)
	}
	if len(snapshot) != 2 {
		t.Fatalf("thought count after release = %d, want 2", len(snapshot))
	}
	ids := map[int64]bool{}
	for _, item := range snapshot {
		ids[item.Thought.ID] = true
	}
	if !ids[firstID] || !ids[thirdID] {
		t.Fatalf("IDs after release = %#v, want %d and %d", ids, firstID, thirdID)
	}
}
