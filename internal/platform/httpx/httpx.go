// Package httpx JSON javoblar, xatolar va so'rovni o'qish uchun yordamchilar.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"eduplatform/internal/platform/i18n"
)

const maxBody = 1 << 20 // 1 MB

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

type errorBody struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// Error tarjima qilingan xato javobini yozadi. code — i18n kaliti.
func Error(w http.ResponseWriter, r *http.Request, status int, code string) {
	JSON(w, status, errorBody{Error: errorPayload{Code: code, Message: i18n.T(i18n.FromRequest(r), code)}})
}

// ErrorWith xato javobiga qo'shimcha maydonlar qo'shadi (masalan, mavjud yozuv ID si).
func ErrorWith(w http.ResponseWriter, r *http.Request, status int, code string, extra map[string]any) {
	body := map[string]any{"error": errorPayload{Code: code, Message: i18n.T(i18n.FromRequest(r), code)}}
	for k, v := range extra {
		body[k] = v
	}
	JSON(w, status, body)
}

// Validation maydonlar bo'yicha xatolar (qiymatlar — maydon xato kodlari).
func Validation(w http.ResponseWriter, r *http.Request, fields map[string]string) {
	JSON(w, http.StatusUnprocessableEntity, errorBody{Error: errorPayload{
		Code:    "validation_failed",
		Message: i18n.T(i18n.FromRequest(r), "validation_failed"),
		Fields:  fields,
	}})
}

// Internal xatoni log qiladi, foydalanuvchiga umumiy xabar qaytaradi.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "internal error", "err", err, "path", r.URL.Path)
	Error(w, r, http.StatusInternalServerError, "internal")
}

// Decode JSON tanani o'qiydi. Noma'lum maydonlar va ortiqcha ma'lumot rad etiladi.
// Xato bo'lsa javobni o'zi yozadi va false qaytaradi.
func Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		Error(w, r, http.StatusUnsupportedMediaType, "bad_request")
		return false
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		Error(w, r, http.StatusBadRequest, "bad_request")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		Error(w, r, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

// Page ?limit=&offset= parametrlari (limit 1..100, standart 50).
func Page(r *http.Request) (limit, offset int32) {
	l, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	o, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if l <= 0 || l > 100 {
		l = 50
	}
	if o < 0 {
		o = 0
	}
	return int32(l), int32(o)
}
