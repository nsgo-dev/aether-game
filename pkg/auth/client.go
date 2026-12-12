package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultHTTPPort is the account API port the dedicated server listens on by default (-auth-addr).
const DefaultHTTPPort = "8445"

// APIError is a non-2xx answer from the account API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("account service returned HTTP %d", e.Status)
}

// Client calls the account HTTP API.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient returns a client for baseURL with a 10 second request timeout.
func NewClient(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// AccountURLFromGameURL derives the account API base URL from a game WebSocket URL: same host, http for ws and https for wss, port DefaultHTTPPort.
func AccountURLFromGameURL(gameURL string) (string, error) {
	raw := strings.TrimSpace(gameURL)
	if raw == "" {
		return "", fmt.Errorf("empty server address")
	}
	if !strings.Contains(raw, "://") {
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid server address %q", gameURL)
	}
	scheme := "http"
	switch strings.ToLower(u.Scheme) {
	case "wss", "https":
		scheme = "https"
	case "ws", "http":
	default:
		return "", fmt.Errorf("unsupported server address scheme %q", u.Scheme)
	}
	return scheme + "://" + net.JoinHostPort(u.Hostname(), DefaultHTTPPort), nil
}

// NormalizeGameURL turns a user-entered server address into a WebSocket URL: a bare host:port becomes ws://host:port, and http(s) is mapped to ws(s).
func NormalizeGameURL(addr string) (string, error) {
	raw := strings.TrimSpace(addr)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "ws://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid server address %q", addr)
	}
	switch strings.ToLower(u.Scheme) {
	case "ws", "wss":
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("unsupported server address scheme %q", u.Scheme)
	}
	return u.String(), nil
}

func (c *Client) do(ctx context.Context, method, path, session string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.Header.Set("Authorization", "Bearer "+session)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		apiErr := &APIError{Status: resp.StatusCode}
		var er ErrorResponse
		if json.Unmarshal(payload, &er) == nil {
			apiErr.Code = er.Code
			apiErr.Message = er.Message
		}
		return apiErr
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(payload, out)
}

// Info reports whether the server runs without accounts.
func (c *Client) Info(ctx context.Context) (InfoResponse, error) {
	var out InfoResponse
	err := c.do(ctx, http.MethodGet, "/auth/info", "", nil, &out)
	return out, err
}

// Register creates an account and logs it in.
func (c *Client) Register(ctx context.Context, account, password string) (LoginResponse, error) {
	var out LoginResponse
	err := c.do(ctx, http.MethodPost, "/auth/register", "", Credentials{Account: account, Password: password}, &out)
	return out, err
}

// Login authenticates an account and returns its session and roster.
func (c *Client) Login(ctx context.Context, account, password string) (LoginResponse, error) {
	var out LoginResponse
	err := c.do(ctx, http.MethodPost, "/auth/login", "", Credentials{Account: account, Password: password}, &out)
	return out, err
}

// Characters returns the account's roster with fresh join tokens.
func (c *Client) Characters(ctx context.Context, session string) ([]Character, error) {
	var out RosterResponse
	err := c.do(ctx, http.MethodGet, "/auth/characters", session, nil, &out)
	return out.Characters, err
}

// CreateCharacter creates and binds a new character to the account.
func (c *Client) CreateCharacter(ctx context.Context, session string, req CreateCharacterRequest) (Character, error) {
	var out Character
	err := c.do(ctx, http.MethodPost, "/auth/characters", session, req, &out)
	return out, err
}

// DeleteCharacter soft-deletes one of the account's characters; it stays restorable for progression.CharacterDeletionRetention. The server requires the character name echoed as confirmation, so call it only after the player confirmed the deletion of exactly this character (the lobby's two-press confirm); DeleteCharacterConfirmed sends a separately typed confirmation instead.
func (c *Client) DeleteCharacter(ctx context.Context, session, name string) error {
	return c.DeleteCharacterConfirmed(ctx, session, name, name)
}

// DeleteCharacterConfirmed soft-deletes name when confirm (what the player typed to confirm) names the same character.
func (c *Client) DeleteCharacterConfirmed(ctx context.Context, session, name, confirm string) error {
	return c.do(ctx, http.MethodPost, "/auth/characters/delete", session, DeleteCharacterRequest{Name: name, Confirm: confirm}, nil)
}

// DeletedCharacters lists the account's soft-deleted characters that can still be restored.
func (c *Client) DeletedCharacters(ctx context.Context, session string) ([]DeletedCharacterInfo, error) {
	var out RosterResponse
	err := c.do(ctx, http.MethodGet, "/auth/characters", session, nil, &out)
	return out.Deleted, err
}

// RestoreCharacter restores a soft-deleted character to the account's roster and returns it with a fresh join token.
func (c *Client) RestoreCharacter(ctx context.Context, session, name string) (Character, error) {
	var out Character
	err := c.do(ctx, http.MethodPost, "/auth/characters/restore", session, RestoreCharacterRequest{Name: name}, &out)
	return out, err
}

// MOTDResponse is the dedicated server's GET /auth/motd answer: the message of the day and the running version's notes in the requested locale, for the login screen. The operator edits them live through POST /admin/motd.
type MOTDResponse struct {
	Locale    string    `json:"locale"`
	Text      string    `json:"text"`
	Notes     string    `json:"notes"`
	Version   string    `json:"version,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
	// ProtocolVersion and MinClientVersion let the login screen tell an outdated client to update before it tries to join.
	ProtocolVersion  uint16 `json:"protocolVersion"`
	MinClientVersion uint16 `json:"minClientVersion"`
}

// MOTD fetches the message of the day and version notes in locale (protocol.LocaleZH or protocol.LocaleEN); no account is needed.
func (c *Client) MOTD(ctx context.Context, locale string) (MOTDResponse, error) {
	var out MOTDResponse
	err := c.do(ctx, http.MethodGet, "/auth/motd?locale="+url.QueryEscape(locale), "", nil, &out)
	return out, err
}

// ChangePassword changes the account's password. Every session and join token issued before the change stops working; the response carries a new session and roster.
func (c *Client) ChangePassword(ctx context.Context, session, oldPassword, newPassword string) (LoginResponse, error) {
	var out LoginResponse
	err := c.do(ctx, http.MethodPost, "/auth/password", session, ChangePasswordRequest{OldPassword: oldPassword, NewPassword: newPassword}, &out)
	return out, err
}
