package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Retail POS (parity Phase 6c).
//
// The counter sells from the Phase 6b catalogue and stock ledger: a sale's
// stock-out rows and its till movement are written in one transaction by the
// store, so the shelf and the drawer cannot disagree. Line prices and line
// discounts come from the catalogue; a basket promotion (retail/discounts)
// then reduces the whole sale once its minimum is met. The client sends
// products and quantities only.

// retailManagers configure promotions, read the drawer and export sales:
// leaders and the bursar.
var retailManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant,
}

// retailWriters run the counter: leaders, the bursar and support staff.
var retailWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant, domain.RoleStaff,
}

// retailReaders may read the sales register. The education authority is an
// observer: it may look, never take money or move stock.
var retailReaders = append([]string{domain.RoleEduAuthority}, retailWriters...)

func isRetailMethod(method string) bool {
	switch method {
	case domain.InventoryMethodCash, domain.InventoryMethodMoMo,
		domain.InventoryMethodBank, domain.InventoryMethodOther:
		return true
	}
	return false
}

// --- discount catalogue ----------------------------------------------------

func (s *Server) listRetailDiscounts(c *gin.Context) {
	active := strings.TrimSpace(c.Query("active"))
	out := make([]domain.RetailDiscount, 0)
	for _, d := range s.db(c).RetailDiscounts() {
		if active != "" {
			want := active == "true" || active == "1"
			if d.Active != want {
				continue
			}
		}
		out = append(out, d)
	}
	sendJSON(c, out)
}

type retailDiscountBody struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Value       int    `json:"value"`
	MinSubtotal int    `json:"minSubtotal"`
	Active      *bool  `json:"active"`
	StartsAt    string `json:"startsAt"`
	EndsAt      string `json:"endsAt"`
}

func (s *Server) saveRetailDiscount(c *gin.Context) {
	var body retailDiscountBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Kind = strings.TrimSpace(body.Kind)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	switch body.Kind {
	case domain.RetailDiscountPercent:
		if body.Value <= 0 || body.Value > 100 {
			fail(c, http.StatusBadRequest, "a percentage must be between 1 and 100")
			return
		}
	case domain.RetailDiscountAmount:
		if body.Value <= 0 {
			fail(c, http.StatusBadRequest, "an amount must be greater than zero")
			return
		}
	default:
		fail(c, http.StatusBadRequest, "kind must be percent or amount")
		return
	}
	if body.MinSubtotal < 0 {
		fail(c, http.StatusBadRequest, "minSubtotal cannot be negative")
		return
	}
	startsAt := strings.TrimSpace(body.StartsAt)
	endsAt := strings.TrimSpace(body.EndsAt)
	if startsAt != "" && !isISODate(startsAt) {
		fail(c, http.StatusBadRequest, "startsAt must be a yyyy-MM-dd date")
		return
	}
	if endsAt != "" && !isISODate(endsAt) {
		fail(c, http.StatusBadRequest, "endsAt must be a yyyy-MM-dd date")
		return
	}
	if startsAt != "" && endsAt != "" && endsAt < startsAt {
		fail(c, http.StatusBadRequest, "endsAt cannot be before startsAt")
		return
	}

	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		id = strings.TrimSpace(body.ID)
	}
	for _, existing := range s.db(c).RetailDiscounts() {
		if existing.ID != id && strings.EqualFold(existing.Name, body.Name) {
			fail(c, http.StatusConflict,
				"A retail discount named "+body.Name+" already exists")
			return
		}
	}

	d := domain.RetailDiscount{Name: body.Name, Kind: body.Kind,
		Value: body.Value, MinSubtotal: body.MinSubtotal, Active: true,
		StartsAt: startsAt, EndsAt: endsAt}
	if id != "" {
		if existing, ok := s.db(c).RetailDiscountByID(id); ok {
			d = existing
			d.Name = body.Name
			d.Kind = body.Kind
			d.Value = body.Value
			d.MinSubtotal = body.MinSubtotal
			d.StartsAt = startsAt
			d.EndsAt = endsAt
		} else {
			d.ID = id
			d.CreatedAt = now()
		}
	} else {
		d.ID = newID("RDSC")
		d.CreatedAt = now()
	}
	if body.Active != nil {
		d.Active = *body.Active
	}
	d.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveRetailDiscount(d)) {
		return
	}
	s.audit(c, "retail.discount.save", d.ID,
		"Saved retail discount "+d.Name+" ("+itoa(d.Value)+" "+d.Kind+")", "")
	sendJSON(c, d)
}

