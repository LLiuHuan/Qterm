package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"changeme/internal/errno"
)

type mcpFileTransfer struct {
	service *Service
}

func (t mcpFileTransfer) UploadLocalFile(ctx context.Context, sessionID, localPath, remotePath string) (int64, error) {
	if t.service == nil || t.service.sftp == nil {
		return 0, errno.New(errno.CodeUnsupported, "settings.mcp.error.unavailable", "")
	}
	root, err := t.service.mcpTransferRoot(ctx)
	if err != nil {
		return 0, err
	}
	resolved, err := resolveMCPTransferLocalPath(root, localPath, true)
	if err != nil {
		return 0, err
	}
	return t.service.sftp.AgentUploadLocalFile(ctx, sessionID, resolved, remotePath)
}

func (t mcpFileTransfer) DownloadRemoteFile(ctx context.Context, sessionID, remotePath, localPath string) (int64, error) {
	if t.service == nil || t.service.sftp == nil {
		return 0, errno.New(errno.CodeUnsupported, "settings.mcp.error.unavailable", "")
	}
	root, err := t.service.mcpTransferRoot(ctx)
	if err != nil {
		return 0, err
	}
	resolved, err := resolveMCPTransferLocalPath(root, localPath, false)
	if err != nil {
		return 0, err
	}
	return t.service.sftp.AgentDownloadRemoteFile(ctx, sessionID, remotePath, resolved)
}

func (s *Service) mcpTransferRoot(ctx context.Context) (string, error) {
	if s.mcpAccess == nil {
		return "", errno.New(errno.CodeUnsupported, "settings.mcp.error.unavailable", "")
	}
	policy, err := s.mcpAccess.Policy(ctx)
	if err != nil {
		return "", err
	}
	return resolveMCPTransferRoot(policy.TransferRoot)
}

func resolveMCPTransferRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errno.New(errno.CodeInvalidArg, "settings.mcp.transfer_root.not_configured", "")
	}
	if strings.IndexByte(root, 0) >= 0 || !filepath.IsAbs(root) {
		return "", errno.New(errno.CodeInvalidArg, "settings.mcp.transfer_root.unavailable", "")
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		return "", errno.New(errno.CodeInvalidArg, "settings.mcp.transfer_root.unavailable", "")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errno.New(errno.CodeInvalidArg, "settings.mcp.transfer_root.unavailable", "")
	}
	return resolved, nil
}

func hasParentPathSegment(value string) bool {
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		if part == ".." {
			return true
		}
	}
	return false
}

func pathWithinTransferRoot(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolveMCPTransferLocalPath(root, requested string, mustExist bool) (string, error) {
	realRoot, err := resolveMCPTransferRoot(root)
	if err != nil {
		return "", err
	}
	requested = strings.TrimSpace(requested)
	if requested == "" || strings.IndexByte(requested, 0) >= 0 || hasParentPathSegment(requested) {
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
	}
	candidate := requested
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(realRoot, candidate)
	}
	candidate = filepath.Clean(candidate)
	if !pathWithinTransferRoot(realRoot, candidate) {
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
	}

	if mustExist {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.local_file_not_found", "")
			}
			return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.transfer_stat_failed", "")
		}
		if !pathWithinTransferRoot(realRoot, resolved) {
			return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
		}
		return resolved, nil
	}

	if info, err := os.Lstat(candidate); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.transfer_stat_failed", "")
	}
	parent := filepath.Dir(candidate)
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {

			return candidate, nil
		}
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.transfer_stat_failed", "")
	}
	if !pathWithinTransferRoot(realRoot, resolvedParent) {
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
	}
	final := filepath.Join(resolvedParent, filepath.Base(candidate))
	if !pathWithinTransferRoot(realRoot, final) {
		return "", errno.New(errno.CodeInvalidArg, "ai.agent.tool.path_outside_transfer_root", "")
	}
	return final, nil
}
