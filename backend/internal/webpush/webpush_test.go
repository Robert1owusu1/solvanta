package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"strings"
	"testing"

	"golang.org/x/crypto/hkdf"
)

// decryptForTest is an independent RFC 8291 reader: it takes the browser's
// private key (the side the test controls) and the body encrypt produced, and
// returns the plaintext. If encryption drifts from the spec this fails.
func decryptForTest(t *testing.T, uaPriv *ecdh.PrivateKey, authSecret, body []byte) []byte {
	t.Helper()
	if len(body) < 16+4+1+65 {
		t.Fatalf("body too short: %d", len(body))
	}
	salt := body[:16]
	rs := binary.BigEndian.Uint32(body[16:20])
	idLen := int(body[20])
	asPub := body[21 : 21+idLen]
	ciphertext := body[21+idLen:]
	if rs != 4096 {
		t.Fatalf("record size = %d, want 4096", rs)
	}
	asKey, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatalf("server public key: %v", err)
	}
	shared, err := uaPriv.ECDH(asKey)
	if err != nil {
		t.Fatalf("ecdh: %v", err)
	}
	uaPub := uaPriv.PublicKey().Bytes()
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPub...)
	ikm := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, shared, authSecret, keyInfo), ikm); err != nil {
		t.Fatal(err)
	}
	cek := make([]byte, 16)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt,
		[]byte("Content-Encoding: aes128gcm\x00")), cek); err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(hkdf.New(sha256.New, ikm, salt,
		[]byte("Content-Encoding: nonce\x00")), nonce); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	record, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if len(record) == 0 || record[len(record)-1] != 0x02 {
		t.Fatalf("missing last-record delimiter: %x", record)
	}
	return record[:len(record)-1]
}

func TestEncryptRoundTripsForBrowser(t *testing.T) {
	ua, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	if _, err := rand.Read(authSecret); err != nil {
		t.Fatal(err)
	}
	p256dh := base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(authSecret)

	payload := []byte(`{"title":"Results are out","body":"Kojo scored 8/10"}`)
	body, err := encrypt(p256dh, auth, payload)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	got := decryptForTest(t, ua, authSecret, body)
	if string(got) != string(payload) {
		t.Fatalf("plaintext = %q, want %q", got, payload)
	}
}

func TestEncryptUsesFreshSaltAndKeyPerMessage(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	p256dh := base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	a, err := encrypt(p256dh, auth, []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := encrypt(p256dh, auth, []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	if string(a[:16]) == string(b[:16]) {
		t.Fatal("two messages reused the same salt")
	}
}

func TestVAPIDTokenIsVerifiableES256(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := priv.PublicKey.ECDH()
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{
		PublicKey: base64.RawURLEncoding.EncodeToString(pub.Bytes()),
		Subject:   "mailto:ops@solvanta.app",
		key:       priv,
	}
	token, err := c.vapidToken("https://fcm.googleapis.com/fcm/send/abc")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token parts = %d, want 3", len(parts))
	}
	var header, claims map[string]any
	if err := json.Unmarshal(mustB64(t, parts[0]), &header); err != nil {
		t.Fatal(err)
	}
	if header["alg"] != "ES256" || header["typ"] != "JWT" {
		t.Fatalf("header = %v", header)
	}
	if err := json.Unmarshal(mustB64(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims["aud"] != "https://fcm.googleapis.com" {
		t.Fatalf("aud = %v", claims["aud"])
	}
	if claims["sub"] != "mailto:ops@solvanta.app" {
		t.Fatalf("sub = %v", claims["sub"])
	}
	sig := mustB64(t, parts[2])
	if len(sig) != 64 {
		t.Fatalf("signature length = %d, want 64", len(sig))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&priv.PublicKey, digest[:], r, s) {
		t.Fatal("signature does not verify")
	}
}

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	return b
}
