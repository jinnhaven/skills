package jinn

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Client func(string, map[string]string) (*http.Response, error)

func PublicClient(session *Session) Client {
	return func(name string, params map[string]string) (*http.Response, error) {
		operation, err := Resolve(name, params)
		if err != nil {
			return nil, err
		}
		return session.Request(operation.Method, operation.Path, nil)
	}
}
func readJSON(client Client, name string, params map[string]string, into any) error {
	response, err := client(name, params)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return safeErrorf("JINN request failed (HTTP %d, operation %s).", response.StatusCode, name)
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

type Run struct {
	raw          json.RawMessage
	RunID        string `json:"runId"`
	Status       string `json:"status"`
	ExitCode     *int   `json:"exitCode,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}
type PollOptions struct {
	Attempts int
	Interval time.Duration
	Sleep    func(time.Duration)
	// Progress, when set, receives the latest nonterminal status and the time
	// elapsed since polling started, about every ProgressEvery (default 30s).
	Progress      func(status string, elapsed time.Duration)
	ProgressEvery time.Duration
	Now           func() time.Time
}

// ProgressInterval is how often watch-write and watch-run report progress.
const ProgressInterval = 30 * time.Second

type PollOutcome struct {
	State string         `json:"state"`
	Value map[string]any `json:"value"`
}

func poll(client Client, name, key, id, wrapper string, allowed []string, options PollOptions) (PollOutcome, error) {
	if options.Attempts == 0 {
		options.Attempts = 100
	}
	if options.Attempts < 1 {
		return PollOutcome{}, safeError("Polling attempts must be positive.")
	}
	if options.Interval == 0 {
		options.Interval = 3 * time.Second
	}
	if options.Sleep == nil {
		options.Sleep = time.Sleep
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.ProgressEvery == 0 {
		options.ProgressEvery = ProgressInterval
	}
	started := options.Now()
	reported := started
	for attempt := 0; ; attempt++ {
		var response map[string]map[string]any
		if err := readJSON(client, name, map[string]string{key: id}, &response); err != nil {
			return PollOutcome{}, err
		}
		value := response[wrapper]
		status, _ := value["status"].(string)
		known := false
		for _, candidate := range allowed {
			if status == candidate {
				known = true
			}
		}
		if !known {
			return PollOutcome{}, safeError("JINN returned an unknown status; inspect the response before continuing.")
		}
		if status == "success" || status == "failed" || status == "canceled" {
			return PollOutcome{status, value}, nil
		}
		if attempt+1 >= options.Attempts {
			return PollOutcome{"pending", value}, nil
		}
		if now := options.Now(); options.Progress != nil && now.Sub(reported) >= options.ProgressEvery {
			reported = now
			options.Progress(status, now.Sub(started))
		}
		options.Sleep(options.Interval)
	}
}
func WatchWrite(client Client, id string, options PollOptions) (PollOutcome, error) {
	return poll(client, "configWrite", "id", id, "write", []string{"queued", "running", "success", "failed"}, options)
}

// WatchRunAttempts gives watch-run a 15-minute default budget (300 polls every
// 3 seconds). A healthy deploy includes a fixed 300-second monitoring window
// after routing is verified, so it often takes 5 to 10 minutes; config writes
// keep the shorter 5-minute default.
const WatchRunAttempts = 300

func WatchRun(client Client, id string, options PollOptions) (PollOutcome, error) {
	if options.Attempts == 0 {
		options.Attempts = WatchRunAttempts
	}
	return poll(client, "jobRun", "runId", id, "run", []string{"queued", "dispatching", "dispatched", "running", "success", "failed", "canceled"}, options)
}

func Preparation(client Client, orgID string) (map[string]any, error) {
	var identity map[string]any
	if err := readJSON(client, "me", nil, &identity); err != nil {
		return nil, err
	}
	member := false
	orgs, _ := identity["orgs"].([]any)
	for _, item := range orgs {
		org, _ := item.(map[string]any)
		if org["id"] == orgID {
			member = true
		}
	}
	if !member {
		return nil, safeError("The selected organization is not in the signed-in identity.")
	}
	result := map[string]any{"identity": identity}
	var accounts any
	if err := readJSON(client, "githubAccounts", nil, &accounts); err != nil {
		return nil, err
	}
	result["githubAccounts"] = accounts
	for _, name := range []string{"repositories", "services", "routes"} {
		var value any
		if err := readJSON(client, name, map[string]string{"orgId": orgID}, &value); err != nil {
			return nil, err
		}
		result[name] = value
	}
	return result, nil
}

type Step struct {
	Status string  `json:"status"`
	RunID  string  `json:"runId,omitempty"`
	Error  *string `json:"error,omitempty"`
}
type ReportService struct {
	Name   string `json:"name"`
	Build  Step   `json:"build"`
	Deploy *Step  `json:"deploy,omitempty"`
}
type PushReport struct {
	raw        json.RawMessage
	Commit     string          `json:"commit"`
	RunID      string          `json:"runId"`
	FinishedAt string          `json:"finishedAt"`
	OK         bool            `json:"ok"`
	Services   []ReportService `json:"services"`
}
type ServiceOutcome struct {
	Name  string  `json:"name"`
	State string  `json:"state"`
	Step  string  `json:"step"`
	RunID string  `json:"runId,omitempty"`
	Error *string `json:"error,omitempty"`
}
type Observation struct {
	State          string           `json:"state"`
	ExpectedCommit string           `json:"expectedCommit"`
	Report         *PushReport      `json:"report,omitempty"`
	Runs           []Run            `json:"runs"`
	Services       []ServiceOutcome `json:"services"`
}

func findRun(runs []Run, id string) *Run {
	for i := range runs {
		if runs[i].RunID == id {
			return &runs[i]
		}
	}
	return nil
}
func stepState(step *Step, runs []Run) string {
	if step == nil {
		return "pending"
	}
	run := findRun(runs, step.RunID)
	if step.Status == "failed" || run != nil && (run.Status == "failed" || run.Status == "canceled") {
		return "failed"
	}
	if run != nil && run.Status != "success" {
		return "pending"
	}
	if step.Status == "manual" {
		return "manual-ready"
	}
	if step.Status == "success" || run != nil && run.Status == "success" {
		return "success"
	}
	return "pending"
}
func InspectPush(client Client, orgID, repository, branch, commit string) (Observation, error) {
	var response struct {
		Connected []struct {
			Repository string      `json:"repository"`
			Branch     string      `json:"branch"`
			LastReport *PushReport `json:"lastReport"`
		} `json:"connected"`
	}
	outcome := Observation{State: "awaiting-report", ExpectedCommit: commit, Runs: []Run{}, Services: []ServiceOutcome{}}
	if err := readJSON(client, "repositories", map[string]string{"orgId": orgID}, &response); err != nil {
		return outcome, err
	}
	var report *PushReport
	for _, connection := range response.Connected {
		if connection.Repository == repository && connection.Branch == branch {
			report = connection.LastReport
			break
		}
	}
	if report == nil || report.Commit != commit {
		return outcome, nil
	}
	outcome.Report = report
	ids := []string{report.RunID}
	for _, service := range report.Services {
		ids = append(ids, service.Build.RunID)
		if service.Deploy != nil {
			ids = append(ids, service.Deploy.RunID)
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var response struct {
			Run Run `json:"run"`
		}
		if err := readJSON(client, "jobRun", map[string]string{"runId": id}, &response); err != nil {
			return outcome, err
		}
		outcome.Runs = append(outcome.Runs, response.Run)
	}
	for _, service := range report.Services {
		step, kind := &service.Build, "build"
		state := stepState(step, outcome.Runs)
		if state == "success" {
			step, kind = service.Deploy, "deploy"
			state = stepState(step, outcome.Runs)
		} else if state != "failed" {
			state = "pending"
		}
		result := ServiceOutcome{Name: service.Name, State: state, Step: kind}
		if step != nil {
			result.RunID, result.Error = step.RunID, step.Error
			if run := findRun(outcome.Runs, step.RunID); result.Error == nil && run != nil && run.ErrorMessage != "" {
				message := run.ErrorMessage
				result.Error = &message
			}
		}
		outcome.Services = append(outcome.Services, result)
	}
	outcome.State = "pending"
	failed, complete, manual := false, len(outcome.Services) > 0, false
	for _, service := range outcome.Services {
		failed = failed || service.State == "failed"
		complete = complete && (service.State == "success" || service.State == "manual-ready")
		manual = manual || service.State == "manual-ready"
	}
	pushRun := findRun(outcome.Runs, report.RunID)
	if failed || pushRun != nil && (pushRun.Status == "failed" || pushRun.Status == "canceled") {
		outcome.State = "failed"
	} else if complete {
		if !report.OK {
			outcome.State = "failed"
		} else if pushRun == nil || pushRun.Status == "success" {
			outcome.State = "success"
			if manual {
				outcome.State = "manual-ready"
			}
		}
	}
	return outcome, nil
}

type Log struct {
	RunID   string  `json:"runId"`
	Status  int     `json:"status"`
	Text    *string `json:"text,omitempty"`
	Pending bool    `json:"pending,omitempty"`
	// Failing marks the run of a failing step; such runs come first.
	Failing bool `json:"failing,omitempty"`
	// FilteredLines counts docker push progress lines dropped from Text and
	// OmittedLines the earlier lines cut to keep the last LogTailLines.
	FilteredLines int `json:"filteredLines,omitempty"`
	OmittedLines  int `json:"omittedLines,omitempty"`
}
type Diagnosis struct {
	Observation
	Logs        []Log  `json:"logs"`
	RuntimeLogs string `json:"runtimeLogs"`
}

// DiagnoseOptions selects diagnose-push logs. Full keeps every line of each
// log; RunID fetches only that run's log.
type DiagnoseOptions struct {
	Full  bool
	RunID string
}

// LogTailLines is how many trailing lines of each log diagnose-push keeps by
// default.
const LogTailLines = 80

// dockerPushProgress matches the per-layer status lines of docker push, which
// fill healthy build logs with hundreds of lines.
var dockerPushProgress = regexp.MustCompile(`(?:^|\s)[0-9a-f]{12,64}: (?:Waiting|Preparing|Pushed|Layer already exists)\s*$`)

// shortenLog drops docker push progress lines and keeps the last LogTailLines.
func shortenLog(text string) (string, int, int) {
	trailing := strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	kept := lines[:0:0]
	for _, line := range lines {
		if !dockerPushProgress.MatchString(strings.TrimRight(line, "\r")) {
			kept = append(kept, line)
		}
	}
	filtered := len(lines) - len(kept)
	omitted := max(len(kept)-LogTailLines, 0)
	kept = kept[omitted:]
	result := strings.Join(kept, "\n")
	if trailing && len(kept) > 0 {
		result += "\n"
	}
	return result, filtered, omitted
}

// failingRuns returns the run IDs of failing steps: failed services' steps,
// then a failed or canceled push run.
func failingRuns(observation Observation) map[string]bool {
	failing := map[string]bool{}
	for _, service := range observation.Services {
		if service.State == "failed" && service.RunID != "" {
			failing[service.RunID] = true
		}
	}
	for _, run := range observation.Runs {
		if run.Status == "failed" || run.Status == "canceled" {
			failing[run.RunID] = true
		}
	}
	return failing
}

func DiagnosePush(client Client, orgID, repository, branch, commit string, options DiagnoseOptions) (Diagnosis, error) {
	observation, err := InspectPush(client, orgID, repository, branch, commit)
	result := Diagnosis{Observation: observation, Logs: []Log{}, RuntimeLogs: "Runtime app logs are dashboard-only."}
	if err != nil {
		return result, err
	}
	failing := failingRuns(observation)
	ids := []string{}
	if options.RunID != "" {
		ids = append(ids, options.RunID)
	} else {
		// The failing step's run first, then the rest in report order.
		for _, first := range []bool{true, false} {
			for _, run := range observation.Runs {
				if failing[run.RunID] == first {
					ids = append(ids, run.RunID)
				}
			}
		}
	}
	for _, id := range ids {
		response, err := client("jobLogs", map[string]string{"runId": id})
		if err != nil {
			return result, err
		}
		log := Log{RunID: id, Status: response.StatusCode, Failing: failing[id]}
		if response.StatusCode == 409 {
			log.Pending = true
		} else if response.StatusCode >= 200 && response.StatusCode < 300 {
			data, err := io.ReadAll(response.Body)
			if err != nil {
				response.Body.Close()
				return result, err
			}
			text := string(data)
			if !options.Full {
				text, log.FilteredLines, log.OmittedLines = shortenLog(text)
			}
			log.Text = &text
		}
		response.Body.Close()
		result.Logs = append(result.Logs, log)
	}
	return result, nil
}

// Preserve complete API records in output, including fields the workflow does
// not inspect. The original helper returned these objects without projecting
// them onto the subset of fields used for decisions.
func (r *Run) UnmarshalJSON(data []byte) error {
	type fields Run
	var value fields
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*r = Run(value)
	r.raw = append(json.RawMessage(nil), data...)
	return nil
}
func (r Run) MarshalJSON() ([]byte, error) {
	if r.raw != nil {
		return r.raw, nil
	}
	type fields Run
	return json.Marshal(fields(r))
}
func (r *PushReport) UnmarshalJSON(data []byte) error {
	type fields PushReport
	var value fields
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*r = PushReport(value)
	r.raw = append(json.RawMessage(nil), data...)
	return nil
}
func (r PushReport) MarshalJSON() ([]byte, error) {
	if r.raw != nil {
		return r.raw, nil
	}
	type fields PushReport
	return json.Marshal(fields(r))
}
