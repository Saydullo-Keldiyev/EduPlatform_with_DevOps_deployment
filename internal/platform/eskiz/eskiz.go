// Package eskiz — Eskiz.uz SMS API mijozi (notify.eskiz.uz).
// Har markaz o'z akkauntini ulaydi; token (30 kun) xotirada saqlanadi va 401 da yangilanadi.
package eskiz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Client struct {
	base string // https://notify.eskiz.uz/api
	http *http.Client

	mu     sync.Mutex
	tokens map[string]token // email -> token
}

type token struct {
	value   string
	expires time.Time
}

func New(base string) *Client {
	if base == "" {
		base = "https://notify.eskiz.uz/api"
	}
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 20 * time.Second}, tokens: map[string]token{}}
}

// Account — markazning Eskiz akkaunti.
type Account struct {
	Email    string
	Password string
	From     string // jo'natuvchi nomi (tasdiqlangan), masalan "4546"
}

var ErrAuth = errors.New("eskiz: login yoki parol noto'g'ri")

func (c *Client) login(ctx context.Context, a Account) (string, error) {
	c.mu.Lock()
	if t, ok := c.tokens[a.Email]; ok && time.Now().Before(t.expires) {
		c.mu.Unlock()
		return t.value, nil
	}
	c.mu.Unlock()

	body, _ := json.Marshal(map[string]string{"email": a.Email, "password": a.Password})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/auth/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusUnprocessableEntity {
		return "", ErrAuth
	}
	var r struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil || r.Data.Token == "" {
		return "", fmt.Errorf("eskiz login: javob noto'g'ri (%d)", res.StatusCode)
	}
	c.mu.Lock()
	c.tokens[a.Email] = token{value: r.Data.Token, expires: time.Now().Add(29 * 24 * time.Hour)}
	c.mu.Unlock()
	return r.Data.Token, nil
}

func (c *Client) forget(email string) {
	c.mu.Lock()
	delete(c.tokens, email)
	c.mu.Unlock()
}

// Check login ma'lumotlarini tekshiradi (sozlamani saqlashda).
func (c *Client) Check(ctx context.Context, a Account) error {
	c.forget(a.Email)
	_, err := c.login(ctx, a)
	return err
}

// Send SMS yuboradi va Eskiz xabar ID sini qaytaradi. phone: +998XXXXXXXXX.
func (c *Client) Send(ctx context.Context, a Account, phone, text string) (string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.login(ctx, a)
		if err != nil {
			return "", err
		}
		body, _ := json.Marshal(map[string]string{
			"mobile_phone": strings.TrimPrefix(phone, "+"), "message": text, "from": a.From,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/message/sms/send", bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := c.http.Do(req)
		if err != nil {
			return "", err
		}
		var r struct {
			ID      string `json:"id"`
			Message string `json:"message"`
			Status  string `json:"status"`
		}
		_ = json.NewDecoder(res.Body).Decode(&r)
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusUnauthorized && attempt == 0:
			c.forget(a.Email) // token eskirgan — qayta kiramiz
			continue
		case res.StatusCode >= 200 && res.StatusCode < 300:
			return r.ID, nil
		default:
			return "", fmt.Errorf("eskiz %d: %s", res.StatusCode, r.Message)
		}
	}
	return "", ErrAuth
}