func (s *Server) deleteRetailDiscount(c *gin.Context) {
	d, ok := s.db(c).RetailDiscountByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Retail discount not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteRetailDiscount(d.ID)) {
		return
	}
	s.audit(c, "retail.discount.delete", d.ID, "Deleted retail discount "+d.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- sales -----------------------------------------------------------------

func (s *Server) listRetailSales(c *gin.Context) {
	studentID := strings.TrimSpace(c.Query("studentId"))
	method := strings.TrimSpace(c.Query("method"))
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	out := make([]domain.RetailSale, 0)
	for _, sale := range s.db(c).RetailSales() {
		if studentID != "" && sale.StudentID != studentID {
			continue
		}
		if method != "" && sale.Method != method {
			continue
		}
		day := sale.At
		if len(day) > 10 {
			day = day[:10]
		}
		if from != "" && day < from {
			continue
		}
		if to != "" && day > to {
			continue
		}
		out = append(out, sale)
	}
	sendJSON(c, out)
}

func (s *Server) retailSaleDetail(c *gin.Context) {
	sale, ok := s.db(c).RetailSaleByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Sale not found")
		return
	}
	sendJSON(c, sale)
}

type retailSaleLineBody struct {
	ProductID string `json:"productId"`
	Quantity  int    `json:"quantity"`
}

type retailSaleBody struct {
	ID         string               `json:"id"`
	Reference  string               `json:"reference"`
	Note       string               `json:"note"`
	Customer   string               `json:"customer"`
	StudentID  string               `json:"studentId"`
	Method     string               `json:"method"`
	AmountPaid int                  `json:"amountPaid"`
	Lines      []retailSaleLineBody `json:"lines"`
}

// sellRetail posts one counter sale. The catalogue decides each line's price
// and line discount; the best live basket promotion decides the sale-level
// reduction; and the sale, its stock-out rows and its till entry are one
// write. A replayed sale id returns the original sale, not a second one.
func (s *Server) sellRetail(c *gin.Context) {
	var body retailSaleBody
	if !bind(c, &body) {
		return
	}
	if len(body.Lines) == 0 {
		fail(c, http.StatusBadRequest, "lines is required")
		return
	}
	if len(body.Lines) > 100 {
		fail(c, http.StatusBadRequest, "at most 100 lines per sale")
		return
	}
	method := strings.TrimSpace(body.Method)
	if method == "" {
		method = domain.InventoryMethodCash
	}
	if !isRetailMethod(method) {
		fail(c, http.StatusBadRequest, "method must be cash, momo, bank or other")
		return
	}
	if body.AmountPaid < 0 {
		fail(c, http.StatusBadRequest, "amountPaid cannot be negative")
		return
	}
	if body.StudentID != "" {
		if _, ok := s.db(c).StudentByID(strings.TrimSpace(body.StudentID)); !ok {
			fail(c, http.StatusBadRequest, "Unknown student "+body.StudentID)
			return
		}
	}

	saleID := strings.TrimSpace(body.ID)
	if saleID != "" {
		if existing, ok := s.db(c).RetailSaleByID(saleID); ok {
			sendJSON(c, existing)
			return
		}
	} else {
		saleID = newID("RTLS")
	}

	products := s.db(c).InventoryProducts()
	groups := s.db(c).InventoryGroups()
	lineRules := s.db(c).InventoryDiscounts()
	promos := s.db(c).RetailDiscounts()
	date := today()

	lines := make([]domain.InventorySaleLine, 0, len(body.Lines))
	stock := make([]domain.InventoryMovement, 0, len(body.Lines))
	seen := map[string]bool{}
	for _, in := range body.Lines {
		productID := strings.TrimSpace(in.ProductID)
		if productID == "" {
			fail(c, http.StatusBadRequest, "every line needs a productId")
			return
		}
		if in.Quantity <= 0 {
			fail(c, http.StatusBadRequest, "every line needs a positive quantity")
			return
		}
		if seen[productID] {
			fail(c, http.StatusBadRequest,
				"product "+productID+" appears on more than one line")
			return
		}
		seen[productID] = true
		var product domain.InventoryProduct
		found := false
		for _, p := range products {
			if p.ID == productID {
				product, found = p, true
				break
			}
		}
		if !found {
			fail(c, http.StatusBadRequest, "Unknown product "+productID)
			return
		}
		if !product.Active {
			fail(c, http.StatusConflict, product.Name+" is not on sale")
			return
		}
		lineSubtotal := product.SalePrice * in.Quantity
		pct := 0
		if best, ok := domain.BestDiscount(product, groups, lineRules, date); ok {
			pct = best.Percent
		}
		line := domain.InventorySaleLine{
			ProductID: product.ID, ProductName: product.Name,
			Quantity: in.Quantity, UnitPrice: product.SalePrice,
			DiscountPct: pct, Discount: domain.DiscountAmount(lineSubtotal, pct),
			CostPrice: product.CostPrice, MovementID: newID("IMV"),
		}
		line.Total = lineSubtotal - line.Discount
		lines = append(lines, line)
		stock = append(stock, domain.InventoryMovement{
			ID: line.MovementID, ProductID: product.ID,
			Direction: domain.InventoryDirectionOut, Quantity: in.Quantity,
			Reason: domain.InventoryReasonSale, Reference: saleID,
			RecordedBy: currentUser(c).Name, At: now(),
		})
	}

	sale := domain.RetailSale{
		ID: saleID, Reference: strings.TrimSpace(body.Reference),
		Note:      strings.TrimSpace(body.Note),
		Customer:  strings.TrimSpace(body.Customer),
		StudentID: strings.TrimSpace(body.StudentID),
		Lines:     lines, Method: method, Status: "completed",
		SoldBy: currentUser(c).Name, At: now(), CreatedAt: now(),
	}
	for _, line := range lines {
		sale.Subtotal += line.UnitPrice * line.Quantity
		sale.LineDiscount += line.Discount
	}
	afterLines := sale.Subtotal - sale.LineDiscount
	if _, amount, ok := domain.RetailBasketDiscount(promos, afterLines, date); ok {
		sale.BasketDiscount = amount
	}
	sale.Discount = sale.LineDiscount + sale.BasketDiscount
	sale.Total = sale.Subtotal - sale.Discount

	paid := body.AmountPaid
	if paid == 0 {
		paid = sale.Total
	}
	if paid < sale.Total {
		fail(c, http.StatusBadRequest, "Amount paid is less than the total")
		return
	}
	sale.AmountPaid = paid
	sale.Change = paid - sale.Total

	till := domain.RetailTillMovement{
		ID: newID("RTIL"), SaleID: sale.ID, Direction: domain.RetailDirectionIn,
		Method: method, Amount: sale.Total, Reference: sale.ID,
		RecordedBy: currentUser(c).Name, At: sale.At,
	}
	sale.TillMovementID = till.ID

	if err := s.db(c).SaveRetailSale(sale, stock, till); err != nil {
		s.retailWriteError(c, err)
		return
	}
	for i := range sale.Lines {
		sale.Lines[i].StockAfterSale = domain.SummariseInventory(
			s.db(c).InventoryMovementsForProduct(sale.Lines[i].ProductID)).Stock
	}
	s.audit(c, "retail.sale", sale.ID,
		"Sold "+itoa(len(sale.Lines))+" line(s) for "+itoa(sale.Total)+
			" GHS to the till", method)
	sendCreated(c, sale)
}

