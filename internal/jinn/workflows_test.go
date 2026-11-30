package jinn

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIdentityFixture(t *testing.T) {
	f := fixtureAPI(t, map[string]fixtureHandler{"me": fixtureValue(fixtureIdentity)}, true)
	response := f.call(t, "me", nil, nil)
	equal(t, decodeResponse(t, response), fixtureIdentity)
	equal(t, requestNames(f), []string{"me"})
}
func TestPreparationConnectionAndConfigWrites(t *testing.T) {
	connected := false
	writes := map[string]int{}
	accounts := map[string]any{"login": "fixture-user", "installations": []any{}}
	f := fixtureAPI(t, map[string]fixtureHandler{
		"me":             fixtureValue(fixtureIdentity),
		"githubAccounts": fixtureValue(accounts),
		"repositories": func(w http.ResponseWriter, r fixtureRequest) {
			if connected {
				jsonResponse(w, fixtureRepositories(nil))
			} else {
				jsonResponse(w, map[string]any{"connected": []any{}, "available": []string{fixtureRepo}})
			}
		},
		"services": fixtureValue(map[string]any{"services": []any{}}),
		"routes":   fixtureValue(map[string]any{"routes": []any{}}),
		"connectRepository": func(w http.ResponseWriter, r fixtureRequest) {
			equal(t, r.Method, "PUT")
			equal(t, r.Body, bodyMap("orgId", fixtureOrg, "repository", fixtureRepo, "branch", fixtureBranch))
			connected = true
			jsonResponse(w, r.Body)
		},
		"createService": func(w http.ResponseWriter, r fixtureRequest) {
			equal(t, r.Body, bodyMap("orgId", fixtureOrg, "name", "web", "repository", "https://github.com/"+fixtureRepo, "repoBranch", fixtureBranch))
			jsonResponse(w, map[string]any{"ok": true, "write": map[string]string{"id": "service-write", "status": "queued"}})
		},
		"createRoute": func(w http.ResponseWriter, r fixtureRequest) {
			equal(t, r.Body, bodyMap("orgId", fixtureOrg, "hostname", "fixture-preview.jinn.sh", "serviceName", "web"))
			equal(t, writes["service-write"], 3)
			jsonResponse(w, map[string]any{"ok": true, "write": map[string]string{"id": "route-write", "status": "queued"}})
		},
		"configWrite": func(w http.ResponseWriter, r fixtureRequest) {
			id := r.Parameters["writeId"]
			writes[id]++
			index := min(writes[id]-1, 2)
			jsonResponse(w, map[string]any{"write": map[string]string{"id": id, "status": []string{"queued", "running", "success"}[index]}})
		},
	}, true)
	inventory, err := Preparation(f.client, fixtureOrg)
	must(t, err)
	equal(t, inventory["identity"], fixtureIdentity)
	equal(t, inventory["githubAccounts"], accounts)
	equal(t, inventory["services"], map[string]any{"services": []any{}})
	for _, r := range f.requests {
		if r.Name != "me" && r.Name != "githubAccounts" {
			equal(t, r.Parameters["orgId"], fixtureOrg)
		}
	}
	f.call(t, "connectRepository", bodyMap("orgId", fixtureOrg, "repository", fixtureRepo, "branch", fixtureBranch), nil)
	response := f.call(t, "repositories", nil, map[string]string{"orgId": fixtureOrg})
	equal(t, decodeResponse(t, response), fixtureRepositories(nil))
	for _, tt := range []struct {
		name string
		body map[string]any
	}{
		{"createService", bodyMap("orgId", fixtureOrg, "name", "web", "repository", "https://github.com/"+fixtureRepo, "repoBranch", fixtureBranch)},
		{"createRoute", bodyMap("orgId", fixtureOrg, "hostname", "fixture-preview.jinn.sh", "serviceName", "web")},
	} {
		result := decodeResponse(t, f.call(t, tt.name, tt.body, nil))
		id := result["write"].(map[string]any)["id"].(string)
		outcome, err := WatchWrite(f.client, id, noSleep)
		must(t, err)
		equal(t, outcome.State, "success")
	}
}
func TestPreparationRejectsOtherOrganization(t *testing.T) {
	f := fixtureAPI(t, map[string]fixtureHandler{"me": fixtureValue(fixtureIdentity)}, true)
	_, err := Preparation(f.client, "another-org")
	if err == nil {
		t.Fatal("accepted nonmember org")
	}
	contains(t, err.Error(), "selected organization")
	equal(t, requestNames(f), []string{"me"})
}
func TestWatchWriteFailureAndBudget(t *testing.T) {
	for _, scenario := range []string{"failed", "pending"} {
		t.Run(scenario, func(t *testing.T) {
			f := fixtureAPI(t, map[string]fixtureHandler{"configWrite": func(w http.ResponseWriter, r fixtureRequest) {
				status := "running"
				if scenario == "failed" {
					status = "failed"
				}
				jsonResponse(w, map[string]any{"write": map[string]string{"id": r.Parameters["writeId"], "status": status, "errorMessage": "invalid container configuration"}})
			}}, true)
			delays := []time.Duration{}
			outcome, err := WatchWrite(f.client, "write", PollOptions{Attempts: 3, Interval: 12 * time.Millisecond, Sleep: func(delay time.Duration) { delays = append(delays, delay) }})
			must(t, err)
			equal(t, outcome.State, scenario)
			if scenario == "failed" {
				equal(t, outcome.Value["errorMessage"], "invalid container configuration")
				equal(t, len(f.requests), 1)
				equal(t, len(delays), 0)
			} else {
				equal(t, len(f.requests), 3)
				equal(t, delays, []time.Duration{12 * time.Millisecond, 12 * time.Millisecond})
			}
		})
	}
}

