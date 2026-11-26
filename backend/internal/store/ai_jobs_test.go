package store

import (
	"testing"

	"solvanta/backend/internal/domain"
)

func TestMemoryAIJobClaimIsAtomicAndReclaimsStale(t *testing.T) {
	st := New()
	j := domain.AIJob{ID: "AIJ-1", DraftID: "MD-1", Status: domain.AIJobQueued, CreatedAt: "2026-11-26 10:00"}
	if err := st.SaveAIJob(j); err != nil {
		t.Fatal(err)
	}
	first, ok := st.ClaimAIJob("1970-01-01 00:00")
	if !ok || first.Status != domain.AIJobProcessing || first.Attempts != 1 {
		t.Fatalf("first claim = %+v %v", first, ok)
	}
	if _, ok := st.ClaimAIJob("1970-01-01 00:00"); ok {
		t.Fatal("a processing job was claimed twice")
	}

	// A job stuck processing before the stale threshold is reclaimable.
	first.StartedAt = "2026-11-26 08:00"
	if err := st.SaveAIJob(first); err != nil {
		t.Fatal(err)
	}
	again, ok := st.ClaimAIJob("2026-11-26 09:00")
	if !ok || again.Attempts != 2 {
		t.Fatalf("stale reclaim = %+v %v", again, ok)
	}
}
