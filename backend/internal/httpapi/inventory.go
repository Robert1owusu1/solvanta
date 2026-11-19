package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
	"solvanta/backend/internal/store"
)

// Inventory (parity Phase 6b).
//
// On-hand stock is never a column on a product: it is the fold of append-only
// inventory_movements rows. A batch and its opening receipt are one write, and
// a sale writes its stock-out rows in the same transaction as the sale, so a
// replayed sale cannot take the goods twice and two readers can never disagree
// about the shelf.
//
// Prices are computed here, never accepted from the client: a line's unit price
// is the catalogue price and its discount is the best active discount for that
// date. Money is whole GHS integers like fees and the canteen.

// inventoryManagers configure the catalogue, discounts and read the
// school-wide analytics: leaders and the bursar.
var inventoryManagers = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant,
}

// inventoryWriters run the counter: leaders, the bursar and support staff.
// Teachers do not touch stock.
var inventoryWriters = []string{
	domain.RoleSuperAdmin, domain.RoleSchoolAdmin, domain.RoleHeadteacher,
	domain.RoleAccountant, domain.RoleStaff,
}

// inventoryReaders may read the catalogue and the sales register. The
// education authority is an external observer — it may look, never move stock
// or take money — matching the client, which routes that role to the staff
// module grid.
var inventoryReaders = append([]string{domain.RoleEduAuthority}, inventoryWriters...)

// --- derived views ---------------------------------------------------------

// inventoryProductView fills a product's derived stock position and names from
// the movement fold and the catalogue. Derivation happens on every read, which
// is what keeps the shelf honest.
func (s *Server) inventoryProductView(c *gin.Context, p domain.InventoryProduct) domain.InventoryProduct {
	if p.CategoryID != "" {
		if cat, ok := s.db(c).InventoryCategoryByID(p.CategoryID); ok {
			p.CategoryName = cat.Name
		}
	}
	summary := domain.SummariseInventory(s.db(c).InventoryMovementsForProduct(p.ID))
	p.Stock = summary.Stock
	p.StockValue = summary.Stock * p.CostPrice
	p.LastMoved = summary.LastMoved
	switch {
	case p.Stock <= 0:
		p.Status = "out"
	case p.ReorderLevel > 0 && p.Stock <= p.ReorderLevel:
		p.Status = "low"
	default:
		p.Status = "ok"
	}
	return p
}

func (s *Server) inventoryBatchView(c *gin.Context, b domain.InventoryBatch) domain.InventoryBatch {
	if p, ok := s.db(c).InventoryProductByID(b.ProductID); ok {
		b.ProductName = p.Name
	}
	b.Quantity = domain.SummariseInventory(s.db(c).InventoryMovementsForBatch(b.ID)).Stock
	return b
}

func (s *Server) inventoryMovementsFor(c *gin.Context) []domain.InventoryMovement {
	return s.db(c).InventoryMovements()
}

// --- categories ------------------------------------------------------------

func (s *Server) listInventoryCategories(c *gin.Context) {
	out := s.db(c).InventoryCategories()
	active := strings.TrimSpace(c.Query("active"))
	if active != "" {
		want := active == "true" || active == "1"
		kept := make([]domain.InventoryCategory, 0, len(out))
		for _, cat := range out {
			if cat.Active == want {
				kept = append(kept, cat)
			}
		}
		out = kept
	}
	sendJSON(c, out)
}

type inventoryCategoryBody struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      *bool  `json:"active"`
}

