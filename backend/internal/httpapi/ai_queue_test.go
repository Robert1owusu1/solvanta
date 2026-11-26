package httpapi

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

func TestDurableAIQueueIsClaimedAndCompleted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.New()
	srv, err := NewServer(st, Config{
		AI:        ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIWorkers: 1,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	r := srv.Router()
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	_, d := draftForSTU002(t, r, teacher, head)

	full, ok := st.MarkingDraftByID(d.ID)
	if !ok {
		t.Fatal("draft not found")
	}
	full.Evaluator = domain.DraftEvaluatorAI
	full.Status = domain.DraftStatusProcessing
	if err := st.SaveMarkingDraft(full); err != nil {
		t.Fatalf("save processing draft: %v", err)
	}
	if msg := srv.enqueueAIJob(aiJob{st: st, actor: "test", draftID: d.ID}); msg != "" {
		t.Fatalf("enqueue: %s", msg)
	}
	if len(st.AIJobs()) != 1 || st.AIJobs()[0].Status != domain.AIJobQueued {
		t.Fatalf("queue = %+v", st.AIJobs())
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := st.MarkingDraftByID(d.ID); ok && got.Status == domain.DraftStatusDraft {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	got, ok := st.MarkingDraftByID(d.ID)
	if !ok || got.Status != domain.DraftStatusDraft || got.DraftTotal != 9 {
		t.Fatalf("completed draft = %+v", got)
	}
	jobs := st.AIJobs()
	if len(jobs) != 1 || jobs[0].Status != domain.AIJobDone || jobs[0].Attempts != 1 {
		t.Fatalf("finished job = %+v", jobs)
	}
}
