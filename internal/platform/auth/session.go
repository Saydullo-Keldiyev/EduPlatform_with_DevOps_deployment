package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type SessionKind string

const (
	KindTenant   SessionKind = "tenant"   // markaz xodimi
	KindPlatform SessionKind = "platform" // SuperAdmin (platforma jamoasi)
)

type Session struct {
	Kind      SessionKind `json:"kind"`
	UserID    uuid.UUID   `json:"user_id"`
	TenantID  uuid.UUID   `json:"tenant_id,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

var ErrNoSession = errors.New("auth: sessiya topilmadi")

// Sessions Redis'da saqlanadi. Kalit sifatida tokenning SHA-256 xeshi ishlatiladi:
// Redis dampi oqib ketsa ham undagi kalitlar bilan tizimga kirib bo'lmaydi.
type Sessions struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewSessions(rdb *redis.Client, ttl time.Duration) *Sessions {
	return &Sessions{rdb: rdb, ttl: ttl}
}

func (s *Sessions) TTL() time.Duration { return s.ttl }

func (s *Sessions) Create(ctx context.Context, sess Session) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sess.CreatedAt = time.Now().UTC()
	b, err := json.Marshal(sess)
	if err != nil {
		return "", err
	}
	if err := s.rdb.Set(ctx, key(token), b, s.ttl).Err(); err != nil {
		return "", fmt.Errorf("session save: %w", err)
	}
	return token, nil
}

func (s *Sessions) Get(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrNoSession
	}
	b, err := s.rdb.Get(ctx, key(token)).Bytes()
	if errors.Is(err, redis.Nil) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return Session{}, err
	}
	return sess, nil
}

func (s *Sessions) Delete(ctx context.Context, token string) error {
	return s.rdb.Del(ctx, key(token)).Err()
}

func key(token string) string {
	h := sha256.Sum256([]byte(token))
	return "sess:" + hex.EncodeToString(h[:])
}

// RateLimiter oddiy qat'iy oyna: key bo'yicha window ichida limit tadan ortiq urinish yo'q.
type RateLimiter struct {
	rdb    *redis.Client
	limit  int64
	window time.Duration
}

func NewRateLimiter(rdb *redis.Client, limit int64, window time.Duration) *RateLimiter {
	return &RateLimiter{rdb: rdb, limit: limit, window: window}
}

// Allow urinishni hisoblaydi va ruxsat berilganini qaytaradi.
func (l *RateLimiter) Allow(ctx context.Context, key string) (bool, error) {
	k := "rl:" + key
	pipe := l.rdb.TxPipeline()
	incr := pipe.Incr(ctx, k)
	pipe.ExpireNX(ctx, k, l.window)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return incr.Val() <= l.limit, nil
}

// Reset muvaffaqiyatli kirishdan keyin hisoblagichni tozalaydi.
func (l *RateLimiter) Reset(ctx context.Context, key string) {
	l.rdb.Del(ctx, "rl:"+key)
}
