package jinn

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const fixtureDeviceCode = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const fixtureUserCode = "BCDF-GHJK"

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) Sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
}

// deviceServer is a TLS fake JINN origin. Each token poll returns the next
// entry of outcomes: an OAuth error code, or "success".
type deviceServer struct {
	server            *httptest.Server
	access, refresh   string
	mu                sync.Mutex
	polls             int
	identityRequested bool
}

func newDeviceServer(t *testing.T, outcomes []string) *deviceServer {
	t.Helper()
	d := &deviceServer{access: testJWT(fixtureNow.Add(24 * time.Hour)), refresh: "device-fixture-refresh"}
	d.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		switch r.URL.Path {
		case Operations["deviceAuthorize"].Path:
			equal(t, r.Method, "POST")
			equal(t, r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
			must(t, r.ParseForm())
			equal(t, map[string][]string(r.PostForm), map[string][]string{"client_id": {"jinn-cli"}})
			w.Header().Set("Cache-Control", "no-store")
			jsonResponse(w, map[string]any{"device_code": fixtureDeviceCode, "user_code": fixtureUserCode, "verification_uri": "https://" + r.Host + "/device", "verification_uri_complete": "https://" + r.Host + "/device?user_code=" + fixtureUserCode, "expires_in": 600, "interval": 5})
		case Operations["deviceToken"].Path:
			equal(t, r.Method, "POST")
			equal(t, r.Header.Get("Authorization"), "")
			must(t, r.ParseForm())
			equal(t, map[string][]string(r.PostForm), map[string][]string{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {fixtureDeviceCode}, "client_id": {"jinn-cli"}})
			outcome := "authorization_pending"
			if d.polls < len(outcomes) {
				outcome = outcomes[d.polls]
			}
			d.polls++
			if outcome == "success" {
				jsonResponse(w, map[string]any{"access_token": d.access, "token_type": "Bearer", "expires_in": 86400, "refresh_token": d.refresh})
				return
			}
			w.WriteHeader(400)
			jsonResponse(w, map[string]string{"error": outcome})
		case Operations["me"].Path:
			equal(t, r.Header.Get("Authorization"), "Bearer "+d.access)
			d.identityRequested = true
			jsonResponse(w, fixtureIdentity)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(d.server.Close)
	return d
}

// client trusts the fake's certificate and keeps the production transport.
func (d *deviceServer) client() *http.Client {
	c := HTTPClient()
	c.Transport = reachTransport{d.server.Client().Transport}
	return c
}

func TestDeviceSignIn(t *testing.T) {
	again := "run jinn login --device again."
	for _, tt := range []struct {
		name     string
		outcomes []string
		sleeps   []time.Duration
		message  string
	}{
		{"pending then success", []string{"authorization_pending", "authorization_pending", "success"}, []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}, ""},
		{"slow_down raises the interval", []string{"slow_down", "authorization_pending", "slow_down", "success"}, []time.Duration{5 * time.Second, 10 * time.Second, 10 * time.Second, 15 * time.Second}, ""},
		{"access_denied", []string{"authorization_pending", "access_denied"}, nil, "Sign-in was denied in the browser. If you didn't deny it, " + again},
		{"expired_token", []string{"expired_token"}, nil, "The sign-in code expired before it was approved; " + again},
		{"invalid_grant", []string{"invalid_grant"}, nil, "The sign-in code is unknown or was already used; " + again},
		{"unknown error", []string{"unsupported_grant_type"}, nil, "Device sign-in failed (unsupported_grant_type); " + again},
		{"error text is not echoed", []string{"Secret Text"}, nil, "Device sign-in failed (unexpected error); " + again},
		// 600 s at 5 s per poll: the helper stops at expires_in on its own.
		{"local expiry", nil, nil, "The sign-in code expired before it was approved; " + again},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := newDeviceServer(t, tt.outcomes)
			store := testStore(t)
			clock := &fakeClock{now: fixtureNow}
			messages := []string{}
			err := DeviceSignIn(d.server.URL+"/", DeviceOptions{Store: store, Client: d.client(), Sleep: clock.Sleep, Now: clock.Now, Announce: func(m string) { messages = append(messages, m) }})
			equal(t, messages, []string{"Open " + d.server.URL + "/device?user_code=" + fixtureUserCode + " and approve code " + fixtureUserCode + " (expires in 10 minutes)"})
			if tt.message != "" {
				if err == nil {
					t.Fatal("sign-in succeeded")
				}
				equal(t, err.Error(), tt.message)
				if _, err := os.Stat(store.File()); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("credentials written after failure")
				}
				if tt.outcomes == nil {
					equal(t, d.polls, 119)
					equal(t, clock.now, fixtureNow.Add(600*time.Second))
				}
				return
			}
			must(t, err)
			equal(t, clock.sleeps, tt.sleeps)
			saved, err := store.Load()
			must(t, err)
			equal(t, saved, Credentials{d.server.URL, d.access, d.refresh, fixtureNow.Add(24 * time.Hour).Format("2006-01-02T15:04:05.000Z")})
			info, err := os.Stat(store.File())
			must(t, err)
			equal(t, info.Mode().Perm(), os.FileMode(0600))
		})
	}
}

