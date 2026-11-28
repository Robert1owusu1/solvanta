package billing

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"solvanta/backend/internal/domain"
)

// Pricing is pure: it takes the catalogue and the numbers the server has
// already counted and returns an integer number of pesewas. No function here
// reads a request body, so a client cannot influence the amount.

// AddCycle returns the end date of a period starting on start (yyyy-MM-dd).
// Monthly adds one calendar month; a school term adds three.
func AddCycle(start, cycle string) string {
	d, err := time.Parse("2006-01-02", start)
	if err != nil {
		return start
	}
	if cycle == domain.CycleTerm {
		return d.AddDate(0, 3, 0).Format("2006-01-02")
	}
	return d.AddDate(0, 1, 0).Format("2006-01-02")
}

// CycleDays is the nominal length of a cycle, used only for proration.
func CycleDays(cycle string) int {
	if cycle == domain.CycleTerm {
		return 91
	}
	return 30
}

// SubscriptionAmount prices a plan for a cycle and a server-counted number of
// billable students.
func SubscriptionAmount(plan domain.Plan, cycle string, billableStudents int) int {
	if billableStudents < 0 {
		billableStudents = 0
	}
	return domain.InvoiceAmount(plan, cycle, billableStudents)
}

// ProratedAmount is the unused portion of a period: full × remaining/total,
// rounded to the nearest pesewa. Used for an immediate upgrade, never for a
// downgrade (which takes effect at the next period).
func ProratedAmount(full, remainingDays, totalDays int) int {
	if full <= 0 || remainingDays <= 0 || totalDays <= 0 {
		return 0
	}
	if remainingDays > totalDays {
		remainingDays = totalDays
	}
	return int(math.Round(float64(full) * float64(remainingDays) / float64(totalDays)))
}

// DaysBetween counts whole days from a to b (b − a). Both are yyyy-MM-dd.
func DaysBetween(a, b string) int {
	start, err1 := time.Parse("2006-01-02", a)
	end, err2 := time.Parse("2006-01-02", b)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(end.Sub(start).Hours() / 24)
}

// PackAppliesTo reports whether a pack is sold to a workspace of kind. A
// school sees "school" and "both"; an independent workspace sees
// "independent" and "both".
func PackAppliesTo(pack TopupPack, kind string) bool {
	if !pack.Active {
		return false
	}
	if pack.Audience == "both" || pack.Audience == "" {
		return true
	}
	if kind == domain.PlanKindSchool {
		return pack.Audience == "school"
	}
	return pack.Audience == "independent"
}

// ValidatePack checks a pack before it is written to the catalogue. Prices are
// integers in pesewas and must be positive.
func ValidatePack(pack TopupPack) error {
	if strings.TrimSpace(pack.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if pack.CreditType != CreditAIMarking && pack.CreditType != CreditExpertReview {
		return fmt.Errorf("creditType must be %s or %s", CreditAIMarking, CreditExpertReview)
	}
	if pack.Credits <= 0 {
		return fmt.Errorf("credits must be greater than zero")
	}
	if pack.PricePesewas <= 0 {
		return fmt.Errorf("pricePesewas must be greater than zero")
	}
	switch pack.Audience {
	case "", "both", "school", "independent":
	default:
		return fmt.Errorf("audience must be independent, school or both")
	}
	return nil
}

// DunningOffsets parses a comma-separated day list ("1,3,5") into positive
// offsets, dropping duplicates and invalid values.
func DunningOffsets(days string) []int {
	seen := map[int]bool{}
	out := []int{}
	for _, part := range strings.Split(days, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n <= 0 || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// DueAt adds hours to a start timestamp (yyyy-MM-dd HH:mm).
func DueAt(start string, hours int) string {
	t, err := time.Parse("2006-01-02 15:04", start)
	if err != nil {
		t, err = time.Parse("2006-01-02", start)
		if err != nil {
			return start
		}
	}
	return t.Add(time.Duration(hours) * time.Hour).Format("2006-01-02 15:04")
}

// AddDays returns date plus days (yyyy-MM-dd).
func AddDays(date string, days int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}

// InvoiceNumber is deterministic per tenant and period, so a retried
// activation cannot create two invoices for the same month.
func InvoiceNumber(tenantID, periodStart string) string {
	clean := strings.NewReplacer("-", "", "/", "", " ", "").Replace(periodStart)
	return "INV-" + tenantID + "-" + clean
}
