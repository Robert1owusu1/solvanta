package billing

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PostgresStore persists billing in the public schema. Every money/credit
// mutation runs in a transaction and locks the wallet row, so two concurrent
// webhooks or workers cannot both spend the same credit.
type PostgresStore struct {
	db *sql.DB
}

// NewPostgresStore opens a small pool for the billing tables. The schema is
// applied by the tenant registry's migrations before this is called.
func NewPostgresStore(dsn string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(6)
	db.SetMaxIdleConns(2)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &PostgresStore{db: db}, nil
}

// Close releases the pool.
func (p *PostgresStore) Close() error { return p.db.Close() }

func (p *PostgresStore) TopupPacks() []TopupPack {
	rows, err := p.db.Query(`SELECT id, name, description, credit_type, credits,
		price_pesewas, currency, audience, active, sort_order
		FROM public.topup_packs ORDER BY sort_order, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []TopupPack
	for rows.Next() {
		var t TopupPack
		if rows.Scan(&t.ID, &t.Name, &t.Description, &t.CreditType, &t.Credits,
			&t.PricePesewas, &t.Currency, &t.Audience, &t.Active, &t.SortOrder) == nil {
			out = append(out, t)
		}
	}
	return out
}

func (p *PostgresStore) TopupPackByID(id string) (TopupPack, bool) {
	var t TopupPack
	err := p.db.QueryRow(`SELECT id, name, description, credit_type, credits,
		price_pesewas, currency, audience, active, sort_order
		FROM public.topup_packs WHERE id = $1`, id).
		Scan(&t.ID, &t.Name, &t.Description, &t.CreditType, &t.Credits,
			&t.PricePesewas, &t.Currency, &t.Audience, &t.Active, &t.SortOrder)
	return t, err == nil
}

func (p *PostgresStore) SaveTopupPack(t TopupPack) error {
	_, err := p.db.Exec(`INSERT INTO public.topup_packs
		(id, name, description, credit_type, credits, price_pesewas, currency,
		 audience, active, sort_order, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now())
		ON CONFLICT (id) DO UPDATE SET
		 name=EXCLUDED.name, description=EXCLUDED.description,
		 credit_type=EXCLUDED.credit_type, credits=EXCLUDED.credits,
		 price_pesewas=EXCLUDED.price_pesewas, currency=EXCLUDED.currency,
		 audience=EXCLUDED.audience, active=EXCLUDED.active,
		 sort_order=EXCLUDED.sort_order, updated_at=now()`,
		t.ID, t.Name, t.Description, t.CreditType, t.Credits, t.PricePesewas,
		firstNonEmpty(t.Currency, "GHS"), t.Audience, t.Active, t.SortOrder)
	return err
}

func (p *PostgresStore) DeleteTopupPack(id string) error {
	_, err := p.db.Exec(`DELETE FROM public.topup_packs WHERE id = $1`, id)
	return err
}

func (p *PostgresStore) FeaturePrices() []FeaturePrice {
	rows, err := p.db.Query(`SELECT feature_key, free, price_pesewas, billing_unit, active
		FROM public.feature_prices ORDER BY feature_key`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []FeaturePrice
	for rows.Next() {
		var f FeaturePrice
		if rows.Scan(&f.FeatureKey, &f.Free, &f.PricePesewas, &f.BillingUnit, &f.Active) == nil {
			out = append(out, f)
		}
	}
	return out
}

func (p *PostgresStore) SaveFeaturePrice(f FeaturePrice) error {
	_, err := p.db.Exec(`INSERT INTO public.feature_prices
		(feature_key, free, price_pesewas, billing_unit, active, updated_at)
		VALUES ($1,$2,$3,$4,$5,now())
		ON CONFLICT (feature_key) DO UPDATE SET
		 free=EXCLUDED.free, price_pesewas=EXCLUDED.price_pesewas,
		 billing_unit=EXCLUDED.billing_unit, active=EXCLUDED.active, updated_at=now()`,
		f.FeatureKey, f.Free, f.PricePesewas, firstNonEmpty(f.BillingUnit, "month"), f.Active)
	return err
}

func (p *PostgresStore) SaveIntent(i PaymentIntent) error {
	meta, _ := json.Marshal(i.Metadata)
	_, err := p.db.Exec(`INSERT INTO public.payment_intents
		(reference, tenant_id, user_id, purpose, expected_amount_pesewas, currency,
		 status, plan_id, billing_cycle, topup_pack_id, credit_type, credits,
		 paystack_access_code, paystack_authorization_url, metadata, expires_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,NULLIF($16,'')::timestamptz,now())
		ON CONFLICT (reference) DO UPDATE SET
		 status=EXCLUDED.status, paystack_access_code=EXCLUDED.paystack_access_code,
		 paystack_authorization_url=EXCLUDED.paystack_authorization_url,
		 metadata=EXCLUDED.metadata, updated_at=now()`,
		i.Reference, i.TenantID, i.UserID, i.Purpose, i.ExpectedAmountPesewas,
		firstNonEmpty(i.Currency, "GHS"), i.Status, i.PlanID, i.BillingCycle,
		i.TopupPackID, i.CreditType, i.Credits, i.PaystackAccessCode,
		i.PaystackAuthorizationURL, string(meta), i.ExpiresAt)
	return err
}

func (p *PostgresStore) IntentByReference(reference string) (PaymentIntent, bool) {
	var i PaymentIntent
	var meta []byte
	var created, updated time.Time
	var expires time.Time
	err := p.db.QueryRow(`SELECT reference, tenant_id, user_id, purpose,
		expected_amount_pesewas, currency, status, plan_id, billing_cycle,
		topup_pack_id, credit_type, credits, paystack_access_code,
		paystack_authorization_url, metadata, expires_at, created_at, updated_at
		FROM public.payment_intents WHERE reference = $1`, reference).
		Scan(&i.Reference, &i.TenantID, &i.UserID, &i.Purpose, &i.ExpectedAmountPesewas,
			&i.Currency, &i.Status, &i.PlanID, &i.BillingCycle, &i.TopupPackID,
			&i.CreditType, &i.Credits, &i.PaystackAccessCode, &i.PaystackAuthorizationURL,
			&meta, &expires, &created, &updated)
	if err != nil {
		return PaymentIntent{}, false
	}
	_ = json.Unmarshal(meta, &i.Metadata)
	i.ExpiresAt = expires.Format("2006-01-02 15:04")
	i.CreatedAt = created.Format("2006-01-02 15:04")
	i.UpdatedAt = updated.Format("2006-01-02 15:04")
	return i, true
}

func (p *PostgresStore) PendingIntents(before string) []PaymentIntent {
	rows, err := p.db.Query(`SELECT reference FROM public.payment_intents
		WHERE status IN ('pending','processing') AND expires_at < $1`, before)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PaymentIntent
	for rows.Next() {
		var ref string
		if rows.Scan(&ref) == nil {
			if i, ok := p.IntentByReference(ref); ok {
				out = append(out, i)
			}
		}
	}
	return out
}

func (p *PostgresStore) SaveTransaction(t PaymentTransaction) (bool, error) {
	raw, _ := json.Marshal(t.Raw)
	res, err := p.db.Exec(`INSERT INTO public.payment_transactions
		(id, reference, provider, provider_reference, event_id, tenant_id, user_id,
		 purpose, amount_pesewas, fees_pesewas, currency, status, channel,
		 gateway_response, paid_at, authorization_code, last4, card_brand, bank,
		 customer_code, payer_email, raw)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22::jsonb)
		ON CONFLICT DO NOTHING`,
		t.ID, t.Reference, firstNonEmpty(t.Provider, "paystack"), t.ProviderReference,
		t.EventID, t.TenantID, t.UserID, t.Purpose, t.AmountPesewas, t.FeesPesewas,
		firstNonEmpty(t.Currency, "GHS"), t.Status, t.Channel, t.GatewayResponse,
		t.PaidAt, t.AuthorizationCode, t.Last4, t.CardBrand, t.Bank, t.CustomerCode,
		t.PayerEmail, string(raw))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (p *PostgresStore) TransactionByReference(reference string) (PaymentTransaction, bool) {
	var t PaymentTransaction
	var created time.Time
	err := p.db.QueryRow(`SELECT id, reference, provider, provider_reference, event_id,
		tenant_id, user_id, purpose, amount_pesewas, fees_pesewas, currency, status,
		channel, gateway_response, paid_at, authorization_code, last4, card_brand,
		bank, customer_code, payer_email, created_at
		FROM public.payment_transactions WHERE reference = $1`, reference).
		Scan(&t.ID, &t.Reference, &t.Provider, &t.ProviderReference, &t.EventID,
			&t.TenantID, &t.UserID, &t.Purpose, &t.AmountPesewas, &t.FeesPesewas,
			&t.Currency, &t.Status, &t.Channel, &t.GatewayResponse, &t.PaidAt,
			&t.AuthorizationCode, &t.Last4, &t.CardBrand, &t.Bank, &t.CustomerCode,
			&t.PayerEmail, &created)
	if err != nil {
		return PaymentTransaction{}, false
	}
	t.CreatedAt = created.Format("2006-01-02 15:04")
	return t, true
}

func (p *PostgresStore) Transactions(tenantID string, limit int) []PaymentTransaction {
	q := `SELECT id, reference, provider, provider_reference, tenant_id, user_id,
		purpose, amount_pesewas, fees_pesewas, currency, status, channel,
		gateway_response, paid_at, last4, card_brand, bank, customer_code, payer_email, created_at
		FROM public.payment_transactions`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PaymentTransaction
	for rows.Next() {
		var t PaymentTransaction
		var created time.Time
		if rows.Scan(&t.ID, &t.Reference, &t.Provider, &t.ProviderReference,
			&t.TenantID, &t.UserID, &t.Purpose, &t.AmountPesewas, &t.FeesPesewas,
			&t.Currency, &t.Status, &t.Channel, &t.GatewayResponse, &t.PaidAt,
			&t.Last4, &t.CardBrand, &t.Bank, &t.CustomerCode, &t.PayerEmail, &created) == nil {
			t.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, t)
		}
	}
	return out
}

func (p *PostgresStore) TransactionsBetween(from, to string) []PaymentTransaction {
	rows, err := p.db.Query(`SELECT id, reference, provider, provider_reference, tenant_id,
		user_id, purpose, amount_pesewas, fees_pesewas, currency, status, channel,
		gateway_response, paid_at, last4, card_brand, bank, customer_code, payer_email, created_at
		FROM public.payment_transactions
		WHERE LEFT(paid_at, 10) BETWEEN $1 AND $2 ORDER BY paid_at`, from, to)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PaymentTransaction
	for rows.Next() {
		var t PaymentTransaction
		var created time.Time
		if rows.Scan(&t.ID, &t.Reference, &t.Provider, &t.ProviderReference,
			&t.TenantID, &t.UserID, &t.Purpose, &t.AmountPesewas, &t.FeesPesewas,
			&t.Currency, &t.Status, &t.Channel, &t.GatewayResponse, &t.PaidAt,
			&t.Last4, &t.CardBrand, &t.Bank, &t.CustomerCode, &t.PayerEmail, &created) == nil {
			t.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, t)
		}
	}
	return out
}

func (p *PostgresStore) SaveInvoice(i Invoice) error {
	_, err := p.db.Exec(`INSERT INTO public.billing_invoices
		(id, number, tenant_id, user_id, subscription_id, purpose, status,
		 amount_due_pesewas, amount_paid_pesewas, currency, period_start,
		 period_end, due_date, paystack_invoice_code, payment_reference, paid_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,now())
		ON CONFLICT (id) DO UPDATE SET
		 status=EXCLUDED.status, amount_due_pesewas=EXCLUDED.amount_due_pesewas,
		 amount_paid_pesewas=EXCLUDED.amount_paid_pesewas,
		 payment_reference=EXCLUDED.payment_reference, paid_at=EXCLUDED.paid_at,
		 updated_at=now()`,
		i.ID, i.Number, i.TenantID, i.UserID, i.SubscriptionID, i.Purpose, i.Status,
		i.AmountDuePesewas, i.AmountPaidPesewas, firstNonEmpty(i.Currency, "GHS"),
		i.PeriodStart, i.PeriodEnd, i.DueDate, i.PaystackInvoiceCode,
		i.PaymentReference, i.PaidAt)
	if err != nil {
		return err
	}
	if len(i.Lines) == 0 {
		return nil
	}
	if _, err := p.db.Exec(`DELETE FROM public.billing_invoice_lines WHERE invoice_id = $1`, i.ID); err != nil {
		return err
	}
	for _, l := range i.Lines {
		if l.ID == "" {
			l.ID = NewID("INL")
		}
		if _, err := p.db.Exec(`INSERT INTO public.billing_invoice_lines
			(id, invoice_id, description, quantity, unit_amount_pesewas, amount_pesewas)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			l.ID, i.ID, l.Description, l.Quantity, l.UnitAmountPesewas, l.AmountPesewas); err != nil {
			return err
		}
	}
	return nil
}