// retailWriteError maps a store write failure to the honest answer: a stock
// conflict is a 409 and anything else is a 500.
func (s *Server) retailWriteError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, store.ErrInsufficientStock):
		fail(c, http.StatusConflict, "Not enough stock on the shelf for this sale")
	case errors.Is(err, store.ErrRetailTillExists):
		fail(c, http.StatusConflict, "This till movement was already recorded")
	case errors.Is(err, store.ErrInventoryMovementExists):
		fail(c, http.StatusConflict, "This stock movement was already recorded")
	default:
		writeFailed(c, err)
	}
}

// --- drawer ----------------------------------------------------------------

func (s *Server) retailTill(c *gin.Context) {
	sendJSON(c, domain.SummariseRetailTill(
		s.db(c).RetailTillMovements(), s.db(c).RetailSales()))
}

// --- export ----------------------------------------------------------------

func (s *Server) exportRetailSales(c *gin.Context) {
	w := csvHeader(c, "retail-sales.csv")
	_ = w.Write([]string{"Sale", "Reference", "Customer", "Student", "Lines",
		"Subtotal", "Line discount", "Basket discount", "Total", "Method",
		"Paid", "Change", "Sold by", "At"})
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	method := strings.TrimSpace(c.Query("method"))
	for _, sale := range s.db(c).RetailSales() {
		day := sale.At
		if len(day) > 10 {
			day = day[:10]
		}
		if from != "" && day < from {
			continue
		}
		if to != "" && day > to {
			continue
		}
		if method != "" && sale.Method != method {
			continue
		}
		_ = w.Write([]string{sale.ID, sale.Reference, sale.Customer,
			sale.StudentID, itoa(len(sale.Lines)), itoa(sale.Subtotal),
			itoa(sale.LineDiscount), itoa(sale.BasketDiscount),
			itoa(sale.Total), sale.Method, itoa(sale.AmountPaid),
			itoa(sale.Change), sale.SoldBy, sale.At})
	}
	w.Flush()
}