// Defaults: watch-run outlasts a healthy deploy's monitoring window (at least
// 15 minutes); watch-write keeps 5 minutes.
func TestDefaultPollingBudgets(t *testing.T) {
	for _, tt := range []struct {
		name   string
		watch  func(Client, string, PollOptions) (PollOutcome, error)
		budget time.Duration
	}{
		{"jobRun", WatchRun, 15 * time.Minute},
		{"configWrite", WatchWrite, 5 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := fixtureAPI(t, map[string]fixtureHandler{tt.name: func(w http.ResponseWriter, r fixtureRequest) {
				jsonResponse(w, map[string]any{"run": map[string]string{"status": "running"}, "write": map[string]string{"status": "running"}})
			}}, true)
			var waited time.Duration
			outcome, err := tt.watch(f.client, "id", PollOptions{Sleep: func(delay time.Duration) { waited += delay }})
			must(t, err)
			equal(t, outcome.State, "pending")
			// The last observation comes after the full budget has been waited.
			equal(t, waited+3*time.Second, tt.budget)
		})
	}
}
func TestNormalShippingReadsExactReportRuns(t *testing.T) {
	report := fixtureReport()
	f := fixtureAPI(t, map[string]fixtureHandler{"repositories": fixtureValue(fixtureRepositories(&report)), "jobRun": successfulJob}, true)
	outcome, err := InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
	must(t, err)
	equal(t, outcome.State, "success")
	ids := []string{}
	for _, run := range outcome.Runs {
		ids = append(ids, run.RunID)
	}
	equal(t, ids, []string{"push-run", "build-run", "deploy-run"})
	assertReadsOnly(t, f)
}
func TestFailedBuildCannotBecomeManualReady(t *testing.T) {
	report := fixtureReport()
	report.OK = false
	report.Services = []ReportService{{Name: "web", Build: Step{Status: "failed", RunID: "build-run", Error: stringPointer("Dockerfile build failed")}, Deploy: &Step{Status: "manual"}}}
	f := fixtureAPI(t, map[string]fixtureHandler{
		"repositories": fixtureValue(fixtureRepositories(&report)),
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			jsonResponse(w, map[string]any{"run": Run{RunID: r.Parameters["runId"], Status: "failed", ErrorMessage: "exit 1", ExitCode: new(1)}})
		},
	}, true)
	outcome, err := InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
	must(t, err)
	equal(t, outcome.State, "failed")
	equal(t, outcome.Services, []ServiceOutcome{{Name: "web", State: "failed", Step: "build", RunID: "build-run", Error: stringPointer("Dockerfile build failed")}})
	assertReadsOnly(t, f)
}
func TestManualShippingExplicitDeployAndWatch(t *testing.T) {
	report := fixtureReport()
	report.Services[0].Deploy = &Step{Status: "manual"}
	polls := 0
	f := fixtureAPI(t, map[string]fixtureHandler{
		"repositories": fixtureValue(fixtureRepositories(&report)),
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			if r.Parameters["runId"] != "manual-run" {
				successfulJob(w, r)
				return
			}
			polls++
			status := "running"
			if polls > 1 {
				status = "success"
			}
			jsonResponse(w, map[string]any{"run": Run{RunID: "manual-run", Status: status}})
		},
		"deploy": func(w http.ResponseWriter, r fixtureRequest) {
			equal(t, r.Body, bodyMap("orgId", fixtureOrg, "serviceName", "web", "commitHash", fixtureCommit))
			w.WriteHeader(201)
			jsonResponse(w, map[string]any{"run": Run{RunID: "manual-run", Status: "queued"}})
		},
	}, true)
	outcome, err := InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
	must(t, err)
	equal(t, outcome.State, "manual-ready")
	assertReadsOnly(t, f)
	response := f.call(t, "deploy", bodyMap("orgId", fixtureOrg, "serviceName", "web", "commitHash", fixtureCommit), nil)
	equal(t, response.StatusCode, 201)
	body := decodeResponse(t, response)
	watched, err := WatchRun(f.client, body["run"].(map[string]any)["runId"].(string), noSleep)
	must(t, err)
	equal(t, watched.State, "success")
	equal(t, polls, 2)
}
func TestStaleWrongBranchAndMissingReports(t *testing.T) {
	for _, scenario := range []string{"stale commit", "wrong branch", "no report"} {
		t.Run(scenario, func(t *testing.T) {
			report := fixtureReport()
			if scenario == "stale commit" {
				report.Commit = strings.Repeat("b", 40)
			}
			var pointer *PushReport = &report
			if scenario == "no report" {
				pointer = nil
			}
			response := fixtureRepositories(pointer)
			if scenario == "wrong branch" {
				response.(map[string]any)["connected"].([]any)[0].(map[string]any)["branch"] = "other"
			}
			f := fixtureAPI(t, map[string]fixtureHandler{"repositories": fixtureValue(response)}, true)
			outcome, err := DiagnosePush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit, DiagnoseOptions{})
			must(t, err)
			equal(t, outcome.State, "awaiting-report")
			equal(t, outcome.ExpectedCommit, fixtureCommit)
			equal(t, len(outcome.Runs), 0)
			equal(t, len(outcome.Logs), 0)
			equal(t, requestNames(f), []string{"repositories"})
		})
	}
}
func TestStartedDeployJobStatuses(t *testing.T) {
	for _, tt := range []struct{ status, state string }{{"running", "pending"}, {"success", "success"}, {"failed", "failed"}, {"canceled", "failed"}} {
		t.Run(tt.status, func(t *testing.T) {
			report := fixtureReport()
			report.Services[0].Deploy = &Step{Status: "started", RunID: "deploy-run"}
			f := fixtureAPI(t, map[string]fixtureHandler{
				"repositories": fixtureValue(fixtureRepositories(&report)),
				"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
					if r.Parameters["runId"] == "deploy-run" {
						jsonResponse(w, map[string]any{"run": Run{RunID: "deploy-run", Status: tt.status}})
					} else {
						successfulJob(w, r)
					}
				},
			}, true)
			outcome, err := InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
			must(t, err)
			equal(t, outcome.State, tt.state)
		})
	}
}
func TestDiagnosisCollectsLogsAndPlacement409(t *testing.T) {
	report := fixtureReport()
	report.OK = false
	report.Services[0].Deploy = &Step{Status: "failed", RunID: "deploy-run", Error: stringPointer("container did not become healthy")}
	f := fixtureAPI(t, map[string]fixtureHandler{
		"repositories": fixtureValue(fixtureRepositories(&report)),
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			if r.Parameters["runId"] == "deploy-run" {
				jsonResponse(w, map[string]any{"run": Run{RunID: "deploy-run", Status: "failed", ExitCode: new(1)}})
			} else {
				successfulJob(w, r)
			}
		},
		"jobLogs": func(w http.ResponseWriter, r fixtureRequest) {
			if r.Parameters["runId"] == "push-run" {
				w.WriteHeader(409)
				fmt.Fprint(w, "Not placed")
			} else {
				fmt.Fprint(w, "fixture log for "+r.Parameters["runId"])
			}
		},
	}, true)
	outcome, err := DiagnosePush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit, DiagnoseOptions{})
	must(t, err)
	equal(t, outcome.State, "failed")
	equal(t, outcome.Services, []ServiceOutcome{{Name: "web", State: "failed", Step: "deploy", RunID: "deploy-run", Error: stringPointer("container did not become healthy")}})
	// The failing deploy's log comes first, then the rest in report order.
	equal(t, outcome.Logs, []Log{{RunID: "deploy-run", Status: 200, Failing: true, Text: stringPointer("fixture log for deploy-run")}, {RunID: "push-run", Status: 409, Pending: true}, {RunID: "build-run", Status: 200, Text: stringPointer("fixture log for build-run")}})
	equal(t, outcome.RuntimeLogs, "Runtime app logs are dashboard-only.")
	assertReadsOnly(t, f)
}
func TestFlowsStopOnMissingCredentials(t *testing.T) {
	for _, flow := range []string{"login", "prepare", "ship", "diagnose"} {
		t.Run(flow, func(t *testing.T) {
			f := fixtureAPI(t, nil, false)
			var err error
			switch flow {
			case "login":
				_, err = f.client("me", nil)
			case "prepare":
				_, err = Preparation(f.client, fixtureOrg)
			case "ship":
				_, err = InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
			case "diagnose":
				_, err = DiagnosePush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit, DiagnoseOptions{})
			}
			if err == nil {
				t.Fatal("flow succeeded without credentials")
			}
			contains(t, err.Error(), "Not signed in. Run the jinn-login skill")
			equal(t, len(f.requests), 0)
		})
	}
}
func TestPollingStatuses(t *testing.T) {
	for _, status := range []string{"queued", "dispatching", "dispatched", "running", "success", "failed", "canceled", "unknown"} {
		t.Run(status, func(t *testing.T) {
			f := fixtureAPI(t, map[string]fixtureHandler{"jobRun": fixtureValue(map[string]any{"run": Run{RunID: "run", Status: status}})}, true)
			outcome, err := WatchRun(f.client, "run", PollOptions{Attempts: 1})
			if status == "unknown" {
				if err == nil {
					t.Fatal("accepted unknown status")
				}
				contains(t, err.Error(), "unknown status")
				return
			}
			must(t, err)
			expected := status
			if status != "success" && status != "failed" && status != "canceled" {
				expected = "pending"
			}
			equal(t, outcome.State, expected)
			equal(t, len(f.requests), 1)
		})
	}
}

