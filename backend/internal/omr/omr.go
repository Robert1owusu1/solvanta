// Package omr reads filled bubbles from a printed answer sheet.
//
// This is deliberately not the handwriting OCR pipeline in internal/ocr. A
// bubble sheet is printed from a template that fixes where every circle sits,
// so reading it is a geometry problem: sample each circle, compare how much of
// it is dark, and pick the filled option. There is no language model and no
// guess at a character — a circle that is neither clearly filled nor clearly
// empty is reported as ambiguous and sent to a person.
//
// The reader works on the template's A4/200-DPI pixel box. A scan or a
// page-filling photo is scaled back into that box; a page whose proportions
// are not a portrait A4 sheet is refused rather than misread, because the
// bubble positions would no longer mean anything.
package omr

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register the formats a scan or phone photo arrives in
	_ "image/png"
	"math"

	"solvanta/backend/internal/domain"
)

// ErrGeometry is returned when the page cannot be a bubble sheet printed from
// the template: wrong proportions or orientation. The job fails with a message
// a person can act on (rescan the page), rather than producing answers read
// from the wrong places.
var ErrGeometry = errors.New("the page is not an A4 bubble sheet")

const (
	// A bubble counts as filled when at least this share of its area is dark.
	fillThreshold = 0.34
	// The winner must beat the runner-up by this much, or the row is
	// ambiguous: one stray mark beside a filled circle must not flip an answer.
	decideMargin = 0.16
	// Luminance below this is ink. The sheet is printed on white paper, so the
	// threshold is generous enough for pencil and a greyish scan.
	darkLuma = 130
	// aspectTolerance is how far a page may be from A4 portrait proportions
	// (√2) and still be scaled into the template box.
	aspectTolerance = 0.12
)

// Decode reads an encoded image (JPEG or PNG) into pixels.
func Decode(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("the sheet is not a readable image: %w", err)
	}
	return img, nil
}

// Read samples every bubble on the grid and returns the options it is sure
// about. Questions with no clearly filled bubble and questions with two
// competing marks are listed, not guessed.
func Read(img image.Image, grid domain.OmrGrid) (domain.OmrReading, error) {
	reading := domain.OmrReading{Answers: map[string]string{}}
	if problem := grid.Problem(); problem != "" {
		return reading, errors.New(problem)
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return reading, ErrGeometry
	}
	aspect := float64(width) / float64(height)
	expected := float64(domain.OmrSheetWidthPx) / float64(domain.OmrSheetHeightPx)
	if math.Abs(aspect-expected)/expected > aspectTolerance {
		return reading, ErrGeometry
	}

	sx := float64(width) / float64(domain.OmrSheetWidthPx)
	sy := float64(height) / float64(domain.OmrSheetHeightPx)
	// A circle printed round stays round only if the page has the template's
	// proportions, which the check above enforces; the mean scale is used so a
	// sub-percent stretch does not shrink the sampled area.
	scale := (sx + sy) / 2
	radius := float64(grid.BubbleRadiusPx) * scale
	options := grid.Columns()

	fillSum := 0.0
	for row := 0; row < grid.Rows; row++ {
		question := row + 1
		best, second := -1.0, -1.0
		bestCol := -1
		for col := 0; col < grid.Cols; col++ {
			cx, cy := grid.Center(row, col)
			fill := darkShare(img, bounds,
				float64(cx)*sx, float64(cy)*sy, radius)
			if fill > best {
				second = best
				best, bestCol = fill, col
			} else if fill > second {
				second = fill
			}
		}
		switch {
		case best < fillThreshold:
			reading.Blanks = append(reading.Blanks, question)
		case bestCol < 0 || best-second < decideMargin:
			reading.Ambiguous = append(reading.Ambiguous, question)
		default:
			reading.Answers[questionKey(question)] = options[bestCol]
			reading.Read++
			fillSum += best
		}
	}

	// Confidence is the share of questions the reader could decide, weighted by
	// how solidly the chosen bubbles were filled. A page of clear marks scores
	// near 100; a page of faint ones sends more rows to review.
	if grid.Rows > 0 {
		reading.Confidence = int(math.Round(
			(fillSum / float64(grid.Rows)) * 100))
	}
	if reading.Blanks == nil {
		reading.Blanks = []int{}
	}
	if reading.Ambiguous == nil {
		reading.Ambiguous = []int{}
	}
	if reading.Read == 0 {
		return reading, fmt.Errorf("%w: no bubble could be read", ErrGeometry)
	}
	return reading, nil
}

// darkShare is the fraction of pixels inside the bubble that are inked.
func darkShare(img image.Image, bounds image.Rectangle, cx, cy, radius float64) float64 {
	area := 0
	dark := 0
	minX := int(math.Floor(cx - radius))
	maxX := int(math.Ceil(cx + radius))
	minY := int(math.Floor(cy - radius))
	maxY := int(math.Ceil(cy + radius))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			if dx*dx+dy*dy > radius*radius {
				continue
			}
			px := bounds.Min.X + x
			py := bounds.Min.Y + y
			if !image.Pt(px, py).In(bounds) {
				continue
			}
			area++
			if luma(img.At(px, py)) < darkLuma {
				dark++
			}
		}
	}
	if area == 0 {
		return 0
	}
	return float64(dark) / float64(area)
}

// luma is the perceptual brightness of a pixel, 0 (black) to 255 (white).
func luma(c interface{ RGBA() (r, g, b, a uint32) }) float64 {
	r, g, b, _ := c.RGBA()
	return 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
}

// questionKey is the question number as the answer key stores it.
func questionKey(question int) string {
	return fmt.Sprintf("%d", question)
}
