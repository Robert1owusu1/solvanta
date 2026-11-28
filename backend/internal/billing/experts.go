package billing

import (
	"fmt"
	"math"
	"strings"
)

// Expert reviews: a teacher reserves one expert_review_credit, a platform
// expert submits proposed marks, and the requesting teacher accepts (consume)
// or rejects (release). An SLA breach releases the hold automatically.

// ExpertReviewRequest creates a review request.
type ExpertReviewRequest struct {
	TenantID     string
	RequestedBy  string
	StudentID    string
	AssessmentID string
	SubmissionID string
	DraftID      string
	Notes        string
}

// RequestExpertReview reserves the credit and records the request.
func (s *Service) RequestExpertReview(req ExpertReviewRequest) (ExpertReview, error) {
	if strings.TrimSpace(req.TenantID) == "" || strings.TrimSpace(req.RequestedBy) == "" {
		return ExpertReview{}, fmt.Errorf("billing: tenant and requester are required")
	}
	settings := s.platform.Settings()
	reviewID := NewID("EXR")
	res, err := s.ReserveCredits(req.TenantID, CreditExpertReview, 1,
		"expert_review", reviewID, req.RequestedBy)
	if err != nil {
		return ExpertReview{}, err
	}
	sla := settings.ExpertReviewSLAHours
	if sla <= 0 {
		sla = 72
	}
	now := s.stamp()
	review := ExpertReview{
		ID: reviewID, TenantID: req.TenantID, RequestedBy: req.RequestedBy,
		StudentID: req.StudentID, AssessmentID: req.AssessmentID,
		SubmissionID: req.SubmissionID, DraftID: req.DraftID,
		CreditType: CreditExpertReview, Status: ReviewRequested,
		ReservationID: res.ID, RequestedAt: now,
		DueAt: DueAt(now, sla), Notes: req.Notes, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: req.RequestedBy, Action: "expert_review.requested",
		TargetType: "expert_review", TargetID: review.ID, TenantID: req.TenantID,
		Detail: "Expert review requested" + noteSuffix(req.Notes),
	})
	s.notifyUser(req.TenantID, req.RequestedBy, "Expert review requested",
		"Your paper is queued for a human expert. You will be notified when the review is ready.")
	return review, nil
}

// AssignExpert assigns a review to a platform expert.
func (s *Service) AssignExpert(reviewID, expertUserID string) (ExpertReview, error) {
	review, ok := s.store.ExpertReviewByID(reviewID)
	if !ok {
		return ExpertReview{}, ErrNotFound
	}
	if review.Status != ReviewRequested && review.Status != ReviewAssigned {
		return ExpertReview{}, fmt.Errorf("billing: this review can no longer be assigned")
	}
	review.ExpertUserID = expertUserID
	review.Status = ReviewAssigned
	review.AssignedAt = s.stamp()
	if review.DueAt == "" {
		sla := s.platform.Settings().ExpertReviewSLAHours
		if sla <= 0 {
			sla = 72
		}
		review.DueAt = DueAt(s.stamp(), sla)
	}
	review.UpdatedAt = s.stamp()
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: expertUserID, Action: "expert_review.assigned",
		TargetType: "expert_review", TargetID: review.ID, TenantID: review.TenantID,
		Detail: "Assigned to expert " + expertUserID,
	})
	s.notifyUser(review.TenantID, review.RequestedBy, "Expert assigned",
		"An expert is now reviewing the paper you submitted.")
	return review, nil
}

// SubmitExpertReview records the expert's proposed marks. It does not consume
// the credit; the teacher's acceptance does.
func (s *Service) SubmitExpertReview(reviewID, expertUserID string, marks []ReviewMark, decision, notes string) (ExpertReview, error) {
	review, ok := s.store.ExpertReviewByID(reviewID)
	if !ok {
		return ExpertReview{}, ErrNotFound
	}
	if review.ExpertUserID != expertUserID {
		return ExpertReview{}, ErrForbidden
	}
	if review.Status != ReviewAssigned && review.Status != ReviewInReview {
		return ExpertReview{}, fmt.Errorf("billing: this review is not open for a decision")
	}
	if len(marks) == 0 {
		return ExpertReview{}, fmt.Errorf("billing: at least one reviewed question is required")
	}
	total, max := 0.0, 0.0
	for i := range marks {
		if marks[i].Marks < 0 {
			marks[i].Marks = 0
		}
		if marks[i].MaxMarks < 0 {
			marks[i].MaxMarks = 0
		}
		if marks[i].MaxMarks > 0 && marks[i].Marks > marks[i].MaxMarks {
			return ExpertReview{}, fmt.Errorf("billing: question %d exceeds its maximum", marks[i].QuestionNumber)
		}
		total += marks[i].Marks
		max += marks[i].MaxMarks
	}
	review.Marks = marks
	review.ProposedTotal = math.Round(total*100) / 100
	review.MaxTotal = math.Round(max*100) / 100
	review.Decision = decision
	review.Notes = notes
	review.Status = ReviewSubmitted
	review.SubmittedAt = s.stamp()
	review.UpdatedAt = s.stamp()
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: expertUserID, Action: "expert_review.submitted",
		TargetType: "expert_review", TargetID: review.ID, TenantID: review.TenantID,
		Detail: fmt.Sprintf("Expert submitted %.2f/%.2f", review.ProposedTotal, review.MaxTotal),
	})
	s.notifyUser(review.TenantID, review.RequestedBy, "Expert review ready",
		"Your expert review is ready to accept or reject.")
	return review, nil
}

