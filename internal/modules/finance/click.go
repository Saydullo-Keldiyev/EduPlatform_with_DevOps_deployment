package finance

// Click SHOP API (Prepare / Complete).
//
// Oqim: ota-ona hisob-faktura havolasi orqali Click'da to'laydi →
// Click bizga Prepare (action=0) yuboradi — buyurtma va summani tekshiramiz →
// pul yechilgach Complete (action=1) — to'lovni yozamiz va hisob-fakturani yopamiz.
// Har bir so'rov imzosi (MD5) markazning maxfiy kaliti bilan tekshiriladi, takroriy
// so'rovlar ikkinchi marta yozilmaydi, hammasi provider_callbacks jurnaliga tushadi.
// Pul to'g'ridan-to'g'ri markazning Click merchant hisobiga tushadi.

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"eduplatform/internal/platform/db"
	"eduplatform/internal/platform/db/dbq"
)

// Click xato kodlari.
const (
	clickOK              = 0
	clickSignFailed      = -1
	clickBadAmount       = -2
	clickActionNotFound  = -3
	clickAlreadyPaid     = -4
	clickOrderNotFound   = -5
	clickTxnNotFound     = -6
	clickUpdateFailed    = -7
	clickBadRequest      = -8
	clickTxnCancelled    = -9
	clickPayURL          = "https://my.click.uz/services/pay"
	clickProvider        = "click"
	clickSecretMinLength = 6
)

type ClickConfig struct {
	ServiceID      int64 `json:"service_id"`
	MerchantID     int64 `json:"merchant_id"`
	MerchantUserID int64 `json:"merchant_user_id"`
	IsActive       bool  `json:"is_active"`
	HasSecret      bool  `json:"has_secret"`
}

type ClickConfigInput struct {
	ServiceID      int64  `json:"service_id"`
	MerchantID     int64  `json:"merchant_id"`
	MerchantUserID int64  `json:"merchant_user_id"`
	SecretKey      string `json:"secret_key"` // bo'sh — avvalgisi saqlanadi
	IsActive       *bool  `json:"is_active"`
}

var errNoBox = errors.New("finance: SECRET_KEY sozlanmagan")

func (s *Service) ClickConfig(ctx context.Context, tenantID uuid.UUID) (out ClickConfig, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		p, err := q.GetPaymentProvider(ctx, clickProvider)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(p.PublicConfig, &out); err != nil {
			return err
		}
		out.IsActive, out.HasSecret = p.IsActive, len(p.SecretEnc) > 0
		return nil
	})
	return out, err
}

func (s *Service) SetClickConfig(ctx context.Context, tenantID uuid.UUID, actor Actor, in ClickConfigInput) (ClickConfig, error) {
	if s.box == nil {
		return ClickConfig{}, errNoBox
	}
	verr := ValidationError{}
	if in.ServiceID <= 0 {
		verr["service_id"] = "required"
	}
	if in.MerchantID <= 0 {
		verr["merchant_id"] = "required"
	}
	if in.MerchantUserID <= 0 {
		verr["merchant_user_id"] = "required"
	}
	in.SecretKey = strings.TrimSpace(in.SecretKey)
	if in.SecretKey != "" && len(in.SecretKey) < clickSecretMinLength {
		verr["secret_key"] = "invalid"
	}
	if len(verr) > 0 {
		return ClickConfig{}, verr
	}
	out := ClickConfig{ServiceID: in.ServiceID, MerchantID: in.MerchantID, MerchantUserID: in.MerchantUserID, IsActive: true, HasSecret: true}
	if in.IsActive != nil {
		out.IsActive = *in.IsActive
	}
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		var sealed []byte
		if in.SecretKey == "" {
			old, err := q.GetPaymentProvider(ctx, clickProvider)
			if db.IsNotFound(err) {
				return ValidationError{"secret_key": "required"}
			}
			if err != nil {
				return err
			}
			sealed = old.SecretEnc
		} else {
			var err error
			if sealed, err = s.box.Seal([]byte(in.SecretKey), tenantID[:]); err != nil {
				return err
			}
		}
		pub, err := json.Marshal(map[string]int64{"service_id": in.ServiceID, "merchant_id": in.MerchantID, "merchant_user_id": in.MerchantUserID})
		if err != nil {
			return err
		}
		if _, err := q.UpsertPaymentProvider(ctx, dbq.UpsertPaymentProviderParams{
			TenantID: tenantID, Provider: clickProvider, IsActive: out.IsActive, PublicConfig: pub, SecretEnc: sealed,
		}); err != nil {
			return err
		}
		// Maxfiy kalit audit log'ga yozilmaydi.
		return record(ctx, tx, tenantID, actor, "update", "payment_provider", clickProvider, map[string]any{
			"service_id": in.ServiceID, "merchant_id": in.MerchantID, "is_active": out.IsActive, "secret_changed": in.SecretKey != "",
		})
	})
	return out, err
}

