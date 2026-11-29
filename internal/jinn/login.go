package jinn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func CallbackHandler(state string, finish func(string)) http.Handler {
	var mu sync.Mutex
	accepted := false
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if accepted || r.Method != "GET" || r.URL.EscapedPath() != "/callback" || r.URL.Query().Get("state") != state {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}
		code := r.URL.Query().Get("code")
		if !codePattern.MatchString(code) {
			http.Error(w, "Invalid sign-in code; try signing in again.", http.StatusBadRequest)
			return
		}
		accepted = true
		fmt.Fprint(w, "Signed in to JINN. You can close this tab.")
		finish(code)
	})
}

type LoginOptions struct {
	Store       CredentialStore
	Client      *http.Client
	OpenBrowser func(string) error
	Announce    func(string)
	Timeout     time.Duration
}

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
	done := make(chan string, 1)
	server := &http.Server{Handler: CallbackHandler(p.State, func(code string) { done <- code }), ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(listener)
	// Shutdown waits for the callback response before closing the listener.
	defer server.Close()
	redirect := "http://" + listener.Addr().String() + "/callback"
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
	var code string
	select {
	case code = <-done:
	case <-timer.C:
		return safeError("Sign-in timed out after 5 minutes; run the jinn-login skill again.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
		RedirectURI  string `json:"redirect_uri"`
		State        string `json:"state"`
	}{code, p.Verifier, redirect, p.State})
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", baseURL+Operations["token"].Path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := options.Client.Do(req)
	if err != nil {
		return err
	}
	access, refresh, err := readTokens(response)
	if err != nil {
		return err
	}
	expiry, err := JWTExpiry(access)
	if err != nil {
		return err
	}
	return options.Store.Save(Credentials{baseURL, access, refresh, expiry})
}
