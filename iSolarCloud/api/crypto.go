package api

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
)

// iSolarCloud rejects plaintext requests with "Request is not encrypted".
// These are the keys embedded in the iSolarCloud web application; they are not
// account credentials, but Sungrow may rotate them at any time.
// Ported from https://github.com/triamazikamno/GoSungrow (branch "encryption").
const (
	apiPublicKey = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQCkecphb6vgsBx4LJknKKes-eyj7-RKQ3fikF5B67EObZ3t4moFZyMGuuJPiadYdaxvRqtxyblIlVM7omAasROtKRhtgKwwRxo2a6878qBhTgUVlsqugpI_7ZC9RmO2Rpmr8WzDeAapGANfHN5bVr7G7GYGwIrjvyxMrAVit_oM4wIDAQAB"
	apiAccessKey = "9grzgbmxdsp3arfmmgq347xjbza4ysps"
)

const randomLetters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func randomWord(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(randomLetters))))
		if err != nil {
			return "", err
		}
		b[i] = randomLetters[idx.Int64()]
	}
	return string(b), nil
}

// encryptAES - AES-128-ECB with PKCS7 padding, hex encoded.
func encryptAES(data []byte, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	size := block.BlockSize()
	pad := size - len(data)%size
	plain := append(append([]byte{}, data...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(plain))
	for i := 0; i < len(plain); i += size {
		block.Encrypt(out[i:i+size], plain[i:i+size])
	}
	return []byte(hex.EncodeToString(out)), nil
}

func decryptAES(data []byte, key []byte) ([]byte, error) {
	encrypted, err := hex.DecodeString(string(bytes.TrimSpace(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid encrypted response: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	size := block.BlockSize()
	if len(encrypted) == 0 || len(encrypted)%size != 0 {
		return nil, errors.New("invalid encrypted response length")
	}
	out := make([]byte, len(encrypted))
	for i := 0; i < len(encrypted); i += size {
		block.Decrypt(out[i:i+size], encrypted[i:i+size])
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > size || !bytes.Equal(out[len(out)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errors.New("invalid encrypted response padding")
	}
	return bytes.TrimSpace(out[:len(out)-pad]), nil
}

func encryptRSA(value []byte) (string, error) {
	der, err := base64.URLEncoding.DecodeString(apiPublicKey)
	if err != nil {
		return "", err
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", err
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return "", errors.New("API public key is not RSA")
	}
	encrypted, err := rsa.EncryptPKCS1v15(rand.Reader, key, value)
	if err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(encrypted), nil
}

// newEncryptedRequest builds the encrypted POST and returns the AES key needed to read the response.
func newEncryptedRequest(url string, body []byte) (*http.Request, []byte, error) {
	var fields map[string]interface{}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return nil, nil, err
	}

	nonce, err := randomWord(32)
	if err != nil {
		return nil, nil, err
	}
	fields["api_key_param"] = map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
		"nonce":     nonce,
	}
	body, err = json.Marshal(fields)
	if err != nil {
		return nil, nil, err
	}

	suffix, err := randomWord(13)
	if err != nil {
		return nil, nil, err
	}
	key := []byte("web" + suffix)
	data, err := encryptAES(body, key)
	if err != nil {
		return nil, nil, err
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	secret, err := encryptRSA(key)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-access-key", apiAccessKey)
	req.Header.Set("x-random-secret-key", secret)

	// Authenticated requests also carry the user ID, (the token prefix).
	token, _ := fields["token"].(string)
	if userId, _, found := strings.Cut(token, "_"); found && userId != "" {
		limit, err := encryptRSA([]byte(userId))
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("x-limit-obj", limit)
	}

	return req, key, nil
}