type clickCreds struct {
	ClickConfig
	secret string
}

func (s *Service) clickCreds(ctx context.Context, q *dbq.Queries, tenantID uuid.UUID) (clickCreds, error) {
	if s.box == nil {
		return clickCreds{}, errNoBox
	}
	p, err := q.GetPaymentProvider(ctx, clickProvider)
	if err != nil {
		return clickCreds{}, err
	}
	var c clickCreds
	if err := json.Unmarshal(p.PublicConfig, &c.ClickConfig); err != nil {
		return c, err
	}
	c.IsActive = p.IsActive
	sec, err := s.box.Open(p.SecretEnc, tenantID[:])
	if err != nil {
		return c, err
	}
	c.secret = string(sec)
	return c, nil
}

// ClickPayLink hisob-fakturaning qolgan summasi uchun Click to'lov havolasi.
func (s *Service) ClickPayLink(ctx context.Context, tenantID uuid.UUID, invoiceID uuid.UUID, returnURL string) (link string, err error) {
	err = s.tx(ctx, tenantID, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := s.clickCreds(ctx, q, tenantID)
		if db.IsNotFound(err) || (err == nil && !c.IsActive) {
			return &StateError{Code: "click_not_configured"}
		}
		if err != nil {
			return err
		}
		inv, err := q.GetInvoice(ctx, invoiceID)
		if db.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if inv.Status != "open" {
			return &StateError{Code: "invoice_not_open"}
		}
		v := url.Values{}
		v.Set("service_id", strconv.FormatInt(c.ServiceID, 10))
		v.Set("merchant_id", strconv.FormatInt(c.MerchantID, 10))
		v.Set("amount", strconv.FormatInt(inv.Amount-inv.PaidAmount, 10))
		v.Set("transaction_param", strconv.FormatInt(inv.Number, 10))
		if returnURL != "" {
			v.Set("return_url", returnURL)
		}
		link = clickPayURL + "?" + v.Encode()
		return nil
	})
	return link, err
}

// ClickRequest — Click'dan keladigan maydonlar (form-urlencoded).
type ClickRequest struct {
	ClickTransID      string
	ServiceID         string
	ClickPaydocID     string
	MerchantTransID   string // = hisob-faktura raqami
	MerchantPrepareID string // faqat Complete
	Amount            string
	Action            string
	Error             string
	ErrorNote         string
	SignTime          string
	SignString        string
}

func ParseClickRequest(form url.Values) ClickRequest {
	return ClickRequest{
		ClickTransID: form.Get("click_trans_id"), ServiceID: form.Get("service_id"), ClickPaydocID: form.Get("click_paydoc_id"),
		MerchantTransID: form.Get("merchant_trans_id"), MerchantPrepareID: form.Get("merchant_prepare_id"),
		Amount: form.Get("amount"), Action: form.Get("action"), Error: form.Get("error"), ErrorNote: form.Get("error_note"),
		SignTime: form.Get("sign_time"), SignString: form.Get("sign_string"),
	}
}

