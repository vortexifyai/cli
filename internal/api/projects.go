package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"vortexify-cli/internal/config"
)

type Project struct {
	OrgID       string                `json:"org_id"`
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Config      *config.ProjectConfig `json:"config,omitempty"`
}

type Organization struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Client) ListOrganizations(ctx context.Context) ([]Organization, error) {
	resp, err := c.Request(ctx, "POST", "/api/v2/identity/organizations/list_user_orgs", map[string]any{})
	if err != nil {
		return nil, err
	}
	rows, err := decode[[]Organization](resp)
	if err != nil {
		return nil, err
	}
	return *rows, nil
}

func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	resp, err := c.Service(ctx, "platform/projects/list_projects", "", map[string]any{})
	if err != nil {
		return nil, err
	}
	rows, err := decode[[]Project](resp)
	if err != nil {
		return nil, err
	}
	return *rows, nil
}

func (c *Client) SearchProjects(ctx context.Context, query string, conversationID ...string) (map[string]any, error) {
	values := map[string]any{"query": query}
	if len(conversationID) > 0 && conversationID[0] != "" {
		values["conversation_id"] = conversationID[0]
	}
	resp, err := c.DiscoveryService(ctx, "platform/projects/search_projects", "", values)
	if err != nil {
		return nil, err
	}
	result, err := decode[map[string]any](resp)
	if err != nil {
		return nil, err
	}
	return *result, nil
}

func (c *Client) CreateProject(ctx context.Context, name, description string) (*Project, error) {
	resp, err := c.Service(ctx, "platform/projects/create_project", "", map[string]any{"values": map[string]string{"name": name, "description": description}})
	if err != nil {
		return nil, err
	}
	return decode[Project](resp)
}
func (c *Client) GetProject(ctx context.Context, id string) (*Project, error) {
	values := map[string]any{"project_id": id}
	if c.OrgID != "" {
		values["org_id"] = c.OrgID
	}
	resp, err := c.Request(ctx, "POST", "/api/v2/platform/projects/get_project", values)
	if err != nil {
		return nil, err
	}
	return decode[Project](resp)
}

// SetProjectSecret saves a value through the existing project-scoped secret service.
func (c *Client) SetProjectSecret(ctx context.Context, projectID, name, value string) error {
	resp, err := c.Service(ctx, "platform/projects/set_project_secret", projectID, map[string]any{"name": name, "value": value})
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// KnowledgeGraphCapacity previews enablement without changing project settings.
type KnowledgeGraphCapacity struct {
	Enabled           bool   `json:"enabled"`
	Datasets          int    `json:"datasets"`
	ProjectPairs      int    `json:"project_pairs"`
	OrganizationPairs int    `json:"organization_pairs"`
	Limit             *int   `json:"limit"`
	Available         bool   `json:"available"`
	Plan              string `json:"plan"`
}

// KnowledgeGraphModel matches the SDK's optional provider/model declaration.
// Empty fields use the platform defaults.
type KnowledgeGraphModel struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// Read configurations from servers that still return the previous tier format.
// Writes always use explicit provider/model objects.
func (m *KnowledgeGraphModel) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var tier string
		if err := json.Unmarshal(data, &tier); err != nil {
			return err
		}
		models := map[string]string{"mini": "gpt-5.4-mini", "standard": "gpt-5.4", "max": "gpt-5.6-sol"}
		model, ok := models[tier]
		if !ok {
			return fmt.Errorf("unknown legacy graph model tier %q", tier)
		}
		*m = KnowledgeGraphModel{Provider: "openai", Model: model}
		return nil
	}
	type modelValue KnowledgeGraphModel
	var value modelValue
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = KnowledgeGraphModel(value)
	return nil
}

type KnowledgeGraphConfiguration struct {
	DiscoveryEnabled   bool                           `json:"discovery_enabled"`
	MaintenanceEnabled bool                           `json:"maintenance_enabled"`
	Models             map[string]KnowledgeGraphModel `json:"models"`
}

func (c *Client) KnowledgeGraphConfiguration(ctx context.Context, projectID string, changes map[string]any) (*KnowledgeGraphConfiguration, error) {
	endpoint := "get_knowledge_graph_configuration"
	values := map[string]any{}
	if len(changes) > 0 {
		endpoint = "set_knowledge_graph_configuration"
		values["changes"] = changes
	}
	resp, err := c.Service(ctx, "platform/projects/"+endpoint, projectID, values)
	if err != nil {
		return nil, err
	}
	return decode[KnowledgeGraphConfiguration](resp)
}

func (c *Client) KnowledgeGraphCapacity(ctx context.Context, projectID string) (*KnowledgeGraphCapacity, error) {
	resp, err := c.Service(ctx, "platform/projects/get_project_knowledge_graph_capacity", projectID, map[string]any{})
	if err != nil {
		return nil, err
	}
	return decode[KnowledgeGraphCapacity](resp)
}

func (c *Client) SetKnowledgeGraph(ctx context.Context, projectID string, enabled bool) error {
	action := "disable_project_knowledge_graph"
	if enabled {
		action = "enable_project_knowledge_graph"
	}
	resp, err := c.Service(ctx, "platform/projects/"+action, projectID, map[string]any{})
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Investigations may make several model/tool calls; other API requests retain their normal timeout.
func (c *Client) DiscoveryService(ctx context.Context, endpoint, projectID string, values map[string]any) (*http.Response, error) {
	scoped := *c
	httpClient := *c.HTTPClient
	httpClient.Timeout = 10 * time.Minute
	if transport, ok := httpClient.Transport.(*http.Transport); ok {
		cloned := transport.Clone()
		cloned.ResponseHeaderTimeout = 10 * time.Minute
		httpClient.Transport = cloned
	}
	scoped.HTTPClient = &httpClient
	return scoped.Service(ctx, endpoint, projectID, values)
}

// Guardian readiness belongs to a project, independently of Celery task IDs.
type GuardianStatus struct {
	Status    string  `json:"guardian_status"`
	Error     *string `json:"guardian_error"`
	UpdatedAt *string `json:"guardian_updated_at,omitempty"`
}

func (c *Client) GetGuardianStatus(ctx context.Context, projectID string) (*GuardianStatus, error) {
	response, err := c.Service(ctx, "platform/projects/get_guardian_status", projectID, map[string]any{})
	if err != nil {
		return nil, err
	}
	return decode[GuardianStatus](response)
}

func (c *Client) ActivateGuardian(ctx context.Context, projectID string) error {
	response, err := c.Service(ctx, "platform/projects/activate_guardian", projectID, map[string]any{})
	if err != nil {
		return err
	}
	_, err = decode[GuardianStatus](response)
	return err
}
