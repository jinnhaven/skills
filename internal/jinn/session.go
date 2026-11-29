package jinn

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const loginHelp = "Run the jinn-login skill to sign in again."
const SignInTimeout = 5 * time.Minute

type Credentials struct {
	BaseURL      string `json:"baseUrl"`
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresAt    string `json:"expiresAt"`
}

type CredentialStore struct{ Directory string }

func DefaultStore() (CredentialStore, error) {
	home, err := os.UserHomeDir()
	return CredentialStore{filepath.Join(home, ".jinn")}, err
}
func (s CredentialStore) File() string { return filepath.Join(s.Directory, "credentials.json") }
func (s CredentialStore) Load() (Credentials, error) {
	data, err := os.ReadFile(s.File())
	var fields map[string]json.RawMessage
	if err != nil || !json.Valid(data) {
		return Credentials{}, safeError("Not signed in. " + loginHelp)
	}
	if json.Unmarshal(data, &fields) != nil {
		return Credentials{}, safeError("Credentials are malformed. " + loginHelp)
	}
	var c Credentials
	// Missing and null fields must not silently become Go zero values.
	for _, key := range []string{"baseUrl", "accessToken", "refreshToken", "expiresAt"} {
		var value string
		if len(fields[key]) == 0 || string(fields[key]) == "null" || json.Unmarshal(fields[key], &value) != nil {
			return c, safeError("Credentials are malformed. " + loginHelp)
		}
	}
	if json.Unmarshal(data, &c) != nil {
		return c, safeError("Credentials are malformed. " + loginHelp)
	}
	if _, err := time.Parse(time.RFC3339Nano, c.ExpiresAt); err != nil {
		return Credentials{}, safeError("Credentials are malformed. " + loginHelp)
	}
	return c, nil
}
func (s CredentialStore) Save(c Credentials) error {
	if err := os.MkdirAll(s.Directory, 0700); err != nil {
		return err
	}
	if err := os.Chmod(s.Directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(s.Directory, "credentials.json.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	// CreateTemp uses 0600, including when replacing an existing less-private file.
	data, err := json.Marshal(c)
	if err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), s.File())
}

type PKCE struct{ State, Verifier, Challenge string }

func NewPKCE() (PKCE, error) {
	state, verifier := make([]byte, 24), make([]byte, 48)
	if _, err := rand.Read(state); err != nil {
		return PKCE{}, err
	}
	if _, err := rand.Read(verifier); err != nil {
		return PKCE{}, err
	}
	p := PKCE{State: base64.RawURLEncoding.EncodeToString(state), Verifier: base64.RawURLEncoding.EncodeToString(verifier)}
	hash := sha256.Sum256([]byte(p.Verifier))
	p.Challenge = base64.RawURLEncoding.EncodeToString(hash[:])
	return p, nil
}
func JWTExpiry(token string) (string, error) {
	invalid := safeError("Access token has no valid JWT expiry. " + loginHelp)
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return "", invalid
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", invalid
	}
	var payload struct {
		Exp *float64 `json:"exp"`
	}
	if json.Unmarshal(data, &payload) != nil || payload.Exp == nil {
		return "", invalid
	}
	seconds := *payload.Exp
	// Match the JavaScript Date range and millisecond precision.
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || math.Abs(seconds*1000) > 8.64e15 {
		return "", invalid
	}
	t := time.UnixMilli(int64(seconds * 1000)).UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return "", invalid
	}
	return t.Format("2006-01-02T15:04:05.000Z"), nil
}

type tokens struct {
	AccessToken  *string `json:"accessToken"`
	RefreshToken *string `json:"refreshToken"`
}

func readTokens(response *http.Response) (string, string, error) {
	defer response.Body.Close()
	var value tokens
	data, err := io.ReadAll(response.Body)
	if err != nil || json.Unmarshal(data, &value) != nil || response.StatusCode < 200 || response.StatusCode >= 300 || value.AccessToken == nil || value.RefreshToken == nil {
		return "", "", safeErrorf("Sign-in failed (HTTP %d). %s", response.StatusCode, loginHelp)
	}
	return *value.AccessToken, *value.RefreshToken, nil
}

// HTTPClient refuses redirects so credentials cannot be forwarded elsewhere,
// and reports requests that never reach the origin as unreachableError.
func HTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: reachTransport{http.DefaultTransport}, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
}

// unreachableError means a request failed before a connection to its host was
// established: DNS, TCP connect, proxy CONNECT or TLS handshake.
type unreachableError struct {
	host  string
	cause error
}

