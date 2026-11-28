package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Paystack is the only payment gateway. The client below covers the four
// operations the billing system needs: initialize a checkout, verify one
// transaction, charge a stored authorization for a renewal, and refund.
//
// The webhook signature is verified with HMAC-SHA512 over the exact raw body
// and a constant-time comparison, before the body is parsed.

const defaultPaystackBase = "https://api.paystack.co"

// PaystackConfig configures the client. BaseURL is overridable for tests and
// for a local stub; it must be HTTPS in production.
type PaystackConfig struct {
	SecretKey   string
	PublicKey   string
	BaseURL     string
	CallbackURL string
	// TestMode is informational: the secret key's prefix (sk_test_/sk_live_)
	// is what Paystack actually enforces.
	TestMode bool
	HTTP     *http.Client
}

// PaystackClient talks to the Paystack REST API.
type PaystackClient struct {
	secret      string
	public      string
	base        string
	callbackURL string
	testMode    bool
	http        *http.Client
}

// NewPaystack builds a client. An empty secret is allowed so the server can
// boot in testing mode without a key; every call then fails with a clear
// message instead of panicking.
func NewPaystack(cfg PaystackConfig) *PaystackClient {
	base := strings.TrimRight(firstNonEmpty(cfg.BaseURL, defaultPaystackBase), "/")
	client := cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &PaystackClient{
		secret: cfg.SecretKey, public: cfg.PublicKey, base: base,
		callbackURL: cfg.CallbackURL, testMode: cfg.TestMode, http: client,
	}
}

// PaystackFromEnv builds a client from PAYSTACK_SECRET_KEY,
// PAYSTACK_PUBLIC_KEY, PAYSTACK_BASE_URL and PAYSTACK_CALLBACK_URL.
func PaystackFromEnv() *PaystackClient {
	secret := strings.TrimSpace(os.Getenv("PAYSTACK_SECRET_KEY"))
	return NewPaystack(PaystackConfig{
		SecretKey:   secret,
		PublicKey:   strings.TrimSpace(os.Getenv("PAYSTACK_PUBLIC_KEY")),
		BaseURL:     strings.TrimSpace(os.Getenv("PAYSTACK_BASE_URL")),
		CallbackURL: strings.TrimSpace(os.Getenv("PAYSTACK_CALLBACK_URL")),
		TestMode:    strings.HasPrefix(secret, "sk_test_"),
	})
}

// Configured reports whether a secret key is present.
func (p *PaystackClient) Configured() bool { return p != nil && p.secret != "" }

// TestMode reports whether the key is a test key.
func (p *PaystackClient) TestMode() bool { return p != nil && p.testMode }

// PublicKey is safe to expose to the client; the secret key never is.
func (p *PaystackClient) PublicKey() string {
	if p == nil {
		return ""
	}
	return p.public
}

// CallbackURL is where Paystack returns the payer.
func (p *PaystackClient) CallbackURL() string {
	if p == nil {
		return ""
	}
	return p.callbackURL
}

// APIError is a non-2xx or status=false response from Paystack.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("paystack: %s (HTTP %d)", e.Message, e.StatusCode)
	}
	return "paystack: " + e.Message
}