// ClickResponse — Click kutgan javob.
type ClickResponse struct {
	ClickTransID      int64  `json:"click_trans_id"`
	MerchantTransID   string `json:"merchant_trans_id"`
	MerchantPrepareID int64  `json:"merchant_prepare_id,omitempty"`
	MerchantConfirmID int64  `json:"merchant_confirm_id,omitempty"`
	Error             int    `json:"error"`
	ErrorNote         string `json:"error_note"`
}

// ClickSign — sign_string hisoblash (Prepare uchun prepareID bo'sh).
func ClickSign(r ClickRequest, secret string) string {
	h := md5.Sum([]byte(r.ClickTransID + r.ServiceID + secret + r.MerchantTransID + r.MerchantPrepareID + r.Amount + r.Action + r.SignTime))
	return hex.EncodeToString(h[:])
}

func clickErr(r ClickRequest, code int, note string) ClickResponse {
	id, _ := strconv.ParseInt(r.ClickTransID, 10, 64)
	return ClickResponse{ClickTransID: id, MerchantTransID: r.MerchantTransID, Error: code, ErrorNote: note}
}

// parseAmount "400000" yoki "400000.00" -> 400000 (faqat butun so'm).
func parseAmount(s string) (int64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 || f != float64(int64(f)) {
		return 0, false
	}
	return int64(f), true
}

// HandleClick Prepare yoki Complete so'rovini qayta ishlaydi. Natija har doim Click
// formatidagi javob; ichki xato bo'lsa error=-7 (Click keyinroq qayta yuboradi).
func (s *Service) HandleClick(ctx context.Context, tenantID uuid.UUID, stage string, r ClickRequest) ClickResponse {
	var resp ClickResponse
	err := s.tx(ctx, tenantID, func(tx pgx.Tx, q *dbq.Queries) error {
		var err error
		resp, err = s.clickTx(ctx, tx, q, tenantID, stage, r)
		if err != nil {
			return err
		}
		reqJSON, _ := json.Marshal(r)
		respJSON, _ := json.Marshal(resp)
		return q.LogProviderCallback(ctx, dbq.LogProviderCallbackParams{
			TenantID: tenantID, Provider: clickProvider, Action: stage, Request: reqJSON, Response: respJSON,
		})
	})
	if err != nil {
		return clickErr(r, clickUpdateFailed, "internal error")
	}
	return resp
}

