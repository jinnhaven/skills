package jinn

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

var fixtureNow = time.Unix(1_800_000_000, 0).UTC()

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v; want %#v", got, want)
	}
}
func contains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("%q does not contain %q", got, want)
	}
}
func testJWT(expiry time.Time) string {
	payload, _ := json.Marshal(map[string]any{"exp": float64(expiry.UnixMilli()) / 1000})
	return "fixture." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}
func testCredentials(expiry time.Time) Credentials {
	return Credentials{BaseURL: "https://fixture.invalid", AccessToken: testJWT(expiry), RefreshToken: "fixture-refresh", ExpiresAt: expiry.UTC().Format("2006-01-02T15:04:05.000Z")}
}
func TestCredentialFixtureExpiryMatchesJWT(t *testing.T) {
	for _, offset := range []int{-6 * 60 * 60, 0, 9 * 60 * 60} {
		t.Run(fmt.Sprint(offset), func(t *testing.T) {
			expiry := fixtureNow.In(time.FixedZone("fixture", offset))
			credentials := testCredentials(expiry)
			jwtExpiry, err := JWTExpiry(credentials.AccessToken)
			must(t, err)
			equal(t, credentials.ExpiresAt, jwtExpiry)
		})
	}
}
func testStore(t *testing.T) CredentialStore {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	store, err := DefaultStore()
	must(t, err)
	return store
}
func jsonResponse(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}
func sessionServer(t *testing.T, remaining time.Duration, handler http.HandlerFunc) (*Session, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	store := testStore(t)
	c := testCredentials(fixtureNow.Add(remaining))
	c.BaseURL = server.URL
	must(t, store.Save(c))
	session := NewSession(store)
	session.Now = func() time.Time { return fixtureNow }
	return session, server
}
func closeResponse(t *testing.T, response *http.Response, err error) *http.Response {
	t.Helper()
	must(t, err)
	t.Cleanup(func() { response.Body.Close() })
	return response
}

func TestPKCE(t *testing.T) {
	first, err := NewPKCE()
	must(t, err)
	second, err := NewPKCE()
	must(t, err)
	for _, tt := range []struct {
		value string
		size  int
	}{{first.State, 24}, {first.Verifier, 48}} {
		decoded, err := base64.RawURLEncoding.DecodeString(tt.value)
		must(t, err)
		equal(t, len(decoded), tt.size)
	}
	hash := sha256.Sum256([]byte(first.Verifier))
	equal(t, first.Challenge, base64.RawURLEncoding.EncodeToString(hash[:]))
	if first.State == second.State || first.Verifier == second.Verifier {
		t.Fatal("reused randomness")
	}
}
func TestCallbackRules(t *testing.T) {
	codes := []string{}
	handler := CallbackHandler("expected", "https://a.jinn.sh/cli/signed-in", func(code string) string { codes = append(codes, code); return "" })
	code := strings.Repeat("a", 64)
	tests := []struct {
		method, path string
		status       int
	}{
		{"GET", "/other?state=expected", 404},
		{"GET", "/%63allback?state=expected&code=" + code, 404},
		{"GET", "/callback?state=wrong&code=" + code, 404},
		{"GET", "/callback?state=expected&code=bad", 400},
		{"GET", "/callback?state=expected", 400},
		{"POST", "/callback?state=expected&code=" + code, 404},
		{"GET", "/callback?state=expected&code=" + code, 302},
		{"GET", "/callback?state=expected&code=" + code, 404},
	}
	for _, tt := range tests {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tt.method, tt.path, nil))
			equal(t, response.Code, tt.status)
			if tt.status == 302 {
				equal(t, response.Header().Get("Location"), "https://a.jinn.sh/cli/signed-in")
			} else if response.Header().Get("Location") != "" {
				t.Fatal("redirected a rejected callback")
			}
		})
	}
	equal(t, codes, []string{code})
}

