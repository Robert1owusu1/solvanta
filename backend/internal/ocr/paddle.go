package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Paddle is an explicit alternative OCR provider. It speaks a small JSON
// contract so a self-hosted PaddleOCR service, a gateway, or a compatible
// vendor endpoint can be used without changing the marking pipeline:
//
//	POST <PADDLE_OCR_URL>
//	{"image":"<base64>","contentType":"image/jpeg"}
//	-> {"text":"...","math":"...","confidence":0.93,"warnings":["..."]}
type Paddle struct {
	url    string
	apiKey string
	client *http.Client
}

func NewPaddle(url, apiKey string, doer Doer) *Paddle {
	p := &Paddle{url: strings.TrimSpace(url), apiKey: strings.TrimSpace(apiKey)}
	if c, ok := doer.(*http.Client); ok && c != nil {
		p.client = c
	} else if doer == nil {
		p.client = &http.Client{Timeout: 60 * time.Second}
	} else {
		p.client = &http.Client{Timeout: 60 * time.Second, Transport: doerTransport{doer}}
	}
	return p
}

// doerTransport adapts an injected Doer to an http.Client transport, keeping
// the provider testable without a real network.
type doerTransport struct{ doer Doer }

func (t doerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.doer.Do(r)
}

func (p *Paddle) Kind() Kind { return KindPaddle }

type paddleRequest struct {
	Image       string `json:"image"`
	ContentType string `json:"contentType"`
}

type paddleResponse struct {
	Text       string   `json:"text"`
	Math       string   `json:"math"`
	Confidence float64  `json:"confidence"`
	Warnings   []string `json:"warnings"`
	Words      []Word   `json:"words"`
}

func (p *Paddle) Recognize(ctx context.Context, in Input) (*Result, error) {
	if len(in.Image) == 0 {
		return nil, ErrNoImage
	}
	if p.url == "" {
		return nil, fmt.Errorf("ocr: PADDLE_OCR_URL is not configured")
	}
	body, err := json.Marshal(paddleRequest{
		Image:       base64.StdEncoding.EncodeToString(in.Image),
		ContentType: contentTypeFor(in),
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	start := time.Now()
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ocr: paddle: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("ocr: paddle: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, fmt.Errorf("ocr: paddle: HTTP %d: %s", resp.StatusCode, msg)
	}
	var pr paddleResponse
	if err := json.Unmarshal(raw, &pr); err != nil {
		return nil, fmt.Errorf("ocr: paddle: malformed response: %w", err)
	}
	res := &Result{
		Text:       pr.Text,
		Math:       pr.Math,
		Confidence: pr.Confidence,
		Warnings:   pr.Warnings,
		Words:      pr.Words,
		DurationMS: time.Since(start).Milliseconds(),
	}
	res.finish(KindPaddle)
	return res, nil
}
