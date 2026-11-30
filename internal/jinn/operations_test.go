package jinn

import (
	"os"
	"strings"
	"testing"
)

func TestOperationsMatchGeneratedContract(t *testing.T) {
	reference, err := os.ReadFile("../../references/api.md")
	if err != nil {
		t.Fatal(err)
	}
	// Operations the skills name must stay in the table, and so in the contract.
	for _, name := range []string{"createService", "updateService", "deleteService", "createRoute", "deleteRoute", "configWrite", "deploy"} {
		if _, ok := Operations[name]; !ok {
			t.Errorf("missing named operation %s", name)
		}
	}
	for name, operation := range Operations {
		if name == "githubConnect" || name == "logout" {
			continue
		} // A browser-only link and logout are not public-reference operations.
		t.Run(name, func(t *testing.T) {
			heading := "## " + operation.Method + " " + operation.Path + "\n"
			if !strings.Contains(string(reference), heading) {
				t.Fatalf("missing endpoint contract %s", heading)
			}
		})
	}
}
func TestResolve(t *testing.T) {
	tests := []struct {
		name                  string
		params                map[string]string
		method, path, message string
	}{
		{"me", nil, "GET", "/api/auth/v1/me", ""},
		{"jobLogs", map[string]string{"runId": "run /+&"}, "GET", "/api/jobs/v1/job-runs/by-run-id/run%20%2F%2B%26/logs", ""},
		{"repositories", map[string]string{"orgId": "org with & + /"}, "GET", "/api/deploy/v1/integrations/github/repositories?orgId=org+with+%26+%2B+%2F", ""},
		{"configWrite", map[string]string{"id": "write"}, "GET", "/api/deploy/v1/config-writes/write", ""},
		{"configWrite", map[string]string{"id": "legacy", "writeId": "write"}, "GET", "/api/deploy/v1/config-writes/write", ""},
		{"configWrite", map[string]string{"writeId": "write"}, "GET", "/api/deploy/v1/config-writes/write", ""},
		{"updateService", nil, "PUT", "/api/deploy/v1/service", ""},
		{"deleteService", map[string]string{"orgId": "org", "serviceName": "web"}, "DELETE", "/api/deploy/v1/service?orgId=org&serviceName=web", ""},
		{"deleteRoute", map[string]string{"orgId": "org", "hostname": "web-preview.jinn.sh"}, "DELETE", "/api/deploy/v1/route?hostname=web-preview.jinn.sh&orgId=org", ""},
		{"jobRun", nil, "", "", "Missing parameter: runId"},
		{"unknown", nil, "", "", "Unknown operation: unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name+tt.path, func(t *testing.T) {
			result, err := Resolve(tt.name, tt.params)
			if tt.message != "" {
				if err == nil || err.Error() != tt.message {
					t.Fatalf("got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Method != tt.method || result.Path != tt.path {
				t.Fatalf("got %+v", result)
			}
		})
	}
}