func (s *Service) clickTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, tenantID uuid.UUID, stage string, r ClickRequest) (ClickResponse, error) {
	c, err := s.clickCreds(ctx, q, tenantID)
	if db.IsNotFound(err) || (err == nil && !c.IsActive) {
		return clickErr(r, clickBadRequest, "Click is not configured"), nil
	}
	if err != nil {
		return ClickResponse{}, err
	}
	if stage == "prepare" {
		r.MerchantPrepareID = "" // Prepare imzosiga kirmaydi
	}
	want := ClickSign(r, c.secret)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(r.SignString)), []byte(want)) != 1 {
		return clickErr(r, clickSignFailed, "SIGN CHECK FAILED!"), nil
	}
	if r.ServiceID != strconv.FormatInt(c.ServiceID, 10) {
		return clickErr(r, clickBadRequest, "Unknown service_id"), nil
	}
	clickID, err1 := strconv.ParseInt(r.ClickTransID, 10, 64)
	number, err2 := strconv.ParseInt(r.MerchantTransID, 10, 64)
	amount, okAmount := parseAmount(r.Amount)
	if err1 != nil || err2 != nil {
		return clickErr(r, clickBadRequest, "Error in request from click"), nil
	}

	switch stage {
	case "prepare":
		if r.Action != "0" {
			return clickErr(r, clickActionNotFound, "Action not found"), nil
		}
		if r.Error != "" && r.Error != "0" {
			return clickErr(r, clickTxnCancelled, "Transaction cancelled"), nil
		}
		inv, err := q.GetInvoiceByNumberForUpdate(ctx, number)
		if db.IsNotFound(err) || (err == nil && inv.Status == "cancelled") {
			return clickErr(r, clickOrderNotFound, "Invoice not found"), nil
		}
		if err != nil {
			return ClickResponse{}, err
		}
		if existing, err := q.GetClickTransaction(ctx, clickID); err == nil {
			switch existing.State {
			case "completed":
				return clickErr(r, clickAlreadyPaid, "Already paid"), nil
			case "cancelled":
				return clickErr(r, clickTxnCancelled, "Transaction cancelled"), nil
			}
			resp := clickErr(r, clickOK, "Success")
			resp.MerchantPrepareID = existing.ID
			return resp, nil
		} else if !db.IsNotFound(err) {
			return ClickResponse{}, err
		}
		if inv.Status == "paid" {
			return clickErr(r, clickAlreadyPaid, "Already paid"), nil
		}
		if !okAmount || amount != inv.Amount-inv.PaidAmount {
			return clickErr(r, clickBadAmount, "Incorrect parameter amount"), nil
		}
		t, err := q.InsertClickTransaction(ctx, dbq.InsertClickTransactionParams{TenantID: tenantID, ClickTransID: clickID, InvoiceID: inv.ID, Amount: amount})
		if err != nil {
			return ClickResponse{}, err
		}
		resp := clickErr(r, clickOK, "Success")
		resp.MerchantPrepareID = t.ID
		return resp, nil

	case "complete":
		if r.Action != "1" {
			return clickErr(r, clickActionNotFound, "Action not found"), nil
		}
		t, err := q.GetClickTransaction(ctx, clickID)
		if db.IsNotFound(err) || (err == nil && strconv.FormatInt(t.ID, 10) != r.MerchantPrepareID) {
			return clickErr(r, clickTxnNotFound, "Transaction does not exist"), nil
		}
		if err != nil {
			return ClickResponse{}, err
		}
		switch t.State {
		case "completed":
			resp := clickErr(r, clickAlreadyPaid, "Already paid")
			return resp, nil
		case "cancelled":
			return clickErr(r, clickTxnCancelled, "Transaction cancelled"), nil
		}
		// Click to'lov amalga oshmaganini bildirdi (error < 0).
		if errCode, _ := strconv.Atoi(r.Error); errCode < 0 {
			if _, err := q.SetClickTransactionState(ctx, dbq.SetClickTransactionStateParams{ID: t.ID, State: "cancelled"}); err != nil {
				return ClickResponse{}, err
			}
			return clickErr(r, clickTxnCancelled, "Transaction cancelled"), nil
		}
		if !okAmount || amount != t.Amount {
			return clickErr(r, clickBadAmount, "Incorrect parameter amount"), nil
		}
		inv, err := q.GetInvoiceForUpdate(ctx, t.InvoiceID)
		if err != nil {
			return ClickResponse{}, err
		}
		if inv.Status != "open" || inv.Amount-inv.PaidAmount < amount {
			// Shu orada kassada to'langan — Click pulni qaytaradi.
			if _, err := q.SetClickTransactionState(ctx, dbq.SetClickTransactionStateParams{ID: t.ID, State: "cancelled"}); err != nil {
				return ClickResponse{}, err
			}
			return clickErr(r, clickAlreadyPaid, "Already paid"), nil
		}
		txn := r.ClickTransID
		res, err := s.pay(ctx, tx, q, tenantID, Actor{}, inv.StudentID, amount, clickProvider, &txn, s.now(),
			fmt.Sprintf("Click #%s, paydoc %s", r.ClickTransID, r.ClickPaydocID), &inv.ID)
		if err != nil {
			return ClickResponse{}, err
		}
		if _, err := q.SetClickTransactionState(ctx, dbq.SetClickTransactionStateParams{
			ID: t.ID, State: "completed", PaymentID: uuid.NullUUID{UUID: res.Payment.ID, Valid: true},
		}); err != nil {
			return ClickResponse{}, err
		}
		resp := clickErr(r, clickOK, "Success")
		resp.MerchantConfirmID = res.Payment.Number
		return resp, nil
	}
	return clickErr(r, clickActionNotFound, "Action not found"), nil
}
