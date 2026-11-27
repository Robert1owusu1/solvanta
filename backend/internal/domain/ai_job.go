package domain

// AIJob is one durable whole-paper evaluation request.
//
// The row is the queue: a worker claims a queued row, marks it processing, and
// either completes or requeues it. Because it lives in the tenant's store, a
// server restart does not lose the work, and multiple application processes can
// claim different rows safely.
type AIJob struct {
	ID         string `json:"id"`
	DraftID    string `json:"draftId"`
	Status     string `json:"status"` // queued | processing | done | failed
	Attempts   int    `json:"attempts"`
	LastError  string `json:"lastError,omitempty"`
	CreatedAt  string `json:"createdAt"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

const (
	AIJobQueued     = "queued"
	AIJobProcessing = "processing"
	AIJobDone       = "done"
	AIJobFailed     = "failed"
)
