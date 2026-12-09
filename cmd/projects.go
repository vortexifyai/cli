package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"vortexify-cli/internal/api"
)

// Organization selection is per invocation; no choice is saved as a default.
func selectOrganization(cmd *cobra.Command, client *api.Client, explicit string) error {
	if strings.TrimSpace(explicit) != "" {
		client.OrgID = strings.TrimSpace(explicit)
		return nil
	}
	orgs, err := client.ListOrganizations(cmd.Context())
	if err != nil {
		return err
	}
	if len(orgs) == 0 {
		return fmt.Errorf("you do not belong to any organizations")
	}
	out := cmd.ErrOrStderr()
	fmt.Fprintln(out, "Choose an organization:")
	for i, org := range orgs {
		if strings.TrimSpace(org.ID) == "" {
			return fmt.Errorf("server returned an organization without an ID")
		}
		fmt.Fprintf(out, "  %d. %s (%s)\n", i+1, org.Name, org.ID)
	}
	reader := bufio.NewScanner(cmd.InOrStdin())
	for {
		fmt.Fprint(out, "Organization number or ID (q to cancel): ")
		if !reader.Scan() {
			if err := reader.Err(); err != nil {
				return err
			}
			return fmt.Errorf("organization selection requires input; use --org-id for noninteractive commands")
		}
		choice := strings.TrimSpace(reader.Text())
		if strings.EqualFold(choice, "q") || choice == "" {
			return fmt.Errorf("organization selection canceled")
		}
		for _, org := range orgs {
			if choice == org.ID {
				client.OrgID = org.ID
				return nil
			}
		}
		if index, err := strconv.Atoi(choice); err == nil && index >= 1 && index <= len(orgs) {
			client.OrgID = orgs[index-1].ID
			return nil
		}
		fmt.Fprintln(out, "Select an organization from the list.")
	}
}

func newProjectsCommand(opts *options) *cobra.Command {
	var asJSON bool
	var conversationID string
	list := func(cmd *cobra.Command, args []string) error {
		client := api.NewClient(opts.apiURL)
		if err := selectOrganization(cmd, client, opts.orgID); err != nil {
			return err
		}
		projects, err := client.ListProjects(cmd.Context())
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(projects)
		}
		return printProjects(cmd, projects)
	}
	command := &cobra.Command{Use: "projects", Short: "List or search projects in a selected organization", Args: cobra.NoArgs, RunE: list}
	command.PersistentFlags().BoolVar(&asJSON, "json", false, "Print structured JSON")
	command.AddCommand(&cobra.Command{Use: "list", Short: "List projects in a selected organization", Args: cobra.NoArgs, RunE: list})
	search := &cobra.Command{Use: "search <query>", Short: "Search projects in a selected organization", Args: cobra.MinimumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		query := strings.TrimSpace(strings.Join(args, " "))
		if query == "" {
			return fmt.Errorf("search query must not be empty")
		}
		client := api.NewClient(opts.apiURL)
		if err := selectOrganization(cmd, client, opts.orgID); err != nil {
			return err
		}
		result, err := client.SearchProjects(cmd.Context(), query, conversationID)
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		}
		// Preserve the server's complete search result in JSON mode; human output
		// shows the answer and the matching project summaries.
		if answer, ok := result["answer"].(string); ok && answer != "" {
			fmt.Fprintln(cmd.OutOrStdout(), answer)
		}
		data, err := json.Marshal(result["projects"])
		if err != nil {
			return err
		}
		var projects []api.Project
		if err := json.Unmarshal(data, &projects); err != nil {
			return err
		}
		apps, _ := result["apps"].([]any)
		if len(projects) > 0 || len(apps) == 0 {
			if err := printProjects(cmd, projects); err != nil {
				return err
			}
		}
		if len(apps) > 0 {
			for _, value := range apps {
				if app, ok := value.(map[string]any); ok {
					fmt.Fprintf(cmd.OutOrStdout(), "App: %v (%v) — %v\n", app["name"], app["id"], app["deployment_status"])
				}
			}
		}
		if id, ok := result["conversation_id"].(string); ok && id != "" {
			fmt.Fprintf(cmd.ErrOrStderr(), "Search conversation: %s\nContinue with --conversation %s\n", id, id)
		}
		return nil
	}}
	search.Flags().StringVar(&conversationID, "conversation", "", "Continue a saved search conversation; omit to start a new search")
	command.AddCommand(search)
	return command
}

func printProjects(cmd *cobra.Command, projects []api.Project) error {
	if len(projects) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No projects found.")
		return err
	}
	out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	fmt.Fprintln(out, "ID\tNAME\tDESCRIPTION")
	for _, project := range projects {
		fmt.Fprintf(out, "%s\t%s\t%s\n", project.ID, project.Name, strings.Join(strings.Fields(project.Description), " "))
	}
	return out.Flush()
}