func TestWorkflowOutputPreservesAPIRecords(t *testing.T) {
	// The helper must print the original report and runs, including fields that
	// do not participate in its decisions.
	original := fixtureReport()
	data, err := json.Marshal(original)
	must(t, err)
	var report map[string]any
	must(t, json.Unmarshal(data, &report))
	report["extraReportField"] = "report fixture"
	report["services"].([]any)[0].(map[string]any)["extraServiceField"] = "service fixture"
	response := map[string]any{"connected": []any{map[string]any{"repository": fixtureRepo, "branch": fixtureBranch, "lastReport": report}}}
	f := fixtureAPI(t, map[string]fixtureHandler{
		"repositories": fixtureValue(response),
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			jsonResponse(w, map[string]any{"run": map[string]any{"runId": r.Parameters["runId"], "status": "success", "extraRunField": "run fixture", "errorMessage": nil}})
		},
	}, true)
	observation, err := InspectPush(f.client, fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit)
	must(t, err)
	data, err = json.Marshal(observation)
	must(t, err)
	var output map[string]any
	must(t, json.Unmarshal(data, &output))
	equal(t, output["report"], report)
	for _, item := range output["runs"].([]any) {
		run := item.(map[string]any)
		equal(t, run["extraRunField"], "run fixture")
		value, ok := run["errorMessage"]
		if !ok || value != nil {
			t.Fatal("lost null API field")
		}
	}
}
