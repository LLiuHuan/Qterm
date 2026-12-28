package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"changeme/internal/ai"
	"changeme/internal/errno"
	"changeme/internal/mcpclient"
	"changeme/internal/model"
)

const (
	agentMcpListTextBytes = 6 << 10

	agentMcpCallTextBytes = 6 << 10

	agentMcpSchemaBytes = 1200

	agentMcpMaxToolsInObservation = 40

	agentMcpDescriptionRune = 200

	agentMcpListTimeout = 20 * time.Second

	agentMcpCallTimeout = 60 * time.Second

	agentMcpResourceTimeout = 30 * time.Second

	agentMcpMaxPromptArgs = 12
)

type mcpServerSummary struct {
	ServerID  string `json:"server_id"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Enabled   bool   `json:"enabled"`
}

type mcpServersObservation struct {
	Servers []mcpServerSummary `json:"servers"`
	Note    string             `json:"note,omitempty"`
}

type mcpToolObservation struct {
	Name          string          `json:"name"`
	Description   string          `json:"description,omitempty"`
	InputSchema   json.RawMessage `json:"input_schema,omitempty"`
	SchemaOmitted bool            `json:"schema_omitted,omitempty"`
	ReadOnly      bool            `json:"read_only,omitempty"`
	Destructive   bool            `json:"destructive,omitempty"`
}

type mcpToolsObservation struct {
	ServerID        string               `json:"server_id"`
	ServerName      string               `json:"server_name"`
	ProtocolVersion string               `json:"protocol_version,omitempty"`
	Query           string               `json:"query,omitempty"`
	Total           int                  `json:"total"`
	Shown           int                  `json:"shown"`
	Truncated       bool                 `json:"truncated,omitempty"`
	Tools           []mcpToolObservation `json:"tools"`
	Note            string               `json:"note,omitempty"`
}

type mcpResourceObservation struct {
	URI         string `json:"uri"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mime_type,omitempty"`
}

type mcpResourceTemplateObservation struct {
	URITemplate string `json:"uri_template"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mime_type,omitempty"`
}

type mcpResourcesObservation struct {
	ServerID          string                           `json:"server_id"`
	ServerName        string                           `json:"server_name"`
	Query             string                           `json:"query,omitempty"`
	Total             int                              `json:"total"`
	Shown             int                              `json:"shown"`
	Truncated         bool                             `json:"truncated,omitempty"`
	Resources         []mcpResourceObservation         `json:"resources"`
	ResourceTemplates []mcpResourceTemplateObservation `json:"resource_templates,omitempty"`
	Note              string                           `json:"note,omitempty"`
}

type mcpPromptArgumentObservation struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type mcpPromptObservation struct {
	Name        string                         `json:"name"`
	Title       string                         `json:"title,omitempty"`
	Description string                         `json:"description,omitempty"`
	Arguments   []mcpPromptArgumentObservation `json:"arguments,omitempty"`
}

type mcpPromptsObservation struct {
	ServerID   string                 `json:"server_id"`
	ServerName string                 `json:"server_name"`
	Query      string                 `json:"query,omitempty"`
	Total      int                    `json:"total"`
	Shown      int                    `json:"shown"`
	Truncated  bool                   `json:"truncated,omitempty"`
	Prompts    []mcpPromptObservation `json:"prompts"`
	Note       string                 `json:"note,omitempty"`
}

func (executor sessionAgentExecutor) executeMcpTool(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	switch request.Kind {
	case ai.StepKindMcpListServers:
		return executor.listMcpServers(ctx, request)
	case ai.StepKindMcpListTools:
		return executor.listMcpTools(ctx, request)
	case ai.StepKindMcpListResources:
		return executor.listMcpResources(ctx, request)
	case ai.StepKindMcpReadResource:
		return executor.readMcpResource(ctx, request)
	case ai.StepKindMcpListPrompts:
		return executor.listMcpPrompts(ctx, request)
	case ai.StepKindMcpGetPrompt:
		return executor.getMcpPrompt(ctx, request)
	case ai.StepKindMcpCall:
		return executor.callMcpTool(ctx, request)
	default:
		return ai.StepResult{}, ai.ErrCapabilityUnavailable
	}
}

