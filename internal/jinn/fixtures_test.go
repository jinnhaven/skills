package jinn

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const fixtureOrg = "org-fixture"
const fixtureRepo = "customer/app"
const fixtureBranch = "main"

var fixtureCommit = strings.Repeat("a", 40)
var fixtureIdentity = map[string]any{"userId": "user-fixture", "email": "fixture@example.invalid", "orgs": []any{map[string]any{"id": fixtureOrg, "role": "admin"}}}

func fixtureReport() PushReport {
	return PushReport{Commit: fixtureCommit, RunID: "push-run", FinishedAt: "2026-11-28T00:00:00Z", OK: true, Services: []ReportService{{Name: "web", Build: Step{Status: "success", RunID: "build-run"}, Deploy: &Step{Status: "success", RunID: "deploy-run"}}}}
}
func fixtureRepositories(report *PushReport) any {
	var value any
	if report != nil {
		value = report
	}
	return map[string]any{"connected": []any{map[string]any{"repository": fixtureRepo, "orgId": fixtureOrg, "branch": fixtureBranch, "lastReport": value}}, "available": []any{}}
}

type fixtureRequest struct {
	Name, Method string
	Parameters   map[string]string
	Body         any
}
type fixtureHandler func(http.ResponseWriter, fixtureRequest)
type fixture struct {
	session  *Session
	client   Client
	requests []fixtureRequest
	server   *httptest.Server
}

func fixtureAPI(t *testing.T, handlers map[string]fixtureHandler, signedIn bool) *fixture {
	t.Helper()
	f := &fixture{requests: []fixtureRequest{}}
	c := testCredentials(time.Now().Add(time.Hour))
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, definition := range Operations {
			if r.Method != definition.Method {
				continue
			}
			pattern := parameterPattern.ReplaceAllString(definition.Path, `([^/]+)`)
			match := regexp.MustCompile("^" + pattern + "$").FindStringSubmatch(r.URL.EscapedPath())
			if match == nil {
				continue
			}
			params := map[string]string{}
			for key, values := range r.URL.Query() {
				params[key] = values[0]
			}
			for i, key := range parameterPattern.FindAllStringSubmatch(definition.Path, -1) {
				value, err := url.PathUnescape(match[i+1])
				must(t, err)
				params[key[1]] = value
			}
			var body any
			if r.Body != nil && r.ContentLength != 0 {
				must(t, json.NewDecoder(r.Body).Decode(&body))
			}
			request := fixtureRequest{Name: name, Method: r.Method, Parameters: params, Body: body}
			f.requests = append(f.requests, request)
			equal(t, r.Header.Get("Authorization"), "Bearer "+c.AccessToken)
			handler, ok := handlers[name]
			if !ok {
				t.Errorf("unexpected operation %s", name)
				http.Error(w, "unexpected fixture operation", 500)
				return
			}
			handler(w, request)
			return
		}
		t.Errorf("unmatched request %s %s", r.Method, r.URL.String())
		http.Error(w, "unmatched operation", 500)
	}))
	t.Cleanup(f.server.Close)
	store := testStore(t)
	c.BaseURL = f.server.URL
	if signedIn {
		must(t, store.Save(c))
	}
	f.session = NewSession(store)
	f.client = PublicClient(f.session)
	return f
}
func (f *fixture) call(t *testing.T, name string, body any, params map[string]string) *http.Response {
	t.Helper()
	operation, err := Resolve(name, params)
	must(t, err)
	var text *string
	if body != nil {
		data, err := json.Marshal(body)
		must(t, err)
		value := string(data)
		text = &value
	}
	response, err := f.session.Request(operation.Method, operation.Path, text)
	return closeResponse(t, response, err)
}
func fixtureValue(value any) fixtureHandler {
	return func(w http.ResponseWriter, _ fixtureRequest) { jsonResponse(w, value) }
}
func successfulJob(w http.ResponseWriter, r fixtureRequest) {
	jsonResponse(w, map[string]any{"run": Run{RunID: r.Parameters["runId"], Status: "success", ExitCode: new(0)}})
}
func requestNames(f *fixture) []string {
	names := []string{}
	for _, request := range f.requests {
		names = append(names, request.Name)
	}
	return names
}
func stringPointer(value string) *string { return &value }

var noSleep = PollOptions{Sleep: func(time.Duration) {}}

func bodyMap(values ...string) map[string]any {
	result := map[string]any{}
	for i := 0; i < len(values); i += 2 {
		result[values[i]] = values[i+1]
	}
	return result
}
func assertReadsOnly(t *testing.T, f *fixture) {
	t.Helper()
	for _, r := range f.requests {
		if r.Method != "GET" {
			t.Fatalf("workflow mutated via %s %s", r.Method, r.Name)
		}
	}
}
func decodeResponse(t *testing.T, r *http.Response) map[string]any {
	t.Helper()
	var body map[string]any
	must(t, json.NewDecoder(r.Body).Decode(&body))
	return body
}