// The browser learns only one of the fixed outcomes; anything else is reported
// as exchange_failed so no server text can reach the address bar.
func TestCallbackRedirectOutcomes(t *testing.T) {
	code := strings.Repeat("c", 64)
	for outcome, location := range map[string]string{
		"":                    "https://a.jinn.sh/cli/signed-in",
		SignInExchangeFailed:  "https://a.jinn.sh/cli/signed-in?error=exchange_failed",
		SignInTimedOut:        "https://a.jinn.sh/cli/signed-in?error=timeout",
		SignInInvalidCode:     "https://a.jinn.sh/cli/signed-in?error=invalid_code",
		"server says " + code: "https://a.jinn.sh/cli/signed-in?error=exchange_failed",
	} {
		t.Run(outcome, func(t *testing.T) {
			handler := CallbackHandler("s", "https://a.jinn.sh/cli/signed-in", func(string) string { return outcome })
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest("GET", "/callback?state=s&code="+code, nil))
			equal(t, response.Code, 302)
			equal(t, response.Header().Get("Location"), location)
			if strings.Contains(response.Body.String(), code) {
				t.Fatal("code in response body")
			}
		})
	}
}

// A request for another path is answered while the exchange is still running.
func TestCallbackAnswersStrayRequestsDuringExchange(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	handler := CallbackHandler("s", "https://a.jinn.sh/cli/signed-in", func(string) string { close(started); <-release; return "" })
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", "/callback?state=s&code="+strings.Repeat("d", 64), nil))
		done <- response
	}()
	<-started
	stray := httptest.NewRecorder()
	handler.ServeHTTP(stray, httptest.NewRequest("GET", "/favicon.ico", nil))
	equal(t, stray.Code, 404)
	close(release)
	equal(t, (<-done).Code, 302)
}
func TestCredentialPermissionsAndAtomicReplacement(t *testing.T) {
	store := testStore(t)
	must(t, store.Save(testCredentials(fixtureNow)))
	for _, tt := range []struct {
		path string
		mode os.FileMode
	}{{store.Directory, 0700}, {store.File(), 0600}} {
		info, err := os.Stat(tt.path)
		must(t, err)
		equal(t, info.Mode().Perm(), tt.mode)
	}
	before, err := os.ReadFile(store.File())
	must(t, err)
	// Deliberately weaken existing modes: Save must restore them on replacement.
	must(t, os.Chmod(store.Directory, 0755))
	must(t, os.Chmod(store.File(), 0644))
	stop := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				result <- nil
				return
			default:
			}
			data, err := os.ReadFile(store.File())
			if err != nil {
				result <- err
				return
			}
			var c Credentials
			if err := json.Unmarshal(data, &c); err != nil {
				result <- err
				return
			}
			if !strings.HasPrefix(c.RefreshToken, "fixture-refresh") {
				result <- fmt.Errorf("partial credentials")
				return
			}
		}
	}()
	for i := 0; i < 10; i++ {
		c := testCredentials(fixtureNow)
		c.RefreshToken = fmt.Sprintf("fixture-refresh-%d", i)
		must(t, store.Save(c))
	}
	close(stop)
	must(t, <-result)
	files, err := os.ReadDir(store.Directory)
	must(t, err)
	equal(t, len(files), 1)
	equal(t, files[0].Name(), "credentials.json")
	after, err := os.ReadFile(store.File())
	must(t, err)
	if string(before) == string(after) {
		t.Fatal("credentials were not replaced")
	}
	c, err := store.Load()
	must(t, err)
	equal(t, c.RefreshToken, "fixture-refresh-9")
	for _, tt := range []struct {
		path string
		mode os.FileMode
	}{{store.Directory, 0700}, {store.File(), 0600}} {
		info, err := os.Stat(tt.path)
		must(t, err)
		equal(t, info.Mode().Perm(), tt.mode)
	}
}
func TestCredentialValidation(t *testing.T) {
	for _, tt := range []struct{ data, message string }{
		{"not json", "Not signed in"},
		{"null", "Credentials are malformed"},
		{"[]", "Credentials are malformed"},
		{"123", "Credentials are malformed"},
		{`"string"`, "Credentials are malformed"},
		{"{}", "Credentials are malformed"},
		{`{"baseUrl":"https://fixture.invalid","accessToken":null,"refreshToken":"secret","expiresAt":"2026-11-28T00:00:00Z"}`, "Credentials are malformed"},
		{`{"baseUrl":"https://fixture.invalid","accessToken":"secret","refreshToken":"secret","expiresAt":"bad"}`, "Credentials are malformed"},
	} {
		t.Run(tt.data, func(t *testing.T) {
			store := testStore(t)
			must(t, os.MkdirAll(store.Directory, 0700))
			must(t, os.WriteFile(store.File(), []byte(tt.data), 0600))
			_, err := store.Load()
			if err == nil {
				t.Fatal("accepted malformed credentials")
			}
			contains(t, err.Error(), tt.message)
		})
	}
}
func TestJWTExpiry(t *testing.T) {
	valid, err := JWTExpiry(testJWT(fixtureNow))
	must(t, err)
	equal(t, valid, fixtureNow.Format("2006-01-02T15:04:05.000Z"))
	for _, payload := range []string{"", "{}", `{"exp":"123"}`, `{"exp":null}`, `{"exp":1e300}`, `{"exp":true}`} {
		token := "secret-not-a-jwt"
		if payload != "" {
			token = "header." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".secret"
		}
		_, err := JWTExpiry(token)
		if err == nil {
			t.Fatal("accepted invalid expiry")
		}
		contains(t, err.Error(), "no valid JWT expiry")
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("token in error")
		}
	}
}
func TestSessionRefreshThresholds(t *testing.T) {
	for _, remaining := range []time.Duration{59 * time.Second, 0, -time.Second, time.Minute, 5 * time.Minute} {
		t.Run(remaining.String(), func(t *testing.T) {
			paths := []string{}
			next := testCredentials(fixtureNow.Add(time.Hour))
			next.RefreshToken = "rotated-fixture-refresh"
			session, server := sessionServer(t, remaining, func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if r.URL.Path == Operations["refresh"].Path {
					equal(t, r.Method, "POST")
					equal(t, r.Header.Get("Content-Type"), "application/json")
					var body map[string]string
					must(t, json.NewDecoder(r.Body).Decode(&body))
					equal(t, body, map[string]string{"refreshToken": "fixture-refresh"})
					if r.Header.Get("Authorization") != "" {
						t.Error("refresh included bearer authorization")
					}
					jsonResponse(w, next)
				} else {
					access := testJWT(fixtureNow.Add(remaining))
					if remaining < time.Minute {
						access = next.AccessToken
					}
					equal(t, r.Header.Get("Authorization"), "Bearer "+access)
					jsonResponse(w, map[string]any{"orgs": []any{}})
				}
			})
			response, err := session.Request("GET", Operations["me"].Path, nil)
			closeResponse(t, response, err)
			equal(t, response.StatusCode, 200)
			expected := []string{Operations["me"].Path}
			if remaining < time.Minute {
				expected = []string{Operations["refresh"].Path, Operations["me"].Path}
				next.BaseURL = server.URL
				saved, err := session.Store.Load()
				must(t, err)
				equal(t, saved, next)
			}
			equal(t, paths, expected)
		})
	}
}
func TestSession401RetriesExactRequestOnce(t *testing.T) {
	type request struct{ method, path, body, authorization string }
	requests := []request{}
	session, _ := sessionServer(t, 5*time.Minute, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		must(t, err)
		requests = append(requests, request{r.Method, r.URL.Path, string(body), r.Header.Get("Authorization")})
		if r.URL.Path == Operations["refresh"].Path {
			jsonResponse(w, testCredentials(fixtureNow.Add(10*time.Minute)))
			return
		}
		w.WriteHeader(401)
		fmt.Fprint(w, "unauthorized")
	})
	body := `{"fixture":true}`
	response, err := session.Request("PUT", Operations["connectRepository"].Path, &body)
	closeResponse(t, response, err)
	equal(t, response.StatusCode, 401)
	equal(t, len(requests), 3)
	equal(t, requests[0].method, "PUT")
	equal(t, requests[2].method, "PUT")
	equal(t, requests[0].body, body)
	equal(t, requests[2].body, body)
	equal(t, requests[0].path, requests[2].path)
	if requests[0].authorization == requests[2].authorization {
		t.Fatal("access token did not rotate")
	}
}
func TestProactiveRefreshThen401(t *testing.T) {
	refreshes, calls := 0, 0
	session, _ := sessionServer(t, 0, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == Operations["refresh"].Path {
			refreshes++
			c := testCredentials(fixtureNow.Add(10*time.Minute + time.Duration(refreshes)*time.Second))
			c.RefreshToken = fmt.Sprintf("rotated-%d", refreshes)
			jsonResponse(w, c)
			return
		}
		calls++
		if calls == 1 {
			w.WriteHeader(401)
			return
		}
		jsonResponse(w, map[string]any{"orgs": []any{}})
	})
	response, err := session.Request("GET", Operations["me"].Path, nil)
	closeResponse(t, response, err)
	equal(t, response.StatusCode, 200)
	equal(t, refreshes, 2)
	equal(t, calls, 2)
	c, err := session.Store.Load()
	must(t, err)
	equal(t, c.RefreshToken, "rotated-2")
}
func TestRefreshFailure(t *testing.T) {
	for _, scenario := range []string{"http failure", "malformed response", "missing tokens", "invalid expiry", "network failure"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			session, server := sessionServer(t, 0, func(w http.ResponseWriter, r *http.Request) {
				calls++
				equal(t, r.URL.Path, Operations["refresh"].Path)
				switch scenario {
				case "http failure":
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":"secret-response-token"}`)
				case "malformed response":
					fmt.Fprint(w, "secret-response-token")
				case "missing tokens":
					jsonResponse(w, map[string]string{"accessToken": "secret-response-token"})
				case "invalid expiry":
					jsonResponse(w, map[string]string{"accessToken": "secret-response-token", "refreshToken": "secret"})
				}
			})
			if scenario == "network failure" {
				server.Close()
			}
			_, err := session.Request("GET", Operations["me"].Path, nil)
			if err == nil {
				t.Fatal("refresh succeeded")
			}
			if scenario == "network failure" {
				// A connect failure names the host instead of blaming the session.
				var unreachable unreachableError
				if !errors.As(err, &unreachable) {
					t.Fatalf("got %v", err)
				}
				contains(t, err.Error(), "Can't reach 127.0.0.1.")
			} else {
				contains(t, err.Error(), "jinn-login")
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("refresh body leaked")
			}
			expected := 1
			if scenario == "network failure" {
				expected = 0
			}
			equal(t, calls, expected)
			saved, err := session.Store.Load()
			must(t, err)
			equal(t, saved.RefreshToken, "fixture-refresh")
		})
	}
}
func TestMissingCredentialsNeverRequest(t *testing.T) {
	session := NewSession(testStore(t))
	_, err := session.Request("GET", Operations["me"].Path, nil)
	if err == nil {
		t.Fatal("request succeeded")
	}
	equal(t, err.Error(), "Not signed in. "+loginHelp)
}
func TestSessionRejectsPathsAndRedirects(t *testing.T) {
	calls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer destination.Close()
	session, _ := sessionServer(t, 5*time.Minute, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, 302) })
	for _, path := range []string{"https://other.invalid/api/me", "//other.invalid/api/me", "/other", "/api/me#fragment"} {
		_, err := session.Request("GET", path, nil)
		if err == nil {
			t.Fatal("accepted invalid path")
		}
		contains(t, err.Error(), "Expected a JINN /api/ path")
	}
	_, err := session.Request("GET", "/api/me", nil)
	if err == nil {
		t.Fatal("followed redirect")
	}
	equal(t, calls, 0)
}