func (p *PostgresStore) InvoiceByID(id string) (Invoice, bool) {
	var i Invoice
	var created, updated time.Time
	err := p.db.QueryRow(`SELECT id, number, tenant_id, user_id, subscription_id, purpose,
		status, amount_due_pesewas, amount_paid_pesewas, currency, period_start,
		period_end, due_date, paystack_invoice_code, payment_reference, paid_at,
		created_at, updated_at FROM public.billing_invoices WHERE id = $1`, id).
		Scan(&i.ID, &i.Number, &i.TenantID, &i.UserID, &i.SubscriptionID, &i.Purpose,
			&i.Status, &i.AmountDuePesewas, &i.AmountPaidPesewas, &i.Currency,
			&i.PeriodStart, &i.PeriodEnd, &i.DueDate, &i.PaystackInvoiceCode,
			&i.PaymentReference, &i.PaidAt, &created, &updated)
	if err != nil {
		return Invoice{}, false
	}
	i.CreatedAt = created.Format("2006-01-02 15:04")
	i.UpdatedAt = updated.Format("2006-01-02 15:04")
	i.Lines = p.invoiceLines(i.ID)
	return i, true
}

func (p *PostgresStore) invoiceLines(invoiceID string) []InvoiceLine {
	rows, err := p.db.Query(`SELECT id, invoice_id, description, quantity,
		unit_amount_pesewas, amount_pesewas FROM public.billing_invoice_lines
		WHERE invoice_id = $1 ORDER BY id`, invoiceID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []InvoiceLine
	for rows.Next() {
		var l InvoiceLine
		if rows.Scan(&l.ID, &l.InvoiceID, &l.Description, &l.Quantity,
			&l.UnitAmountPesewas, &l.AmountPesewas) == nil {
			out = append(out, l)
		}
	}
	return out
}

func (p *PostgresStore) InvoiceByNumber(number string) (Invoice, bool) {
	var id string
	if err := p.db.QueryRow(`SELECT id FROM public.billing_invoices WHERE number = $1`, number).Scan(&id); err != nil {
		return Invoice{}, false
	}
	return p.InvoiceByID(id)
}

func (p *PostgresStore) Invoices(tenantID string) []Invoice {
	q := `SELECT id FROM public.billing_invoices`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Invoice
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if i, ok := p.InvoiceByID(id); ok {
				out = append(out, i)
			}
		}
	}
	return out
}

