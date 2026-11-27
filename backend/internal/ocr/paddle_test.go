package ocr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPaddleRecognizeSendsImageAndParsesResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Image       string `json:"image"`
			ContentType string `json:"contentType"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if body.ContentType != "image/png" {
			t.Errorf("contentType = %q", body.ContentType)
		}
		if raw, err := base64.StdEncoding.DecodeString(body.Image); err != nil || string(raw) != "page" {
			t.Errorf("image = %q err=%v", raw, err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text":       "2/4",
			"math":       "\\frac{2}{4}",
			"confidence": 0.91,
			"warnings":   []string{"faint pencil"},
		})
	}))
	defer srv.Close()

	p := NewPaddle(srv.URL, "test-key", nil)
	res, err := p.Recognize(context.Background(), Input{Image: []byte("page"), ContentType: "image/png"})
	if err != nil {
		t.Fatalf("Recognize: %v", err)
	}
	if res.Text != "2/4" || res.Math != "\\frac{2}{4}" || res.Confidence != 0.91 {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Warnings) != 1 || res.Provider != KindPaddle {
		t.Fatalf("warnings/provider = %+v", res)
	}
}

func TestPaddleRefusesEmptyImageAndBadStatus(t *testing.T) {
	p := NewPaddle("http://example.invalid", "", nil)
	if _, err := p.Recognize(context.Background(), Input{}); err != ErrNoImage {
		t.Fatalf("empty image error = %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusBadGateway)
	}))
	defer srv.Close()
	p = NewPaddle(srv.URL, "", nil)
	if _, err := p.Recognize(context.Background(), Input{Image: []byte("x")}); err == nil {
		t.Fatal("expected an HTTP error")
	}
}

func TestRouterSelectsPaddleForAnExplicitOverride(t *testing.T) {
	math := &spyProvider{kind: KindMathpix, text: "math"}
	text := &spyProvider{kind: KindVision, text: "text"}
	paddle := &spyProvider{kind: KindPaddle, text: "paddle"}
	r := NewRouterWithAll(math, text, paddle)
	if got := r.Provider("MATH", "paddle"); got.Kind() != KindPaddle {
		t.Fatalf("explicit paddle route = %s", got.Kind())
	}
	if got := r.Provider("ENG", "paddle"); got.Kind() != KindPaddle {
		t.Fatalf("override on non-math = %s", got.Kind())
	}
	if got := r.Provider("MATH", ""); got.Kind() != KindMathpix {
		t.Fatalf("math default = %s", got.Kind())
	}
}

type spyProvider struct {
	kind Kind
	text string
}

func (s *spyProvider) Kind() Kind { return s.kind }
func (s *spyProvider) Recognize(context.Context, Input) (*Result, error) {
	return &Result{Text: s.text, Provider: s.kind}, nil
}
