-- =============================================================================
-- Expert review workflow
-- =============================================================================
--
-- A teacher (independent workspace owner or school teacher) may ask a human
-- expert to review a paper that AI has drafted, or to mark one directly. The
-- request reserves one expert_review_credit before any expert is assigned.
-- The credit is consumed only when the requesting teacher accepts the review;
-- a rejection, cancellation, or an SLA breach releases it.
--
-- Experts are platform-level accounts (role 'expert') living in the default
-- school, so this table is in `public` alongside the rest of platform billing.

CREATE TABLE IF NOT EXISTS public.expert_reviews (
    id                  TEXT PRIMARY KEY,
    tenant_id           TEXT NOT NULL,
    requested_by        TEXT NOT NULL,
    student_id          TEXT NOT NULL DEFAULT '',
    assessment_id       TEXT NOT NULL DEFAULT '',
    submission_id       TEXT NOT NULL DEFAULT '',
    draft_id            TEXT NOT NULL DEFAULT '',
    credit_type         TEXT NOT NULL DEFAULT 'expert_review_credit'
                        CHECK (credit_type = 'expert_review_credit'),
    status              TEXT NOT NULL DEFAULT 'requested'
                        CHECK (status IN ('requested', 'assigned', 'in_review',
                                          'submitted', 'accepted', 'rejected',
                                          'cancelled', 'expired')),
    reservation_id      TEXT NOT NULL DEFAULT '',
    expert_user_id      TEXT NOT NULL DEFAULT '',
    requested_at        TEXT NOT NULL DEFAULT '',
    assigned_at         TEXT NOT NULL DEFAULT '',
    due_at              TEXT NOT NULL DEFAULT '',
    submitted_at        TEXT NOT NULL DEFAULT '',
    completed_at        TEXT NOT NULL DEFAULT '',
    decision            TEXT NOT NULL DEFAULT '',
    notes               TEXT NOT NULL DEFAULT '',
    teacher_note        TEXT NOT NULL DEFAULT '',
    marks               JSONB NOT NULL DEFAULT '[]'::jsonb,
    proposed_total      NUMERIC(10,2) NOT NULL DEFAULT 0,
    max_total           NUMERIC(10,2) NOT NULL DEFAULT 0,
    credits_charged     INTEGER NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_expert_reviews_tenant
    ON public.expert_reviews (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_expert_reviews_expert
    ON public.expert_reviews (expert_user_id, status, due_at);
CREATE INDEX IF NOT EXISTS idx_expert_reviews_due
    ON public.expert_reviews (status, due_at);

-- An expert's decision is recorded once per review; the marks array is the
-- reviewer's proposed answer to every question, kept apart from the teacher's
-- recorded marks until the teacher accepts.
COMMENT ON COLUMN public.expert_reviews.marks IS
    'JSON array of {questionNumber, marks, maxMarks, comment} proposed by the expert';

-- Expert accounts are ordinary users with a new role. The role is seeded in
-- the default school by the super admin; no schema change is needed beyond
-- documenting the value here for operators.
COMMENT ON TABLE public.expert_reviews IS
    'Human expert review requests; credits reserved on request, consumed on teacher acceptance';
