// Package ai is Solvanta's answer-evaluation layer.
//
// It is deliberately independent of the OCR layer and of the deterministic
// matching engine: OCR reads the page, this package interprets an answer
// against a marking scheme, and the marking package validates and records the
// result. A provider is replaceable; Gemini is the first implementation.
//
// The package never fabricates a mark. When no provider is configured the
// engine reports itself not ready and the API refuses AI marking with a clear
// message, leaving the deterministic draft flow available.
package ai

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PromptVersion is bumped whenever the evaluation instructions or the
// required output shape change. Every evaluation records it, so a mark can
// always be traced to the prompt that produced it.
const PromptVersion = "2026-11-23.1"

// ProviderGemini is the provider name recorded in usage rows.
const ProviderGemini = "gemini"

// Routing modes accepted by AI_ROUTING_MODE.
const (
	RoutingAuto    = "auto"
	RoutingEconomy = "economy"
	RoutingComplex = "complex"
)

// Price is a model's cost in pesewas per million tokens.
type Price struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}

// Config holds the AI provider configuration. Nothing here is a secret that
// can reach the Flutter client: the API key stays on the server.
type Config struct {
	// APIKey authenticates Gemini (GEMINI_API_KEY). Empty means AI marking is
	// not configured; it is not an error at boot.
	APIKey string
	// BaseURL is the Gemini API root. Overridable for tests or a compatible
	// proxy. Defaults to Google's v1beta endpoint.
	BaseURL string

	// ComplexModel handles essays, structured answers, maths with working and
	// any answer escalated for a second opinion.
	ComplexModel string
	// EconomyModel handles short, objective and straightforward answers.
	EconomyModel string
	// FallbackModel is used only when the selected model is unavailable AND a
	// fallback was explicitly configured. There is no silent substitution.
	FallbackModel string

	// RoutingMode is auto, economy or complex.
	RoutingMode string
	// MinConfidence is the threshold below which an economy result is
	// escalated to the complex model (and below which a teacher sees a review
	// warning).
	MinConfidence float64

	// RequestTimeout bounds one provider call.
	RequestTimeout time.Duration
	// PaperTimeout bounds one whole-paper evaluation.
	PaperTimeout time.Duration
	// Concurrency bounds simultaneous provider calls for one paper.
	Concurrency int

	// InputPricePesewasPerMTok and OutputPricePesewasPerMTok are the default
	// prices. Pricing can be overridden per model in Pricing.
	InputPricePesewasPerMTok  int
	OutputPricePesewasPerMTok int
	// Pricing maps a model id to its price; a missing model uses the defaults.
	Pricing map[string]Price
}

// FromEnv builds the engine from the environment. It always returns an engine;
// Ready reports whether a provider key is present.
func FromEnv() *Engine {
	return New(configFromEnv())
}

