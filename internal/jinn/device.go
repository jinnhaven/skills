package jinn

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// DeviceClientID is the OAuth client JINN registers for this helper.
const DeviceClientID = "jinn-cli"
const deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

var errorCodePattern = regexp.MustCompile(`^[a-z_]{1,40}$`)
var userCodePattern = regexp.MustCompile(`^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$`)

type DeviceOptions struct {
	Store    CredentialStore
	Client   *http.Client
	Announce func(string)
	// Sleep and Now are injectable so tests can poll without waiting.
	Sleep func(time.Duration)
	Now   func() time.Time
}

type deviceStart struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

const deviceAgain = "run jinn login --device again."

// DeviceSignIn runs the RFC 8628 device authorization grant and saves the
// same credentials loopback sign-in writes. The device code is a secret: it is
// sent only in form bodies and never appears in messages.
func DeviceSignIn(baseURL string, options DeviceOptions) error {
	baseURL, err := parseOrigin(baseURL)
	if err != nil {
		return err
	}
	if options.Client == nil {
		options.Client = HTTPClient()
	}
	if options.Announce == nil {
		options.Announce = func(string) {}
	}
	if options.Sleep == nil {
		options.Sleep = time.Sleep
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	response, err := postForm(options.Client, baseURL+Operations["deviceAuthorize"].Path, url.Values{"client_id": {DeviceClientID}})
	if err != nil {
		return err
	}
	var start deviceStart
	status, err := readJSONBody(response, &start)
	if err != nil || status != http.StatusOK {
		return safeErrorf("Could not start device sign-in (HTTP %d); %s", status, deviceAgain)
	}
	link, linkErr := url.Parse(start.VerificationURIComplete)
	if !codePattern.MatchString(start.DeviceCode) || !userCodePattern.MatchString(start.UserCode) || linkErr != nil || link.Scheme != "https" || link.Host == "" || start.ExpiresIn <= 0 || start.Interval < 0 {
		return safeError("JINN returned an invalid device sign-in response; " + deviceAgain)
	}
	interval := time.Duration(start.Interval) * time.Second
	if interval == 0 {
		interval = 5 * time.Second // RFC 8628 section 3.2 default.
	}
	minutes := (start.ExpiresIn + 59) / 60
	unit := "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	options.Announce(fmt.Sprintf("Open %s and approve code %s (expires in %d %s)", link.String(), start.UserCode, minutes, unit))
	expired := safeError("The sign-in code expired before it was approved; " + deviceAgain)
	deadline := options.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	form := url.Values{"grant_type": {deviceGrantType}, "device_code": {start.DeviceCode}, "client_id": {DeviceClientID}}
	for {
		options.Sleep(interval)
		if !options.Now().Before(deadline) {
			return expired
		}
		response, err := postForm(options.Client, baseURL+Operations["deviceToken"].Path, form)
		if err != nil {
			return err
		}
		var result struct {
			Error        string  `json:"error"`
			AccessToken  *string `json:"access_token"`
			TokenType    string  `json:"token_type"`
			RefreshToken *string `json:"refresh_token"`
		}
		status, err := readJSONBody(response, &result)
		if status == http.StatusOK && err == nil {
			if result.AccessToken == nil || result.RefreshToken == nil || !strings.EqualFold(result.TokenType, "Bearer") {
				return safeError("JINN returned an invalid token response; " + deviceAgain)
			}
			expiry, err := JWTExpiry(*result.AccessToken)
			if err != nil {
				return err
			}
			return options.Store.Save(Credentials{baseURL, *result.AccessToken, *result.RefreshToken, expiry})
		}
		if status != http.StatusBadRequest || err != nil {
			return safeErrorf("Device sign-in failed (HTTP %d); %s", status, deviceAgain)
		}
		switch result.Error {
		case "authorization_pending":
		case "slow_down":
			interval += 5 * time.Second
		case "access_denied":
			return safeError("Sign-in was denied in the browser. If you didn't deny it, " + deviceAgain)
		case "expired_token":
			return expired
		case "invalid_grant":
			return safeError("The sign-in code is unknown or was already used; " + deviceAgain)
		default:
			// Only fixed codes are echoed; anything else could carry server text.
			code := "unexpected error"
			if errorCodePattern.MatchString(result.Error) {
				code = result.Error
			}
			return safeErrorf("Device sign-in failed (%s); %s", code, deviceAgain)
		}
	}
}

func postForm(client *http.Client, link string, form url.Values) (*http.Response, error) {
	req, err := http.NewRequest("POST", link, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return client.Do(req)
}

func readJSONBody(response *http.Response, into any) (int, error) {
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, err
	}
	return response.StatusCode, json.Unmarshal(data, into)
}

// Logout revokes the saved refresh token's family on the server and deletes
// the local credentials, even when the server revoke fails.
func Logout(session *Session, stdout io.Writer) error {
	store := session.Store
	if _, err := os.Lstat(store.File()); errors.Is(err, os.ErrNotExist) {
		_, err := fmt.Fprintln(stdout, "Not signed in to JINN; nothing to sign out.")
		return err
	}
	c, loadErr := store.Load()
	var revokeErr error
	if loadErr != nil {
		revokeErr = safeError("Deleted unreadable JINN credentials without revoking them on the server.")
	} else {
		session.remember(c)
		revokeErr = revoke(session.Client, c)
	}
	if err := os.Remove(store.File()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return safeError("Could not delete the JINN credentials file; remove ~/.jinn/credentials.json by hand.")
	}
	if revokeErr != nil {
		return revokeErr
	}
	_, err := fmt.Fprintln(stdout, "Signed out of JINN; the session is revoked.")
	return err
}

func revoke(client *http.Client, c Credentials) error {
	failed := "Deleted the local JINN credentials, but the server revoke failed"
	body, _ := json.Marshal(map[string]string{"refreshToken": c.RefreshToken})
	req, err := http.NewRequest("POST", c.BaseURL+Operations["logout"].Path, bytes.NewReader(body))
	if err != nil {
		return safeError(failed + ".")
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	var unreachable unreachableError
	if errors.As(err, &unreachable) {
		return safeError(failed + ".\n" + unreachable.Error())
	}
	if err != nil {
		return safeError(failed + ".")
	}
	defer response.Body.Close()
	io.Copy(io.Discard, response.Body)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return safeErrorf("%s (HTTP %d).", failed, response.StatusCode)
	}
	return nil
}