func (executor sessionAgentExecutor) listMcpServers(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		Query string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	servers := loadAIMcpServers(ctx, executor.preferences)
	items := make([]mcpServerSummary, 0, len(servers))
	for _, server := range servers {
		if query != "" && !strings.Contains(strings.ToLower(server.Name), query) &&
			!strings.Contains(strings.ToLower(server.ID), query) {
			continue
		}
		items = append(items, mcpServerSummary{
			ServerID:  server.ID,
			Name:      server.Name,
			Transport: server.Transport,
			Enabled:   server.Enabled,
		})
	}
	observation := mcpServersObservation{Servers: items}
	if len(items) == 0 {
		observation.Servers = []mcpServerSummary{}
		observation.Note = "No matching MCP servers. Only enabled servers can be used; ask the user to add or enable one in Settings → AI → MCP."
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) listMcpTools(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID string `json:"server_id"`
		Query    string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q was not found. Call mcp_list_servers to see configured servers.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is disabled. Ask the user to enable it in Settings → AI → MCP.", server.Name),
			"mcp server disabled",
		), nil
	}
	inspectCtx, cancel := context.WithTimeout(ctx, agentMcpListTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(inspectCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	info, tools, err := mcpclient.Inspect(inspectCtx, cfg)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(inspectCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP tools/list failed for server %q: timed out after %s. Check the server configuration or try again.", server.Name, agentMcpListTimeout),
				"mcp tools/list timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP tools/list failed for server %q: %s. Check the server configuration or ask the user.", server.Name, mcpSafeDetail(err)),
			"mcp tools/list failed",
		), nil
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	filtered := make([]mcpclient.ToolInfo, 0, len(tools))
	for _, tool := range tools {
		if query != "" && !strings.Contains(strings.ToLower(tool.Name), query) &&
			!strings.Contains(strings.ToLower(tool.Description), query) {
			continue
		}
		filtered = append(filtered, tool)
	}
	if len(filtered) == 0 {
		message := fmt.Sprintf("No tools found on MCP server %q.", server.Name)
		if query != "" {
			message = fmt.Sprintf("No tools on MCP server %q matched query %q.", server.Name, args.Query)
		}
		return ai.StepResult{Observation: message}, nil
	}

	limit := agentMcpListTextBytes - 300
	items := make([]mcpToolObservation, 0, len(filtered))
	truncated := false
	for _, tool := range filtered {
		if len(items) >= agentMcpMaxToolsInObservation {
			truncated = true
			break
		}
		item := mcpToolObservation{
			Name:        truncateRunes(tool.Name, 128),
			Description: truncateRunes(strings.TrimSpace(tool.Description), agentMcpDescriptionRune),
			ReadOnly:    tool.ReadOnly,
			Destructive: tool.Destructive,
		}
		schema := bytes.TrimSpace(tool.InputSchema)
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		if len(schema) > agentMcpSchemaBytes || !json.Valid(schema) {
			item.InputSchema = json.RawMessage(`{"type":"object"}`)
			item.SchemaOmitted = true
		} else {
			item.InputSchema = append(json.RawMessage(nil), schema...)
		}
		trial := mcpToolsObservation{
			ServerID:        server.ID,
			ServerName:      server.Name,
			ProtocolVersion: info.ProtocolVersion,
			Query:           strings.TrimSpace(args.Query),
			Total:           len(filtered),
			Shown:           len(items) + 1,
			Tools:           append(append([]mcpToolObservation{}, items...), item),
		}
		encoded, marshalErr := json.Marshal(trial)
		if marshalErr != nil {
			return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", marshalErr)
		}
		if len(encoded) > limit {
			truncated = true
			break
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return mcpStepFailure(
			fmt.Sprintf("MCP tools/list for server %q returned tools, but none fit the observation budget. Ask the user to run a smaller tool or check the server.", server.Name),
			"mcp tools/list output too large",
		), nil
	}
	observation := mcpToolsObservation{
		ServerID:        server.ID,
		ServerName:      server.Name,
		ProtocolVersion: info.ProtocolVersion,
		Query:           strings.TrimSpace(args.Query),
		Total:           len(filtered),
		Shown:           len(items),
		Truncated:       truncated || len(items) < len(filtered),
		Tools:           items,
	}
	if observation.Truncated {
		observation.Note = "Output was trimmed to fit the observation budget; narrow with query or inspect fewer tools."
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) listMcpResources(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID string `json:"server_id"`
		Query    string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q was not found. Call mcp_list_servers to see configured servers.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is disabled. Ask the user to enable it in Settings → AI → MCP.", server.Name),
			"mcp server disabled",
		), nil
	}
	listCtx, cancel := context.WithTimeout(ctx, agentMcpListTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(listCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	resources, templates, err := mcpclient.ListResources(listCtx, cfg)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(listCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP resources/list failed for server %q: timed out after %s. Check the server configuration or try again.", server.Name, agentMcpListTimeout),
				"mcp resources/list timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP resources/list failed for server %q: %s. Check the server configuration or ask the user.", server.Name, mcpSafeDetail(err)),
			"mcp resources/list failed",
		), nil
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	matches := func(values ...string) bool {
		if query == "" {
			return true
		}
		for _, value := range values {
			if strings.Contains(strings.ToLower(value), query) {
				return true
			}
		}
		return false
	}
	filteredResources := make([]mcpclient.ResourceInfo, 0, len(resources))
	for _, resource := range resources {
		if matches(resource.URI, resource.Name, resource.Title, resource.Description) {
			filteredResources = append(filteredResources, resource)
		}
	}
	filteredTemplates := make([]mcpclient.ResourceTemplateInfo, 0, len(templates))
	for _, template := range templates {
		if matches(template.URITemplate, template.Name, template.Title, template.Description) {
			filteredTemplates = append(filteredTemplates, template)
		}
	}
	if len(filteredResources) == 0 && len(filteredTemplates) == 0 {
		message := fmt.Sprintf("No resources or resource templates found on MCP server %q.", server.Name)
		if query != "" {
			message = fmt.Sprintf("No resources or resource templates on MCP server %q matched query %q.", server.Name, args.Query)
		}
		return ai.StepResult{Observation: message}, nil
	}
	observation := mcpResourcesObservation{
		ServerID:   server.ID,
		ServerName: server.Name,
		Query:      strings.TrimSpace(args.Query),
		Total:      len(filteredResources) + len(filteredTemplates),
		Resources:  []mcpResourceObservation{},
	}
	limit := agentMcpListTextBytes - 300
	truncated := false
	for _, resource := range filteredResources {
		if len(observation.Resources)+len(observation.ResourceTemplates) >= agentMcpMaxToolsInObservation {
			truncated = true
			break
		}
		item := mcpResourceObservation{
			URI:         truncateRunes(resource.URI, 512),
			Name:        truncateRunes(strings.TrimSpace(resource.Name), 128),
			Title:       truncateRunes(strings.TrimSpace(resource.Title), agentMcpDescriptionRune),
			Description: truncateRunes(strings.TrimSpace(resource.Description), agentMcpDescriptionRune),
			MimeType:    truncateRunes(strings.TrimSpace(resource.MimeType), 128),
		}
		observation.Resources = append(observation.Resources, item)
		encoded, marshalErr := json.Marshal(observation)
		if marshalErr != nil {
			return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", marshalErr)
		}
		if len(encoded) > limit {
			observation.Resources = observation.Resources[:len(observation.Resources)-1]
			truncated = true
			break
		}
	}
	if !truncated {
		for _, template := range filteredTemplates {
			if len(observation.Resources)+len(observation.ResourceTemplates) >= agentMcpMaxToolsInObservation {
				truncated = true
				break
			}
			item := mcpResourceTemplateObservation{
				URITemplate: truncateRunes(template.URITemplate, 512),
				Name:        truncateRunes(strings.TrimSpace(template.Name), 128),
				Title:       truncateRunes(strings.TrimSpace(template.Title), agentMcpDescriptionRune),
				Description: truncateRunes(strings.TrimSpace(template.Description), agentMcpDescriptionRune),
				MimeType:    truncateRunes(strings.TrimSpace(template.MimeType), 128),
			}
			observation.ResourceTemplates = append(observation.ResourceTemplates, item)
			encoded, marshalErr := json.Marshal(observation)
			if marshalErr != nil {
				return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", marshalErr)
			}
			if len(encoded) > limit {
				observation.ResourceTemplates = observation.ResourceTemplates[:len(observation.ResourceTemplates)-1]
				truncated = true
				break
			}
		}
	}
	observation.Shown = len(observation.Resources) + len(observation.ResourceTemplates)
	observation.Truncated = truncated || observation.Shown < observation.Total
	if observation.Shown == 0 {
		return mcpStepFailure(
			fmt.Sprintf("MCP resources/list for server %q returned resources, but none fit the observation budget. Ask the user to inspect the server or read resources individually.", server.Name),
			"mcp resources/list output too large",
		), nil
	}
	if observation.Truncated {
		observation.Note = "Output was trimmed to fit the observation budget; narrow with query or read resources individually."
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) readMcpResource(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID string `json:"server_id"`
		URI      string `json:"uri"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	uri := strings.TrimSpace(args.URI)
	if serverID == "" || uri == "" {
		return ai.StepResult{}, errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is no longer configured; nothing was read. Call mcp_list_servers for the current list.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is disabled. Ask the user to enable it in Settings → AI → MCP.", server.Name),
			"mcp server disabled",
		), nil
	}
	readCtx, cancel := context.WithTimeout(ctx, agentMcpResourceTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(readCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	result, err := mcpclient.ReadResource(readCtx, cfg, uri)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(readCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP resources/read failed for server %q: timed out after %s. Check the server configuration or try again.", server.Name, agentMcpResourceTimeout),
				"mcp resources/read timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP resources/read failed for server %q: %s", server.Name, mcpSafeDetail(err)),
			"mcp resources/read failed",
		), nil
	}
	head := fmt.Sprintf("[MCP server: %s | resource: %s]\n", server.Name, uri)
	text := strings.TrimRight(result.Text, "\n")
	if text == "" {
		text = "(MCP resource returned no text content; binary resources are reported as a marker only)"
	}
	available := agentMcpCallTextBytes - len(head) - 32
	if available < 256 {
		available = 256
	}
	fitted, truncated := truncateTextToBytes(text, available)
	observation := head + fitted
	if truncated {
		observation += "\n[output truncated]"
	}
	return ai.StepResult{Observation: observation}, nil
}

func (executor sessionAgentExecutor) listMcpPrompts(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID string `json:"server_id"`
		Query    string `json:"query"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q was not found. Call mcp_list_servers to see configured servers.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is disabled. Ask the user to enable it in Settings → AI → MCP.", server.Name),
			"mcp server disabled",
		), nil
	}
	listCtx, cancel := context.WithTimeout(ctx, agentMcpListTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(listCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	prompts, err := mcpclient.ListPrompts(listCtx, cfg)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(listCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP prompts/list failed for server %q: timed out after %s. Check the server configuration or try again.", server.Name, agentMcpListTimeout),
				"mcp prompts/list timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP prompts/list failed for server %q: %s. Check the server configuration or ask the user.", server.Name, mcpSafeDetail(err)),
			"mcp prompts/list failed",
		), nil
	}
	query := strings.ToLower(strings.TrimSpace(args.Query))
	filtered := make([]mcpclient.PromptInfo, 0, len(prompts))
	for _, prompt := range prompts {
		if query != "" && !strings.Contains(strings.ToLower(prompt.Name), query) &&
			!strings.Contains(strings.ToLower(prompt.Title), query) &&
			!strings.Contains(strings.ToLower(prompt.Description), query) {
			continue
		}
		filtered = append(filtered, prompt)
	}
	if len(filtered) == 0 {
		message := fmt.Sprintf("No prompts found on MCP server %q.", server.Name)
		if query != "" {
			message = fmt.Sprintf("No prompts on MCP server %q matched query %q.", server.Name, args.Query)
		}
		return ai.StepResult{Observation: message}, nil
	}
	observation := mcpPromptsObservation{
		ServerID:   server.ID,
		ServerName: server.Name,
		Query:      strings.TrimSpace(args.Query),
		Total:      len(filtered),
		Prompts:    []mcpPromptObservation{},
	}
	limit := agentMcpListTextBytes - 300
	truncated := false
	for _, prompt := range filtered {
		if len(observation.Prompts) >= agentMcpMaxToolsInObservation {
			truncated = true
			break
		}
		item := mcpPromptObservation{
			Name:        truncateRunes(strings.TrimSpace(prompt.Name), 128),
			Title:       truncateRunes(strings.TrimSpace(prompt.Title), agentMcpDescriptionRune),
			Description: truncateRunes(strings.TrimSpace(prompt.Description), agentMcpDescriptionRune),
		}
		for _, argument := range prompt.Arguments {
			if len(item.Arguments) >= agentMcpMaxPromptArgs {
				break
			}
			name := truncateRunes(strings.TrimSpace(argument.Name), 128)
			if name == "" {
				continue
			}
			item.Arguments = append(item.Arguments, mcpPromptArgumentObservation{
				Name:        name,
				Description: truncateRunes(strings.TrimSpace(argument.Description), agentMcpDescriptionRune),
				Required:    argument.Required,
			})
		}
		observation.Prompts = append(observation.Prompts, item)
		encoded, marshalErr := json.Marshal(observation)
		if marshalErr != nil {
			return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", marshalErr)
		}
		if len(encoded) > limit {
			observation.Prompts = observation.Prompts[:len(observation.Prompts)-1]
			truncated = true
			break
		}
	}
	observation.Shown = len(observation.Prompts)
	observation.Truncated = truncated || observation.Shown < observation.Total
	if observation.Shown == 0 {
		return mcpStepFailure(
			fmt.Sprintf("MCP prompts/list for server %q returned prompts, but none fit the observation budget. Ask the user to check the server.", server.Name),
			"mcp prompts/list output too large",
		), nil
	}
	if observation.Truncated {
		observation.Note = "Output was trimmed to fit the observation budget; narrow with query or fetch prompts individually."
	}
	encoded, err := json.Marshal(observation)
	if err != nil {
		return ai.StepResult{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.StepResult{Observation: string(encoded)}, nil
}

func (executor sessionAgentExecutor) getMcpPrompt(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID  string            `json:"server_id"`
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	name := strings.TrimSpace(args.Name)
	if serverID == "" || name == "" {
		return ai.StepResult{}, errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is no longer configured; nothing was fetched. Call mcp_list_servers for the current list.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is disabled. Ask the user to enable it in Settings → AI → MCP.", server.Name),
			"mcp server disabled",
		), nil
	}
	getCtx, cancel := context.WithTimeout(ctx, agentMcpResourceTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(getCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	result, err := mcpclient.GetPrompt(getCtx, cfg, name, args.Arguments)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(getCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP prompts/get failed for server %q: timed out after %s. Check the server configuration or try again.", server.Name, agentMcpResourceTimeout),
				"mcp prompts/get timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP prompts/get failed for server %q: %s", server.Name, mcpSafeDetail(err)),
			"mcp prompts/get failed",
		), nil
	}
	head := fmt.Sprintf("[MCP server: %s | prompt: %s]\n", server.Name, name)
	var body strings.Builder
	if description := strings.TrimSpace(result.Description); description != "" {
		body.WriteString("description: ")
		body.WriteString(description)
		body.WriteString("\n\n")
	}
	text := strings.TrimRight(result.Text, "\n")
	if text == "" {
		text = "(MCP prompt returned no text messages)"
	}
	body.WriteString(text)
	available := agentMcpCallTextBytes - len(head) - 32
	if available < 256 {
		available = 256
	}
	fitted, truncated := truncateTextToBytes(body.String(), available)
	observation := head + fitted
	if truncated {
		observation += "\n[output truncated]"
	}
	return ai.StepResult{Observation: observation}, nil
}

func (executor sessionAgentExecutor) callMcpTool(ctx context.Context, request ai.ToolRequest) (ai.StepResult, error) {
	var args struct {
		ServerID  string          `json:"server_id"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.StepResult{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	toolName := strings.TrimSpace(args.Tool)
	if serverID == "" || toolName == "" {
		return ai.StepResult{}, errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q is no longer configured; nothing was called. Call mcp_list_servers for the current list.", serverID),
			"mcp server not found",
		), nil
	}
	if !server.Enabled {
		return mcpStepFailure(
			fmt.Sprintf("MCP server %q was disabled before the call; nothing was called.", server.Name),
			"mcp server disabled",
		), nil
	}
	arguments := bytes.TrimSpace(args.Arguments)
	if len(arguments) == 0 || bytes.Equal(arguments, []byte("null")) {
		arguments = json.RawMessage(`{}`)
	}
	callCtx, cancel := context.WithTimeout(ctx, agentMcpCallTimeout)
	defer cancel()
	cfg, cfgErr := executor.mcpConfigFor(callCtx, server)
	if cfgErr != nil {
		return mcpConfigFailure(server.Name, cfgErr), nil
	}
	result, err := mcpclient.Call(callCtx, cfg, toolName, arguments)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return mcpStepFailure(
				fmt.Sprintf("MCP call %q on server %q timed out after %s. The tool may still have run on the server; check before retrying.", toolName, server.Name, agentMcpCallTimeout),
				"mcp call timed out",
			), nil
		}
		return mcpStepFailure(
			fmt.Sprintf("MCP call %q on server %q failed: %s", toolName, server.Name, mcpSafeDetail(err)),
			"mcp call failed",
		), nil
	}

	head := fmt.Sprintf("[MCP server: %s | tool: %s]\n", server.Name, toolName)
	var body strings.Builder
	if result.IsError {
		body.WriteString("MCP tool reported an error (isError=true).\n")
	}
	text := strings.TrimRight(result.Text, "\n")
	structured := bytes.TrimSpace(result.Structured)
	if len(structured) > 0 {
		var compact bytes.Buffer
		if compactErr := json.Compact(&compact, structured); compactErr == nil {
			structured = compact.Bytes()
		}
	}
	switch {
	case text != "" && len(structured) > 0:
		body.WriteString(text)
		body.WriteString("\nstructured_content:\n")
		body.Write(structured)
	case text != "":
		body.WriteString(text)
	case len(structured) > 0:
		body.WriteString("structured_content:\n")
		body.Write(structured)
	default:
		body.WriteString("(MCP tool returned no output)")
	}
	available := agentMcpCallTextBytes - len(head) - 32
	if available < 256 {
		available = 256
	}
	fitted, truncated := truncateTextToBytes(body.String(), available)
	observation := head + fitted
	if truncated {
		observation += "\n[output truncated]"
	}
	return ai.StepResult{Observation: observation}, nil
}

func (executor sessionAgentExecutor) prepareMcpCall(ctx context.Context, request ai.ToolRequest) (ai.ToolPrep, error) {
	var args struct {
		ServerID  string          `json:"server_id"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := decodeMcpArgs(request.Args, &args); err != nil {
		return ai.ToolPrep{}, err
	}
	serverID := strings.TrimSpace(args.ServerID)
	toolName := strings.TrimSpace(args.Tool)
	if serverID == "" || toolName == "" {
		return ai.ToolPrep{}, errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	arguments := bytes.TrimSpace(args.Arguments)
	if len(arguments) == 0 || bytes.Equal(arguments, []byte("null")) {
		arguments = json.RawMessage(`{}`)
	}
	if len(arguments) == 0 || arguments[0] != '{' || !json.Valid(arguments) {
		return ai.ToolPrep{}, errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	server, ok := executor.findMcpServer(ctx, serverID)
	if !ok {
		return ai.ToolPrep{}, errno.New(errno.CodeNotFound, "ai.mcp.not_found", "")
	}
	if !server.Enabled {
		return ai.ToolPrep{}, errno.New(errno.CodeInvalidArg, "ai.mcp.disabled", "")
	}
	data, err := json.Marshal(struct {
		ServerID   string          `json:"serverId"`
		ServerName string          `json:"serverName"`
		Transport  string          `json:"transport"`
		Tool       string          `json:"tool"`
		Arguments  json.RawMessage `json:"arguments"`
	}{
		ServerID:   server.ID,
		ServerName: server.Name,
		Transport:  server.Transport,
		Tool:       toolName,
		Arguments:  arguments,
	})
	if err != nil {
		return ai.ToolPrep{}, errno.Wrap(errno.CodeUnknown, "ai.agent.tool.encode_failed", err)
	}
	return ai.ToolPrep{
		Preview: ai.ToolPreview{Kind: "mcp_call", Data: data},
		Args:    append(json.RawMessage(nil), request.Args...),
	}, nil
}

func decodeMcpArgs(raw json.RawMessage, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return errno.New(errno.CodeInvalidArg, "ai.agent.tool.invalid_args", "")
	}
	return nil
}

func (executor sessionAgentExecutor) findMcpServer(ctx context.Context, serverID string) (model.AIMcpServer, bool) {
	servers := loadAIMcpServers(ctx, executor.preferences)
	index := aiMcpServerIndexByID(servers, serverID)
	if index < 0 {
		return model.AIMcpServer{}, false
	}
	return servers[index], true
}

func (executor sessionAgentExecutor) mcpConfigFor(ctx context.Context, server model.AIMcpServer) (mcpclient.Config, error) {
	if executor.service != nil {
		return executor.service.aiMcpConfigFor(ctx, server)
	}
	return aiMcpConfig(server), nil
}

func mcpConfigFailure(serverName string, err error) ai.StepResult {
	detail := mcpSafeDetail(err)
	if appErr := errno.Extract(err); appErr != nil {
		detail = appErr.SafeDetail
		if detail == "" {
			detail = appErr.MessageKey
		}
	}
	return mcpStepFailure(
		fmt.Sprintf("MCP server %q is not available: %s. Ask the user to complete OAuth authorization in Settings → AI → MCP.", serverName, detail),
		"mcp oauth unavailable",
	)
}

func mcpStepFailure(observation, failure string) ai.StepResult {
	return ai.StepResult{Observation: observation, Failure: failure}
}