func configFromEnv() Config {
	cfg := Config{
		APIKey:                    strings.TrimSpace(os.Getenv("GEMINI_API_KEY")),
		BaseURL:                   envOr("GEMINI_API_BASE_URL", "https://generativelanguage.googleapis.com/v1beta"),
		ComplexModel:              envOr("AI_MODEL_COMPLEX", "gemini-3.8-flash"),
		EconomyModel:              envOr("AI_MODEL_ECONOMY", "gemini-3.1-flash-lite"),
		FallbackModel:             strings.TrimSpace(os.Getenv("AI_MODEL_FALLBACK")),
		RoutingMode:               strings.ToLower(envOr("AI_ROUTING_MODE", RoutingAuto)),
		MinConfidence:             0.72,
		RequestTimeout:            60 * time.Second,
		PaperTimeout:              8 * time.Minute,
		Concurrency:               3,
		InputPricePesewasPerMTok:  0,
		OutputPricePesewasPerMTok: 0,
		Pricing:                   map[string]Price{},
	}
	if v := strings.TrimSpace(os.Getenv("AI_MIN_CONFIDENCE")); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f <= 1 {
			cfg.MinConfidence = f
		}
	}
	if v := strings.TrimSpace(os.Getenv("AI_REQUEST_TIMEOUT_SECONDS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RequestTimeout = time.Duration(n) * time.Second
		}
	}
	if v := strings.TrimSpace(os.Getenv("AI_PAPER_TIMEOUT_SECONDS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.PaperTimeout = time.Duration(n) * time.Second
		}
	}
	if v := strings.TrimSpace(os.Getenv("AI_CONCURRENCY")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 16 {
			cfg.Concurrency = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("AI_PRICE_INPUT_PESEWAS_PER_MTOK")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.InputPricePesewasPerMTok = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("AI_PRICE_OUTPUT_PESEWAS_PER_MTOK")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.OutputPricePesewasPerMTok = n
		}
	}
	if raw := strings.TrimSpace(os.Getenv("AI_PRICE_JSON")); raw != "" {
		var prices map[string]Price
		if json.Unmarshal([]byte(raw), &prices) == nil {
			for k, p := range prices {
				cfg.Pricing[strings.TrimSpace(k)] = p
			}
		}
	}
	switch cfg.RoutingMode {
	case RoutingAuto, RoutingEconomy, RoutingComplex:
	default:
		cfg.RoutingMode = RoutingAuto
	}
	if cfg.ComplexModel == "" {
		cfg.ComplexModel = "gemini-3.8-flash"
	}
	if cfg.EconomyModel == "" {
		cfg.EconomyModel = "gemini-3.1-flash-lite"
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// Ready reports whether the engine can call a provider. An injected provider
// (tests, a self-hosted gateway) counts as ready even without a Gemini key.
func (e *Engine) Ready() bool {
	return e != nil && e.provider != nil
}

// Status is the safe, secret-free summary the API exposes.
type Status struct {
	Ready              bool     `json:"ready"`
	Provider           string   `json:"provider"`
	ComplexModel       string   `json:"complexModel"`
	EconomyModel       string   `json:"economyModel"`
	FallbackModel      string   `json:"fallbackModel,omitempty"`
	RoutingMode        string   `json:"routingMode"`
	MinConfidence      float64  `json:"minConfidence"`
	PromptVersion      string   `json:"promptVersion"`
	PricingConfigured  bool     `json:"pricingConfigured"`
	PricedModels       []string `json:"pricedModels,omitempty"`
	RequestTimeoutMS   int64    `json:"requestTimeoutMs"`
	PaperTimeoutMS     int64    `json:"paperTimeoutMs"`
	Concurrency        int      `json:"concurrency"`
	UnavailableMessage string   `json:"unavailableMessage,omitempty"`
}

// Status returns a safe summary. It never contains the API key.
func (e *Engine) Status() Status {
	if e == nil {
		return Status{UnavailableMessage: "AI marking is not configured"}
	}
	models := []string{}
	for m := range e.cfg.Pricing {
		models = append(models, m)
	}
	sort.Strings(models)
	s := Status{
		Ready:             e.Ready(),
		Provider:          ProviderGemini,
		ComplexModel:      e.cfg.ComplexModel,
		EconomyModel:      e.cfg.EconomyModel,
		FallbackModel:     e.cfg.FallbackModel,
		RoutingMode:       e.cfg.RoutingMode,
		MinConfidence:     e.cfg.MinConfidence,
		PromptVersion:     PromptVersion,
		PricingConfigured: e.cfg.InputPricePesewasPerMTok > 0 || e.cfg.OutputPricePesewasPerMTok > 0 || len(e.cfg.Pricing) > 0,
		PricedModels:      models,
		RequestTimeoutMS:  e.cfg.RequestTimeout.Milliseconds(),
		PaperTimeoutMS:    e.cfg.PaperTimeout.Milliseconds(),
		Concurrency:       e.cfg.Concurrency,
	}
	if !s.Ready {
		s.UnavailableMessage = "AI marking is not configured on this server. Set GEMINI_API_KEY to enable it."
	}
	return s
}
