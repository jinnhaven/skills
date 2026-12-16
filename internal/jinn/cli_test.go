package jinn

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var testBinary string

func TestMain(m *testing.M) {
	directory, err := os.MkdirTemp("", "jinn-test-binary-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testBinary = filepath.Join(directory, "jinn")
	build := exec.Command("go", "build", "-trimpath", "-o", testBinary, "../../cmd/jinn")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build CLI: %v\n%s", err, output)
		os.RemoveAll(directory)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(directory)
	os.Exit(code)
}

type cliEnvironment struct {
	home, customer            string
	store                     CredentialStore
	accessToken, refreshToken string
}

func cliFixture(t *testing.T, handler http.HandlerFunc) cliEnvironment {
	t.Helper()
	home := t.TempDir()
	customer := filepath.Join(home, "unrelated-customer-repository")
	must(t, os.Mkdir(customer, 0700))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	credentials := testCredentials(time.Now().Add(time.Hour))
	credentials.BaseURL = server.URL
	credentials.RefreshToken = "cli-fixture-refresh-token"
	store := CredentialStore{filepath.Join(home, ".jinn")}
	must(t, store.Save(credentials))
	return cliEnvironment{home, customer, store, credentials.AccessToken, credentials.RefreshToken}
}

type cliResult struct {
	stdout, stderr string
	code           int
}

func runCLI(t *testing.T, home, cwd string, args []string, input string, executable string) cliResult {
	t.Helper()
	if executable == "" {
		executable = testBinary
	}
	child := exec.Command(executable, args...)
	child.Dir = cwd
	// An empty PATH proves requests need neither a runtime nor another program.
	child.Env = []string{"HOME=" + home, "PATH="}
	child.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	child.Stdout = &stdout
	child.Stderr = &stderr
	err := child.Run()
	code := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return cliResult{stdout.String(), stderr.String(), code}
}
func TestCLIIdentityOutsideBundle(t *testing.T) {
	authorization := make(chan string, 1)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		equal(t, r.URL.Path, Operations["me"].Path)
		authorization <- r.Header.Get("Authorization")
		jsonResponse(w, fixtureIdentity)
	})
	result := runCLI(t, env.home, env.customer, []string{"request", "me"}, "", "")
	equal(t, result.code, 0)
	equal(t, result.stderr, "")
	var identity map[string]any
	must(t, json.Unmarshal([]byte(result.stdout), &identity))
	equal(t, identity, fixtureIdentity)
	equal(t, <-authorization, "Bearer "+env.accessToken)
	for _, secret := range []string{env.accessToken, env.refreshToken} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("token in output")
		}
	}
}
func TestCLIMutationStdinAndQueryEncoding(t *testing.T) {
	type request struct {
		method, path, org string
		body              any
	}
	requests := make(chan request, 3)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		var body any
		if r.Method == "PUT" {
			must(t, json.NewDecoder(r.Body).Decode(&body))
		}
		requests <- request{r.Method, r.URL.Path, r.URL.Query().Get("orgId"), body}
		jsonResponse(w, map[string]bool{"ok": true})
	})
	body := `{"orgId":"org-fixture","repository":"customer/app","branch":"feature/ship"}`
	result := runCLI(t, env.home, env.customer, []string{"request", "connectRepository", "{}", "-"}, body, "")
	equal(t, result.code, 0)
	first := <-requests
	equal(t, first, request{"PUT", Operations["connectRepository"].Path, "", bodyMap("orgId", fixtureOrg, "repository", fixtureRepo, "branch", "feature/ship")})
	result = runCLI(t, env.home, env.customer, []string{"request", "repositories", `{"orgId":"org with & + /"}`}, "", "")
	equal(t, result.code, 0)
	equal(t, (<-requests).org, "org with & + /")
	result = runCLI(t, env.home, env.customer, []string{"api", "put", Operations["connectRepository"].Path, "-"}, body, "")
	equal(t, result.code, 0)
	equal(t, <-requests, first)
}
// A database login's password is returned once, so the helper must print it
// rather than redact it like a session token.
func TestCLIDatabaseCredentialPrintsPasswordOnce(t *testing.T) {
	const password = "fixture-db-password"
	requests := make(chan map[string]any, 1)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		equal(t, r.Method+" "+r.URL.Path, "POST "+Operations["createDatabaseCredential"].Path)
		var body map[string]any
		must(t, json.NewDecoder(r.Body).Decode(&body))
		requests <- body
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(202)
		jsonResponse(w, map[string]any{"ok": true,
			"credential": map[string]any{"name": "ci", "username": "acme__app__ci", "database": "acme__app"},
			"password":   password,
			"write":      map[string]any{"id": "write-1", "status": "queued"},
			"run":        map[string]any{"runId": "run-1", "status": "queued"}})
	})
	body := `{"orgId":"acme","serviceName":"shared-db","database":"app","name":"ci"}`
	result := runCLI(t, env.home, env.customer, []string{"request", "createDatabaseCredential", "{}", "-"}, body, "")
	equal(t, result.code, 0)
	equal(t, <-requests, map[string]any{"orgId": "acme", "serviceName": "shared-db", "database": "app", "name": "ci"})
	equal(t, strings.Count(result.stdout, password), 1)
	if strings.Contains(result.stderr, password) {
		t.Fatal("password on stderr")
	}
}
// Deleting a database takes two calls. The first answers 409 with a warning for
// the human and a confirm code, so the helper must print that body even though
// it exits 1; the second call sends the code back as a query parameter.
func TestCLIDeleteDatabasePrintsConfirmation(t *testing.T) {
	const warning = "This deletes database 'app' on shared-db and its logins. It can't be undone."
	const code = "8ce614c3dd07"
	queries := make(chan url.Values, 2)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		equal(t, r.Method+" "+r.URL.Path, "DELETE "+Operations["deleteDatabase"].Path)
		query := r.URL.Query()
		queries <- query
		w.Header().Set("Content-Type", "application/json")
		if query.Get("confirm") != code {
			w.WriteHeader(409)
			jsonResponse(w, map[string]any{"error": "confirmation_required", "confirm": code, "expiresInSeconds": 600,
				"warning": warning, "database": map[string]any{"name": "app", "dbName": "acme__app"},
				"credentials": []any{}, "lastBackupAt": nil})
			return
		}
		w.WriteHeader(202)
		jsonResponse(w, map[string]any{"ok": true,
			"database": map[string]any{"name": "app", "dbName": "acme__app", "ownerRole": "acme__app"},
			"run":      map[string]any{"runId": "run-1", "status": "queued"},
			"write":    map[string]any{"id": "write-1", "status": "queued"}})
	})
	first := runCLI(t, env.home, env.customer, []string{"request", "deleteDatabase",
		`{"orgId":"acme","serviceName":"shared-db","name":"app"}`}, "", "")
	equal(t, first.code, 1)
	equal(t, first.stderr, "JINN request failed (HTTP 409).\n")
	equal(t, (<-queries).Encode(), "name=app&orgId=acme&serviceName=shared-db")
	var confirmation map[string]any
	must(t, json.Unmarshal([]byte(first.stdout), &confirmation))
	equal(t, confirmation["error"], "confirmation_required")
	equal(t, confirmation["warning"], warning)
	equal(t, confirmation["confirm"], code)
	second := runCLI(t, env.home, env.customer, []string{"request", "deleteDatabase",
		`{"orgId":"acme","serviceName":"shared-db","name":"app","confirm":"` + code + `"}`}, "", "")
	equal(t, second.code, 0)
	equal(t, second.stderr, "")
	equal(t, (<-queries).Get("confirm"), code)
	contains(t, second.stdout, `"runId":"run-1"`)
}
func TestCLIPlaintextLogsAnd409(t *testing.T) {
	var ready atomic.Bool
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		equal(t, r.URL.Path, "/api/jobs/v1/job-runs/by-run-id/run fixture/logs")
		if ready.Load() {
			fmt.Fprint(w, "fixture build log\n")
		} else {
			w.WriteHeader(409)
			fmt.Fprint(w, "Not placed yet")
		}
	})
	args := []string{"request", "jobLogs", `{"runId":"run fixture"}`}
	pending := runCLI(t, env.home, env.customer, args, "", "")
	equal(t, pending.code, 1)
	equal(t, pending.stdout, "Not placed yet\n")
	contains(t, pending.stderr, "HTTP 409")
	ready.Store(true)
	placed := runCLI(t, env.home, env.customer, args, "", "")
	equal(t, placed.code, 0)
	equal(t, placed.stdout, "fixture build log\n")
}
func TestCLIRedactsEchoedAndNestedTokens(t *testing.T) {
	tokens := make(chan [2]string, 1)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		secret := <-tokens
		jsonResponse(w, map[string]any{"error": secret[0] + " " + secret[1], "nested": map[string]any{"accessToken": "new-fixture-access", "refresh_token": "new-fixture-refresh"}})
	})
	access, refresh := env.accessToken, env.refreshToken
	tokens <- [2]string{access, refresh}
	result := runCLI(t, env.home, env.customer, []string{"request", "me"}, "", "")
	equal(t, result.code, 1)
	for _, secret := range []string{access, refresh, "new-fixture-access", "new-fixture-refresh"} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("token in output")
		}
	}
	var body map[string]any
	must(t, json.Unmarshal([]byte(result.stdout), &body))
	equal(t, body["nested"], map[string]any{"accessToken": "[REDACTED]", "refresh_token": "[REDACTED]"})
	contains(t, result.stderr, "HTTP 400")
}
func TestCLIRedactsTokensBeforeAndAfterRefresh(t *testing.T) {
	tokens := make(chan [2]string, 1)
	next := testCredentials(time.Now().Add(2 * time.Hour))
	next.RefreshToken = "rotated-cli-refresh"
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == Operations["refresh"].Path {
			jsonResponse(w, next)
			return
		}
		old := <-tokens
		jsonResponse(w, map[string]any{"echo": []string{old[0], old[1], next.AccessToken, next.RefreshToken}, "nested": []any{map[string]string{"ACCESS_TOKEN": "unremembered-secret"}}})
	})
	credentials, err := env.store.Load()
	must(t, err)
	oldAccess, oldRefresh := credentials.AccessToken, credentials.RefreshToken
	tokens <- [2]string{oldAccess, oldRefresh}
	credentials.ExpiresAt = time.Now().Format(time.RFC3339Nano)
	must(t, env.store.Save(credentials))
	result := runCLI(t, env.home, env.customer, []string{"request", "me"}, "", "")
	equal(t, result.code, 0)
	for _, secret := range []string{oldAccess, oldRefresh, next.AccessToken, next.RefreshToken, "unremembered-secret"} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("old or new token in output")
		}
	}
}
func TestCLIRefusesBrowserOnlyOperations(t *testing.T) {
	var requests atomic.Int64
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) { requests.Add(1); jsonResponse(w, map[string]any{}) })
	for _, name := range []string{"authorize", "token", "refresh", "githubConnect"} {
		t.Run(name, func(t *testing.T) {
			argsList := [][]string{{"request", name}, {"api", Operations[name].Method, Operations[name].Path}, {"api", Operations[name].Method, Operations[name].Path + "/?ignored=1"}, {"api", Operations[name].Method, "/api/x/../.." + Operations[name].Path}, {"api", Operations[name].Method, "/api/x/%2e%2E/%2E." + Operations[name].Path + "/."}, {"api", Operations[name].Method, dotted(Operations[name].Path)}}
			for _, args := range argsList {
				result := runCLI(t, env.home, env.customer, args, "", "")
				equal(t, result.code, 1)
				contains(t, result.stderr, "Use the jinn-login skill")
				equal(t, result.stdout, "")
			}
		})
	}
	equal(t, requests.Load(), int64(0))
}
func TestCLIMissingCredentialsGuidance(t *testing.T) {
	home := t.TempDir()
	result := runCLI(t, home, home, []string{"request", "me"}, "", "")
	equal(t, result.code, 1)
	equal(t, result.stdout, "")
	equal(t, result.stderr, "Not signed in. Run the jinn-login skill to sign in again.\n")
}
func TestCLIOnlySafeErrors(t *testing.T) {
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	})
	result := runCLI(t, env.home, env.customer, []string{"request", "me"}, "", "")
	equal(t, result.code, 1)
	equal(t, result.stdout, "")
	equal(t, result.stderr, "JINN request failed; check connectivity and sign in with jinn-login if needed.\n")
	for _, params := range []string{"null", "[]", `{"orgId":1}`, `{"orgId":null}`, "bad json"} {
		result := runCLI(t, env.home, env.customer, []string{"request", "repositories", params}, "", "")
		equal(t, result.code, 1)
		equal(t, result.stderr, "Operation parameters must be a JSON object of strings.\n")
	}
}
func TestCLICopyAndSymlinkInstalls(t *testing.T) {
	root, err := filepath.Abs("../..")
	must(t, err)
	for _, mode := range []string{"copy", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			installed := filepath.Join(home, "agent-skills")
			customer := filepath.Join(home, "customer")
			bin := filepath.Join(home, ".jinn", "bin")
			must(t, os.MkdirAll(installed, 0700))
			must(t, os.Mkdir(customer, 0700))
			must(t, os.MkdirAll(bin, 0700))
			for _, directory := range []string{"jinn-login", "jinn-prepare-app", "jinn-ship", "jinn-diagnose", "references"} {
				source, destination := filepath.Join(root, directory), filepath.Join(installed, directory)
				if mode == "copy" {
					must(t, os.CopyFS(destination, os.DirFS(source)))
				} else {
					must(t, os.Symlink(source, destination))
				}
			}
			executable := filepath.Join(bin, "jinn")
			if mode == "copy" {
				data, err := os.ReadFile(testBinary)
				must(t, err)
				must(t, os.WriteFile(executable, data, 0755))
			} else {
				must(t, os.Symlink(testBinary, executable))
			}
			result := runCLI(t, home, customer, []string{"request", "me"}, "", executable)
			equal(t, result.code, 1)
			equal(t, result.stderr, "Not signed in. Run the jinn-login skill to sign in again.\n")
			for _, skill := range []string{"jinn-login", "jinn-prepare-app", "jinn-ship", "jinn-diagnose"} {
				source := filepath.Join(installed, skill, "SKILL.md")
				data, err := os.ReadFile(source)
				must(t, err)
				for _, reference := range []string{"../references/api.md", "../references/usage.md"} {
					contains(t, string(data), "]("+reference+")")
					file, err := os.Open(filepath.Join(filepath.Dir(source), reference))
					must(t, err)
					_, err = io.Copy(io.Discard, file)
					file.Close()
					must(t, err)
				}
			}
		})
	}
}

