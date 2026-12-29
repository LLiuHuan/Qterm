package app

import (
	"context"
	"errors"
	"sort"
	"strings"

	"changeme/internal/errno"
	"changeme/internal/mcpaccess"
)

type MCPAccessHostOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Protocol string `json:"protocol"`

	Icon string `json:"icon"`
}

type MCPAccessToolOption struct {
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

type MCPAccessState struct {
	Settings mcpaccess.Settings          `json:"settings"`
	Audit    []mcpaccess.AuditEntry      `json:"audit"`
	Hosts    []MCPAccessHostOption       `json:"hosts"`
	Tools    []MCPAccessToolOption       `json:"tools"`
	Pending  []mcpaccess.PendingApproval `json:"pending"`
}

func (s *Service) MCPAccessState(ctx context.Context) (MCPAccessState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPAccessState{}, err
	}
	return s.buildMCPAccessState(ctx)
}

func (s *Service) buildMCPAccessState(ctx context.Context) (MCPAccessState, error) {
	if s.mcpAccess == nil {
		return MCPAccessState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	current, err := s.mcpAccess.State(ctx)
	if err != nil {
		return MCPAccessState{}, publicMCPAccessError(err)
	}
	hosts := make([]MCPAccessHostOption, 0)
	if s.hosts != nil {
		items, err := s.hosts.ListHosts()
		if err != nil {
			return MCPAccessState{}, publicMCPAccessError(err)
		}
		for _, item := range items {
			hosts = append(hosts, MCPAccessHostOption{
				ID:       item.ID,
				Name:     item.Name,
				Address:  item.Address,
				Protocol: item.Protocol,
				Icon:     item.Icon,
			})
		}
		sort.Slice(hosts, func(i, j int) bool {
			if hosts[i].Name == hosts[j].Name {
				return hosts[i].ID < hosts[j].ID
			}
			return hosts[i].Name < hosts[j].Name
		})
	}
	tools := make([]MCPAccessToolOption, 0)
	for _, item := range mcpaccess.ToolCatalog() {
		tools = append(tools, MCPAccessToolOption{Name: item.Name, ReadOnly: item.ReadOnly})
	}
	return MCPAccessState{
		Settings: current.Settings,
		Audit:    current.Audit,
		Hosts:    hosts,
		Tools:    tools,
		Pending:  s.mcpAccess.PendingApprovals(),
	}, nil
}

func (s *Service) ApplyMCPAccessSettings(ctx context.Context, settings mcpaccess.Settings) (MCPAccessState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPAccessState{}, err
	}
	if s.mcpAccess == nil {
		return MCPAccessState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	if _, err := s.mcpAccess.ApplySettings(ctx, settings); err != nil {
		return MCPAccessState{}, publicMCPAccessError(err)
	}
	return s.buildMCPAccessState(ctx)
}

func (s *Service) ClearMCPAccessAudit(ctx context.Context) (MCPAccessState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPAccessState{}, err
	}
	if s.mcpAccess == nil {
		return MCPAccessState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	if err := s.mcpAccess.ClearAudit(ctx); err != nil {
		return MCPAccessState{}, publicMCPAccessError(err)
	}
	return s.buildMCPAccessState(ctx)
}

func (s *Service) DecideMCPApproval(ctx context.Context, approvalID string, approve bool) (MCPAccessState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPAccessState{}, err
	}
	if s.mcpAccess == nil {
		return MCPAccessState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	approvalID = strings.TrimSpace(approvalID)
	if approvalID == "" {
		return MCPAccessState{}, errno.New(errno.CodeInvalidArg, "settings.mcp.error.approval_required", "")
	}
	if err := s.mcpAccess.DecideApproval(ctx, approvalID, approve); err != nil {
		if errors.Is(err, mcpaccess.ErrApprovalNotFound) {
			return MCPAccessState{}, errno.New(errno.CodeNotFound, "settings.mcp.error.approval_not_found", "")
		}
		return MCPAccessState{}, publicMCPAccessError(err)
	}
	return s.buildMCPAccessState(ctx)
}

func publicMCPAccessError(err error) error {
	if err == nil {
		return nil
	}

	return errno.Wrap(errno.CodeStoreFailed, "settings.mcp.error.generic", err)
}
