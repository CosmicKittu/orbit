// Package mirror keeps a copy of Orbit on a server of the user's own, for
// reading and for saving thoughts away from the laptop. The laptop holds the
// main copy and starts every exchange, so it never has to be reachable.
package mirror

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// Thought is something typed on the copy that the laptop doesn't have yet.
type Thought struct {
	ID   string    `json:"id"`
	Body string    `json:"body"`
	At   time.Time `json:"at"`
}

// NewKey makes the secret that the laptop and the copy share.
func NewKey() string {
	raw := make([]byte, 32)
	rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func ValidKey(key string) error {
	if raw, err := base64.RawURLEncoding.DecodeString(key); err != nil || len(raw) != 32 {
		return errors.New("the copy key must be the one Orbit made for you, unchanged")
	}
	return nil
}

// derive makes a separate key for each use, so that none reveals another.
func derive(key, use string) []byte {
	out, err := hkdf.Key(sha256.New, []byte(key), nil, "orbit copy: "+use, 32)
	if err != nil {
		panic(err) // only for impossible lengths
	}
	return out
}

func pushToken(key string) string { return hex.EncodeToString(derive(key, "push")) }

// box encrypts what is stored, so that the database provider can't read it.
type box struct{ aead cipher.AEAD }

func newBox(key string) box {
	block, err := aes.NewCipher(derive(key, "storage"))
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return box{aead}
}

func (b box) seal(plain []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	rand.Read(nonce)
	return b.aead.Seal(nonce, nonce, plain, nil)
}

func (b box) open(sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("stored data is damaged")
	}
	plain, err := b.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return nil, errors.New("stored data can't be read with this copy key")
	}
	return plain, nil
}