func (p *PostgresStore) Wallet(tenantID, creditType string) (Wallet, bool) {
	var w Wallet
	var updated time.Time
	err := p.db.QueryRow(`SELECT id, tenant_id, credit_type, available, reserved, updated_at
		FROM public.credit_wallets WHERE tenant_id = $1 AND credit_type = $2`,
		tenantID, creditType).
		Scan(&w.ID, &w.TenantID, &w.CreditType, &w.Available, &w.Reserved, &updated)
	if err != nil {
		return Wallet{}, false
	}
	w.UpdatedAt = updated.Format("2006-01-02 15:04")
	return w, true
}

func (p *PostgresStore) Wallets(tenantID string) []Wallet {
	rows, err := p.db.Query(`SELECT id, tenant_id, credit_type, available, reserved, updated_at
		FROM public.credit_wallets WHERE tenant_id = $1 ORDER BY credit_type`, tenantID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Wallet
	for rows.Next() {
		var w Wallet
		var updated time.Time
		if rows.Scan(&w.ID, &w.TenantID, &w.CreditType, &w.Available, &w.Reserved, &updated) == nil {
			w.UpdatedAt = updated.Format("2006-01-02 15:04")
			out = append(out, w)
		}
	}
	return out
}

func (p *PostgresStore) ApplyEntry(tenantID, creditType string, e LedgerEntry) (Wallet, error) {
	tx, err := p.db.Begin()
	if err != nil {
		return Wallet{}, err
	}
	defer tx.Rollback()

	w, err := lockWallet(tx, tenantID, creditType)
	if err != nil {
		return Wallet{}, err
	}
	if e.IdempotencyKey != "" {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM public.credit_ledger WHERE idempotency_key = $1)`,
			e.IdempotencyKey).Scan(&exists); err != nil {
			return Wallet{}, err
		}
		if exists {
			return w, tx.Commit()
		}
	}
	nextAvail := w.Available + e.DeltaAvailable
	nextRes := w.Reserved + e.DeltaReserved
	if nextAvail < 0 || nextRes < 0 {
		return Wallet{}, ErrInsufficientCredits
	}
	if err := insertLedger(tx, w, e, nextAvail, nextRes); err != nil {
		return Wallet{}, err
	}
	if err := updateWallet(tx, w.ID, nextAvail, nextRes); err != nil {
		return Wallet{}, err
	}
	w.Available, w.Reserved = nextAvail, nextRes
	return w, tx.Commit()
}

func (p *PostgresStore) Reserve(r Reservation, e LedgerEntry) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	w, err := lockWallet(tx, r.TenantID, r.CreditType)
	if err != nil {
		return err
	}
	if e.IdempotencyKey != "" {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM public.credit_ledger WHERE idempotency_key = $1)`,
			e.IdempotencyKey).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return tx.Commit()
		}
	}
	if w.Available < r.Quantity {
		return ErrInsufficientCredits
	}
	nextAvail := w.Available - r.Quantity
	nextRes := w.Reserved + r.Quantity
	e.DeltaAvailable, e.DeltaReserved = -r.Quantity, r.Quantity
	if err := insertLedger(tx, w, e, nextAvail, nextRes); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO public.credit_reservations
		(id, reference, tenant_id, credit_type, quantity, status, resource_type,
		 resource_id, reason, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,'reserved',$6,$7,$8,NULLIF($9,'')::timestamptz,now())
		ON CONFLICT (id) DO NOTHING`,
		r.ID, r.Reference, r.TenantID, r.CreditType, r.Quantity, r.ResourceType,
		r.ResourceID, r.Reason, r.ExpiresAt); err != nil {
		return err
	}
	if err := updateWallet(tx, w.ID, nextAvail, nextRes); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *PostgresStore) Settle(reservationID, status string, e LedgerEntry) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var r Reservation
	var expires sql.NullTime
	var created time.Time
	err = tx.QueryRow(`SELECT id, reference, tenant_id, credit_type, quantity, status,
		resource_type, resource_id, reason, expires_at, created_at
		FROM public.credit_reservations WHERE id = $1 FOR UPDATE`, reservationID).
		Scan(&r.ID, &r.Reference, &r.TenantID, &r.CreditType, &r.Quantity, &r.Status,
			&r.ResourceType, &r.ResourceID, &r.Reason, &expires, &created)
	if err != nil {
		return ErrNotFound
	}
	if r.Status != Reserved {
		return tx.Commit() // idempotent replay
	}
	w, err := lockWallet(tx, r.TenantID, r.CreditType)
	if err != nil {
		return err
	}
	nextAvail := w.Available
	nextRes := w.Reserved - r.Quantity
	if status != Consumed {
		nextAvail += r.Quantity
	}
	if nextAvail < 0 || nextRes < 0 {
		return ErrInsufficientCredits
	}
	e.DeltaReserved = -r.Quantity
	if status != Consumed {
		e.DeltaAvailable = r.Quantity
	}
	if err := insertLedger(tx, w, e, nextAvail, nextRes); err != nil {
		return err
	}
	if err := updateWallet(tx, w.ID, nextAvail, nextRes); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE public.credit_reservations
		SET status = $2, settled_at = now() WHERE id = $1`, reservationID, status); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *PostgresStore) ReservationByID(id string) (Reservation, bool) {
	var r Reservation
	var expires sql.NullTime
	var created time.Time
	err := p.db.QueryRow(`SELECT id, reference, tenant_id, credit_type, quantity, status,
		resource_type, resource_id, reason, expires_at, created_at
		FROM public.credit_reservations WHERE id = $1`, id).
		Scan(&r.ID, &r.Reference, &r.TenantID, &r.CreditType, &r.Quantity, &r.Status,
			&r.ResourceType, &r.ResourceID, &r.Reason, &expires, &created)
	if err != nil {
		return Reservation{}, false
	}
	if expires.Valid {
		r.ExpiresAt = expires.Time.Format("2006-01-02 15:04")
	}
	r.CreatedAt = created.Format("2006-01-02 15:04")
	return r, true
}

