package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/evyz/litematic-ai/services/api/internal/store"
	"github.com/google/uuid"
)

func (s *server) walletRoutes(mux *http.ServeMux) {
	enabled := os.Getenv("PAYMENTS_MOCK") == "true"
	mux.HandleFunc("GET /api/wallet", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		var before int64
		if cursor := r.URL.Query().Get("before"); cursor != "" {
			id, err := strconv.ParseInt(cursor, 10, 64)
			if err != nil || id <= 0 {
				writeError(w, 400, "invalid_cursor", "Invalid history cursor")
				return
			}
			before = id
		}
		wallet, err := s.store.WalletPage(r.Context(), u.ID, before)
		if err != nil {
			internalError(w, err)
			return
		}
		wallet.TopUpEnabled = enabled
		writeJSON(w, 200, wallet)
	}))
	mux.HandleFunc("GET /api/wallet/spending", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		zone := r.URL.Query().Get("zone")
		if zone == "" {
			zone = "UTC"
		}
		if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
			writeError(w, 400, "invalid_zone", "Invalid time zone")
			return
		}
		days, err := s.store.DailySpending(r.Context(), u.ID, zone)
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, 200, days)
	}))
	if !enabled {
		return
	}
	secret := os.Getenv("PAYMENTS_SECRET")
	if strings.TrimSpace(secret) == "" {
		panic("PAYMENTS_SECRET is required when PAYMENTS_MOCK=true")
	}
	port := os.Getenv("PAYMENTS_PORT")
	if port == "" {
		port = "8090"
	}
	mux.HandleFunc("POST /api/wallet/payments", s.auth(func(w http.ResponseWriter, r *http.Request, u store.User) {
		id, err := s.store.CreatePayment(r.Context(), u.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, 201, map[string]string{"url": "http://127.0.0.1:" + port + "/?paymentId=" + id})
	}))
	mux.HandleFunc("POST /api/payments/webhook", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		sig, err := hex.DecodeString(r.Header.Get("X-Signature"))
		if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
			w.WriteHeader(401)
			return
		}
		var data struct {
			PaymentID string `json:"paymentId"`
			Tokens    int64  `json:"tokens"`
		}
		if json.Unmarshal(body, &data) != nil || uuid.Validate(data.PaymentID) != nil || len(data.PaymentID) != 36 || data.Tokens < 1 || data.Tokens > 10000000 {
			w.WriteHeader(400)
			return
		}
		switch err := s.store.Pay(r.Context(), data.PaymentID, data.Tokens); err {
		case nil:
			w.WriteHeader(204)
		case store.ErrAmount:
			w.WriteHeader(409)
		case store.ErrNotFound:
			w.WriteHeader(404)
		default:
			internalError(w, err)
		}
	})
}