func (s *Server) saveInventoryCategory(c *gin.Context) {
	var body inventoryCategoryBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	for _, existing := range s.db(c).InventoryCategories() {
		if existing.ID != body.ID && strings.EqualFold(existing.Name, body.Name) {
			fail(c, http.StatusConflict, "A category named "+body.Name+" already exists")
			return
		}
	}
	cat := domain.InventoryCategory{Name: body.Name,
		Description: strings.TrimSpace(body.Description), Active: true}
	if id := strings.TrimSpace(c.Param("id")); id != "" {
		body.ID = id
	}
	if body.ID != "" {
		if existing, ok := s.db(c).InventoryCategoryByID(body.ID); ok {
			cat = existing
			cat.Name = body.Name
			cat.Description = strings.TrimSpace(body.Description)
		} else {
			cat.ID = body.ID
			cat.CreatedAt = now()
		}
	} else {
		cat.ID = newID("ICAT")
		cat.CreatedAt = now()
	}
	if body.Active != nil {
		cat.Active = *body.Active
	}
	cat.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveInventoryCategory(cat)) {
		return
	}
	s.audit(c, "inventory.category.save", cat.ID, "Saved category "+cat.Name, "")
	sendJSON(c, cat)
}

func (s *Server) deleteInventoryCategory(c *gin.Context) {
	cat, ok := s.db(c).InventoryCategoryByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Category not found")
		return
	}
	for _, p := range s.db(c).InventoryProducts() {
		if p.CategoryID == cat.ID {
			fail(c, http.StatusConflict,
				"Products still use this category; move them first")
			return
		}
	}
	if writeFailed(c, s.db(c).DeleteInventoryCategory(cat.ID)) {
		return
	}
	s.audit(c, "inventory.category.delete", cat.ID, "Deleted category "+cat.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- products --------------------------------------------------------------

func (s *Server) listInventoryProducts(c *gin.Context) {
	categoryID := strings.TrimSpace(c.Query("categoryId"))
	q := strings.ToLower(strings.TrimSpace(c.Query("q")))
	status := strings.TrimSpace(c.Query("status"))
	active := strings.TrimSpace(c.Query("active"))

	out := make([]domain.InventoryProduct, 0)
	for _, p := range s.db(c).InventoryProducts() {
		if categoryID != "" && p.CategoryID != categoryID {
			continue
		}
		if active != "" {
			want := active == "true" || active == "1"
			if p.Active != want {
				continue
			}
		}
		p = s.inventoryProductView(c, p)
		if status != "" && p.Status != status {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) &&
			!strings.Contains(strings.ToLower(p.SKU), q) {
			continue
		}
		out = append(out, p)
	}
	sendJSON(c, out)
}

func (s *Server) inventoryProductDetail(c *gin.Context) {
	p, ok := s.db(c).InventoryProductByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Product not found")
		return
	}
	sendJSON(c, s.inventoryProductView(c, p))
}