func TestBrowserSignIn(t *testing.T) {
	store := testStore(t)
	token := testJWT(fixtureNow.Add(10 * time.Minute))
	// A TLS fake represents the HTTPS JINN origin; the callback is a real loopback server.
	var authorizeURL, redirectURL string
	var messagesMu sync.Mutex
	messages := []string{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		equal(t, r.Method, "POST")
		equal(t, r.URL.Path, Operations["token"].Path)
		equal(t, r.Header.Get("Content-Type"), "application/json")
		var body map[string]string
		must(t, json.NewDecoder(r.Body).Decode(&body))
		equal(t, len(body), 4)
		equal(t, body["redirect_uri"], redirectURL)
		equal(t, body["code"], strings.Repeat("b", 64))
		authorize, err := url.Parse(authorizeURL)
		must(t, err)
		equal(t, body["state"], authorize.Query().Get("state"))
		hash := sha256.Sum256([]byte(body["code_verifier"]))
		equal(t, base64.RawURLEncoding.EncodeToString(hash[:]), authorize.Query().Get("code_challenge"))
		jsonResponse(w, map[string]any{"accessToken": token, "refreshToken": "browser-fixture-refresh", "expiresIn": 1})
	}))
	defer server.Close()
	type callback struct {
		status       int
		location     string
		err, loadErr error
	}
	callbacks := make(chan callback, 1)
	err := SignIn(server.URL, LoginOptions{Store: store, Client: server.Client(), Announce: func(message string) {
		messagesMu.Lock()
		defer messagesMu.Unlock()
		messages = append(messages, message)
	}, OpenBrowser: func(link string) error {
		authorizeURL = link
		authorize, err := url.Parse(link)
		if err != nil {
			return err
		}
		redirectURL = authorize.Query().Get("redirect_uri")
		redirect, err := url.Parse(redirectURL)
		if err != nil {
			return err
		}
		equal(t, redirect.Hostname(), "127.0.0.1")
		if redirect.Port() == "0" || redirect.Port() == "" {
			t.Error("listener did not choose a port")
		}
		equal(t, redirect.Path, "/callback")
		equal(t, redirect.RawQuery, "")
		equal(t, authorize.Query().Get("code_challenge_method"), "S256")
		query := redirect.Query()
		query.Set("state", authorize.Query().Get("state"))
		query.Set("code", strings.Repeat("b", 64))
		redirect.RawQuery = query.Encode()
		response, err := noRedirects.Get(redirect.String())
		if err != nil {
			callbacks <- callback{err: err}
			return nil
		}
		defer response.Body.Close()
		// The redirect is sent only after the credentials were written.
		_, loadErr := store.Load()
		callbacks <- callback{status: response.StatusCode, location: response.Header.Get("Location"), loadErr: loadErr}
		return nil
	}})
	must(t, err)
	// SignIn does not wait for the browser goroutine, so assert here.
	result := <-callbacks
	must(t, result.err)
	must(t, result.loadErr)
	equal(t, result.status, 302)
	equal(t, result.location, server.URL+"/cli/signed-in")
	saved, err := store.Load()
	must(t, err)
	equal(t, saved.ExpiresAt, fixtureNow.Add(10*time.Minute).Format("2006-01-02T15:04:05.000Z"))
	equal(t, saved.BaseURL, server.URL)
	messagesMu.Lock()
	output := strings.Join(messages, "\n")
	messagesMu.Unlock()
	for _, secret := range []string{token, "browser-fixture-refresh"} {
		if strings.Contains(output, secret) {
			t.Fatal("token in announcements")
		}
	}
	if response, err := http.Get(redirectURL); err == nil {
		response.Body.Close()
		t.Fatal("listener still running")
	}
}

