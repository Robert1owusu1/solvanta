package httpapi

import "testing"

func TestCSVCellsCannotBecomeFormulas(t *testing.T) {
	for _, in := range []string{"=HYPERLINK(\"http://x\")", "+1+1", "-2+3", "@SUM(A1)", "\t=cmd"} {
		got := csvCell(in)
		if got == in || got == "" || got[0] != '\'' {
			t.Errorf("csvCell(%q) = %q, want a quoted cell", in, got)
		}
	}
	if got := csvCell("Kojo Owusu"); got != "Kojo Owusu" {
		t.Errorf("ordinary name changed: %q", got)
	}
}