func (e unreachableError) Error() string {
	return "Can't reach " + e.host + ". If this runs in a sandbox with restricted network access, add " + e.host + " to its allowlist."
}
func (e unreachableError) Unwrap() error { return e.cause }

// reachTransport classifies by phase rather than by error type: GotConn fires
// only once DNS, dialing, any proxy CONNECT and the TLS handshake succeeded, so
// an error without it is a connect failure, while a dropped response is not.
type reachTransport struct{ base http.RoundTripper }

func (t reachTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	response, err := t.base.RoundTrip(r.WithContext(httptrace.WithClientTrace(r.Context(), trace)))
	if err != nil && !connected.Load() {
		return nil, unreachableError{r.URL.Hostname(), err}
	}
	return response, err
}

type Session struct {
	Store   CredentialStore
	Client  *http.Client
	Now     func() time.Time
	Sleep   func(time.Duration)
	secrets []string
}

func NewSession(store CredentialStore) *Session {
	return &Session{Store: store, Client: HTTPClient(), Now: time.Now, Sleep: time.Sleep}
}
func (s *Session) remember(c Credentials) {
	s.secrets = append(s.secrets, c.AccessToken, c.RefreshToken)
}
func (s *Session) Redact(text string) string {
	for _, secret := range s.secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[REDACTED]")
		}
	}
	return text
}
func (s *Session) refresh(c Credentials) (Credentials, error) {
	s.remember(c)
	body, _ := json.Marshal(map[string]string{"refreshToken": c.RefreshToken})
	req, err := http.NewRequest("POST", c.BaseURL+Operations["refresh"].Path, bytes.NewReader(body))
	if err != nil {
		return Credentials{}, safeError("Could not refresh the JINN session. " + loginHelp)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := s.Client.Do(req)
	var unreachable unreachableError
	if errors.As(err, &unreachable) {
		return Credentials{}, unreachable
	}
	if err != nil {
		return Credentials{}, safeError("Could not refresh the JINN session. " + loginHelp)
	}
	access, refresh, err := readTokens(response)
	if err != nil {
		return Credentials{}, err
	}
	c.AccessToken, c.RefreshToken = access, refresh
	c.ExpiresAt, err = JWTExpiry(access)
	if err != nil {
		return Credentials{}, err
	}
	s.remember(c)
	if err := s.Store.Save(c); err != nil {
		return Credentials{}, err
	}
	return c, nil
}
func (s *Session) Request(method, apiPath string, body *string) (*http.Response, error) {
	if !strings.HasPrefix(apiPath, "/api/") || strings.Contains(apiPath, "#") {
		return nil, safeError("Expected a JINN /api/ path.")
	}
	c, err := s.Store.Load()
	if err != nil {
		return nil, err
	}
	s.remember(c)
	expiry, _ := time.Parse(time.RFC3339Nano, c.ExpiresAt)
	if expiry.Sub(s.Now()) < time.Minute {
		c, err = s.refresh(c)
		if err != nil {
			return nil, err
		}
	}
	send := func() (*http.Response, error) {
		var reader io.Reader
		if body != nil {
			reader = strings.NewReader(*body)
		}
		req, err := http.NewRequest(method, c.BaseURL+apiPath, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return s.Client.Do(req)
	}
	response, err := send()
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusUnauthorized {
		response.Body.Close()
		c, err = s.refresh(c)
		if err != nil {
			return nil, err
		}
		return send()
	}
	return response, nil
}

var tokenField = regexp.MustCompile(`(?i)^(access_?token|refresh_?token)$`)

func RedactTokenFields(text string) string {
	return redactOutput(text, func(value string) string { return value })
}

// Decode before scrubbing: a server may echo known tokens using JSON escape
// sequences. Scrub keys as well as string values, including nested arrays.
func redactOutput(text string, redact func(string) string) string {
	var value any
	if json.Unmarshal([]byte(text), &value) != nil {
		return redact(text)
	}
	var scrub func(any) any
	scrub = func(value any) any {
		switch item := value.(type) {
		case map[string]any:
			result := make(map[string]any, len(item))
			for key, child := range item {
				if tokenField.MatchString(key) {
					child = "[REDACTED]"
				} else {
					child = scrub(child)
				}
				result[redact(key)] = child
			}
			return result
		case []any:
			for i, child := range item {
				item[i] = scrub(child)
			}
			return item
		case string:
			return redact(item)
		default:
			return item
		}
	}
	data, err := json.Marshal(scrub(value))
	if err != nil {
		return redact(text)
	}
	return string(data)
}
