package jinn

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// numbered returns lines "<prefix> 1" to "<prefix> n", newline-terminated.
func numbered(prefix string, n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s %d\n", prefix, i)
	}
	return b.String()
}

// A healthy build log full of docker push progress, and a failing deploy log
// longer than the default tail.
var (
	buildLog = numbered("build step", 100) + strings.Repeat(
		"3f4e5d6c7b8a: Preparing\n"+
			"#12 3f4e5d6c7b8a: Waiting\n"+
			"2026-11-30T00:00:00Z 9a8b7c6d5e4f: Layer already exists\n"+
			"9a8b7c6d5e4f: Pushed\r\n", 75) + "build done\n"
	deployLog = numbered("deploy step", 90) + "error: capacity_exhausted\n"
)

func diagnosisFixture(t *testing.T) *fixture {
	report := fixtureReport()
	report.OK = false
	report.Services[0].Deploy = &Step{Status: "failed", RunID: "deploy-run", Error: stringPointer("capacity_exhausted")}
	return fixtureAPI(t, map[string]fixtureHandler{
		"repositories": fixtureValue(fixtureRepositories(&report)),
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			if r.Parameters["runId"] == "deploy-run" {
				jsonResponse(w, map[string]any{"run": Run{RunID: "deploy-run", Status: "failed", ExitCode: new(1)}})
			} else {
				successfulJob(w, r)
			}
		},
		"jobLogs": func(w http.ResponseWriter, r fixtureRequest) {
			switch r.Parameters["runId"] {
			case "build-run":
				fmt.Fprint(w, buildLog)
			case "deploy-run":
				fmt.Fprint(w, deployLog)
			default:
				fmt.Fprint(w, "push log\n")
			}
		},
	}, true)
}

func diagnoseCLI(t *testing.T, f *fixture, extra ...string) (cliResult, Diagnosis) {
	t.Helper()
	args := append([]string{"diagnose-push", fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit}, extra...)
	result := runInProcess(t, f.session, args...)
	var diagnosis Diagnosis
	must(t, json.Unmarshal([]byte(result.stdout), &diagnosis))
	return result, diagnosis
}

func TestDiagnoseDefaultOutputIsShort(t *testing.T) {
	f := diagnosisFixture(t)
	result, diagnosis := diagnoseCLI(t, f)
	equal(t, result.code, 1)
	ids := []string{}
	for _, log := range diagnosis.Logs {
		ids = append(ids, log.RunID)
	}
	equal(t, ids, []string{"deploy-run", "push-run", "build-run"})
	deploy, push, build := diagnosis.Logs[0], diagnosis.Logs[1], diagnosis.Logs[2]
	equal(t, deploy.Failing, true)
	equal(t, push.Failing, false)
	// The failing deploy's last 80 lines, ending with its error.
	equal(t, *deploy.Text, numbered("deploy step", 90)[len(numbered("deploy step", 11)):]+"error: capacity_exhausted\n")
	equal(t, deploy.OmittedLines, 11)
	equal(t, deploy.FilteredLines, 0)
	equal(t, *push.Text, "push log\n")
	equal(t, push.OmittedLines, 0)
	// docker push progress is dropped before tailing.
	equal(t, build.FilteredLines, 300)
	equal(t, build.OmittedLines, 21)
	equal(t, *build.Text, numbered("build step", 100)[len(numbered("build step", 21)):]+"build done\n")
	for _, word := range []string{"Waiting", "Preparing", "Pushed", "Layer already exists"} {
		if strings.Contains(result.stdout, word) {
			t.Fatalf("docker push progress %q in default output", word)
		}
	}
	assertReadsOnly(t, f)
}

