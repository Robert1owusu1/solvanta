package omr

import (
	"image"
	"image/color"
	"testing"

	"solvanta/backend/internal/domain"
)

// A bubble sheet is read by geometry, so the test draws the page it reads:
// white A4 at the template's pixel size, with discs inked at the template's
// bubble centres. Nothing here depends on a real scanner.

func testGrid() domain.OmrGrid {
	return domain.OmrGrid{
		Rows: 5, Cols: 4, BubbleRadiusPx: 10,
		StartX: 200, StartY: 400, StepX: 60, StepY: 60,
		Options: []string{"A", "B", "C", "D"},
	}
}

func blankSheet() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, domain.OmrSheetWidthPx, domain.OmrSheetHeightPx))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

// ink darkens a disc, or the left half of one when half is true.
func ink(img *image.RGBA, cx, cy, radius int, half bool) {
	for y := cy - radius; y <= cy+radius; y++ {
		for x := cx - radius; x <= cx+radius; x++ {
			if half && x > cx {
				continue
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			img.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
}

// mark pages one answer per question. A question absent from the map stays
// blank; "AB" fills both A and B to make the row ambiguous.
func markedSheet(grid domain.OmrGrid, marks map[int]string) *image.RGBA {
	img := blankSheet()
	colOf := map[string]int{}
	for i, o := range grid.Columns() {
		colOf[o] = i
	}
	for question, answer := range marks {
		row := question - 1
		if row < 0 || row >= grid.Rows {
			continue
		}
		if len(answer) == 2 {
			for i := 0; i < 2; i++ {
				col := colOf[string(answer[i])]
				cx, cy := grid.Center(row, col)
				ink(img, cx, cy, grid.BubbleRadiusPx, true)
			}
			continue
		}
		col, ok := colOf[answer]
		if !ok {
			continue
		}
		cx, cy := grid.Center(row, col)
		ink(img, cx, cy, grid.BubbleRadiusPx, false)
	}
	return img
}

func TestReadPicksTheFilledBubbleAndFlagsTheRest(t *testing.T) {
	grid := testGrid()
	reading, err := Read(markedSheet(grid, map[int]string{
		1: "A", 2: "C", 3: "B", 5: "BD", // 4 left blank, 5 double-marked
	}), grid)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := map[string]string{"1": "A", "2": "C", "3": "B"}
	if len(reading.Answers) != len(want) {
		t.Fatalf("answers = %v, want %v", reading.Answers, want)
	}
	for q, option := range want {
		if reading.Answers[q] != option {
			t.Errorf("question %s = %q, want %q", q, reading.Answers[q], option)
		}
	}
	if len(reading.Blanks) != 1 || reading.Blanks[0] != 4 {
		t.Errorf("blanks = %v, want [4]", reading.Blanks)
	}
	if len(reading.Ambiguous) != 1 || reading.Ambiguous[0] != 5 {
		t.Errorf("ambiguous = %v, want [5]", reading.Ambiguous)
	}
	if reading.Read != 3 {
		t.Errorf("read = %d, want 3", reading.Read)
	}
	if reading.Confidence <= 0 || reading.Confidence > 100 {
		t.Errorf("confidence = %d, want 1..100", reading.Confidence)
	}
}

func TestReadScalesAPhotoIntoTheTemplateBox(t *testing.T) {
	grid := testGrid()
	full := markedSheet(grid, map[int]string{1: "D", 2: "A", 3: "C", 4: "B", 5: "A"})

	// A scanner at half the template's resolution: same page, half the pixels.
	half := image.NewRGBA(image.Rect(0, 0, domain.OmrSheetWidthPx/2, domain.OmrSheetHeightPx/2))
	for y := 0; y < half.Bounds().Dy(); y++ {
		for x := 0; x < half.Bounds().Dx(); x++ {
			half.Set(x, y, full.At(x*2, y*2))
		}
	}
	reading, err := Read(half, grid)
	if err != nil {
		t.Fatalf("read half-size page: %v", err)
	}
	if reading.Read != 5 || len(reading.Blanks) != 0 || len(reading.Ambiguous) != 0 {
		t.Fatalf("half-size reading = %+v, want all five decided", reading)
	}
	if reading.Answers["5"] != "A" {
		t.Fatalf("question 5 = %q, want A", reading.Answers["5"])
	}
}

func TestReadRefusesAPageThatIsNotASheet(t *testing.T) {
	grid := testGrid()

	// An empty page has no bubbles to anchor a reading.
	if _, err := Read(blankSheet(), grid); err == nil {
		t.Fatal("a blank page must not produce a reading")
	}

	// A landscape photo has the wrong proportions for the portrait template;
	// scaling it would put the sampled circles in the wrong places.
	landscape := image.NewRGBA(image.Rect(0, 0, domain.OmrSheetHeightPx, domain.OmrSheetWidthPx))
	for i := range landscape.Pix {
		landscape.Pix[i] = 255
	}
	if _, err := Read(landscape, grid); err == nil {
		t.Fatal("a landscape page must be refused")
	}

	// A grid that runs off the page is a bad template, not a bad scan.
	bad := grid
	bad.StartX = domain.OmrSheetWidthPx
	if _, err := Read(blankSheet(), bad); err == nil {
		t.Fatal("an impossible grid must be refused")
	}
}

func TestDecodeRejectsNonImages(t *testing.T) {
	if _, err := Decode([]byte("not an image")); err == nil {
		t.Fatal("garbage must not decode as an image")
	}
}
