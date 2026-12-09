package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"vortexify-cli/internal/config"
)

func TestKnowledgeGraphConfigurationPreservesModelsAndScope(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("VORTEXIFY_TOKEN", "token")
	if err := config.Save(".", config.Default("project", "demo", "")); err != nil {
		t.Fatal(err)
	}
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/platform/projects/set_knowledge_graph_configuration" {
			t.Error(r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		json.NewEncoder(w).Encode(map[string]any{"discovery_enabled": true, "maintenance_enabled": true,
			"models": map[string]any{"candidates": map[string]string{"provider": "openai", "model": "candidate-snapshot"}, "primary_keys": map[string]string{"provider": "anthropic", "model": "custom-model-snapshot"}, "relationships": map[string]string{"provider": "openai", "model": "relationship-snapshot"}}})
	}))
	defer server.Close()
	out, err := run(t, "--api-url", server.URL, "--org-id", "org", "knowledge-graph", "config", "--key-provider", "anthropic", "--key-model", "custom-model-snapshot", "--json")
	if err != nil {
		t.Fatal(out, err)
	}
	changes := received["changes"].(map[string]any)
	if received["project_id"] != "project" || received["org_id"] != "org" || len(changes) != 1 {
		t.Fatal(received)
	}
	if !reflect.DeepEqual(changes["models"], map[string]any{"primary_keys": map[string]any{"provider": "anthropic", "model": "custom-model-snapshot"}}) {
		t.Fatal(received)
	}
	if !strings.Contains(out, `"candidates":{"provider":"openai","model":"candidate-snapshot"}`) {
		t.Fatal(out)
	}
}

func TestKnowledgeGraphConfigurationRejectsInvalidOptionsBeforeRequests(t *testing.T) {
	for _, args := range [][]string{{"--key-provider", "unknown"}, {"--candidate-provider", "unknown"}, {"--relationship-provider", "unknown"}, {"--key-model", ""}, {"--candidate-model", "  "}, {"--relationship-model", " spaced "}, {"--discovery=false", "--maintenance=true"}} {
		_, err := run(t, append([]string{"knowledge-graph", "config"}, args...)...)
		if err == nil {
			t.Fatal(args)
		}
	}
}

func TestKnowledgeGraphConfigurationSendsExplicitFalseSwitch(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("VORTEXIFY_TOKEN", "token")
	if err := config.Save(".", config.Default("project", "demo", "")); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		changes := request["changes"].(map[string]any)
		if len(changes) != 1 || changes["discovery_enabled"] != false {
			t.Error(request)
		}
		json.NewEncoder(w).Encode(map[string]any{"discovery_enabled": false, "maintenance_enabled": false,
			"models": map[string]string{"candidates": "mini", "primary_keys": "standard", "relationships": "standard"}})
	}))
	defer server.Close()
	out, err := run(t, "--api-url", server.URL, "--org-id", "org", "knowledge-graph", "config", "--discovery=false", "--json")
	if err != nil || !strings.Contains(out, `"discovery_enabled":false`) {
		t.Fatal(out, err)
	}
}

func TestKnowledgeGraphConfigurationReadsLegacyModels(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("VORTEXIFY_TOKEN", "token")
	if err := config.Save(".", config.Default("project", "demo", "")); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/platform/projects/get_knowledge_graph_configuration" {
			t.Error(r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"discovery_enabled": true, "maintenance_enabled": false, "models": map[string]string{"candidates": "mini", "primary_keys": "standard", "relationships": "max"}})
	}))
	defer server.Close()
	out, err := run(t, "--api-url", server.URL, "--org-id", "org", "knowledge-graph", "config")
	if err != nil {
		t.Fatal(out, err)
	}
	for _, want := range []string{"candidates provider: openai", "candidates model: gpt-5.4-mini", "primary keys model: gpt-5.4", "relationships model: gpt-5.6-sol"} {
		if !strings.Contains(out, want) {
			t.Fatal(want, out)
		}
	}
}

func TestKnowledgeGraphConfigurationPartialModelChanges(t *testing.T) {
	for _, tc := range []struct{ flag, value, agent, field string }{
		{"--candidate-provider", "openai", "candidates", "provider"},
		{"--key-model", "arbitrary-model-id", "primary_keys", "model"},
		{"--relationship-provider", "anthropic", "relationships", "provider"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("VORTEXIFY_TOKEN", "token")
			if err := config.Save(".", config.Default("project", "demo", "")); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Fatal(err)
				}
				want := map[string]any{"models": map[string]any{tc.agent: map[string]any{tc.field: tc.value}}}
				if !reflect.DeepEqual(request["changes"], want) {
					t.Errorf("changes: %#v, want %#v", request["changes"], want)
				}
				json.NewEncoder(w).Encode(map[string]any{"models": map[string]any{"candidates": map[string]string{"provider": "openai", "model": "candidate-id"}, "primary_keys": map[string]string{"provider": "anthropic", "model": "key-id"}, "relationships": map[string]string{}}})
			}))
			defer server.Close()
			out, err := run(t, "--api-url", server.URL, "--org-id", "org", "knowledge-graph", "config", tc.flag, tc.value)
			if err != nil {
				t.Fatal(out, err)
			}
			for _, want := range []string{"primary keys provider: anthropic", "primary keys model: key-id", "relationships provider: (default)", "relationships model: (default)"} {
				if !strings.Contains(out, want) {
					t.Fatal(want, out)
				}
			}
		})
	}
}
