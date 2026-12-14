// Package telegram — Telegram Bot API uchun minimal mijoz (har markazning o'z boti,
// shuning uchun token har chaqiruvda beriladi).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Client struct {
	base string // https://api.telegram.org (testlarda — soxta server)
	http *http.Client
}

func New(base string) *Client {
	if base == "" {
		base = "https://api.telegram.org"
	}
	return &Client{base: base, http: &http.Client{Timeout: 40 * time.Second}}
}

// Error — Telegram qaytargan xato. Code 403 — foydalanuvchi botni bloklagan,
// 429 — juda tez (RetryAfter soniyadan keyin).
type Error struct {
	Code        int
	Description string
	RetryAfter  int
}

func (e *Error) Error() string { return fmt.Sprintf("telegram %d: %s", e.Code, e.Description) }

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (c *Client) call(ctx context.Context, token, method string, params any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/%s", c.base, token, method), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r apiResponse
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return fmt.Errorf("telegram %s: javob o'qilmadi (%d): %w", method, res.StatusCode, err)
	}
	if !r.OK {
		return &Error{Code: r.ErrorCode, Description: r.Description, RetryAfter: r.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	UserID      int64  `json:"user_id"`
}

type Message struct {
	MessageID int64    `json:"message_id"`
	From      *User    `json:"from"`
	Chat      Chat     `json:"chat"`
	Text      string   `json:"text"`
	Contact   *Contact `json:"contact"`
}

type MemberUpdate struct {
	Chat          Chat `json:"chat"`
	NewChatMember struct {
		Status string `json:"status"` // "kicked" — bot bloklandi
	} `json:"new_chat_member"`
}

type Update struct {
	UpdateID     int64         `json:"update_id"`
	Message      *Message      `json:"message"`
	MyChatMember *MemberUpdate `json:"my_chat_member"`
}

func (c *Client) GetMe(ctx context.Context, token string) (User, error) {
	var u User
	err := c.call(ctx, token, "getMe", map[string]any{}, &u)
	return u, err
}

// Keyboard — pastki tugmalar. RequestContact — "telefon raqamni yuborish" tugmasi.
type Button struct {
	Text           string `json:"text"`
	RequestContact bool   `json:"request_contact,omitempty"`
}

type ReplyMarkup struct {
	Keyboard       [][]Button `json:"keyboard,omitempty"`
	ResizeKeyboard bool       `json:"resize_keyboard,omitempty"`
	RemoveKeyboard bool       `json:"remove_keyboard,omitempty"`
}

func Keyboard(rows ...[]Button) *ReplyMarkup {
	return &ReplyMarkup{Keyboard: rows, ResizeKeyboard: true}
}

// SendMessage matn yuboradi (HTML formatda) va xabar ID sini qaytaradi.
func (c *Client) SendMessage(ctx context.Context, token string, chatID int64, text string, markup *ReplyMarkup) (int64, error) {
	p := map[string]any{"chat_id": chatID, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true}
	if markup != nil {
		p["reply_markup"] = markup
	}
	var m Message
	err := c.call(ctx, token, "sendMessage", p, &m)
	return m.MessageID, err
}

// GetUpdates — long polling (dev muhit). timeout soniyada.
func (c *Client) GetUpdates(ctx context.Context, token string, offset int64, timeout int) ([]Update, error) {
	var u []Update
	err := c.call(ctx, token, "getUpdates", map[string]any{
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "my_chat_member"},
	}, &u)
	return u, err
}

// SetWebhook — prod: Telegram yangilanishlarni url ga yuboradi, secret X-Telegram-Bot-Api-Secret-Token sarlavhasida.
func (c *Client) SetWebhook(ctx context.Context, token, url, secret string) error {
	return c.call(ctx, token, "setWebhook", map[string]any{
		"url": url, "secret_token": secret, "allowed_updates": []string{"message", "my_chat_member"},
	}, nil)
}

func (c *Client) DeleteWebhook(ctx context.Context, token string) error {
	return c.call(ctx, token, "deleteWebhook", map[string]any{}, nil)
}
