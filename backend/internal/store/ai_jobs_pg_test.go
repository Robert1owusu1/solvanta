package store

import (
	"testing"

	"solvanta/backend/internal/domain"
)

func TestPostgresAIJobClaimLifecycle(t *testing.T) {
	pg := postgresTest(t)
	j := domain.AIJob{
		ID: "AIJ-PG-1", DraftID: "MD-PG-1", Status: domain.AIJobQueued,
		CreatedAt: "2026-11-26 10:00",
	}
	if err := pg.SaveAIJob(j); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, ok := pg.ClaimAIJob("1970-01-01 00:00")
	if !ok || got.Status != domain.AIJobProcessing || got.Attempts != 1 {
		t.Fatalf("claim = %+v %v", got, ok)
	}
	if _, ok := pg.ClaimAIJob("1970-01-01 00:00"); ok {
		t.Fatal("processing job was claimed twice")
	}
	got.StartedAt = "2026-01-01 00:00"
	if err := pg.SaveAIJob(got); err != nil {
		t.Fatalf("save stale: %v", err)
	}
	again, ok := pg.ClaimAIJob("2026-06-01 00:00")
	if !ok || again.Attempts != 2 {
		t.Fatalf("stale claim = %+v %v", again, ok)
	}
}