type inventoryProductBody struct {
	ID           string `json:"id"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	CategoryID   string `json:"categoryId"`
	Unit         string `json:"unit"`
	CostPrice    int    `json:"costPrice"`
	SalePrice    int    `json:"salePrice"`
	ReorderLevel int    `json:"reorderLevel"`
	Active       *bool  `json:"active"`
}

func (s *Server) saveInventoryProduct(c *gin.Context) {
	var body inventoryProductBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.SKU = strings.TrimSpace(body.SKU)
	body.CategoryID = strings.TrimSpace(body.CategoryID)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	if body.CostPrice < 0 || body.SalePrice < 0 {
		fail(c, http.StatusBadRequest, "prices cannot be negative")
		return
	}
	if body.ReorderLevel < 0 {
		fail(c, http.StatusBadRequest, "reorderLevel cannot be negative")
		return
	}
	if body.CategoryID != "" {
		if _, ok := s.db(c).InventoryCategoryByID(body.CategoryID); !ok {
			fail(c, http.StatusBadRequest, "Unknown category "+body.CategoryID)
			return
		}
	}
	for _, existing := range s.db(c).InventoryProducts() {
		if body.SKU != "" && existing.ID != body.ID &&
			strings.EqualFold(existing.SKU, body.SKU) {
			fail(c, http.StatusConflict, "SKU "+body.SKU+" is already used")
			return
		}
	}

	p := domain.InventoryProduct{SKU: body.SKU, Name: body.Name,
		CategoryID: body.CategoryID, Unit: strings.TrimSpace(body.Unit),
		CostPrice: body.CostPrice, SalePrice: body.SalePrice,
		ReorderLevel: body.ReorderLevel, Active: true}
	if id := strings.TrimSpace(c.Param("id")); id != "" {
		body.ID = id
	}
	if body.ID != "" {
		if existing, ok := s.db(c).InventoryProductByID(body.ID); ok {
			p = existing
			p.SKU = body.SKU
			p.Name = body.Name
			p.CategoryID = body.CategoryID
			p.Unit = strings.TrimSpace(body.Unit)
			p.CostPrice = body.CostPrice
			p.SalePrice = body.SalePrice
			p.ReorderLevel = body.ReorderLevel
		} else {
			p.ID = body.ID
			p.CreatedAt = now()
		}
	} else {
		p.ID = newID("IPRD")
		p.CreatedAt = now()
	}
	if body.Active != nil {
		p.Active = *body.Active
	}
	p.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveInventoryProduct(p)) {
		return
	}
	s.audit(c, "inventory.product.save", p.ID, "Saved product "+p.Name, "")
	sendJSON(c, s.inventoryProductView(c, p))
}

func (s *Server) deleteInventoryProduct(c *gin.Context) {
	p, ok := s.db(c).InventoryProductByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Product not found")
		return
	}
	// Movements are the stock history and sale lines are what a family paid;
	// deleting the product would orphan both. Archiving keeps the audit.
	if len(s.db(c).InventoryMovementsForProduct(p.ID)) > 0 {
		fail(c, http.StatusConflict,
			"This product has stock history; archive it instead of deleting")
		return
	}
	for _, sale := range s.db(c).InventorySales() {
		for _, line := range sale.Lines {
			if line.ProductID == p.ID {
				fail(c, http.StatusConflict,
					"This product has sales history; archive it instead of deleting")
				return
			}
		}
	}
	if writeFailed(c, s.db(c).DeleteInventoryProduct(p.ID)) {
		return
	}
	s.audit(c, "inventory.product.delete", p.ID, "Deleted product "+p.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- batches ---------------------------------------------------------------

func (s *Server) listInventoryBatches(c *gin.Context) {
	productID := strings.TrimSpace(c.Query("productId"))
	out := make([]domain.InventoryBatch, 0)
	for _, b := range s.db(c).InventoryBatches() {
		if productID != "" && b.ProductID != productID {
			continue
		}
		out = append(out, s.inventoryBatchView(c, b))
	}
	sendJSON(c, out)
}

type inventoryBatchBody struct {
	ID         string `json:"id"`
	ProductID  string `json:"productId"`
	BatchNo    string `json:"batchNo"`
	UnitCost   int    `json:"unitCost"`
	ReceivedAt string `json:"receivedAt"`
	ExpiryDate string `json:"expiryDate"`
	Note       string `json:"note"`
	Quantity   int    `json:"quantity"`
}

// saveInventoryBatch receives a lot: the batch row and its opening stock-in
// movement are one write, so a batch can never exist without the goods it
// brought.
func (s *Server) saveInventoryBatch(c *gin.Context) {
	var body inventoryBatchBody
	if !bind(c, &body) {
		return
	}
	productID := strings.TrimSpace(body.ProductID)
	product, ok := s.db(c).InventoryProductByID(productID)
	if !ok {
		fail(c, http.StatusBadRequest, "Unknown product "+productID)
		return
	}
	quantity := body.Quantity
	if quantity <= 0 {
		fail(c, http.StatusBadRequest, "quantity must be greater than zero")
		return
	}
	if body.UnitCost < 0 {
		fail(c, http.StatusBadRequest, "unitCost cannot be negative")
		return
	}
	receivedAt := strings.TrimSpace(body.ReceivedAt)
	if receivedAt == "" {
		receivedAt = today()
	} else if !isISODate(receivedAt) {
		fail(c, http.StatusBadRequest, "receivedAt must be a yyyy-MM-dd date")
		return
	}
	expiry := strings.TrimSpace(body.ExpiryDate)
	if expiry != "" && !isISODate(expiry) {
		fail(c, http.StatusBadRequest, "expiryDate must be a yyyy-MM-dd date")
		return
	}
	batchNo := strings.TrimSpace(body.BatchNo)
	if batchNo == "" {
		batchNo = firstNonEmpty(strings.TrimSpace(body.ID), newID("IBT"))
	}
	b := domain.InventoryBatch{
		ID:        firstNonEmpty(strings.TrimSpace(body.ID), newID("IBT")),
		ProductID: product.ID, BatchNo: batchNo, UnitCost: body.UnitCost,
		ReceivedAt: receivedAt, ExpiryDate: expiry,
		Note: strings.TrimSpace(body.Note), CreatedAt: now(), UpdatedAt: now(),
	}
	mv := domain.InventoryMovement{
		ID: newID("IMV"), ProductID: product.ID, BatchID: b.ID,
		Direction: domain.InventoryDirectionIn, Quantity: quantity,
		Reason: domain.InventoryReasonReceipt, Reference: b.BatchNo,
		Note: "Opening receipt", RecordedBy: currentUser(c).Name, At: now(),
	}
	if writeFailed(c, s.db(c).SaveInventoryBatch(b, mv)) {
		return
	}
	s.audit(c, "inventory.batch.receive", b.ID,
		"Received "+itoa(quantity)+" "+product.Name+" ("+b.BatchNo+")", "")
	sendCreated(c, s.inventoryBatchView(c, b))
}

// --- movements -------------------------------------------------------------

type inventoryMovementBody struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
	BatchID   string `json:"batchId"`
	Direction string `json:"direction"`
	Quantity  int    `json:"quantity"`
	Reason    string `json:"reason"`
	Reference string `json:"reference"`
	Note      string `json:"note"`
}

// inventoryMovementFrom validates a movement against the catalogue and the
// direction its reason implies.
func (s *Server) inventoryMovementFrom(c *gin.Context, body inventoryMovementBody) (domain.InventoryMovement, string) {
	product, ok := s.db(c).InventoryProductByID(strings.TrimSpace(body.ProductID))
	if !ok {
		return domain.InventoryMovement{}, "unknown product"
	}
	reason := strings.TrimSpace(body.Reason)
	implied, ok := domain.InventoryReasonDirection(reason)
	if !ok && reason != domain.InventoryReasonAdjustment {
		return domain.InventoryMovement{}, "reason must be receipt, sale, issue, return, damage, transfer or adjustment"
	}
	direction := strings.TrimSpace(body.Direction)
	if implied != "" {
		if direction != "" && direction != implied {
			return domain.InventoryMovement{}, "direction " + direction + " contradicts reason " + reason
		}
		direction = implied
	} else if direction == "" {
		return domain.InventoryMovement{}, "direction is required for an adjustment"
	}
	if direction != domain.InventoryDirectionIn && direction != domain.InventoryDirectionOut {
		return domain.InventoryMovement{}, "direction must be in or out"
	}
	if body.Quantity <= 0 {
		return domain.InventoryMovement{}, "quantity must be greater than zero"
	}
	batchID := strings.TrimSpace(body.BatchID)
	if batchID != "" {
		batch, ok := s.db(c).InventoryBatchByID(batchID)
		if !ok {
			return domain.InventoryMovement{}, "unknown batch"
		}
		if batch.ProductID != product.ID {
			return domain.InventoryMovement{}, "batch belongs to another product"
		}
	}
	return domain.InventoryMovement{
		ID:        firstNonEmpty(strings.TrimSpace(body.ID), newID("IMV")),
		ProductID: product.ID, BatchID: batchID, Direction: direction,
		Quantity: body.Quantity, Reason: reason,
		Reference:  strings.TrimSpace(body.Reference),
		Note:       strings.TrimSpace(body.Note),
		RecordedBy: currentUser(c).Name, At: now(),
	}, ""
}

func (s *Server) listInventoryMovements(c *gin.Context) {
	productID := strings.TrimSpace(c.Query("productId"))
	batchID := strings.TrimSpace(c.Query("batchId"))
	reason := strings.TrimSpace(c.Query("reason"))
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	out := make([]domain.InventoryMovement, 0)
	for _, m := range s.inventoryMovementsFor(c) {
		if productID != "" && m.ProductID != productID {
			continue
		}
		if batchID != "" && m.BatchID != batchID {
			continue
		}
		if reason != "" && m.Reason != reason {
			continue
		}
		day := m.At
		if len(day) > 10 {
			day = day[:10]
		}
		if from != "" && day < from {
			continue
		}
		if to != "" && day > to {
			continue
		}
		out = append(out, m)
	}
	sendJSON(c, out)
}

func (s *Server) createInventoryMovement(c *gin.Context) {
	var body inventoryMovementBody
	if !bind(c, &body) {
		return
	}
	mv, msg := s.inventoryMovementFrom(c, body)
	if msg != "" {
		fail(c, http.StatusBadRequest, msg)
		return
	}
	if err := s.db(c).SaveInventoryMovement(mv); err != nil {
		s.inventoryWriteError(c, err)
		return
	}
	s.audit(c, "inventory.movement."+mv.Reason, mv.ID,
		mv.Direction+" "+itoa(mv.Quantity)+" of "+mv.ProductID, mv.Reference)
	sendCreated(c, mv)
}

// inventoryWriteError maps a store write failure to the honest answer: a stock
// or batch conflict is a 409, anything else is a 500.
func (s *Server) inventoryWriteError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, store.ErrInsufficientStock):
		fail(c, http.StatusConflict, "Not enough stock on the shelf for this movement")
	case errors.Is(err, store.ErrInventoryBatchProduct):
		fail(c, http.StatusConflict, "The batch belongs to another product")
	case errors.Is(err, store.ErrInventoryMovementExists):
		fail(c, http.StatusConflict, "This movement was already recorded")
	default:
		writeFailed(c, err)
	}
}

// --- groups ----------------------------------------------------------------

func (s *Server) listInventoryGroups(c *gin.Context) {
	sendJSON(c, s.db(c).InventoryGroups())
}

type inventoryGroupBody struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	ProductIDs  []string `json:"productIds"`
	DiscountPct int      `json:"discountPct"`
	Active      *bool    `json:"active"`
}

func (s *Server) saveInventoryGroup(c *gin.Context) {
	var body inventoryGroupBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	if body.DiscountPct < 0 || body.DiscountPct > 100 {
		fail(c, http.StatusBadRequest, "discountPct must be between 0 and 100")
		return
	}
	ids := make([]string, 0, len(body.ProductIDs))
	for _, id := range body.ProductIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := s.db(c).InventoryProductByID(id); !ok {
			fail(c, http.StatusBadRequest, "Unknown product "+id)
			return
		}
		ids = append(ids, id)
	}
	g := domain.InventoryGroup{Name: body.Name, ProductIDs: ids,
		DiscountPct: body.DiscountPct, Active: true}
	if id := strings.TrimSpace(c.Param("id")); id != "" {
		body.ID = id
	}
	if body.ID != "" {
		if existing, ok := s.db(c).InventoryGroupByID(body.ID); ok {
			g = existing
			g.Name = body.Name
			g.ProductIDs = ids
			g.DiscountPct = body.DiscountPct
		} else {
			g.ID = body.ID
			g.CreatedAt = now()
		}
	} else {
		g.ID = newID("IGRP")
		g.CreatedAt = now()
	}
	if body.Active != nil {
		g.Active = *body.Active
	}
	g.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveInventoryGroup(g)) {
		return
	}
	s.audit(c, "inventory.group.save", g.ID, "Saved product group "+g.Name, "")
	sendJSON(c, g)
}

func (s *Server) deleteInventoryGroup(c *gin.Context) {
	g, ok := s.db(c).InventoryGroupByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Product group not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteInventoryGroup(g.ID)) {
		return
	}
	s.audit(c, "inventory.group.delete", g.ID, "Deleted product group "+g.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- discounts -------------------------------------------------------------

func (s *Server) listInventoryDiscounts(c *gin.Context) {
	active := strings.TrimSpace(c.Query("active"))
	out := make([]domain.InventoryDiscount, 0)
	for _, d := range s.db(c).InventoryDiscounts() {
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

type inventoryDiscountBody struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	TargetID string `json:"targetId"`
	Percent  int    `json:"percent"`
	Active   *bool  `json:"active"`
	StartsAt string `json:"startsAt"`
	EndsAt   string `json:"endsAt"`
}

func (s *Server) saveInventoryDiscount(c *gin.Context) {
	var body inventoryDiscountBody
	if !bind(c, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Scope = strings.TrimSpace(body.Scope)
	body.TargetID = strings.TrimSpace(body.TargetID)
	if body.Name == "" {
		fail(c, http.StatusBadRequest, "name is required")
		return
	}
	if body.Percent <= 0 || body.Percent > 100 {
		fail(c, http.StatusBadRequest, "percent must be between 1 and 100")
		return
	}
	switch body.Scope {
	case domain.InventoryDiscountProduct:
		if _, ok := s.db(c).InventoryProductByID(body.TargetID); !ok {
			fail(c, http.StatusBadRequest, "Unknown product "+body.TargetID)
			return
		}
	case domain.InventoryDiscountCategory:
		if _, ok := s.db(c).InventoryCategoryByID(body.TargetID); !ok {
			fail(c, http.StatusBadRequest, "Unknown category "+body.TargetID)
			return
		}
	case domain.InventoryDiscountGroup:
		if _, ok := s.db(c).InventoryGroupByID(body.TargetID); !ok {
			fail(c, http.StatusBadRequest, "Unknown product group "+body.TargetID)
			return
		}
	default:
		fail(c, http.StatusBadRequest, "scope must be product, category or group")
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
	d := domain.InventoryDiscount{Name: body.Name, Scope: body.Scope,
		TargetID: body.TargetID, Percent: body.Percent, Active: true,
		StartsAt: startsAt, EndsAt: endsAt}
	if id := strings.TrimSpace(c.Param("id")); id != "" {
		body.ID = id
	}
	if body.ID != "" {
		if existing, ok := s.db(c).InventoryDiscountByID(body.ID); ok {
			d = existing
			d.Name = body.Name
			d.Scope = body.Scope
			d.TargetID = body.TargetID
			d.Percent = body.Percent
			d.StartsAt = startsAt
			d.EndsAt = endsAt
		} else {
			d.ID = body.ID
			d.CreatedAt = now()
		}
	} else {
		d.ID = newID("IDSC")
		d.CreatedAt = now()
	}
	if body.Active != nil {
		d.Active = *body.Active
	}
	d.UpdatedAt = now()
	if writeFailed(c, s.db(c).SaveInventoryDiscount(d)) {
		return
	}
	s.audit(c, "inventory.discount.save", d.ID,
		"Saved discount "+d.Name+" ("+itoa(d.Percent)+"% "+d.Scope+")", "")
	sendJSON(c, d)
}

func (s *Server) deleteInventoryDiscount(c *gin.Context) {
	d, ok := s.db(c).InventoryDiscountByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Discount not found")
		return
	}
	if writeFailed(c, s.db(c).DeleteInventoryDiscount(d.ID)) {
		return
	}
	s.audit(c, "inventory.discount.delete", d.ID, "Deleted discount "+d.Name, "")
	sendJSON(c, gin.H{"status": "deleted"})
}

// --- sales -----------------------------------------------------------------

func (s *Server) listInventorySales(c *gin.Context) {
	studentID := strings.TrimSpace(c.Query("studentId"))
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	out := make([]domain.InventorySale, 0)
	for _, sale := range s.db(c).InventorySales() {
		if studentID != "" && sale.StudentID != studentID {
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

func (s *Server) inventorySaleDetail(c *gin.Context) {
	sale, ok := s.db(c).InventorySaleByID(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, "Sale not found")
		return
	}
	sendJSON(c, sale)
}

// inventorySaleLineBody is what the counter sends: product and quantity only.
// The price and discount are the server's to decide.
type inventorySaleLineBody struct {
	ProductID string `json:"productId"`
	BatchID   string `json:"batchId"`
	Quantity  int    `json:"quantity"`
}

type inventorySaleBody struct {
	ID         string                  `json:"id"`
	Reference  string                  `json:"reference"`
	Customer   string                  `json:"customer"`
	StudentID  string                  `json:"studentId"`
	Method     string                  `json:"method"`
	AmountPaid int                     `json:"amountPaid"`
	Lines      []inventorySaleLineBody `json:"lines"`
}

// sellInventory posts one counter sale. Prices come from the catalogue and the
// best active discount; the stock-out rows are written with the sale in one
// transaction, so neither can exist without the other.
func (s *Server) sellInventory(c *gin.Context) {
	var body inventorySaleBody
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
	if body.StudentID != "" {
		if _, ok := s.db(c).StudentByID(body.StudentID); !ok {
			fail(c, http.StatusBadRequest, "Unknown student "+body.StudentID)
			return
		}
	}
	method := strings.TrimSpace(body.Method)
	if method == "" {
		method = domain.InventoryMethodCash
	}
	switch method {
	case domain.InventoryMethodCash, domain.InventoryMethodMoMo,
		domain.InventoryMethodBank, domain.InventoryMethodOther:
	default:
		fail(c, http.StatusBadRequest, "method must be cash, momo, bank or other")
		return
	}

	// A replayed sale id returns what was already written rather than selling
	// the same goods a second time.
	saleID := strings.TrimSpace(body.ID)
	if saleID != "" {
		if existing, ok := s.db(c).InventorySaleByID(saleID); ok {
			sendJSON(c, existing)
			return
		}
	} else {
		saleID = newID("SAL")
	}

	products := s.db(c).InventoryProducts()
	groups := s.db(c).InventoryGroups()
	discounts := s.db(c).InventoryDiscounts()
	date := today()

	lines := make([]domain.InventorySaleLine, 0, len(body.Lines))
	movements := make([]domain.InventoryMovement, 0, len(body.Lines))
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
			fail(c, http.StatusBadRequest, "product "+productID+" appears on more than one line")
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
		batchID := strings.TrimSpace(in.BatchID)
		if batchID != "" {
			batch, ok := s.db(c).InventoryBatchByID(batchID)
			if !ok || batch.ProductID != product.ID {
				fail(c, http.StatusBadRequest, "Unknown batch for "+product.Name)
				return
			}
		}
		lineSubtotal := product.SalePrice * in.Quantity
		pct := 0
		if best, ok := domain.BestDiscount(product, groups, discounts, date); ok {
			pct = best.Percent
		}
		line := domain.InventorySaleLine{
			ProductID: product.ID, ProductName: product.Name, BatchID: batchID,
			Quantity: in.Quantity, UnitPrice: product.SalePrice,
			DiscountPct: pct, Discount: domain.DiscountAmount(lineSubtotal, pct),
			CostPrice: product.CostPrice,
		}
		line.Total = lineSubtotal - line.Discount
		line.MovementID = newID("IMV")
		lines = append(lines, line)
		movements = append(movements, domain.InventoryMovement{
			ID: line.MovementID, ProductID: product.ID, BatchID: batchID,
			Direction: domain.InventoryDirectionOut, Quantity: in.Quantity,
			Reason: domain.InventoryReasonSale, Reference: saleID,
			RecordedBy: currentUser(c).Name, At: now(),
		})
	}

	sale := domain.InventorySale{
		ID: saleID, Reference: strings.TrimSpace(body.Reference),
		Customer:  strings.TrimSpace(body.Customer),
		StudentID: strings.TrimSpace(body.StudentID), Lines: lines,
		Method: method, Status: "completed",
		SoldBy: currentUser(c).Name, At: now(), CreatedAt: now(),
	}
	for _, line := range lines {
		sale.Subtotal += line.UnitPrice * line.Quantity
		sale.Discount += line.Discount
	}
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

	if err := s.db(c).SaveInventorySale(sale, movements); err != nil {
		s.inventoryWriteError(c, err)
		return
	}
	// Fill the post-sale shelf position so the counter sees what is left.
	for i := range sale.Lines {
		sale.Lines[i].StockAfterSale =
			domain.SummariseInventory(s.db(c).InventoryMovementsForProduct(sale.Lines[i].ProductID)).Stock
	}
	s.audit(c, "inventory.sale", sale.ID,
		"Sold "+itoa(len(sale.Lines))+" line(s) for "+itoa(sale.Total)+" GHS", method)
	sendCreated(c, sale)
}

// --- reports & exports -----------------------------------------------------

func (s *Server) inventoryStockRows(c *gin.Context) []domain.InventoryStockRow {
	rows := make([]domain.InventoryStockRow, 0)
	for _, p := range s.db(c).InventoryProducts() {
		view := s.inventoryProductView(c, p)
		rows = append(rows, domain.InventoryStockRow{
			ProductID: view.ID, SKU: view.SKU, Name: view.Name,
			CategoryID: view.CategoryID, CategoryName: view.CategoryName,
			Unit: view.Unit, Stock: view.Stock, ReorderLevel: view.ReorderLevel,
			CostPrice: view.CostPrice, SalePrice: view.SalePrice,
			StockValue: view.StockValue, Status: view.Status,
		})
	}
	return rows
}

func (s *Server) inventoryStockReport(c *gin.Context) {
	sendJSON(c, s.inventoryStockRows(c))
}

func (s *Server) inventoryLowStockReport(c *gin.Context) {
	out := make([]domain.InventoryStockRow, 0)
	for _, row := range s.inventoryStockRows(c) {
		if row.Status != "ok" {
			out = append(out, row)
		}
	}
	sendJSON(c, out)
}

func (s *Server) exportInventoryProducts(c *gin.Context) {
	w := csvHeader(c, "inventory-stock.csv")
	_ = w.Write([]string{"Product", "SKU", "Name", "Category", "Unit",
		"Stock", "Reorder level", "Cost price", "Sale price", "Stock value", "Status"})
	for _, row := range s.inventoryStockRows(c) {
		_ = w.Write([]string{row.ProductID, row.SKU, row.Name, row.CategoryName,
			row.Unit, itoa(row.Stock), itoa(row.ReorderLevel), itoa(row.CostPrice),
			itoa(row.SalePrice), itoa(row.StockValue), row.Status})
	}
	w.Flush()
}

func (s *Server) exportInventoryMovements(c *gin.Context) {
	w := csvHeader(c, "inventory-movements.csv")
	_ = w.Write([]string{"Movement", "Product", "Batch", "Direction", "Quantity",
		"Reason", "Reference", "Note", "Recorded by", "At"})
	productID := strings.TrimSpace(c.Query("productId"))
	for _, m := range s.inventoryMovementsFor(c) {
		if productID != "" && m.ProductID != productID {
			continue
		}
		_ = w.Write([]string{m.ID, m.ProductID, m.BatchID, m.Direction,
			itoa(m.Quantity), m.Reason, m.Reference, m.Note, m.RecordedBy, m.At})
	}
	w.Flush()
}

func (s *Server) exportInventorySales(c *gin.Context) {
	w := csvHeader(c, "inventory-sales.csv")
	_ = w.Write([]string{"Sale", "Reference", "Customer", "Student", "Lines",
		"Subtotal", "Discount", "Total", "Method", "Paid", "Change", "Sold by", "At"})
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	for _, sale := range s.db(c).InventorySales() {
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
		_ = w.Write([]string{sale.ID, sale.Reference, sale.Customer, sale.StudentID,
			itoa(len(sale.Lines)), itoa(sale.Subtotal), itoa(sale.Discount),
			itoa(sale.Total), sale.Method, itoa(sale.AmountPaid), itoa(sale.Change),
			sale.SoldBy, sale.At})
	}
	w.Flush()
}