func (p *PostgresStore) ReservationByResource(resourceType, resourceID string) (Reservation, bool) {
	var id string
	if err := p.db.QueryRow(`SELECT id FROM public.credit_reservations
		WHERE resource_type = $1 AND resource_id = $2 ORDER BY created_at DESC LIMIT 1`,
		resourceType, resourceID).Scan(&id); err != nil {
		return Reservation{}, false
	}
	return p.ReservationByID(id)
}

func (p *PostgresStore) Reservations(tenantID string) []Reservation {
	q := `SELECT id FROM public.credit_reservations`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Reservation
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if r, ok := p.ReservationByID(id); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

func (p *PostgresStore) Ledger(tenantID string, limit int) []LedgerEntry {
	q := `SELECT id, wallet_id, tenant_id, credit_type, entry_type, delta_available,
		delta_reserved, balance_available_after, balance_reserved_after, reason,
		reference, actor_user_id, resource_type, resource_id, metadata, created_at
		FROM public.credit_ledger`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []LedgerEntry
	for rows.Next() {
		var e LedgerEntry
		var meta []byte
		var created time.Time
		if rows.Scan(&e.ID, &e.WalletID, &e.TenantID, &e.CreditType, &e.EntryType,
			&e.DeltaAvailable, &e.DeltaReserved, &e.BalanceAvailableAfter,
			&e.BalanceReservedAfter, &e.Reason, &e.Reference, &e.ActorUserID,
			&e.ResourceType, &e.ResourceID, &meta, &created) == nil {
			_ = json.Unmarshal(meta, &e.Metadata)
			e.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, e)
		}
	}
	return out
}

