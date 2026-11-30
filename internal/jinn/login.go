package jinn

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var codePattern = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)

// Sign-in outcomes the callback may name in its redirect. Only these fixed
// values reach the browser; server text, tokens and the code never do.
const (
	SignInExchangeFailed = "exchange_failed"
	SignInTimedOut       = "timeout"
	SignInInvalidCode    = "invalid_code"
)

// SignedInPath is the JINN page the browser lands on after the callback, so the
// one-time code does not stay in the address bar of a local page.
const SignedInPath = "/cli/signed-in"

// CallbackHandler accepts one valid callback, runs finish (the token exchange
// and credentials write) and only then redirects the browser to signedIn,
// adding ?error=<outcome> when finish reports a failure. finish must return
// "" on success or one of the SignIn* outcomes, and must bound its own run.
// Wrong paths and states stay local 404s; a malformed code is a local 400.
func CallbackHandler(state, signedIn string, finish func(string) string) http.Handler {
	var mu sync.Mutex
	accepted := false
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if accepted || r.Method != "GET" || r.URL.EscapedPath() != "/callback" || r.URL.Query().Get("state") != state {
			mu.Unlock()
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}
		code := r.URL.Query().Get("code")
		if !codePattern.MatchString(code) {
			mu.Unlock()
			http.Error(w, "Invalid sign-in code; try signing in again.", http.StatusBadRequest)
			return
		}
		accepted = true
		// Unlock before the exchange so stray requests get their 404 meanwhile.
		mu.Unlock()
		target := signedIn
		switch outcome := finish(code); outcome {
		case "":
		case SignInExchangeFailed, SignInTimedOut, SignInInvalidCode:
			target += "?error=" + outcome
		default:
			target += "?error=" + SignInExchangeFailed
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, target, http.StatusFound)
	})
}

type LoginOptions struct {
	Store       CredentialStore
	Client      *http.Client
	OpenBrowser func(string) error
	Announce    func(string)
	Timeout     time.Duration
	// ExchangeTimeout bounds the token exchange and credentials write after
	// the callback arrives; the browser waits that long for its redirect.
	ExchangeTimeout time.Duration
}

// ExchangeTimeout is the default bound on the code exchange after a callback.
const ExchangeTimeout = 15 * time.Second

func browser(link string) error {
	launcher := "xdg-open"
	if runtime.GOOS == "darwin" {
		launcher = "open"
	}
	cmd := exec.Command(launcher, link)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// DefaultOrigin is the JINN origin used when login gets no origin argument.
const DefaultOrigin = "https://a.jinn.sh"

// parseOrigin accepts only a bare HTTPS origin, so tokens are never sent over
// plain HTTP or to a path or query an attacker could have chosen.
func parseOrigin(raw string) (string, error) {
	base, err := url.Parse(raw)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil || (base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || strings.Contains(raw, "#") {
		return "", safeError("Sign-in requires an HTTPS JINN origin (default " + DefaultOrigin + ").")
	}
	return base.Scheme + "://" + base.Host, nil
}

func SignIn(baseURL string, options LoginOptions) error {
	baseURL, err := parseOrigin(baseURL)
	if err != nil {
		return err
	}
	if options.Client == nil {
		options.Client = HTTPClient()
	}
	if options.OpenBrowser == nil {
		options.OpenBrowser = browser
	}
	if options.Announce == nil {
		options.Announce = func(string) {}
	}
	if options.Timeout == 0 {
		options.Timeout = SignInTimeout
	}
	p, err := NewPKCE()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	if options.ExchangeTimeout == 0 {
		options.ExchangeTimeout = ExchangeTimeout
	}
	redirect := "http://" + listener.Addr().String() + "/callback"
	accepted := make(chan struct{})
	result := make(chan error, 1)
	finish := func(code string) string {
		close(accepted)
		ctx, cancel := context.WithTimeout(context.Background(), options.ExchangeTimeout)
		defer cancel()
		outcome, err := exchange(ctx, baseURL, code, redirect, p, options)
		result <- err
		return outcome
	}
	server := &http.Server{Handler: CallbackHandler(p.State, baseURL+SignedInPath, finish), ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(listener)
	// Close is the fallback; Shutdown below lets the redirect response finish.
	defer server.Close()
	authorize, _ := url.Parse(baseURL + Operations["authorize"].Path)
	authorize.RawQuery = url.Values{
		"redirect_uri": {redirect}, "state": {p.State}, "code_challenge": {p.Challenge}, "code_challenge_method": {"S256"},
	}.Encode()
	options.Announce("Opening the JINN sign-in page. If no browser opens, visit:\n  " + authorize.String())
	go func() {
		if err := options.OpenBrowser(authorize.String()); err != nil {
			options.Announce("No browser launcher is available; open the URL above in your browser.")
		}
	}()
	timer := time.NewTimer(options.Timeout)
	defer timer.Stop()
	select {
	case <-accepted:
	case <-timer.C:
		return safeError("Sign-in timed out after 5 minutes; run the jinn-login skill again.")
	}
	// The exchange is bounded by ExchangeTimeout, so this wait is too.
	err = <-result
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if shutdownErr := server.Shutdown(ctx); err == nil {
		err = shutdownErr
	}
	return err
}

// exchange trades the callback code for tokens and saves them, returning the
// browser outcome for the redirect alongside the error for the terminal.
func exchange(ctx context.Context, baseURL, code, redirect string, p PKCE, options LoginOptions) (string, error) {
	body, err := json.Marshal(struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		RedirectURI  string `json:"redirect_uri"`
		State        string `json:"state"`
	}{code, p.Verifier, redirect, p.State})
	if err != nil {
		return SignInExchangeFailed, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+Operations["token"].Path, bytes.NewReader(body))
	if err != nil {
		return SignInExchangeFailed, err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := options.Client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return SignInTimedOut, safeError("Sign-in timed out while JINN exchanged the code; run the jinn-login skill again.")
		}
		return SignInExchangeFailed, err
	}
	status := response.StatusCode
	access, refresh, err := readTokens(response)
	if err != nil {
		if ctx.Err() != nil {
			return SignInTimedOut, safeError("Sign-in timed out while JINN exchanged the code; run the jinn-login skill again.")
		}
		if status == http.StatusBadRequest {
			return SignInInvalidCode, err
		}
		return SignInExchangeFailed, err
	}
	expiry, err := JWTExpiry(access)
	if err != nil {
		return SignInExchangeFailed, err
	}
	if ctx.Err() != nil {
		// Too late for the browser's redirect: report the timeout and keep the
		// terminal consistent with it rather than saving afterwards.
		return SignInTimedOut, safeError("Sign-in timed out while JINN exchanged the code; run the jinn-login skill again.")
	}
	if err := options.Store.Save(Credentials{baseURL, access, refresh, expiry}); err != nil {
		return SignInExchangeFailed, err
	}
	return "", nil
}
