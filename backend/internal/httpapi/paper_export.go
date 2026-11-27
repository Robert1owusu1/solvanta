package httpapi

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Printable examination paper and personalized answer sheet.
//
// The paper is the school's own exam document: branding, title, instructions,
// question numbers, marks and answer space. The answer sheet carries the
// student's identity and a unique submission id in a Code 39 barcode, so a
// scanned page can be tied back to the correct paper without handwriting the
// student's name into an OCR prompt. Neither document contains the answer key.

func examPaperPDF(st interface {
	School() domain.School
}, a domain.Assessment) ([]byte, error) {
	if len(a.Questions) == 0 {
		return nil, fmt.Errorf("this assessment has no questions to print")
	}
	school := st.School()
	doc := newPDF()
	if school.Name != "" {
		doc.heading(school.Name)
	}
	if school.Motto != "" {
		doc.line("%s", school.Motto)
	}
	doc.blank()
	doc.heading("EXAMINATION PAPER")
	doc.subheading(a.Title)
	doc.line("Subject: %s    Class: %s    Date: %s", domain.SubjectName(a.SubjectID), a.ClassID, a.Date)
	doc.line("Total marks: %s    Questions: %d", formatMarks(a.EffectiveTotal()), len(a.Questions))
	doc.blank()
	doc.subheading("INSTRUCTIONS")
	doc.line("Answer all questions in the spaces provided.")
	doc.line("Write your name and admission number on every page.")
	doc.line("Show all working where marks are awarded for method.")
	doc.line("The marks for each question are shown in brackets.")
	doc.blank()

	for i, q := range a.Questions {
		doc.subheading(fmt.Sprintf("Question %d  (%s mark%s)", i+1, formatMarks(q.Marks), plural(q.Marks)))
		doc.text(q.Stem)
		if len(q.Options) > 0 {
			for _, opt := range q.Options {
				doc.line("    ( ) %s", opt)
			}
		}
		for k := 0; k < answerLines(q); k++ {
			doc.blank()
		}
		doc.blank()
	}
	doc.line("END OF PAPER")
	doc.stampPageNumbers()
	return doc.bytes(), nil
}

func answerSheetPDF(school domain.School, a domain.Assessment, student domain.Student, submissionID string) []byte {
	doc := newPDF()
	if school.Name != "" {
		doc.heading(school.Name)
	}
	if school.Motto != "" {
		doc.line("%s", school.Motto)
	}
	doc.blank()
	doc.heading("ANSWER SHEET")
	doc.subheading(a.Title)
	doc.line("Subject: %s    Class: %s    Date: %s", domain.SubjectName(a.SubjectID), a.ClassID, a.Date)
	doc.line("Student: %s    Admission no: %s", student.FullName(), student.AdmissionNo)
	doc.line("Total marks: %s    Questions: %d", formatMarks(a.EffectiveTotal()), len(a.Questions))
	doc.blank()
	doc.line("Submission code: %s", submissionID)
	// Reserve space below the header for the barcode, then continue the
	// flowing text after it. The barcode carries only this submission id.
	y := doc.y - 10
	drawCode39(doc, pdfMargin, y, 0.55, 34, submissionID)
	doc.y = y - 46
	doc.text("Scan this barcode to identify the paper. Do not write over it.")
	doc.blank()
	doc.subheading("CANDIDATE DECLARATION")
	doc.line("I confirm that this is my own work.")
	doc.line("Signature: ______________________________________    Date: ________________")
	doc.blank()

	for i, q := range a.Questions {
		doc.subheading(fmt.Sprintf("Question %d  (%s mark%s)", i+1, formatMarks(q.Marks), plural(q.Marks)))
		if len(q.Options) > 0 {
			for _, opt := range q.Options {
				doc.line("    ( ) %s", opt)
			}
		}
		doc.line("Answer:")
		for k := 0; k < answerLines(q); k++ {
			doc.blank()
		}
		doc.blank()
	}
	doc.line("END OF ANSWER SHEET")
	doc.stampPageNumbers()
	return doc.bytes()
}

func answerLines(q domain.Question) int {
	switch q.Type {
	case domain.QTypeEssay:
		return 12
	case domain.QTypeStructured, domain.QTypePractical:
		return 8
	case domain.QTypeMath:
		return 6
	case domain.QTypeShortAnswer:
		return 4
	default:
		return 2
	}
}

func plural(v float64) string {
	if v == 1 {
		return ""
	}
	return "s"
}

func (s *Server) assessmentPaperPDF(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only print papers for your own class")
		return
	}
	data, err := examPaperPDF(s.db(c), a)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(c, "assessment.paper.print", a.ID, "Printed examination paper for "+a.Title, "")
	writePDF(c, "assessment-"+safeFilename(a.ID)+".pdf", data)
}

func (s *Server) studentAnswerSheetPDF(c *gin.Context) {
	a, ok := s.db(c).AssessmentByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Assessment not found")
		return
	}
	st, ok := s.db(c).StudentByID(c.Param("studentId"))
	if !ok || st.ClassID != a.ClassID {
		fail(c, http.StatusNotFound, "That student is not in this assessment's class")
		return
	}
	u := currentUser(c)
	if !s.teacherCoversClass(c, u, a.ClassID) {
		fail(c, http.StatusForbidden, "You may only print sheets for your own class")
		return
	}
	sub, ok := s.db(c).SubmissionFor(a.ID, st.ID)
	if ok {
		if len(sub.Answers) > 0 || sub.Source == domain.SourceAI || sub.Source == domain.SourceManual {
			fail(c, http.StatusConflict, "This student already has a recorded result. Reopen the paper or use a fresh assessment.")
			return
		}
	} else {
		sub = domain.Submission{
			ID:           newID("SUB"),
			AssessmentID: a.ID,
			StudentID:    st.ID,
			ClassID:      st.ClassID,
			Date:         today(),
			Answers:      map[string]string{},
			TeacherMarks: map[string]float64{},
		}
		if writeFailed(c, s.db(c).SaveSubmission(sub)) {
			return
		}
		if saved, found := s.db(c).SubmissionFor(a.ID, st.ID); found {
			sub = saved
		}
	}
	data := answerSheetPDF(s.db(c).School(), a, st, sub.ID)
	s.audit(c, "assessment.answer_sheet.print", sub.ID,
		"Printed answer sheet for "+st.FullName()+" on "+a.Title, "")
	writePDF(c, "answer-sheet-"+safeFilename(st.AdmissionNo)+"-"+safeFilename(a.ID)+".pdf", data)
}

func writePDF(c *gin.Context, filename string, data []byte) {
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Data(http.StatusOK, "application/pdf", data)
}

func safeFilename(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "paper"
	}
	return out
}