func (p *PostgresStore) SaveWebhookEvent(e WebhookEvent) error {
	_, err := p.db.Exec(`INSERT INTO public.webhook_events
		(id, provider, event_id, event_type, reference, payload_hash, status, error, ip, received_at, processed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,now(),NULLIF($10,'')::timestamptz)
		ON CONFLICT (provider, event_id) DO UPDATE SET
		 status=EXCLUDED.status, error=EXCLUDED.error,
		 processed_at=EXCLUDED.processed_at`,
		e.ID, firstNonEmpty(e.Provider, "paystack"), e.EventID, e.EventType,
		e.Reference, e.PayloadHash, e.Status, e.Error, e.IP, e.ProcessedAt)
	return err
}

func (p *PostgresStore) WebhookEventByEventID(provider, eventID string) (WebhookEvent, bool) {
	var e WebhookEvent
	var received time.Time
	var processed sql.NullTime
	err := p.db.QueryRow(`SELECT id, provider, event_id, event_type, reference,
		payload_hash, status, error, ip, received_at, processed_at
		FROM public.webhook_events WHERE provider = $1 AND event_id = $2`,
		provider, eventID).
		Scan(&e.ID, &e.Provider, &e.EventID, &e.EventType, &e.Reference,
			&e.PayloadHash, &e.Status, &e.Error, &e.IP, &received, &processed)
	if err != nil {
		return WebhookEvent{}, false
	}
	e.ReceivedAt = received.Format("2006-01-02 15:04")
	if processed.Valid {
		e.ProcessedAt = processed.Time.Format("2006-01-02 15:04")
	}
	return e, true
}

