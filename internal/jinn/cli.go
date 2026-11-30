package jinn

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

const usage = `usage:
  jinn login [--device] [origin]
  jinn logout
  jinn request <operation> [parameters-json] [body-json | -]
  jinn api <METHOD> </api/path> [body-json | -]
  jinn watch-write <id>
  jinn watch-run <runId>
  jinn inspect-preparation <orgId>
  jinn inspect-push <orgId> <repository> <branch> <commit>
  jinn diagnose-push <orgId> <repository> <branch> <commit> [--full] [--run <runId>]
  jinn version | --version`

// Version is the release version, set at build time with
// -ldflags "-X github.com/jinnhaven/skills/internal/jinn.Version=...".
var Version = "dev"

// Execute is the command entry point. Only deliberately safe errors may reach
// stderr; HTTP errors, filesystem paths and token endpoint bodies stay private.
func Execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	store, err := DefaultStore()
	if err != nil {
		fmt.Fprintln(stderr, "JINN request failed; check connectivity and sign in with jinn-login if needed.")
		return 1
	}
	return run(NewSession(store), args, stdin, stdout, stderr)
}

// run executes a command and reports its error as a safe, redacted message.
func run(session *Session, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	store := session.Store
	code, err := execute(session, args, stdin, stdout, stderr)
	if err != nil {
		message := "JINN request failed; check connectivity and sign in with jinn-login if needed."
		var known safeError
		var unreachable unreachableError
		if errors.As(err, &unreachable) {
			message = unreachable.Error()
		} else if errors.As(err, &known) {
			message = string(known)
		}
		if c, loadErr := store.Load(); loadErr == nil {
			session.remember(c)
		}
		fmt.Fprintln(stderr, session.Redact(message))
		return 1
	}
	return code
}
func printText(session *Session, text string, stdout io.Writer) error {
	if c, err := session.Store.Load(); err == nil {
		session.remember(c)
	}
	safe := redactOutput(text, session.Redact)
	if !strings.HasSuffix(safe, "\n") {
		safe += "\n"
	}
	_, err := io.WriteString(stdout, safe)
	return err
}
func printResponse(session *Session, responseBody io.ReadCloser, status int, stdout io.Writer) error {
	defer responseBody.Close()
	data, err := io.ReadAll(responseBody)
	if err != nil {
		return err
	}
	if err := printText(session, string(data), stdout); err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return safeErrorf("JINN request failed (HTTP %d).", status)
	}
	return nil
}
func printJSON(session *Session, value any, stdout io.Writer) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return printText(session, string(data), stdout)
}
func execute(session *Session, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 1, safeError(usage)
	}
	command, args := args[0], args[1:]
	if (command == "version" || command == "--version") && len(args) == 0 {
		_, err := fmt.Fprintln(stdout, Version)
		return 0, err
	}
	if command == "logout" && len(args) == 0 {
		return 0, Logout(session, stdout)
	}
	if command == "login" {
		baseURL, device := "", false
		for _, arg := range args {
			if arg == "--device" && !device {
				device = true
			} else if baseURL == "" && !strings.HasPrefix(arg, "-") {
				baseURL = arg
			} else {
				return 1, safeError(usage)
			}
		}
		if baseURL == "" {
			baseURL = DefaultOrigin
		}
		announce := func(message string) { fmt.Fprintln(stderr, message) }
		if device {
			return 0, deviceLogin(session, baseURL, DeviceOptions{Store: session.Store, Client: session.Client, Announce: announce, Sleep: session.Sleep, Now: session.Now}, stdout)
		}
		err := SignIn(baseURL, LoginOptions{Store: session.Store, Client: session.Client, Announce: announce})
		if err != nil {
			return 1, err
		}
		response, err := session.Request("GET", Operations["me"].Path, nil)
		if err != nil {
			return 1, err
		}
		return 0, printResponse(session, response.Body, response.StatusCode, stdout)
	}
	client := PublicClient(session)
	if (command == "watch-write" || command == "watch-run") && len(args) > 0 {
		watch := WatchWrite
		if command == "watch-run" {
			watch = WatchRun
		}
		id := args[0]
		progress := func(status string, elapsed time.Duration) {
			line := fmt.Sprintf("%s %s: %s, %s elapsed", command, id, status, elapsed.Round(time.Second))
			if command == "watch-run" && inMonitoringWindow(client, id) {
				line += ", monitoring window"
			}
			fmt.Fprintln(stderr, session.Redact(line))
		}
		outcome, err := watch(client, id, PollOptions{Sleep: session.Sleep, Now: session.Now, Progress: progress})
		if err != nil {
			return 1, err
		}
		err = printJSON(session, outcome, stdout)
		code := 0
		if outcome.State != "success" {
			code = 1
		}
		return code, err
	}
	if command == "inspect-preparation" && len(args) > 0 {
		outcome, err := Preparation(client, args[0])
		if err != nil {
			return 1, err
		}
		return 0, printJSON(session, outcome, stdout)
	}
	if command == "diagnose-push" {
		positional, options := []string{}, DiagnoseOptions{}
		for i := 0; i < len(args); i++ {
			switch {
			case args[i] == "--full" && !options.Full:
				options.Full = true
			case args[i] == "--run" && options.RunID == "" && i+1 < len(args) && args[i+1] != "":
				i++
				options.RunID = args[i]
			case !strings.HasPrefix(args[i], "-"):
				positional = append(positional, args[i])
			default:
				return 1, safeError(usage)
			}
		}
		if len(positional) != 4 {
			return 1, safeError(usage)
		}
		observation, err := DiagnosePush(client, positional[0], positional[1], positional[2], positional[3], options)
		if err != nil {
			return 1, err
		}
		code := 0
		if observation.State == "failed" {
			code = 1
		}
		return code, printJSON(session, observation, stdout)
	}
	if command == "inspect-push" && len(args) == 4 {
		observation, err := InspectPush(client, args[0], args[1], args[2], args[3])
		if err != nil {
			return 1, err
		}
		code := 0
		if observation.State == "failed" {
			code = 1
		}
		return code, printJSON(session, observation, stdout)
	}
	var operation Operation
	var body *string
	if command == "request" && len(args) > 0 {
		parametersJSON := "{}"
		if len(args) > 1 {
			parametersJSON = args[1]
		}
		var raw map[string]json.RawMessage
		if json.Unmarshal([]byte(parametersJSON), &raw) != nil || raw == nil {
			return 1, safeError("Operation parameters must be a JSON object of strings.")
		}
		parameters := map[string]string{}
		for key, value := range raw {
			var text string
			if string(value) == "null" || json.Unmarshal(value, &text) != nil {
				return 1, safeError("Operation parameters must be a JSON object of strings.")
			}
			parameters[key] = text
		}
		var err error
		operation, err = Resolve(args[0], parameters)
		if err != nil {
			return 1, err
		}
		if len(args) > 2 {
			body = &args[2]
		}
	} else if command == "api" && len(args) > 1 {
		operation = Operation{strings.ToUpper(args[0]), args[1]}
		if len(args) > 2 {
			body = &args[2]
		}
	} else {
		return 1, safeError(usage)
	}
	parsed, err := url.Parse(operation.Path)
	if err != nil {
		return 1, err
	}
	// Resolve dot segments, as the TypeScript helper's URL pathname did, so a
	// path such as /api/auth/v1/x/../agent/token cannot slip past the refusal.
	// The normalized path is also what gets sent.
	escapedPath := parsed.EscapedPath()
	if strings.HasPrefix(operation.Path, "/") && !strings.Contains(operation.Path, "#") {
		escapedPath = normalizeDotSegments(escapedPath)
		operation.Path = escapedPath
		if parsed.RawQuery != "" || parsed.ForceQuery {
			operation.Path += "?" + parsed.RawQuery
		}
	}
	decodedPath, err := url.PathUnescape(escapedPath)
	if err != nil {
		return 1, err
	}
	pathname := strings.TrimSuffix(decodedPath, "/")
	for _, name := range []string{"authorize", "token", "refresh", "deviceAuthorize", "deviceToken", "logout", "githubConnect"} {
		if Operations[name].Path == pathname {
			return 1, safeError("Use the jinn-login skill (jinn login or jinn logout) for sign-in or the browser for GitHub authorization.")
		}
	}
	if body != nil && *body == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return 1, err
		}
		text := string(data)
		body = &text
	}
	response, err := session.Request(operation.Method, operation.Path, body)
	if err != nil {
		return 1, err
	}
	return 0, printResponse(session, response.Body, response.StatusCode, stdout)
}