func TestCLIRedactsJSONEscapedSessionTokens(t *testing.T) {
	secrets := make(chan [2]string, 1)
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		secret := <-secrets
		// JSON escape sequences must not hide a known token from redaction.
		access := strings.ReplaceAll(secret[0], "f", `\u0066`)
		refresh := strings.ReplaceAll(secret[1], "f", `\u0066`)
		fmt.Fprintf(w, `{"echo":"%s","nested":[{"%s":"%s"}]}`, access, refresh, refresh)
	})
	secrets <- [2]string{env.accessToken, env.refreshToken}
	result := runCLI(t, env.home, env.customer, []string{"request", "me"}, "", "")
	equal(t, result.code, 0)
	for _, secret := range []string{env.accessToken, env.refreshToken} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("JSON-escaped session token leaked")
		}
	}
}

// dotted inserts "./" and "x/../" segments before the last segment of path.
func dotted(path string) string {
	index := strings.LastIndex(path, "/")
	return path[:index] + "/./x/.." + path[index:]
}

func TestCLISendsNormalizedPath(t *testing.T) {
	var got atomic.Value
	env := cliFixture(t, func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.URL.RawPath + "|" + r.URL.Path + "?" + r.URL.RawQuery)
		jsonResponse(w, map[string]any{})
	})
	cases := []struct{ input, want string }{
		{"/api/deploy/v1/me", "|/api/deploy/v1/me?"},
		{"/api/deploy/v1/x/../me?a=1", "|/api/deploy/v1/me?a=1"},
		{"/api/deploy/v1/./a%2Fb/%2e%2e/c", "|/api/deploy/v1/c?"},
		{"/api/deploy/v1/repos/a%2Fb", "/api/deploy/v1/repos/a%2Fb|/api/deploy/v1/repos/a/b?"},
	}
	for _, c := range cases {
		result := runCLI(t, env.home, env.customer, []string{"api", "GET", c.input}, "", "")
		equal(t, result.code, 0)
		equal(t, got.Load().(string), c.want)
	}
	result := runCLI(t, env.home, env.customer, []string{"api", "GET", "/api/../secret"}, "", "")
	equal(t, result.code, 1)
	contains(t, result.stderr, "Expected a JINN /api/ path.")
}