func (p *PostgresStore) SaveAudit(a BillingAudit) error {
	meta, _ := json.Marshal(a.Metadata)
	_, err := p.db.Exec(`INSERT INTO public.billing_audit_logs
		(id, actor_user_id, actor_role, action, target_type, target_id, tenant_id,
		 detail, reason, ip, user_agent, amount_pesewas, currency, metadata, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,now())`,
		firstNonEmpty(a.ID, NewID("BAL")), a.ActorUserID, a.ActorRole, a.Action,
		a.TargetType, a.TargetID, a.TenantID, a.Detail, a.Reason, a.IP,
		a.UserAgent, a.AmountPesewas, firstNonEmpty(a.Currency, "GHS"), string(meta))
	return err
}

func (p *PostgresStore) Audits(tenantID string, limit int) []BillingAudit {
	q := `SELECT id, actor_user_id, actor_role, action, target_type, target_id,
		tenant_id, detail, reason, ip, user_agent, amount_pesewas, currency, metadata, created_at
		FROM public.billing_audit_logs`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []BillingAudit
	for rows.Next() {
		var a BillingAudit
		var meta []byte
		var created time.Time
		if rows.Scan(&a.ID, &a.ActorUserID, &a.ActorRole, &a.Action, &a.TargetType,
			&a.TargetID, &a.TenantID, &a.Detail, &a.Reason, &a.IP, &a.UserAgent,
			&a.AmountPesewas, &a.Currency, &meta, &created) == nil {
			_ = json.Unmarshal(meta, &a.Metadata)
			a.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, a)
		}
	}
	return out
}

func (p *PostgresStore) SaveRefund(r Refund) error {
	_, err := p.db.Exec(`INSERT INTO public.refunds
		(id, payment_id, tenant_id, provider_refund_id, amount_pesewas, currency,
		 status, reason, requested_by, approved_by, paystack_status, created_at, processed_at)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$9,$10,$11,now(),NULLIF($12,'')::timestamptz)
		ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status,
		 paystack_status=EXCLUDED.paystack_status, processed_at=EXCLUDED.processed_at`,
		r.ID, r.PaymentID, r.TenantID, r.ProviderRefundID, r.AmountPesewas,
		firstNonEmpty(r.Currency, "GHS"), r.Status, r.Reason, r.RequestedBy,
		r.ApprovedBy, r.PaystackStatus, r.ProcessedAt)
	return err
}

func (p *PostgresStore) Refunds(tenantID string) []Refund {
	q := `SELECT id, payment_id, tenant_id, COALESCE(provider_refund_id,''), amount_pesewas,
		currency, status, reason, requested_by, approved_by, paystack_status, created_at
		FROM public.refunds`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Refund
	for rows.Next() {
		var r Refund
		var created time.Time
		if rows.Scan(&r.ID, &r.PaymentID, &r.TenantID, &r.ProviderRefundID,
			&r.AmountPesewas, &r.Currency, &r.Status, &r.Reason, &r.RequestedBy,
			&r.ApprovedBy, &r.PaystackStatus, &created) == nil {
			r.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, r)
		}
	}
	return out
}