func TestDiagnoseFullAndRun(t *testing.T) {
	f := diagnosisFixture(t)
	_, diagnosis := diagnoseCLI(t, f, "--full")
	equal(t, len(diagnosis.Logs), 3)
	equal(t, *diagnosis.Logs[0].Text, deployLog)
	equal(t, *diagnosis.Logs[2].Text, buildLog)
	equal(t, diagnosis.Logs[2].FilteredLines, 0)
	equal(t, diagnosis.Logs[2].OmittedLines, 0)

	for _, extra := range [][]string{{"--run", "build-run"}, {"--run", "build-run", "--full"}} {
		f := diagnosisFixture(t)
		_, diagnosis := diagnoseCLI(t, f, extra...)
		equal(t, len(diagnosis.Logs), 1)
		equal(t, diagnosis.Logs[0].RunID, "build-run")
		logRequests := []string{}
		for _, r := range f.requests {
			if r.Name == "jobLogs" {
				logRequests = append(logRequests, r.Parameters["runId"])
			}
		}
		equal(t, logRequests, []string{"build-run"})
		if len(extra) == 3 {
			equal(t, *diagnosis.Logs[0].Text, buildLog)
		} else {
			equal(t, diagnosis.Logs[0].FilteredLines, 300)
		}
	}
	// The observation is still reported with --run.
	equal(t, diagnosis.State, "failed")

	for _, args := range [][]string{{"--run"}, {"--run", ""}, {"--full", "--full"}, {"--verbose"}, {"extra"}} {
		f := diagnosisFixture(t)
		result := runInProcess(t, f.session, append([]string{"diagnose-push", fixtureOrg, fixtureRepo, fixtureBranch, fixtureCommit}, args...)...)
		equal(t, result.code, 1)
		contains(t, result.stderr, "usage:")
		equal(t, len(f.requests), 0)
	}
}

func TestShortenLogKeepsShortLogs(t *testing.T) {
	for _, text := range []string{"", "one line", "a\nb\n"} {
		got, filtered, omitted := shortenLog(text)
		equal(t, got, text)
		equal(t, filtered, 0)
		equal(t, omitted, 0)
	}
}

func TestWatchRunPrintsProgressToStderr(t *testing.T) {
	polls := 0
	f := fixtureAPI(t, map[string]fixtureHandler{
		"jobRun": func(w http.ResponseWriter, r fixtureRequest) {
			polls++
			status := "running"
			if polls > 25 {
				status = "success"
			}
			jsonResponse(w, map[string]any{"run": map[string]any{"runId": "deploy-run", "status": status}})
		},
		"jobLogs": func(w http.ResponseWriter, r fixtureRequest) {
			if polls < 15 {
				w.WriteHeader(409)
				return
			}
			fmt.Fprint(w, "routing verified\nentering 300s monitoring window\n")
		},
	}, true)
	clock := &fakeClock{now: time.Now()}
	f.session.Now, f.session.Sleep = clock.Now, clock.Sleep
	result := runInProcess(t, f.session, "watch-run", "deploy-run")
	equal(t, result.code, 0)
	// Polls every 3s; progress about every 30s, with the monitoring window
	// once the run log mentions it.
	equal(t, result.stderr, "watch-run deploy-run: running, 30s elapsed\n"+
		"watch-run deploy-run: running, 1m0s elapsed, monitoring window\n")
	expected, err := json.Marshal(PollOutcome{"success", map[string]any{"runId": "deploy-run", "status": "success"}})
	must(t, err)
	equal(t, result.stdout, string(expected)+"\n")
}

func TestWatchWritePrintsProgressWithoutLogs(t *testing.T) {
	polls := 0
	f := fixtureAPI(t, map[string]fixtureHandler{
		"configWrite": func(w http.ResponseWriter, r fixtureRequest) {
			polls++
			status := "queued"
			if polls > 12 {
				status = "success"
			}
			jsonResponse(w, map[string]any{"write": map[string]any{"id": "write", "status": status}})
		},
	}, true)
	clock := &fakeClock{now: time.Now()}
	f.session.Now, f.session.Sleep = clock.Now, clock.Sleep
	result := runInProcess(t, f.session, "watch-write", "write")
	equal(t, result.code, 0)
	equal(t, result.stderr, "watch-write write: queued, 30s elapsed\n")
	equal(t, result.stdout, `{"state":"success","value":{"id":"write","status":"success"}}`+"\n")
	equal(t, requestNames(f), []string{"configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite", "configWrite"})
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"version"}} {
		result := runCLI(t, t.TempDir(), t.TempDir(), args, "", "")
		equal(t, result, cliResult{"dev\n", "", 0})
	}
	result := runCLI(t, t.TempDir(), t.TempDir(), []string{"version", "extra"}, "", "")
	equal(t, result.code, 1)

	// The release build injects the version as .goreleaser.yaml does.
	binary := filepath.Join(t.TempDir(), "jinn")
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-X github.com/jinnhaven/skills/internal/jinn.Version=1.2.3", "-o", binary, "../../cmd/jinn")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, args := range [][]string{{"--version"}, {"version"}} {
		result := runCLI(t, t.TempDir(), t.TempDir(), args, "", binary)
		equal(t, result, cliResult{"1.2.3\n", "", 0})
	}
}