// AcceptExpertReview consumes the reserved credit and closes the review.
func (s *Service) AcceptExpertReview(reviewID, actorUserID, note string) (ExpertReview, error) {
	review, ok := s.store.ExpertReviewByID(reviewID)
	if !ok {
		return ExpertReview{}, ErrNotFound
	}
	if review.Status != ReviewSubmitted {
		return ExpertReview{}, fmt.Errorf("billing: only a submitted review can be accepted")
	}
	if err := s.ConsumeReservation(review.ReservationID, "expert review accepted"); err != nil {
		return ExpertReview{}, err
	}
	review.Status = ReviewAccepted
	review.CompletedAt = s.stamp()
	review.TeacherNote = note
	review.UpdatedAt = s.stamp()
	if review.ReservationID != "" && review.ReservationID != "exempt" {
		if r, ok := s.store.ReservationByID(review.ReservationID); ok {
			review.CreditsCharged = r.Quantity
		}
	}
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: actorUserID, Action: "expert_review.accepted",
		TargetType: "expert_review", TargetID: review.ID, TenantID: review.TenantID,
		Detail: "Teacher accepted the expert review; one credit consumed",
	})
	return review, nil
}

// RejectExpertReview releases the hold and closes the review.
func (s *Service) RejectExpertReview(reviewID, actorUserID, reason string) (ExpertReview, error) {
	review, ok := s.store.ExpertReviewByID(reviewID)
	if !ok {
		return ExpertReview{}, ErrNotFound
	}
	if review.Status != ReviewSubmitted && review.Status != ReviewAssigned && review.Status != ReviewInReview {
		return ExpertReview{}, fmt.Errorf("billing: this review can no longer be rejected")
	}
	if err := s.ReleaseReservation(review.ReservationID, "expert review rejected"); err != nil {
		return ExpertReview{}, err
	}
	review.Status = ReviewRejected
	review.CompletedAt = s.stamp()
	review.TeacherNote = reason
	review.UpdatedAt = s.stamp()
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: actorUserID, Action: "expert_review.rejected",
		TargetType: "expert_review", TargetID: review.ID, TenantID: review.TenantID,
		Reason: reason, Detail: "Teacher rejected the review; credit released",
	})
	return review, nil
}

// CancelExpertReview cancels a request before it is accepted.
func (s *Service) CancelExpertReview(reviewID, actorUserID string) (ExpertReview, error) {
	review, ok := s.store.ExpertReviewByID(reviewID)
	if !ok {
		return ExpertReview{}, ErrNotFound
	}
	switch review.Status {
	case ReviewAccepted, ReviewRejected, ReviewCancelled, ReviewExpired:
		return review, nil
	}
	if err := s.ReleaseReservation(review.ReservationID, "expert review cancelled"); err != nil {
		return ExpertReview{}, err
	}
	review.Status = ReviewCancelled
	review.CompletedAt = s.stamp()
	review.UpdatedAt = s.stamp()
	if err := s.store.SaveExpertReview(review); err != nil {
		return ExpertReview{}, err
	}
	s.Audit(BillingAudit{
		ActorUserID: actorUserID, Action: "expert_review.cancelled",
		TargetType: "expert_review", TargetID: review.ID, TenantID: review.TenantID,
		Detail: "Review cancelled; credit released",
	})
	return review, nil
}

// ExpireOverdueReviews releases the hold on reviews past their SLA and marks
// them expired.
func (s *Service) ExpireOverdueReviews() int {
	n := 0
	for _, review := range s.store.OverdueExpertReviews(s.stamp()) {
		if err := s.ReleaseReservation(review.ReservationID, "expert review SLA expired"); err != nil {
			continue
		}
		review.Status = ReviewExpired
		review.CompletedAt = s.stamp()
		review.UpdatedAt = s.stamp()
		if err := s.store.SaveExpertReview(review); err != nil {
			continue
		}
		s.notifyUser(review.TenantID, review.RequestedBy, "Expert review expired",
			"The review passed its service window, so your credit was returned. Please request another review.")
		n++
	}
	return n
}

func noteSuffix(note string) string {
	if strings.TrimSpace(note) == "" {
		return ""
	}
	return ": " + note
}