// noRedirects reads the callback's own redirect instead of following it.
var noRedirects = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// signInWithToken runs browser sign-in against a token endpoint and returns
// the callback's raw response and SignIn's error.
func signInWithToken(t *testing.T, store CredentialStore, exchangeTimeout time.Duration, token http.HandlerFunc, returned func()) (int, string, string, error) {
	t.Helper()
	server := httptest.NewTLSServer(token)
	defer server.Close()
	type callback struct {
		status         int
		location, body string
	}
	responses := make(chan callback, 1)
	err := SignIn(server.URL, LoginOptions{Store: store, Client: server.Client(), ExchangeTimeout: exchangeTimeout, OpenBrowser: func(link string) error {
		authorize, err := url.Parse(link)
		if err != nil {
			return err
		}
		redirect, err := url.Parse(authorize.Query().Get("redirect_uri"))
		if err != nil {
			return err
		}
		redirect.RawQuery = url.Values{"state": {authorize.Query().Get("state")}, "code": {strings.Repeat("e", 64)}}.Encode()
		response, err := noRedirects.Get(redirect.String())
		if err != nil {
			t.Error(err)
			responses <- callback{}
			return nil
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		responses <- callback{response.StatusCode, response.Header.Get("Location"), string(data)}
		return nil
	}})
	returned()
	// SignIn returns once the exchange is done; the browser side may lag.
	result := <-responses
	return result.status, result.location, result.body, err
}

func TestBrowserSignInFailureRedirects(t *testing.T) {
	access := testJWT(fixtureNow.Add(10 * time.Minute))
	for _, tt := range []struct {
		name     string
		bound    time.Duration
		token    http.HandlerFunc
		location string
		message  string
	}{
		{"rejected code", 0, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"private server detail"}`)
		}, "/cli/signed-in?error=invalid_code", "Sign-in failed (HTTP 400)"},
		{"server error", 0, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			fmt.Fprint(w, `{"error":"private server detail"}`)
		}, "/cli/signed-in?error=exchange_failed", "Sign-in failed (HTTP 500)"},
		{"malformed tokens", 0, func(w http.ResponseWriter, r *http.Request) {
			jsonResponse(w, map[string]any{"accessToken": "not-a-jwt", "refreshToken": "private-refresh"})
		}, "/cli/signed-in?error=exchange_failed", ""},
		{"hung exchange", 50 * time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
			io.ReadAll(r.Body) // Lets the server notice the client giving up.
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			jsonResponse(w, map[string]any{"accessToken": access, "refreshToken": "private-refresh"})
		}, "/cli/signed-in?error=timeout", "Sign-in timed out while JINN exchanged the code"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := testStore(t)
			started := time.Now()
			status, location, body, err := signInWithToken(t, store, tt.bound, tt.token, func() {
				if tt.bound != 0 && time.Since(started) > 3*time.Second {
					t.Error("exchange was not bounded")
				}
			})
			if err == nil {
				t.Fatal("sign-in succeeded")
			}
			if tt.message != "" {
				contains(t, err.Error(), tt.message)
			}
			equal(t, status, 302)
			if !strings.HasSuffix(location, tt.location) {
				t.Fatalf("location %q", location)
			}
			for _, secret := range []string{strings.Repeat("e", 64), "private", access} {
				if strings.Contains(location, secret) || strings.Contains(body, secret) {
					t.Fatalf("response leaks %q", secret)
				}
			}
			if _, err := store.Load(); err == nil {
				t.Fatal("credentials saved after a failed exchange")
			}
		})
	}
}

func TestSignInTimeoutAndBrowserFallback(t *testing.T) {
	equal(t, SignInTimeout, 5*time.Minute)
	equal(t, ExchangeTimeout, 15*time.Second)
	store := testStore(t)
	redirect := make(chan string, 1)
	announced := make(chan string, 2)
	err := SignIn("https://fixture.invalid", LoginOptions{Store: store, Timeout: 30 * time.Millisecond, Announce: func(message string) { announced <- message }, OpenBrowser: func(link string) error {
		authorize, err := url.Parse(link)
		if err != nil {
			return err
		}
		redirect <- authorize.Query().Get("redirect_uri")
		return fmt.Errorf("private launcher error")
	}})
	if err == nil {
		t.Fatal("sign-in succeeded")
	}
	contains(t, err.Error(), "Sign-in timed out after 5 minutes; run the jinn-login skill again")
	link := <-redirect
	if response, err := http.Get(link); err == nil {
		response.Body.Close()
		t.Fatal("listener still running")
	}
	_, err = store.Load()
	if err == nil {
		t.Fatal("credentials saved after timeout")
	}
	contains(t, <-announced, "Opening the JINN sign-in page")
	contains(t, <-announced, "No browser launcher is available")
}
func TestSignInRejectsNonOrigins(t *testing.T) {
	for _, origin := range []string{"http://a.jinn.sh", "https://user:password@a.jinn.sh", "https://a.jinn.sh/path", "https://a.jinn.sh?x=1", "https://a.jinn.sh?", "https://a.jinn.sh#fragment", "https://a.jinn.sh#", "not a URL", "https:///"} {
		t.Run(origin, func(t *testing.T) {
			err := SignIn(origin, LoginOptions{Store: CredentialStore{Directory: filepath.Join(t.TempDir(), ".jinn")}})
			if err == nil {
				t.Fatal("accepted invalid origin")
			}
			equal(t, err.Error(), "Sign-in requires an HTTPS JINN origin (default https://a.jinn.sh).")
		})
	}
}
