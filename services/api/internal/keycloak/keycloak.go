// Package keycloak checks passwords and manages accounts in Keycloak. Browsers never talk to it.
package keycloak

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	realm    = "litematic"
	clientID = "litematic-api"
)

var (
	// ErrRejected means a wrong password, or a session that has ended.
	ErrRejected = errors.New("rejected by Keycloak")
	ErrDisabled = errors.New("account is disabled")
	ErrNotFound = errors.New("no such account")
	ErrTaken    = errors.New("name or e-mail is taken")
	ErrInvalid  = errors.New("name, e-mail or password is not allowed")
)

type Client struct {
	url, secret string
	http        http.Client
}

func New(url, secret string) *Client {
	return &Client{url: strings.TrimSuffix(url, "/"), secret: secret, http: http.Client{Timeout: 10 * time.Second}}
}

// Login is a successful check of a password.
type Login struct {
	UserID, Name, RefreshToken string
}

func (c *Client) Login(ctx context.Context, name, password string) (Login, error) {
	tokens, err := c.token(ctx, url.Values{
		"grant_type": {"password"}, "scope": {"openid"}, "username": {name}, "password": {password},
	})
	if err != nil {
		return Login{}, err
	}
	// The token came straight from Keycloak, so there is no need to check its signature.
	var claims struct {
		Subject string `json:"sub"`
		Name    string `json:"preferred_username"`
	}
	parts := strings.Split(tokens.ID, ".")
	if len(parts) != 3 {
		return Login{}, errors.New("keycloak: broken ID token")
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err == nil {
		err = json.Unmarshal(data, &claims)
	}
	if err != nil {
		return Login{}, fmt.Errorf("keycloak: broken ID token: %w", err)
	}
	return Login{claims.Subject, claims.Name, tokens.Refresh}, nil
}

// Refresh returns the next refresh token, or ErrRejected if the session has ended: the account was
// disabled or deleted, or an admin signed the user out.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (string, error) {
	tokens, err := c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
	return tokens.Refresh, err
}

func (c *Client) Logout(ctx context.Context, refreshToken string) error {
	status, body, err := c.form(ctx, "logout", url.Values{"refresh_token": {refreshToken}})
	if err == nil && status != http.StatusNoContent {
		err = unexpected(status, body)
	}
	return err
}

// Register creates an account. The e-mail is not verified: there is no mail server.
func (c *Client) Register(ctx context.Context, name, email, password string) error {
	status, body, err := c.admin(ctx, http.MethodPost, "/users", map[string]any{
		"username": name, "email": email, "enabled": true,
		"credentials": []map[string]any{{"type": "password", "value": password, "temporary": false}},
	})
	switch {
	case err != nil:
		return err
	case status == http.StatusCreated:
		return nil
	case status == http.StatusConflict:
		return ErrTaken
	case status == http.StatusBadRequest:
		return ErrInvalid
	}
	return unexpected(status, body)
}

// Active tells whether the account exists and is not disabled.
func (c *Client) Active(ctx context.Context, userID string) (bool, error) {
	status, body, err := c.admin(ctx, http.MethodGet, "/users/"+url.PathEscape(userID), nil)
	if err != nil {
		return false, err
	}
	if status == http.StatusNotFound {
		return false, nil
	}
	var user struct{ Enabled bool }
	if status != http.StatusOK {
		return false, unexpected(status, body)
	}
	err = json.Unmarshal(body, &user)
	return user.Enabled, err
}

type Account struct {
	ID      string `json:"id"`
	Name    string `json:"username"`
	Enabled bool   `json:"enabled"`
}

// Find looks for an account by its exact name. A disabled one counts as missing.
func (c *Client) Find(ctx context.Context, name string) (Account, error) {
	status, body, err := c.admin(ctx, http.MethodGet, "/users?"+url.Values{"username": {name}, "exact": {"true"}}.Encode(), nil)
	if err != nil {
		return Account{}, err
	}
	if status != http.StatusOK {
		return Account{}, unexpected(status, body)
	}
	var accounts []Account
	if err := json.Unmarshal(body, &accounts); err != nil {
		return Account{}, err
	}
	if len(accounts) != 1 || !accounts[0].Enabled {
		return Account{}, ErrNotFound
	}
	return accounts[0], nil
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	ID      string `json:"id_token"`
}

func (c *Client) token(ctx context.Context, values url.Values) (tokens, error) {
	var out tokens
	status, body, err := c.form(ctx, "token", values)
	if err != nil {
		return out, err
	}
	if status == http.StatusOK {
		err = json.Unmarshal(body, &out)
		return out, err
	}
	var failure struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &failure) // anything else is unexpected
	if failure.Error != "invalid_grant" {
		return out, unexpected(status, body)
	}
	// Keycloak says it only after a correct password.
	if failure.Description == "Account disabled" {
		return out, ErrDisabled
	}
	return out, ErrRejected
}

func (c *Client) form(ctx context.Context, endpoint string, values url.Values) (int, []byte, error) {
	values.Set("client_id", clientID)
	values.Set("client_secret", c.secret)
	return c.send(ctx, http.MethodPost, "/realms/"+realm+"/protocol/openid-connect/"+endpoint,
		"application/x-www-form-urlencoded", "", []byte(values.Encode()))
}

// admin calls the admin API as the service account of the client. It is rare, so the token is not kept.
func (c *Client) admin(ctx context.Context, method, path string, body any) (int, []byte, error) {
	// The admin API accepts only tokens with this scope.
	tokens, err := c.token(ctx, url.Values{"grant_type": {"client_credentials"}, "scope": {"kc-admin-api"}})
	if err != nil {
		return 0, nil, err
	}
	var data []byte
	if body != nil {
		if data, err = json.Marshal(body); err != nil {
			return 0, nil, err
		}
	}
	return c.send(ctx, method, "/admin/realms/"+realm+path, "application/json", tokens.Access, data)
}

func (c *Client) send(ctx context.Context, method, path, contentType, token string, body []byte) (int, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, c.url+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Content-Type", contentType)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return response.StatusCode, data, err
}

func unexpected(status int, body []byte) error {
	return fmt.Errorf("keycloak: unexpected answer %d: %.300s", status, body)
}