// deviceLogin signs in with the device grant and prints only the email of the
// signed-in identity; organizations are available from jinn request me.
func deviceLogin(session *Session, baseURL string, options DeviceOptions, stdout io.Writer) error {
	if err := DeviceSignIn(baseURL, options); err != nil {
		return err
	}
	var identity struct {
		Email string `json:"email"`
	}
	if err := readJSON(PublicClient(session), "me", nil, &identity); err != nil {
		return err
	}
	if identity.Email == "" {
		return safeError("Signed in, but JINN returned no email for the identity; run jinn request me.")
	}
	return printText(session, identity.Email, stdout)
}

// normalizeDotSegments removes "." and ".." segments (including their
// percent-encoded forms) from an escaped absolute path, as RFC 3986 section
// 5.2.4 does, while keeping every other segment's escaping unchanged.
func normalizeDotSegments(escaped string) string {
	segments := strings.Split(escaped, "/")
	var output []string
	for i, segment := range segments {
		if i == 0 {
			continue
		}
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			decoded = segment
		}
		last := i == len(segments)-1
		switch decoded {
		case ".":
			if last {
				output = append(output, "")
			}
		case "..":
			if len(output) > 0 {
				output = output[:len(output)-1]
			}
			if last {
				output = append(output, "")
			}
		default:
			output = append(output, segment)
		}
	}
	return "/" + strings.Join(output, "/")
}

// inMonitoringWindow reports whether the run's log says the deploy is in its
// monitoring window. Progress is best effort: a missing log reads as no.
func inMonitoringWindow(client Client, runID string) bool {
	response, err := client("jobLogs", map[string]string{"runId": runID})
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false
	}
	data, err := io.ReadAll(response.Body)
	return err == nil && strings.Contains(strings.ToLower(string(data)), "monitoring window")
}
