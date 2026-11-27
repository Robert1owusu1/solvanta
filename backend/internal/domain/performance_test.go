package domain

import "testing"

func f64(v float64) *float64 { return &v }

func TestPerformanceThresholdsComeFromTheSchool(t *testing.T) {
	def := DefaultGradingConfig("SCH-001").DefaultScheme()
	got := def.PerformanceThresholds()
	if got.OnTrackAt != 50 || got.CriticalBelow != 40 || got.Source != "default" {
		t.Fatalf("default thresholds = %+v", got)
	}

	withYearRules := def
	withYearRules.InterventionBelow = f64(60)
	withYearRules.RepeatBelow = f64(45)
	got = withYearRules.PerformanceThresholds()
	if got.OnTrackAt != 60 || got.CriticalBelow != 45 || got.Source != "schoolPolicy" {
		t.Fatalf("year-rule fallback = %+v", got)
	}

	own := def
	own.PerformanceOnTrackAt = f64(70)
	own.PerformanceCriticalBelow = f64(55)
	got = own.PerformanceThresholds()
	if got.OnTrackAt != 70 || got.CriticalBelow != 55 || got.Source != "performance" {
		t.Fatalf("school performance bands = %+v", got)
	}
	if lvl := own.PerformanceLevel(60); lvl != PerformanceNeedsSupport {
		t.Errorf("60 under 70/55 = %q", lvl)
	}
	if lvl := own.PerformanceLevel(80); lvl != PerformanceOnTrack {
		t.Errorf("80 under 70/55 = %q", lvl)
	}
	if lvl := own.PerformanceLevel(50); lvl != PerformanceCritical {
		t.Errorf("50 under 70/55 = %q", lvl)
	}
}

func TestEvaluatePerformanceExplainsItsBand(t *testing.T) {
	scheme := DefaultGradingConfig("SCH-001").DefaultScheme()

	tests := []struct {
		name     string
		average  float64
		hasData  bool
		subjects []PerformanceSubject
		want     string
	}{
		{
			name: "no marks is not a failure", hasData: false,
			want: PerformanceNoData,
		},
		{
			name: "overall pass", average: 80, hasData: true,
			subjects: []PerformanceSubject{{SubjectName: "Maths", Average: 85, HasData: true}},
			want:     PerformanceOnTrack,
		},
		{
			name: "overall below pass", average: 45, hasData: true,
			subjects: []PerformanceSubject{{SubjectName: "Maths", Average: 45, HasData: true}},
			want:     PerformanceNeedsSupport,
		},
		{
			name: "one weak subject asks for help without condemning", average: 65, hasData: true,
			subjects: []PerformanceSubject{
				{SubjectName: "Maths", Average: 34, HasData: true},
				{SubjectName: "English", Average: 72, HasData: true},
			},
			want: PerformanceNeedsSupport,
		},
		{
			name: "two critical subjects", average: 65, hasData: true,
			subjects: []PerformanceSubject{
				{SubjectName: "Maths", Average: 34, HasData: true},
				{SubjectName: "Science", Average: 30, HasData: true},
			},
			want: PerformanceCritical,
		},
		{
			name: "overall critical", average: 30, hasData: true,
			subjects: []PerformanceSubject{{SubjectName: "Maths", Average: 30, HasData: true}},
			want:     PerformanceCritical,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := scheme.EvaluatePerformance(tt.average, tt.hasData, tt.subjects)
			if got.Status != tt.want {
				t.Fatalf("status = %q, want %q (%+v)", got.Status, tt.want, got)
			}
			if got.Label == "" {
				t.Error("status has no label")
			}
			if tt.hasData && got.Grade == "" {
				t.Error("marked pupil has no grade")
			}
			if got.Status != PerformanceOnTrack && got.Status != PerformanceNoData && len(got.Reasons) == 0 {
				t.Errorf("status %q has no reasons", got.Status)
			}
		})
	}

	one := scheme.EvaluatePerformance(65, true, []PerformanceSubject{
		{SubjectName: "Maths", Average: 34, HasData: true},
	})
	if len(one.WeakSubjects) != 1 || one.WeakSubjects[0] != "Maths" {
		t.Errorf("weak subjects = %v", one.WeakSubjects)
	}
}

func TestAssessmentTypeLabel(t *testing.T) {
	if AssessmentTypeLabel(TypeClassTest) != "Class Test" {
		t.Error("class test label")
	}
	if AssessmentTypeLabel("newType") != "newType" {
		t.Error("unknown type should keep its key")
	}
}