func (p *PostgresStore) SaveExpertReview(r ExpertReview) error {
	marks, _ := json.Marshal(r.Marks)
	_, err := p.db.Exec(`INSERT INTO public.expert_reviews
		(id, tenant_id, requested_by, student_id, assessment_id, submission_id, draft_id,
		 credit_type, status, reservation_id, expert_user_id, requested_at, assigned_at,
		 due_at, submitted_at, completed_at, decision, notes, teacher_note, marks,
		 proposed_total, max_total, credits_charged, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20::jsonb,$21,$22,$23,now())
		ON CONFLICT (id) DO UPDATE SET
		 status=EXCLUDED.status, reservation_id=EXCLUDED.reservation_id,
		 expert_user_id=EXCLUDED.expert_user_id, assigned_at=EXCLUDED.assigned_at,
		 due_at=EXCLUDED.due_at, submitted_at=EXCLUDED.submitted_at,
		 completed_at=EXCLUDED.completed_at, decision=EXCLUDED.decision,
		 notes=EXCLUDED.notes, teacher_note=EXCLUDED.teacher_note,
		 marks=EXCLUDED.marks, proposed_total=EXCLUDED.proposed_total,
		 max_total=EXCLUDED.max_total, credits_charged=EXCLUDED.credits_charged,
		 updated_at=now()`,
		r.ID, r.TenantID, r.RequestedBy, r.StudentID, r.AssessmentID, r.SubmissionID,
		r.DraftID, firstNonEmpty(r.CreditType, CreditExpertReview), r.Status,
		r.ReservationID, r.ExpertUserID, r.RequestedAt, r.AssignedAt, r.DueAt,
		r.SubmittedAt, r.CompletedAt, r.Decision, r.Notes, r.TeacherNote,
		string(marks), r.ProposedTotal, r.MaxTotal, r.CreditsCharged)
	return err
}

func (p *PostgresStore) ExpertReviewByID(id string) (ExpertReview, bool) {
	var r ExpertReview
	var marks []byte
	var created, updated time.Time
	err := p.db.QueryRow(`SELECT id, tenant_id, requested_by, student_id, assessment_id,
		submission_id, draft_id, credit_type, status, reservation_id, expert_user_id,
		requested_at, assigned_at, due_at, submitted_at, completed_at, decision,
		notes, teacher_note, marks, proposed_total, max_total, credits_charged,
		created_at, updated_at FROM public.expert_reviews WHERE id = $1`, id).
		Scan(&r.ID, &r.TenantID, &r.RequestedBy, &r.StudentID, &r.AssessmentID,
			&r.SubmissionID, &r.DraftID, &r.CreditType, &r.Status, &r.ReservationID,
			&r.ExpertUserID, &r.RequestedAt, &r.AssignedAt, &r.DueAt, &r.SubmittedAt,
			&r.CompletedAt, &r.Decision, &r.Notes, &r.TeacherNote, &marks,
			&r.ProposedTotal, &r.MaxTotal, &r.CreditsCharged, &created, &updated)
	if err != nil {
		return ExpertReview{}, false
	}
	_ = json.Unmarshal(marks, &r.Marks)
	r.CreatedAt = created.Format("2006-01-02 15:04")
	r.UpdatedAt = updated.Format("2006-01-02 15:04")
	return r, true
}

func (p *PostgresStore) ExpertReviews(tenantID string) []ExpertReview {
	q := `SELECT id FROM public.expert_reviews`
	args := []any{}
	if tenantID != "" {
		q += ` WHERE tenant_id = $1`
		args = append(args, tenantID)
	}
	q += ` ORDER BY created_at DESC`
	return p.expertReviewIDs(q, args...)
}

func (p *PostgresStore) ExpertReviewsForExpert(expertUserID string) []ExpertReview {
	return p.expertReviewIDs(`SELECT id FROM public.expert_reviews
		WHERE expert_user_id = $1 ORDER BY created_at DESC`, expertUserID)
}

func (p *PostgresStore) OverdueExpertReviews(now string) []ExpertReview {
	return p.expertReviewIDs(`SELECT id FROM public.expert_reviews
		WHERE status IN ('requested','assigned','in_review') AND due_at <> '' AND due_at < $1`, now)
}

