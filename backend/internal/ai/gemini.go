package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Gemini is the first Provider implementation. It uses the public
// generateContent REST endpoint and never receives a student's name.
type Gemini struct {
	cfg    Config
	client *http.Client
}

// NewGemini builds a Gemini provider. The request timeout is enforced by the
// engine as well; the client timeout is a second, transport-level guard.
func NewGemini(cfg Config) *Gemini {
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Gemini{cfg: cfg, client: &http.Client{Timeout: timeout}}
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiGenerationConfig struct {
	Temperature      float64        `json:"temperature"`
	MaxOutputTokens  int            `json:"maxOutputTokens"`
	ResponseMIMEType string         `json:"responseMimeType"`
	ResponseSchema   map[string]any `json:"responseSchema,omitempty"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent         `json:"systemInstruction,omitempty"`
	Contents          []geminiContent        `json:"contents"`
	GenerationConfig  geminiGenerationConfig `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Role  string       `json:"role"`
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

// Generate calls Gemini and returns the raw JSON text plus its meter.
func (g *Gemini) Generate(ctx context.Context, model string, p Prompt) (*ProviderResponse, error) {
	if g == nil {
		return nil, &ProviderError{StatusCode: 0, Message: "no Gemini provider is configured"}
	}
	if strings.TrimSpace(g.cfg.APIKey) == "" {
		return nil, &ProviderError{StatusCode: 0, Message: "GEMINI_API_KEY is not set"}
	}
	if strings.TrimSpace(model) == "" {
		return nil, &ProviderError{StatusCode: 0, Message: "no AI model id was supplied"}
	}
	body, err := json.Marshal(geminiRequest{
		SystemInstruction: &geminiContent{Parts: []geminiPart{{Text: p.System}}},
		Contents:          []geminiContent{{Role: "user", Parts: []geminiPart{{Text: p.User}}}},
		GenerationConfig: geminiGenerationConfig{
			Temperature:      0.1,
			MaxOutputTokens:  2048,
			ResponseMIMEType: "application/json",
			ResponseSchema:   evaluationSchema(),
		},
	})
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(g.cfg.BaseURL, "/") + "/models/" + url.PathEscape(model) +
		":generateContent"

	const maxAttempts = 3
	var lastErr error
	start := time.Now()
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		// The key goes in a header, not a query string: a URL key ends up in
		// proxy logs, error strings and traces.
		req.Header.Set("x-goog-api-key", g.cfg.APIKey)
		resp, err := g.client.Do(req)
		if err != nil {
			lastErr = &ProviderError{StatusCode: 0, Message: "could not reach the AI provider: " + err.Error()}
			if attempt < maxAttempts && sleepBackoff(ctx, attempt) {
				continue
			}
			break
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = &ProviderError{StatusCode: resp.StatusCode, Message: "could not read the AI response"}
			if attempt < maxAttempts && sleepBackoff(ctx, attempt) {
				continue
			}
			break
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := providerErrorMessage(raw, resp.StatusCode)
			lastErr = &ProviderError{StatusCode: resp.StatusCode, Message: msg}
			if retryableStatus(resp.StatusCode) && attempt < maxAttempts && sleepBackoff(ctx, attempt) {
				continue
			}
			return nil, lastErr
		}
		var gr geminiResponse
		if err := json.Unmarshal(raw, &gr); err != nil {
			return nil, &ProviderError{StatusCode: resp.StatusCode, Message: "the AI provider returned malformed JSON"}
		}
		if gr.Error != nil {
			return nil, &ProviderError{StatusCode: gr.Error.Code, Message: gr.Error.Message}
		}
		text := ""
		for _, c := range gr.Candidates {
			for _, part := range c.Content.Parts {
				if strings.TrimSpace(part.Text) != "" {
					if text != "" {
						text += "\n"
					}
					text += part.Text
				}
			}
		}
		if strings.TrimSpace(text) == "" {
			return nil, &ProviderError{StatusCode: resp.StatusCode, Message: "the AI provider returned no text"}
		}
		total := gr.UsageMetadata.TotalTokenCount
		if total == 0 {
			total = gr.UsageMetadata.PromptTokenCount + gr.UsageMetadata.CandidatesTokenCount
		}
		return &ProviderResponse{
			Text:         text,
			PromptTokens: gr.UsageMetadata.PromptTokenCount,
			OutputTokens: gr.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  total,
			DurationMS:   time.Since(start).Milliseconds(),
			RequestID:    firstNonEmpty(resp.Header.Get("x-goog-request-id"), resp.Header.Get("x-request-id")),
			Retries:      attempt - 1,
		}, nil
	}
	if lastErr == nil {
		lastErr = &ProviderError{StatusCode: 0, Message: "the AI provider did not answer"}
	}
	return nil, lastErr
}

func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func sleepBackoff(ctx context.Context, attempt int) bool {
	d := time.Duration(1<<uint(attempt-1)) * 400 * time.Millisecond
	if d > 3*time.Second {
		d = 3 * time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func providerErrorMessage(raw []byte, status int) string {
	var gr geminiResponse
	if json.Unmarshal(raw, &gr) == nil && gr.Error != nil && strings.TrimSpace(gr.Error.Message) != "" {
		return gr.Error.Message
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return fmt.Sprintf("the AI provider returned HTTP %d", status)
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