func TestDeviceSignInRejectsNonOriginsAndBadStarts(t *testing.T) {
	err := DeviceSignIn("http://a.jinn.sh", DeviceOptions{Store: testStore(t)})
	equal(t, err.Error(), "Sign-in requires an HTTPS JINN origin (default https://a.jinn.sh).")
	for _, start := range []map[string]any{
		{"device_code": "short", "user_code": fixtureUserCode, "verification_uri_complete": "https://a.jinn.sh/device", "expires_in": 600, "interval": 5},
		{"device_code": fixtureDeviceCode, "user_code": "bad", "verification_uri_complete": "https://a.jinn.sh/device", "expires_in": 600, "interval": 5},
		{"device_code": fixtureDeviceCode, "user_code": fixtureUserCode, "verification_uri_complete": "javascript:alert(1)", "expires_in": 600, "interval": 5},
		{"device_code": fixtureDeviceCode, "user_code": fixtureUserCode, "verification_uri_complete": "https://a.jinn.sh/device", "expires_in": 0, "interval": 5},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { jsonResponse(w, start) }))
		announced := false
		err := DeviceSignIn(server.URL, DeviceOptions{Store: testStore(t), Client: server.Client(), Announce: func(string) { announced = true }})
		server.Close()
		equal(t, err.Error(), "JINN returned an invalid device sign-in response; run jinn login --device again.")
		equal(t, announced, false)
	}
}

// runInProcess runs the CLI against a session whose client trusts the fake.
func runInProcess(t *testing.T, session *Session, args ...string) cliResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(session, args, strings.NewReader(""), &stdout, &stderr)
	return cliResult{stdout.String(), stderr.String(), code}
}

func TestCLIDeviceLogin(t *testing.T) {
	d := newDeviceServer(t, []string{"authorization_pending", "success"})
	session := NewSession(testStore(t))
	session.Client = d.client()
	clock := &fakeClock{now: time.Now()}
	session.Now, session.Sleep = clock.Now, clock.Sleep
	result := runInProcess(t, session, "login", "--device", d.server.URL)
	equal(t, result.code, 0)
	equal(t, result.stdout, "fixture@example.invalid\n")
	equal(t, result.stderr, "Open "+d.server.URL+"/device?user_code="+fixtureUserCode+" and approve code "+fixtureUserCode+" (expires in 10 minutes)\n")
	equal(t, d.identityRequested, true)
	for _, secret := range []string{fixtureDeviceCode, d.access, d.refresh} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("device code or token in output")
		}
	}

	denied := newDeviceServer(t, []string{"access_denied"})
	session = NewSession(testStore(t))
	session.Client, session.Sleep = denied.client(), func(time.Duration) {}
	result = runInProcess(t, session, "login", denied.server.URL, "--device")
	equal(t, result.code, 1)
	equal(t, result.stdout, "")
	contains(t, result.stderr, "Sign-in was denied in the browser. If you didn't deny it, run jinn login --device again.\n")
	if strings.Contains(result.stderr, fixtureDeviceCode) {
		t.Fatal("device code in output")
	}

	for _, args := range [][]string{{"login", "--device", "--device"}, {"login", "--devices"}, {"login", "a", "b"}, {"logout", "extra"}} {
		result := runInProcess(t, NewSession(testStore(t)), args...)
		equal(t, result.code, 1)
		contains(t, result.stderr, "usage:\n  jinn login [--device] [origin]\n  jinn logout\n")
	}
}

