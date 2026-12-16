// Package jinn implements the public deployment helper without external runtimes.
package jinn

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type Operation struct{ Method, Path string }

// Operations is compiled into the binary. references/api.md is an independently
// generated contract, checked by tests but never needed by an installed helper.
var Operations = map[string]Operation{
	"authorize":                {"GET", "/api/auth/v1/agent/authorize"},
	"token":                    {"POST", "/api/auth/v1/agent/token"},
	"refresh":                  {"POST", "/api/auth/v1/token/refresh"},
	"deviceAuthorize":          {"POST", "/api/auth/v1/oauth/device"},
	"deviceToken":              {"POST", "/api/auth/v1/oauth/token"},
	"logout":                   {"POST", "/api/auth/v1/logout"},
	"me":                       {"GET", "/api/auth/v1/me"},
	"githubConnect":            {"GET", "/api/deploy/v1/integrations/github/connect"},
	"githubAccounts":           {"GET", "/api/deploy/v1/integrations/github/accounts"},
	"repositories":             {"GET", "/api/deploy/v1/integrations/github/repositories"},
	"connectRepository":        {"PUT", "/api/deploy/v1/repo-connections"},
	"createService":            {"POST", "/api/deploy/v1/service"},
	"updateService":            {"PUT", "/api/deploy/v1/service"},
	"deleteService":            {"DELETE", "/api/deploy/v1/service"},
	"services":                 {"GET", "/api/deploy/v1/services"},
	"createRoute":              {"POST", "/api/deploy/v1/route"},
	"routes":                   {"GET", "/api/deploy/v1/routes"},
	"deleteRoute":              {"DELETE", "/api/deploy/v1/route"},
	"databases":                {"GET", "/api/deploy/v1/databases"},
	"createDatabase":           {"POST", "/api/deploy/v1/databases"},
	"deleteDatabase":           {"DELETE", "/api/deploy/v1/databases"},
	"createDatabaseCredential": {"POST", "/api/deploy/v1/database-credentials"},
	"rotateDatabaseCredential": {"POST", "/api/deploy/v1/database-credentials/rotate"},
	"revokeDatabaseCredential": {"POST", "/api/deploy/v1/database-credentials/revoke"},
	"configWrite":              {"GET", "/api/deploy/v1/config-writes/{writeId}"},
	"deploy":                   {"POST", "/api/deploy/v1/deploy"},
	"jobRun":                   {"GET", "/api/jobs/v1/job-runs/by-run-id/{runId}"},
	"jobLogs":                  {"GET", "/api/jobs/v1/job-runs/by-run-id/{runId}/logs"},
}

var parameterPattern = regexp.MustCompile(`\{(\w+)\}`)

func Resolve(name string, parameters map[string]string) (Operation, error) {
	definition, ok := Operations[name]
	if !ok {
		return Operation{}, safeErrorf("Unknown operation: %s", name)
	}
	remaining := url.Values{}
	for key, value := range parameters {
		remaining.Set(key, value)
	}
	// Preserve the original helper's id parameter while matching the generated
	// contract's writeId spelling. An explicit writeId takes precedence.
	if name == "configWrite" && remaining.Has("id") {
		if !remaining.Has("writeId") {
			remaining.Set("writeId", remaining.Get("id"))
		}
		remaining.Del("id")
	}
	var missing string
	definition.Path = parameterPattern.ReplaceAllStringFunc(definition.Path, func(match string) string {
		key := match[1 : len(match)-1]
		value := remaining.Get(key)
		if value == "" {
			missing = key
		}
		remaining.Del(key)
		// encodeURIComponent-compatible escaping, including reserved path bytes.
		escaped := url.QueryEscape(value)
		return strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(escaped)
	})
	if missing != "" {
		return Operation{}, safeErrorf("Missing parameter: %s", missing)
	}
	if query := remaining.Encode(); query != "" {
		definition.Path += "?" + query
	}
	return definition, nil
}

type safeError string

func (e safeError) Error() string                 { return string(e) }
func safeErrorf(format string, args ...any) error { return safeError(fmt.Sprintf(format, args...)) }
