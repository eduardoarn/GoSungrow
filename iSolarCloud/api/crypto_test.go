package api

import (
	"bytes"
	"testing"
)

func TestAESRoundTrip(t *testing.T) {
	key := []byte("web1234567890abc")
	for _, plain := range []string{`{}`, `{"a":"1234567"}`, `{"a":"12345678"}`} {
		enc, err := encryptAES([]byte(plain), key)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := decryptAES(enc, key)
		if err != nil || !bytes.Equal(dec, []byte(plain)) {
			t.Fatalf("round trip %q: got %q, %v", plain, dec, err)
		}
	}
}

func TestNewEncryptedRequest(t *testing.T) {
	req, key, err := newEncryptedRequest("https://example.invalid/v1/x", []byte(`{"token":"42_abc"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 16 || req.Header.Get("x-random-secret-key") == "" || req.Header.Get("x-limit-obj") == "" {
		t.Fatal("missing key or headers")
	}
}