func TestCLILogout(t *testing.T) {
	for _, tt := range []struct {
		name    string
		status  int // 0: the origin is unreachable
		code    int
		stdout  string
		stderr  string
		revoked bool
	}{
		{"revoked", 200, 0, "Signed out of JINN; the session is revoked.\n", "", true},
		{"server error", 500, 1, "", "Deleted the local JINN credentials, but the server revoke failed (HTTP 500).\n", true},
		{"unreachable", 0, 1, "", "Deleted the local JINN credentials, but the server revoke failed.\nCan't reach 127.0.0.1. If this runs in a sandbox with restricted network access, add 127.0.0.1 to its allowlist.\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bodies := make(chan string, 1)
			env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
				equal(t, r.Method, "POST")
				equal(t, r.URL.Path, "/api/auth/v1/logout")
				equal(t, r.Header.Get("Authorization"), "")
				equal(t, r.Header.Get("Content-Type"), "application/json")
				body, err := io.ReadAll(r.Body)
				must(t, err)
				bodies <- string(body)
				w.WriteHeader(tt.status)
				jsonResponse(w, map[string]bool{"ok": tt.status == 200})
			})
			if tt.status == 0 {
				credentials, err := env.store.Load()
				must(t, err)
				credentials.BaseURL = closedOrigin(t, "http")
				must(t, env.store.Save(credentials))
			}
			result := runCLI(t, env.home, env.customer, []string{"logout"}, "", "")
			equal(t, result, cliResult{tt.stdout, tt.stderr, tt.code})
			if tt.revoked {
				var body map[string]string
				must(t, json.Unmarshal([]byte(<-bodies), &body))
				equal(t, body, map[string]string{"refreshToken": env.refreshToken})
			}
			if _, err := os.Stat(env.store.File()); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("credentials not deleted")
			}
			for _, secret := range []string{env.accessToken, env.refreshToken} {
				if strings.Contains(result.stdout+result.stderr, secret) {
					t.Fatal("token in output")
				}
			}
		})
	}
	t.Run("not signed in", func(t *testing.T) {
		home := t.TempDir()
		result := runCLI(t, home, home, []string{"logout"}, "", "")
		equal(t, result, cliResult{"Not signed in to JINN; nothing to sign out.\n", "", 0})
	})
	t.Run("unreadable credentials", func(t *testing.T) {
		home := t.TempDir()
		store := CredentialStore{filepath.Join(home, ".jinn")}
		must(t, os.MkdirAll(store.Directory, 0700))
		must(t, os.WriteFile(store.File(), []byte("{}"), 0600))
		result := runCLI(t, home, home, []string{"logout"}, "", "")
		equal(t, result, cliResult{"", "Deleted unreadable JINN credentials without revoking them on the server.\n", 1})
		if _, err := os.Stat(store.File()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("credentials not deleted")
		}
	})
}

// closedOrigin returns an origin on a loopback port nothing listens on.
func closedOrigin(t *testing.T, scheme string) string {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	origin := strings.Replace(server.URL, "http", scheme, 1)
	server.Close()
	return origin
}

func TestCLIUnreachableOriginHint(t *testing.T) {
	hint := "Can't reach 127.0.0.1. If this runs in a sandbox with restricted network access, add 127.0.0.1 to its allowlist.\n"
	// TLS failure: the fake's certificate is not trusted by the real binary.
	untrusted := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("request reached the handler") }))
	defer untrusted.Close()
	home := t.TempDir()
	for _, origin := range []string{closedOrigin(t, "https"), untrusted.URL} {
		result := runCLI(t, home, home, []string{"login", "--device", origin}, "", "")
		equal(t, result, cliResult{"", hint, 1})
	}
	// Signed-in commands, including the proactive refresh path.
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("request reached the handler") })
	credentials, err := env.store.Load()
	must(t, err)
	credentials.BaseURL = closedOrigin(t, "http")
	must(t, env.store.Save(credentials))
	for _, expiry := range []time.Time{time.Now().Add(time.Hour), time.Now()} {
		credentials.ExpiresAt = expiry.UTC().Format(time.RFC3339Nano)
		must(t, env.store.Save(credentials))
		for _, args := range [][]string{{"request", "me"}, {"watch-run", "run"}, {"inspect-preparation", fixtureOrg}} {
			result := runCLI(t, env.home, env.customer, args, "", "")
			equal(t, result, cliResult{"", hint, 1})
		}
	}
}

func TestReachTransportNamesConfiguredHost(t *testing.T) {
	// DNS failure on a reserved name: the hint names the host without a port.
	client := HTTPClient()
	_, err := client.Get("https://jinn-unreachable.invalid:8443/api/auth/v1/me")
	var unreachable unreachableError
	if !errors.As(err, &unreachable) {
		t.Fatalf("got %v", err)
	}
	equal(t, unreachable.Error(), "Can't reach jinn-unreachable.invalid. If this runs in a sandbox with restricted network access, add jinn-unreachable.invalid to its allowlist.")
	// An HTTP status, or a connection dropped after connecting, is not a reach failure.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/drop" {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	response, err := client.Get(server.URL + "/status")
	must(t, err)
	response.Body.Close()
	equal(t, response.StatusCode, 503)
	_, err = client.Get(server.URL + "/drop")
	if err == nil || errors.As(err, &unreachable) {
		t.Fatalf("got %v", err)
	}
}
