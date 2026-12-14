// Package secret — bazada saqlanadigan maxfiy qiymatlarni (to'lov tizimlari kalitlari)
// AES-256-GCM bilan shifrlash. Kalit faqat muhit o'zgaruvchisida (SECRET_KEY) turadi:
// baza dampi oqib ketsa ham merchant kalitlari ochiq bo'lmaydi.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

type Box struct{ aead cipher.AEAD }

// New base64 ko'rinishidagi 32 baytli kalitdan Box yaratadi.
func New(keyB64 string) (*Box, error) {
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(key) != 32 {
		return nil, errors.New("SECRET_KEY: base64 ko'rinishida 32 bayt bo'lishi kerak (openssl rand -base64 32)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal: nonce + shifrlangan matn. aad — qiymat bog'langan kontekst (masalan, tenant ID):
// bir markaz kalitini boshqasiga ko'chirib qo'yib bo'lmaydi.
func (b *Box) Seal(plain, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plain, aad), nil
}

func (b *Box) Open(sealed, aad []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("secret: buzilgan qiymat")
	}
	out, err := b.aead.Open(nil, sealed[:n], sealed[n:], aad)
	if err != nil {
		return nil, fmt.Errorf("secret: ochib bo'lmadi: %w", err)
	}
	return out, nil
}
