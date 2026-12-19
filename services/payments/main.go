package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

var page = template.Must(template.New("payment").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Test payment</title>
<style>body{font:16px system-ui;max-width:24rem;margin:10vh auto;padding:2rem}input,button{display:block;font:inherit;padding:.6rem;margin:.6rem 0;width:100%;box-sizing:border-box}button{background:#145447;color:white;border:none;border-radius:.4rem}</style>
<h1>Test payment</h1><p>This is a test. No money will be charged.</p>
{{if .Paid}}<p>Tokens added. You can close this tab.</p>{{else}}
<p role="alert">{{.Error}}</p>
<form method="post"><label>How many tokens?<input type="number" name="tokens" min="1" max="10000000" value="{{.Tokens}}" required></label>
<button>Top up</button></form>{{end}}</html>`))

func main() {
	secret := os.Getenv("PAYMENTS_SECRET")
	enabled := os.Getenv("PAYMENTS_MOCK") == "true"
	if enabled && secret == "" {
		log.Fatal("Missing PAYMENTS_SECRET")
	}
	webhook := os.Getenv("PAYMENTS_WEBHOOK_URL")
	if enabled && webhook == "" {
		log.Fatal("Missing PAYMENTS_WEBHOOK_URL")
	}
	client := http.Client{Timeout: 8 * time.Second}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !enabled {
			http.NotFound(w, r)
			return
		}
		data := struct {
			Tokens string
			Paid   bool
			Error  string
		}{Tokens: "12000"}
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 1024)
			data.Tokens = r.PostFormValue("tokens")
			n, err := strconv.Atoi(data.Tokens)
			if err != nil || n < 1 || n > 10000000 {
				data.Error = "Enter 1 to 10,000,000 tokens."
			} else {
				body, _ := json.Marshal(map[string]any{"paymentId": r.URL.Query().Get("paymentId"), "tokens": n})
				mac := hmac.New(sha256.New, []byte(secret))
				mac.Write(body)
				req, err := http.NewRequestWithContext(r.Context(), "POST", webhook, bytes.NewReader(body))
				if err != nil {
					log.Fatal(err)
				}
				req.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
				req.Header.Set("Content-Type", "application/json")
				res, err := client.Do(req)
				data.Error = "Payment could not be confirmed. Try again with the same amount."
				if err == nil {
					res.Body.Close()
					data.Paid = res.StatusCode == 204
					if res.StatusCode == 409 {
						data.Error = "Already paid with a different amount."
					}
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		page.Execute(w, data)
	})
	srv := http.Server{Addr: ":8090", Handler: handler, ReadTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
