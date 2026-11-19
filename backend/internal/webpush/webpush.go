// Package webpush delivers a notification to a browser's Push API endpoint
// using the standards the browser expects: VAPID (RFC 8292) for the request's
// identity and aes128gcm (RFC 8188/8291) for the payload.
//
// It is deliberately small and dependency-free beyond x/crypto's HKDF: the
// platform only needs "send this title/body to this endpoint", and the keys
// arrive from the environment (VAPID_PRIVATE_KEY, VAPID_SUBJECT). With no key
// configured FromEnv returns nil and the server keeps working — the in-app
// notification feed is still the source of truth.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/hkdf"
)

// ErrGone means the push service no longer knows the subscription (404/410).
// The caller should delete the stored endpoint rather than retry.
var ErrGone = errors.New("webpush: subscription is gone")

// Client signs and encrypts web-push requests with one VAPID key pair.
type Client struct {
	// PublicKey is the base64url-encoded uncompressed P-256 point a browser
	// passes to pushManager.subscribe (applicationServerKey).
	PublicKey string
	Subject   string
	HTTP      *http.Client

	key *ecdsa.PrivateKey
}

// FromEnv builds a client from VAPID_PRIVATE_KEY (base64url 32-byte scalar or
// PEM) and VAPID_SUBJECT (a mailto: or https: contact). It returns nil when no
// key is configured — web push is simply off, not misconfigured.
func FromEnv() *Client {
	raw := strings.TrimSpace(os.Getenv("VAPID_PRIVATE_KEY"))
	if raw == "" {
		return nil
	}
	key, err := parsePrivateKey(raw)
	if err != nil {
		return nil
	}
	subject := strings.TrimSpace(os.Getenv("VAPID_SUBJECT"))
	if subject == "" {
		subject = "mailto:admin@solvanta.app"
	}
	pub, err := key.PublicKey.ECDH()
	if err != nil {
		return nil
	}
	return &Client{
		PublicKey: base64.RawURLEncoding.EncodeToString(pub.Bytes()),
		Subject:   subject,
		HTTP:      &http.Client{Timeout: 15 * time.Second},
		key:       key,
	}
}

func parsePrivateKey(raw string) (*ecdsa.PrivateKey, error) {
	if strings.Contains(raw, "BEGIN") {
		block, _ := pem.Decode([]byte(raw))
		if block == nil {
			return nil, errors.New("webpush: invalid PEM")
		}
		if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			return k, nil
		}
		any, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		k, ok := any.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("webpush: not an EC private key")
		}
		return k, nil
	}
	// Unpadded base64url of the 32-byte scalar, as web-push libraries emit.
	b, err := decodeKey(raw)
	if err != nil {
		return nil, err
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("webpush: expected a 32-byte private key, got %d", len(b))
	}
	curve := elliptic.P256()
	d := new(big.Int).SetBytes(b)
	x, y := curve.ScalarBaseMult(b)
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y},
		D:         d,
	}, nil
}

// decodeKey accepts padded or unpadded base64 (URL or standard alphabet): keys
// copied out of different tools arrive in either form.
func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

// Send encrypts payload for one subscription and POSTs it to the push service.
// payload is the JSON the service worker receives ({"title":…,"body":…}).
func (c *Client) Send(ctx context.Context, endpoint, p256dh, auth string, payload []byte) error {
	if c == nil {
		return errors.New("webpush: not configured")
	}
	body, err := encrypt(p256dh, auth, payload)
	if err != nil {
		return err
	}
	jwt, err := c.vapidToken(endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "3600")
	req.Header.Set("Urgency", "normal")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+c.PublicKey)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return ErrGone
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("webpush: push service returned %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// vapidToken builds the ES256 JWT for one endpoint: aud is the endpoint's
// origin, valid for 12 hours (the maximum a push service accepts).
func (c *Client) vapidToken(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("webpush: invalid endpoint")
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": time.Now().Add(12 * time.Hour).Unix(),
		"sub": c.Subject,
	})
	if err != nil {
		return "", err
	}
	signingInput := header + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, c.key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// encrypt implements RFC 8291 for a single record. The returned body is the
// aes128gcm content-coding header followed by one AES-128-GCM ciphertext.
func encrypt(p256dh, auth string, plaintext []byte) ([]byte, error) {
	uaBytes, err := decodeKey(p256dh)
	if err != nil {
		return nil, fmt.Errorf("webpush: bad p256dh: %w", err)
	}
	authSecret, err := decodeKey(auth)
	if err != nil {
		return nil, fmt.Errorf("webpush: bad auth secret: %w", err)
	}
	curve := ecdh.P256()
	uaPub, err := curve.NewPublicKey(uaBytes)
	if err != nil {
		return nil, fmt.Errorf("webpush: bad p256dh point: %w", err)
	}
	eph, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPub := eph.PublicKey().Bytes()

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}

	// IKM = HKDF(auth_secret, ecdh_secret, "WebPush: info" || 0 || ua || as)
	keyInfo := append([]byte("WebPush: info\x00"), uaBytes...)
	keyInfo = append(keyInfo, asPub...)
	ikm := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, authSecret, keyInfo), ikm); err != nil {
		return nil, err
	}
	cek := make([]byte, 16)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt,
		[]byte("Content-Encoding: aes128gcm\x00")), cek); err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt,
		[]byte("Content-Encoding: nonce\x00")), nonce); err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// 0x02 marks the last (only) record, as RFC 8188 requires.
	record := append(append([]byte{}, plaintext...), 0x02)
	ciphertext := gcm.Seal(nil, nonce, record, nil)

	var out bytes.Buffer
	out.Write(salt)
	var rs [4]byte
	binary.BigEndian.PutUint32(rs[:], 4096)
	out.Write(rs[:])
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(ciphertext)
	return out.Bytes(), nil
}