type apiEnvelope struct {
	Status  bool            `json:"status"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// InitializeRequest starts a hosted checkout.
type InitializeRequest struct {
	Email       string
	Amount      int // pesewas
	Currency    string
	Reference   string
	CallbackURL string
	Channels    []string
	Metadata    map[string]string
}

// InitializeResult is the redirect the client opens.
type InitializeResult struct {
	AuthorizationURL string `json:"authorizationUrl"`
	AccessCode       string `json:"accessCode"`
	Reference        string `json:"reference"`
}

// Initialize creates a Paystack transaction. Amount is integer pesewas, which
// is exactly what Paystack expects for GHS.
func (p *PaystackClient) Initialize(ctx context.Context, req InitializeRequest) (InitializeResult, error) {
	if !p.Configured() {
		return InitializeResult{}, &APIError{Message: "PAYSTACK_SECRET_KEY is not set"}
	}
	if req.Email == "" || req.Amount <= 0 || req.Reference == "" {
		return InitializeResult{}, &APIError{Message: "email, amount and reference are required"}
	}
	body := map[string]any{
		"email":     req.Email,
		"amount":    req.Amount,
		"currency":  firstNonEmpty(req.Currency, "GHS"),
		"reference": req.Reference,
	}
	if cb := firstNonEmpty(req.CallbackURL, p.callbackURL); cb != "" {
		body["callback_url"] = cb
	}
	if len(req.Channels) > 0 {
		body["channels"] = req.Channels
	}
	if len(req.Metadata) > 0 {
		body["metadata"] = req.Metadata
	}
	var out struct {
		AuthorizationURL string `json:"authorization_url"`
		AccessCode       string `json:"access_code"`
		Reference        string `json:"reference"`
	}
	if err := p.do(ctx, http.MethodPost, "/transaction/initialize", body, &out); err != nil {
		return InitializeResult{}, err
	}
	return InitializeResult{
		AuthorizationURL: out.AuthorizationURL, AccessCode: out.AccessCode,
		Reference: out.Reference,
	}, nil
}

// Transaction is the verified shape of one Paystack transaction. It carries
// only non-sensitive card metadata: Paystack's reusable authorization code,
// last four digits and brand.
type Transaction struct {
	ID              int64            `json:"id"`
	Reference       string           `json:"reference"`
	Status          string           `json:"status"`
	Amount          int              `json:"amount"`
	Currency        string           `json:"currency"`
	PaidAt          string           `json:"paid_at"`
	Channel         string           `json:"channel"`
	GatewayResponse string           `json:"gateway_response"`
	Fees            int              `json:"fees"`
	Customer        PaystackCustomer `json:"customer"`
	Authorization   PaystackAuth     `json:"authorization"`
	Metadata        map[string]any   `json:"metadata"`
}

// PaystackCustomer is the non-sensitive customer record.
type PaystackCustomer struct {
	Email        string `json:"email"`
	CustomerCode string `json:"customer_code"`
}

// PaystackAuth is the reusable authorization, never a card number.
type PaystackAuth struct {
	AuthorizationCode string `json:"authorization_code"`
	Last4             string `json:"last4"`
	Brand             string `json:"brand"`
	Bank              string `json:"bank"`
	ExpMonth          string `json:"exp_month"`
	ExpYear           string `json:"exp_year"`
	Channel           string `json:"channel"`
	Reusable          bool   `json:"reusable"`
}

// Verify fetches a transaction by reference from Paystack. This is the
// server-side fallback when a webhook is delayed or lost; fulfilment still
// checks the amount and currency.
func (p *PaystackClient) Verify(ctx context.Context, reference string) (Transaction, error) {
	if !p.Configured() {
		return Transaction{}, &APIError{Message: "PAYSTACK_SECRET_KEY is not set"}
	}
	var out Transaction
	if err := p.do(ctx, http.MethodGet, "/transaction/verify/"+url.PathEscape(reference), nil, &out); err != nil {
		return Transaction{}, err
	}
	return out, nil
}

// ChargeAuthorizationRequest charges a stored authorization for a renewal.
type ChargeAuthorizationRequest struct {
	Email             string
	Amount            int
	Currency          string
	AuthorizationCode string
	Reference         string
	Metadata          map[string]string
}

// ChargeAuthorization collects a renewal without the payer present. It is only
// used when the subscription carries a reusable authorization code.
func (p *PaystackClient) ChargeAuthorization(ctx context.Context, req ChargeAuthorizationRequest) (Transaction, error) {
	if !p.Configured() {
		return Transaction{}, &APIError{Message: "PAYSTACK_SECRET_KEY is not set"}
	}
	if req.Email == "" || req.Amount <= 0 || req.AuthorizationCode == "" || req.Reference == "" {
		return Transaction{}, &APIError{Message: "email, amount, authorizationCode and reference are required"}
	}
	body := map[string]any{
		"email":              req.Email,
		"amount":             req.Amount,
		"currency":           firstNonEmpty(req.Currency, "GHS"),
		"authorization_code": req.AuthorizationCode,
		"reference":          req.Reference,
	}
	if len(req.Metadata) > 0 {
		body["metadata"] = req.Metadata
	}
	var out Transaction
	if err := p.do(ctx, http.MethodPost, "/transaction/charge_authorization", body, &out); err != nil {
		return Transaction{}, err
	}
	return out, nil
}

// RefundRequest asks Paystack to refund all or part of a transaction.
type RefundRequest struct {
	Reference    string
	Amount       int // pesewas; 0 means the full amount
	Reason       string
	MerchantNote string
}

// RefundResult is Paystack's refund record.
type RefundResult struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	Amount    int    `json:"amount"`
	Currency  string `json:"currency"`
	Reference string `json:"transaction_reference"`
}

// Refund reverses a collected payment. It is idempotent on Paystack's side for
// the same transaction.
func (p *PaystackClient) Refund(ctx context.Context, req RefundRequest) (RefundResult, error) {
	if !p.Configured() {
		return RefundResult{}, &APIError{Message: "PAYSTACK_SECRET_KEY is not set"}
	}
	body := map[string]any{"transaction": req.Reference}
	if req.Amount > 0 {
		body["amount"] = req.Amount
	}
	if req.Reason != "" {
		body["reason"] = req.Reason
	}
	if req.MerchantNote != "" {
		body["merchant_note"] = req.MerchantNote
	}
	var out RefundResult
	if err := p.do(ctx, http.MethodPost, "/refund", body, &out); err != nil {
		return RefundResult{}, err
	}
	return out, nil
}

// ListTransactions pages through Paystack's transactions for reconciliation.
// from and to are yyyy-MM-dd.
func (p *PaystackClient) ListTransactions(ctx context.Context, from, to string, page int) ([]Transaction, error) {
	if !p.Configured() {
		return nil, &APIError{Message: "PAYSTACK_SECRET_KEY is not set"}
	}
	if page <= 0 {
		page = 1
	}
	q := url.Values{}
	q.Set("from", from)
	q.Set("to", to)
	q.Set("perPage", "100")
	q.Set("page", strconv.Itoa(page))
	var out []Transaction
	if err := p.do(ctx, http.MethodGet, "/transaction?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// VerifySignature validates the x-paystack-signature header. Paystack signs the
// exact raw request body with HMAC-SHA512 using the secret key. hmac.Equal is
// constant-time, so a wrong signature leaks no timing information.
func VerifySignature(secret string, body []byte, signature string) bool {
	if secret == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write(body)
	expected := mac.Sum(nil)
	given, err := hex.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return false
	}
	return hmac.Equal(given, expected)
}

// VerifyWebhook checks a Paystack webhook signature using this client's secret.
func (p *PaystackClient) VerifyWebhook(body []byte, signature string) bool {
	return p != nil && VerifySignature(p.secret, body, signature)
}

func (p *PaystackClient) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env apiEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return &APIError{StatusCode: resp.StatusCode, Message: "invalid response from Paystack"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !env.Status {
		msg := env.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return &APIError{StatusCode: resp.StatusCode, Message: msg}
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return &APIError{StatusCode: resp.StatusCode, Message: "could not read Paystack data"}
		}
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