// Graph controls use the server as the source of truth.
func newKnowledgeGraphCommand(opts *options) *cobra.Command {
	var yes, asJSON bool
	cmd := &cobra.Command{Use: "knowledge-graph <status|enable|disable|config>", Short: "Inspect or enable PK and relationship analysis for this project", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		action := args[0]
		if action != "status" && action != "enable" && action != "disable" {
			return fmt.Errorf("choose status, enable or disable")
		}
		_, cfg, client, err := workspace(opts)
		if err != nil {
			return err
		}
		capacity, err := client.KnowledgeGraphCapacity(cmd.Context(), cfg.ProjectID)
		if err != nil {
			return err
		}
		if asJSON && action == "status" {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(capacity)
		}
		limit := "custom"
		if capacity.Limit != nil {
			limit = strconv.Itoa(*capacity.Limit)
		}
		if !asJSON {
			fmt.Fprintf(cmd.OutOrStdout(), "Knowledge graph enabled: %t\nEligible source datasets: %d\nProject potential pairs: %d\nOrganization capacity if enabled: %d / %s\n", capacity.Enabled, capacity.Datasets, capacity.ProjectPairs, capacity.OrganizationPairs, limit)
		}
		if action == "status" {
			return nil
		}
		enabled := action == "enable"
		if enabled {
			if !capacity.Available {
				return fmt.Errorf("knowledge graph capacity exceeded; disable another project or request a Business quota increase")
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Enabling adds %d source datasets (%d potential pairs) to this project's knowledge graph and permits automatic PK and relationship analysis. Transform outputs and database tables are excluded.\n", capacity.Datasets, capacity.ProjectPairs)
			if !yes {
				fmt.Fprint(cmd.ErrOrStderr(), "Enable knowledge graph? [y/N]: ")
				scanner := bufio.NewScanner(cmd.InOrStdin())
				if !scanner.Scan() {
					return fmt.Errorf("confirmation required; use --yes for noninteractive enablement")
				}
				answer := strings.TrimSpace(scanner.Text())
				if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
					return fmt.Errorf("knowledge graph enablement canceled")
				}
			}
		}
		if err := client.SetKnowledgeGraph(cmd.Context(), cfg.ProjectID, enabled); err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]bool{"enabled": enabled})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Knowledge graph enabled: %t. Existing findings are preserved.\n", enabled)
		return nil
	}}
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm enabling after displaying capacity impact")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print structured status")
	cmd.AddCommand(newKnowledgeGraphConfigurationCommand(opts))
	return cmd
}

func newKnowledgeGraphConfigurationCommand(opts *options) *cobra.Command {
	var candidates, keys, relationships, candidateProvider, keyProvider, relationshipProvider string
	var discovery, maintenance, asJSON bool
	command := &cobra.Command{Use: "config", Short: "Inspect or configure knowledge graph discovery, maintenance and agent models", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			changes := map[string]any{}
			if cmd.Flags().Changed("discovery") {
				changes["discovery_enabled"] = discovery
			}
			if cmd.Flags().Changed("maintenance") {
				changes["maintenance_enabled"] = maintenance
			}
			if cmd.Flags().Changed("discovery") && !discovery && maintenance {
				return fmt.Errorf("maintenance requires discovery")
			}
			models := map[string]map[string]string{}
			for _, agent := range []struct{ name, prefix, provider, model string }{
				{"candidates", "candidate", candidateProvider, candidates},
				{"primary_keys", "key", keyProvider, keys},
				{"relationships", "relationship", relationshipProvider, relationships},
			} {
				selection := map[string]string{}
				if cmd.Flags().Changed(agent.prefix + "-provider") {
					if agent.provider != "openai" && agent.provider != "anthropic" {
						return fmt.Errorf("%s provider must be openai or anthropic", agent.name)
					}
					selection["provider"] = agent.provider
				}
				if cmd.Flags().Changed(agent.prefix + "-model") {
					if strings.TrimSpace(agent.model) == "" || strings.TrimSpace(agent.model) != agent.model {
						return fmt.Errorf("%s model must be a non-empty provider model ID without surrounding whitespace", agent.name)
					}
					selection["model"] = agent.model
				}
				if len(selection) > 0 {
					models[agent.name] = selection
				}
			}
			if len(models) > 0 {
				changes["models"] = models
			}
			_, cfg, client, err := workspace(opts)
			if err != nil {
				return err
			}
			result, err := client.KnowledgeGraphConfiguration(cmd.Context(), cfg.ProjectID, changes)
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Automatic discovery: %t\nAutomatic maintenance: %t\n", result.DiscoveryEnabled, result.MaintenanceEnabled)
			for _, agent := range []string{"candidates", "primary_keys", "relationships"} {
				selection := result.Models[agent]
				provider, model := selection.Provider, selection.Model
				if provider == "" {
					provider = "(default)"
				}
				if model == "" {
					model = "(default)"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s provider: %s\n%s model: %s\n", strings.ReplaceAll(agent, "_", " "), provider, strings.ReplaceAll(agent, "_", " "), model)
			}
			return nil
		}}
	command.Flags().BoolVar(&discovery, "discovery", false, "Enable or disable automatic discovery (--discovery=false)")
	command.Flags().BoolVar(&maintenance, "maintenance", false, "Enable or disable automatic maintenance (--maintenance=false)")
	command.Flags().StringVar(&candidateProvider, "candidate-provider", "", "Candidate agent provider: openai or anthropic")
	command.Flags().StringVar(&keyProvider, "key-provider", "", "Primary key agent provider: openai or anthropic")
	command.Flags().StringVar(&relationshipProvider, "relationship-provider", "", "Relationship agent provider: openai or anthropic")
	command.Flags().StringVar(&candidates, "candidate-model", "", "Candidate agent provider model ID")
	command.Flags().StringVar(&keys, "key-model", "", "Primary key agent provider model ID")
	command.Flags().StringVar(&relationships, "relationship-model", "", "Relationship agent provider model ID")
	command.Flags().BoolVar(&asJSON, "json", false, "Print the complete configuration")
	return command
}
