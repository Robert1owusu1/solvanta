package httpapi

import (
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"solvanta/backend/internal/domain"
)

// Inventory analytics (parity Phase 6b): four read-only projections of the
// same catalogue, movement fold and sales rows. Nothing is stored twice.

// inventoryWindow resolves the optional from/to query, defaulting to the
// current month so an unfiltered overview answers "how is the shop doing now"
// rather than silently all time.
func inventoryWindow(c *gin.Context) (string, string) {
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	if from == "" && to == "" {
		from = today()[:8] + "01"
		to = today()
	}
	return from, to
}

func inventoryInWindow(at, from, to string) bool {
	day := at
	if len(day) > 10 {
		day = day[:10]
	}
	if from != "" && day < from {
		return false
	}
	if to != "" && day > to {
		return false
	}
	return true
}

// inventoryOverview is the stock-and-sales headline for a window.
func (s *Server) inventoryOverview(c *gin.Context) {
	from, to := inventoryWindow(c)
	var out domain.InventoryOverview
	out.From, out.To = from, to
	for _, p := range s.db(c).InventoryProducts() {
		view := s.inventoryProductView(c, p)
		out.Products++
		if view.Active {
			out.ActiveProducts++
		}
		out.StockUnits += view.Stock
		out.StockValue += view.StockValue
		switch view.Status {
		case "low":
			out.LowStock++
		case "out":
			out.OutOfStock++
		}
	}
	for _, m := range s.db(c).InventoryMovements() {
		if inventoryInWindow(m.At, from, to) {
			out.Movements++
		}
	}
	for _, sale := range s.db(c).InventorySales() {
		if !inventoryInWindow(sale.At, from, to) {
			continue
		}
		out.Sales++
		out.Revenue += sale.Total
		out.Discounts += sale.Discount
		for _, line := range sale.Lines {
			out.UnitsSold += line.Quantity
		}
	}
	sendJSON(c, out)
}

// inventoryByCategory folds the catalogue's stock position by category.
func (s *Server) inventoryByCategory(c *gin.Context) {
	byID := map[string]*domain.InventoryCategoryRow{}
	order := make([]string, 0)
	for _, p := range s.db(c).InventoryProducts() {
		view := s.inventoryProductView(c, p)
		key := view.CategoryID
		row, ok := byID[key]
		if !ok {
			name := view.CategoryName
			if name == "" {
				name = "Uncategorised"
			}
			row = &domain.InventoryCategoryRow{CategoryID: key, CategoryName: name}
			byID[key] = row
			order = append(order, key)
		}
		row.Products++
		row.Units += view.Stock
		row.Value += view.StockValue
		if view.Status != "ok" {
			row.LowStock++
		}
	}
	out := make([]domain.InventoryCategoryRow, 0, len(order))
	for _, key := range order {
		out = append(out, *byID[key])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Value != out[j].Value {
			return out[i].Value > out[j].Value
		}
		return out[i].CategoryName < out[j].CategoryName
	})
	sendJSON(c, out)
}

// inventorySalesTrends aggregates completed sales by day.
func (s *Server) inventorySalesTrends(c *gin.Context) {
	from, to := inventoryWindow(c)
	byDay := map[string]*domain.InventoryTrendPoint{}
	order := make([]string, 0)
	for _, sale := range s.db(c).InventorySales() {
		if !inventoryInWindow(sale.At, from, to) {
			continue
		}
		day := sale.At
		if len(day) > 10 {
			day = day[:10]
		}
		point, ok := byDay[day]
		if !ok {
			point = &domain.InventoryTrendPoint{Period: day}
			byDay[day] = point
			order = append(order, day)
		}
		point.Sales++
		point.Revenue += sale.Total
		point.Discount += sale.Discount
		for _, line := range sale.Lines {
			point.Units += line.Quantity
		}
	}
	sort.Strings(order)
	out := make([]domain.InventoryTrendPoint, 0, len(order))
	for _, day := range order {
		out = append(out, *byDay[day])
	}
	sendJSON(c, out)
}

// inventoryTopProducts ranks products by revenue in a window.
func (s *Server) inventoryTopProducts(c *gin.Context) {
	from, to := inventoryWindow(c)
	byID := map[string]*domain.InventoryProductRow{}
	order := make([]string, 0)
	for _, sale := range s.db(c).InventorySales() {
		if !inventoryInWindow(sale.At, from, to) {
			continue
		}
		for _, line := range sale.Lines {
			row, ok := byID[line.ProductID]
			if !ok {
				row = &domain.InventoryProductRow{
					ProductID: line.ProductID, ProductName: line.ProductName,
				}
				byID[line.ProductID] = row
				order = append(order, line.ProductID)
			}
			row.Units += line.Quantity
			row.Revenue += line.Total
			row.Discount += line.Discount
			row.Sales++
		}
	}
	out := make([]domain.InventoryProductRow, 0, len(order))
	for _, id := range order {
		row := *byID[id]
		if p, ok := s.db(c).InventoryProductByID(id); ok {
			if row.ProductName == "" {
				row.ProductName = p.Name
			}
			row.Stock = domain.SummariseInventory(
				s.db(c).InventoryMovementsForProduct(id)).Stock
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Revenue != out[j].Revenue {
			return out[i].Revenue > out[j].Revenue
		}
		return out[i].ProductName < out[j].ProductName
	})
	if len(out) > 20 {
		out = out[:20]
	}
	sendJSON(c, out)
}
