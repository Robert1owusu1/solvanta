package httpapi

import (
	"testing"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/ai"
	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

func TestAIProcessingDraftIsRecoveredAfterRestart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st := store.New()
	srv, err := NewServer(st, Config{
		AI:       ai.NewWithProvider(aiTestConfig(), fakeAIProvider{}),
		AIInline: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	r := srv.Router()
	teacher := login(t, r, "efua.mensah@school.gh", "teacher123")
	head := login(t, r, "head@school.gh", "head123")
	_, d := draftForSTU002(t, r, teacher, head)

	// Simulate a process that died after writing the processing draft. A new
	// process's recovery pass must reconstruct and finish it.
	full, ok := st.MarkingDraftByID(d.ID)
	if !ok {
		t.Fatal("draft not found")
	}
	full.Evaluator = domain.DraftEvaluatorAI
	full.Status = domain.DraftStatusProcessing
	if err := st.SaveMarkingDraft(full); err != nil {
		t.Fatalf("save processing draft: %v", err)
	}
	srv.recoverAIJobs(st)

	done, ok := st.MarkingDraftByID(d.ID)
	if !ok {
		t.Fatal("draft vanished")
	}
	if done.Status != domain.DraftStatusDraft || done.Evaluator != domain.DraftEvaluatorAI {
		t.Fatalf("recovered draft = %+v", done)
	}
	if done.DraftTotal != 9 || len(done.Answers) != 3 {
		t.Fatalf("recovered marks = %v answers=%d", done.DraftTotal, len(done.Answers))
	}
	if len(st.AIUsage()) != 3 {
		t.Fatalf("usage rows = %d", len(st.AIUsage()))
	}
}