func (p *PostgresStore) expertReviewIDs(q string, args ...any) []ExpertReview {
	rows, err := p.db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ExpertReview
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if r, ok := p.ExpertReviewByID(id); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

func (p *PostgresStore) SaveReconciliationRun(r ReconciliationRun) error {
	_, err := p.db.Exec(`INSERT INTO public.reconciliation_runs
		(id, from_date, to_date, status, checked, matched, mismatched, error, started_at, finished_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now(),NULLIF($9,'')::timestamptz)
		ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status, checked=EXCLUDED.checked,
		 matched=EXCLUDED.matched, mismatched=EXCLUDED.mismatched, error=EXCLUDED.error,
		 finished_at=EXCLUDED.finished_at`,
		r.ID, r.FromDate, r.ToDate, r.Status, r.Checked, r.Matched, r.Mismatched,
		r.Error, r.FinishedAt)
	return err
}

func (p *PostgresStore) ReconciliationRuns(limit int) []ReconciliationRun {
	q := `SELECT id, from_date, to_date, status, checked, matched, mismatched, error, started_at
		FROM public.reconciliation_runs ORDER BY started_at DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := p.db.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ReconciliationRun
	for rows.Next() {
		var r ReconciliationRun
		var started time.Time
		if rows.Scan(&r.ID, &r.FromDate, &r.ToDate, &r.Status, &r.Checked,
			&r.Matched, &r.Mismatched, &r.Error, &started) == nil {
			r.StartedAt = started.Format("2006-01-02 15:04")
			out = append(out, r)
		}
	}
	return out
}

func (p *PostgresStore) SaveReconciliationFlag(f ReconciliationFlag) error {
	_, err := p.db.Exec(`INSERT INTO public.reconciliation_flags
		(id, run_id, kind, reference, provider_reference, expected_amount,
		 actual_amount, detail, resolved)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		firstNonEmpty(f.ID, NewID("RCF")), f.RunID, f.Kind, f.Reference,
		f.ProviderReference, f.ExpectedAmount, f.ActualAmount, f.Detail, f.Resolved)
	return err
}

func (p *PostgresStore) ReconciliationFlags(runID string) []ReconciliationFlag {
	rows, err := p.db.Query(`SELECT id, run_id, kind, reference, provider_reference,
		expected_amount, actual_amount, detail, resolved, created_at
		FROM public.reconciliation_flags WHERE run_id = $1 ORDER BY created_at`, runID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []ReconciliationFlag
	for rows.Next() {
		var f ReconciliationFlag
		var created time.Time
		if rows.Scan(&f.ID, &f.RunID, &f.Kind, &f.Reference, &f.ProviderReference,
			&f.ExpectedAmount, &f.ActualAmount, &f.Detail, &f.Resolved, &created) == nil {
			f.CreatedAt = created.Format("2006-01-02 15:04")
			out = append(out, f)
		}
	}
	return out
}

// --- helpers ---------------------------------------------------------------

func lockWallet(tx *sql.Tx, tenantID, creditType string) (Wallet, error) {
	if _, err := tx.Exec(`INSERT INTO public.credit_wallets
		(id, tenant_id, credit_type, available, reserved)
		VALUES ($1,$2,$3,0,0) ON CONFLICT (tenant_id, credit_type) DO NOTHING`,
		NewID("WAL"), tenantID, creditType); err != nil {
		return Wallet{}, err
	}
	var w Wallet
	var updated time.Time
	err := tx.QueryRow(`SELECT id, tenant_id, credit_type, available, reserved, updated_at
		FROM public.credit_wallets WHERE tenant_id = $1 AND credit_type = $2 FOR UPDATE`,
		tenantID, creditType).
		Scan(&w.ID, &w.TenantID, &w.CreditType, &w.Available, &w.Reserved, &updated)
	return w, err
}

func insertLedger(tx *sql.Tx, w Wallet, e LedgerEntry, availAfter, resAfter int) error {
	meta, _ := json.Marshal(e.Metadata)
	_, err := tx.Exec(`INSERT INTO public.credit_ledger
		(id, wallet_id, tenant_id, credit_type, entry_type, delta_available,
		 delta_reserved, balance_available_after, balance_reserved_after, reason,
		 reference, idempotency_key, actor_user_id, resource_type, resource_id, metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb)`,
		firstNonEmpty(e.ID, NewID("LED")), w.ID, w.TenantID, w.CreditType,
		e.EntryType, e.DeltaAvailable, e.DeltaReserved, availAfter, resAfter,
		e.Reason, e.Reference, firstNonEmpty(e.IdempotencyKey, NewID("IDK")),
		e.ActorUserID, e.ResourceType, e.ResourceID, string(meta))
	return err
}

func updateWallet(tx *sql.Tx, id string, available, reserved int) error {
	_, err := tx.Exec(`UPDATE public.credit_wallets
		SET available = $2, reserved = $3, updated_at = now() WHERE id = $1`,
		id, available, reserved)
	return err
}

// sortReviews is used by memory-only callers that need deterministic output.
func sortReviews(out []ExpertReview) {
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
}
