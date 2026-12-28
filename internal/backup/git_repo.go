package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	gitRepoDefaultBranch   = "main"
	gitRepoDefaultUsername = "x-access-token"
	gitRepoBackupDir       = "qterm-backup/v1"
	gitRepoCommitName      = "Qterm Backup"
	gitRepoCommitEmail     = "qterm-backup@localhost"
)

type GitRepoStoreOptions struct {
	RepoURL  string
	Branch   string
	Username string
	Token    string
	Root     string
	Binary   string
	TempDir  string
}

type GitRepoStore struct {
	repoURL  string
	branch   string
	username string
	token    string
	root     string
	binary   string
	tempBase string

	mu        sync.Mutex
	batchDir  string
	allowFile bool
}

func validGitRepoURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" || u.User != nil ||
		u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	if u.Path == "" || u.Path == "/" || strings.HasSuffix(u.Path, "/") {
		return false
	}
	for _, seg := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, "\\") {
			return false
		}
	}
	return true
}

func validGitRepoBranch(branch string) bool {
	if len(branch) == 0 || len(branch) > 128 || branch[0] == '-' || strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "//") {
		return false
	}
	for _, seg := range strings.Split(branch, "/") {
		if seg == "" || seg[0] == '.' || seg[0] == '-' || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, ".lock") {
			return false
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

func validGitRepoUsername(username string) bool {
	if len(username) == 0 || len(username) > 128 {
		return false
	}
	for i := 0; i < len(username); i++ {
		c := username[i]
		if c < 0x21 || c > 0x7e || c == ':' {
			return false
		}
	}
	return true
}

func normalizeGitRepoURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func normalizeGitRepoBranch(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return gitRepoDefaultBranch
	}
	return v
}

func normalizeGitRepoUsername(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return gitRepoDefaultUsername
	}
	return v
}

func gitRepoStorageRoot(root string) string {
	root = normalizeS3Prefix(root)
	if root == "" {
		return gitRepoBackupDir
	}
	return path.Join(root, gitRepoBackupDir)
}

func NewGitRepoStore(opts GitRepoStoreOptions) (*GitRepoStore, error) {
	return newGitRepoStore(opts, false)
}

func newGitRepoStore(opts GitRepoStoreOptions, allowFileURL bool) (*GitRepoStore, error) {
	repoURL := normalizeGitRepoURL(opts.RepoURL)
	validURL := validGitRepoURL(repoURL)
	if !validURL && allowFileURL {
		u, err := url.Parse(repoURL)
		validURL = err == nil && u.Scheme == "file" && u.Host == "" && strings.HasPrefix(u.Path, "/") && u.RawQuery == "" && u.Fragment == ""
	}
	if !validURL {
		return nil, ErrInvalidInput
	}
	branch := normalizeGitRepoBranch(opts.Branch)
	username := normalizeGitRepoUsername(opts.Username)
	if !validGitRepoBranch(branch) || !validGitRepoUsername(username) || !validCloudSecret(opts.Token, 4096) ||
		!validateS3Prefix(opts.Root) {
		return nil, ErrInvalidInput
	}
	binary := strings.TrimSpace(opts.Binary)
	if binary == "" {
		binary = "git"
	}
	tempBase := strings.TrimSpace(opts.TempDir)
	if tempBase == "" {
		tempBase = os.TempDir()
	}
	return &GitRepoStore{
		repoURL: repoURL, branch: branch, username: username, token: opts.Token,
		root: gitRepoStorageRoot(opts.Root), binary: binary, tempBase: tempBase, allowFile: allowFileURL,
	}, nil
}

func (s *GitRepoStore) gitEnv() []string {
	encoded := base64.StdEncoding.EncodeToString([]byte(s.username + ":" + s.token))
	env := make([]string, 0, len(os.Environ())+16)
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "GIT_") || key == "SSH_ASKPASS" || key == "SSH_AUTH_SOCK" {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=Authorization: Basic "+encoded,
		"GIT_CONFIG_KEY_1=http.followRedirects",
		"GIT_CONFIG_VALUE_1=false",
		"GIT_AUTHOR_NAME="+gitRepoCommitName,
		"GIT_AUTHOR_EMAIL="+gitRepoCommitEmail,
		"GIT_COMMITTER_NAME="+gitRepoCommitName,
		"GIT_COMMITTER_EMAIL="+gitRepoCommitEmail,
		"LC_ALL=C",
		"LANG=C",
	)
	return env
}

func gitSafeStderrDetail(stderr string, op string) (error, string) {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "authentication failed"), strings.Contains(low, "could not read username"),
		strings.Contains(low, "invalid username or password"), strings.Contains(low, "repository not found"),
		strings.Contains(low, "not authorized"), strings.Contains(low, "permission denied"),
		strings.Contains(low, "access denied"), strings.Contains(low, "returned error: 401"),
		strings.Contains(low, "returned error: 403"):
		return ErrTargetAuth, "git authentication or repository permission failed"
	case gitStderrIsNonFastForward(low):
		return ErrTargetRejected, "git push rejected: remote branch advanced"
	case strings.Contains(low, "protected branch"), strings.Contains(low, "hook declined"):
		return ErrTargetRejected, "git push rejected: protected branch or hook"
	case strings.Contains(low, "failed to push some refs"), strings.Contains(low, "[rejected]"):
		return ErrTargetRejected, "git push rejected: remote branch changed or protected"
	case strings.Contains(low, "does not appear to be a git repository"):
		return ErrTargetRejected, "git remote is not a repository"
	default:
		return ErrTargetTransport, "git " + op + " failed"
	}
}

func gitStderrIsNonFastForward(stderr string) bool {
	low := strings.ToLower(stderr)
	if strings.Contains(low, "protected branch") || strings.Contains(low, "hook declined") {
		return false
	}
	return strings.Contains(low, "non-fast-forward") ||
		strings.Contains(low, "fetch first") ||
		strings.Contains(low, "remote contains work that you do")
}

func (s *GitRepoStore) runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	op := "operation"
	if len(args) > 0 {
		op = args[0]
	}
	filePolicy := "protocol.file.allow=never"
	if s.allowFile {

		filePolicy = "protocol.file.allow=always"
	}
	full := append([]string{"-c", "credential.helper=", "-c", filePolicy}, args...)
	cmd := exec.CommandContext(ctx, s.binary, full...)
	cmd.Dir = dir
	cmd.Env = s.gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.Bytes(), ctxErr
		}
		kind, detail := gitSafeStderrDetail(stderr.String(), op)
		wrapped := withTargetDetail(kind, detail)
		if kind == ErrTargetRejected && gitStderrIsNonFastForward(stderr.String()) {
			return stdout.Bytes(), fmt.Errorf("%w: %w", ErrTargetConcurrentUpdate, wrapped)
		}
		return stdout.Bytes(), wrapped
	}
	return stdout.Bytes(), nil
}

func (s *GitRepoStore) gitCommitAt(ctx context.Context, dir, rev string) (string, bool, error) {
	cmd := exec.CommandContext(ctx, s.binary, "rev-parse", "--verify", "-q", rev)
	cmd.Dir = dir
	cmd.Env = s.gitEnv()
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", false, ctxErr
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", false, nil
		}
		return "", false, newTargetTransportError(err)
	}
	value := strings.TrimSpace(string(out))
	if value == "" {
		return "", false, nil
	}
	return value, true, nil
}

func (s *GitRepoStore) gitChangedFiles(ctx context.Context, dir, from, to string) (map[string]struct{}, error) {
	var out []byte
	var err error
	if from == "" {
		out, err = s.runGit(ctx, dir, "ls-tree", "-r", "--name-only", to)
	} else {
		out, err = s.runGit(ctx, dir, "diff", "--name-only", "--no-renames", from, to)
	}
	if err != nil {
		return nil, err
	}
	changed := make(map[string]struct{})
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			changed[line] = struct{}{}
		}
	}
	return changed, nil
}

func (s *GitRepoStore) gitMutationOverlap(ctx context.Context, dir, base, ours, theirs string) (bool, error) {
	localChanges, err := s.gitChangedFiles(ctx, dir, base, ours)
	if err != nil {
		return true, err
	}
	remoteChanges, err := s.gitChangedFiles(ctx, dir, base, theirs)
	if err != nil {
		return true, err
	}
	for rel := range localChanges {
		if _, exists := remoteChanges[rel]; exists {
			return true, nil
		}
	}
	return false, nil
}

func (s *GitRepoStore) prepareTree(ctx context.Context) (string, error) {
	dir, err := os.MkdirTemp(s.tempBase, "qterm-git-")
	if err != nil {
		return "", newTargetTransportError(err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	if _, err := s.runGit(ctx, dir, "init", "-q"); err != nil {
		return "", err
	}
	if _, err := s.runGit(ctx, dir, "symbolic-ref", "HEAD", "refs/heads/"+s.branch); err != nil {
		return "", err
	}

	if strings.HasPrefix(s.repoURL, "file://") {
		if _, err := s.runGitRaw(ctx, dir, "remote", "add", "origin", s.repoURL); err != nil {
			return "", err
		}
	} else if _, err := s.runGit(ctx, dir, "remote", "add", "origin", s.repoURL); err != nil {
		return "", err
	}
	ref := "refs/heads/" + s.branch
	heads, err := s.runGit(ctx, dir, "ls-remote", "--heads", "origin", ref)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(heads)) != "" {
		if _, err := s.runGit(ctx, dir, "fetch", "-q", "--depth", "1", "origin", ref); err != nil {
			return "", err
		}
		if _, err := s.runGit(ctx, dir, "checkout", "-q", "-B", s.branch, "FETCH_HEAD"); err != nil {
			return "", err
		}
	}
	ok = true
	return dir, nil
}

func (s *GitRepoStore) runGitRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, s.binary, args...)
	cmd.Dir = dir
	cmd.Env = s.gitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return stdout.Bytes(), ctxErr
		}
		kind, detail := gitSafeStderrDetail(stderr.String(), "remote")
		return stdout.Bytes(), withTargetDetail(kind, detail)
	}
	return stdout.Bytes(), nil
}

func (s *GitRepoStore) activeBatchDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.batchDir
}

func (s *GitRepoStore) BeginBatch(ctx context.Context) error {
	s.mu.Lock()
	if s.batchDir != "" {
		s.mu.Unlock()
		return ErrBusy
	}
	s.mu.Unlock()
	dir, err := s.prepareTree(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.batchDir != "" {
		s.mu.Unlock()
		_ = os.RemoveAll(dir)
		return ErrBusy
	}
	s.batchDir = dir
	s.mu.Unlock()
	return nil
}

func (s *GitRepoStore) CommitBatch(ctx context.Context, message string) error {
	dir := s.activeBatchDir()
	if dir == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	s.batchDir = ""
	s.mu.Unlock()
	defer os.RemoveAll(dir)
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.runGit(ctx, dir, "add", "-A"); err != nil {
		return err
	}

	status, statusErr := s.runGit(ctx, dir, "status", "--porcelain")
	if statusErr != nil {
		return statusErr
	}
	if strings.TrimSpace(string(status)) == "" {
		return nil
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "qterm backup"
	}
	if len(msg) > 256 {
		msg = msg[:256]
	}
	if _, err := s.runGit(ctx, dir, "commit", "-q", "-m", msg); err != nil {
		return err
	}
	if _, err := s.runGit(ctx, dir, "push", "-q", "origin", "HEAD:refs/heads/"+s.branch); err != nil {
		return err
	}
	return nil
}

func (s *GitRepoStore) AbortBatch() {
	s.mu.Lock()
	dir := s.batchDir
	s.batchDir = ""
	s.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (s *GitRepoStore) withDir(ctx context.Context, fn func(dir string) error) error {
	if dir := s.activeBatchDir(); dir != "" {
		return fn(dir)
	}
	dir, err := s.prepareTree(ctx)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return fn(dir)
}

func gitRepoRelPath(root, key string) (string, error) {
	rel := key
	if root != "" {
		rel = root + "/" + key
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", ErrInvalidInput
		}
	}
	return rel, nil
}

func resolveGitRepoFile(dir, rel string, mustExist bool) (string, fs.FileInfo, error) {
	parts := strings.Split(rel, "/")
	cur := dir
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				if mustExist {
					return "", nil, ErrObjectNotFound
				}
				return cur, nil, nil
			}
			return "", nil, newTargetTransportError(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, withTargetDetail(ErrTargetRejected, "git repository contains a symlink in backup path")
		}
		if i < len(parts)-1 && !info.IsDir() {
			if mustExist {
				return "", nil, ErrObjectNotFound
			}
			return "", nil, withTargetDetail(ErrTargetRejected, "git backup parent path is not a directory")
		}
		if i == len(parts)-1 {
			return cur, info, nil
		}
	}
	return "", nil, ErrInvalidInput
}

func ensureGitRepoWritePath(dir, rel string) (string, error) {
	parts := strings.Split(rel, "/")
	cur := dir
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		last := i == len(parts)-1
		if os.IsNotExist(err) {
			if last {
				return cur, nil
			}
			if err := os.Mkdir(cur, 0o700); err != nil {
				return "", newTargetTransportError(err)
			}
			continue
		}
		if err != nil {
			return "", newTargetTransportError(err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", withTargetDetail(ErrTargetRejected, "git repository contains a symlink in backup path")
		}
		if last {
			if !info.Mode().IsRegular() {
				return "", withTargetDetail(ErrTargetRejected, "git backup path exists and is not a regular file")
			}
		} else if !info.IsDir() {
			return "", withTargetDetail(ErrTargetRejected, "git backup parent path is not a directory")
		}
	}
	return cur, nil
}

const gitMutationAttempts = 4

func (s *GitRepoStore) mutate(ctx context.Context, fn func(dir string) error, message string) error {
	if dir := s.activeBatchDir(); dir != "" {
		return fn(dir)
	}
	var lastErr error
	for attempt := 0; attempt < gitMutationAttempts; attempt++ {
		retry, err := s.mutateOnce(ctx, fn, message)
		if err == nil {
			return nil
		}
		if !retry || !errors.Is(err, ErrTargetConcurrentUpdate) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

func (s *GitRepoStore) mutateOnce(ctx context.Context, fn func(dir string) error, message string) (bool, error) {
	dir, err := s.prepareTree(ctx)
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	base, hasBase, err := s.gitCommitAt(ctx, dir, "HEAD^{commit}")
	if err != nil {
		return false, err
	}
	if !hasBase {
		base = ""
	}
	if err := fn(dir); err != nil {
		return false, err
	}
	if _, err := s.runGit(ctx, dir, "add", "-A"); err != nil {
		return false, err
	}
	status, err := s.runGit(ctx, dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(status)) == "" {
		return false, nil
	}
	if _, err := s.runGit(ctx, dir, "commit", "-q", "-m", message); err != nil {
		return false, err
	}
	ours, hasOurs, err := s.gitCommitAt(ctx, dir, "HEAD^{commit}")
	if err != nil {
		return false, err
	}
	if !hasOurs {
		return false, withTargetDetail(ErrTargetRejected, "git commit was not created")
	}
	if _, err := s.runGit(ctx, dir, "push", "-q", "origin", "HEAD:refs/heads/"+s.branch); err == nil {
		return false, nil
	} else if !errors.Is(err, ErrTargetConcurrentUpdate) {
		return false, err
	} else {

		if _, fetchErr := s.runGit(ctx, dir, "fetch", "-q", "--depth", "1", "origin", "refs/heads/"+s.branch); fetchErr != nil {
			return false, err
		}
		theirs, hasTheirs, headErr := s.gitCommitAt(ctx, dir, "FETCH_HEAD^{commit}")
		if headErr != nil || !hasTheirs {
			return false, err
		}
		overlap, overlapErr := s.gitMutationOverlap(ctx, dir, base, ours, theirs)
		if overlapErr != nil {
			return false, err
		}
		if overlap {
			return false, err
		}
		return true, err
	}
}

func (s *GitRepoStore) Put(ctx context.Context, key string, data []byte) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return ctx.Err()
		}
		return ErrInvalidInput
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return withTargetDetail(ErrTargetRejected, "git object exceeds size limit")
	}
	rel, err := gitRepoRelPath(s.root, key)
	if err != nil {
		return err
	}
	return s.mutate(ctx, func(dir string) error {
		target, err := ensureGitRepoWritePath(dir, rel)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return newTargetTransportError(err)
		}
		return nil
	}, "qterm backup: put "+key)
}

func (s *GitRepoStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return nil, ctx.Err()
		}
		return nil, ErrInvalidInput
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	rel, err := gitRepoRelPath(s.root, key)
	if err != nil {
		return nil, err
	}
	var out []byte
	err = s.withDir(ctx, func(dir string) error {
		target, info, err := resolveGitRepoFile(dir, rel, true)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrObjectNotFound
		}
		if info.Size() > storeMaxObjectBytes {
			return withTargetDetail(ErrTargetRejected, "git object exceeds size limit")
		}
		data, err := os.ReadFile(target)
		if err != nil {
			if os.IsNotExist(err) {
				return ErrObjectNotFound
			}
			return newTargetTransportError(err)
		}
		if int64(len(data)) > storeMaxObjectBytes {
			return withTargetDetail(ErrTargetRejected, "git object exceeds size limit")
		}
		out = data
		return nil
	})
	return out, err
}

func (s *GitRepoStore) Delete(ctx context.Context, key string) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return ctx.Err()
		}
		return ErrInvalidInput
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	rel, err := gitRepoRelPath(s.root, key)
	if err != nil {
		return err
	}
	return s.mutate(ctx, func(dir string) error {
		target, info, err := resolveGitRepoFile(dir, rel, false)
		if err != nil {
			if errors.Is(err, ErrObjectNotFound) {
				return nil
			}
			return err
		}
		if info == nil {
			return nil
		}
		if !info.Mode().IsRegular() {
			return withTargetDetail(ErrTargetRejected, "git backup path is not a regular file")
		}
		if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
			return newTargetTransportError(err)
		}
		return nil
	}, "qterm backup: delete "+key)
}

func (s *GitRepoStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return nil, ctx.Err()
		}
		return nil, ErrInvalidInput
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	relDir := s.root
	if prefix != "" {
		trimmed := strings.TrimSuffix(prefix, "/")
		relDir, _ = gitRepoRelPath(s.root, trimmed)
	}
	var out []ObjectInfo
	err := s.withDir(ctx, func(dir string) error {
		target, info, err := resolveGitRepoFile(dir, relDir, false)
		if err != nil {
			if errors.Is(err, ErrObjectNotFound) {
				out = []ObjectInfo{}
				return nil
			}
			return err
		}
		if info == nil || !info.IsDir() {
			out = []ObjectInfo{}
			return nil
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return newTargetTransportError(err)
		}
		seen := make(map[string]struct{}, len(entries))
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
				continue
			}
			key := prefix + entry.Name()
			if err := validateObjectKey(key); err != nil {
				continue
			}
			if _, dup := seen[key]; dup {
				return withTargetDetail(ErrTargetRejected, "git repository has duplicate backup names")
			}
			seen[key] = struct{}{}
			st, err := entry.Info()
			if err != nil {
				continue
			}
			out = append(out, ObjectInfo{Key: key, Size: st.Size(), ModTime: st.ModTime().UTC()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ObjectInfo{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (s *GitRepoStore) Test(ctx context.Context) error {
	probe := "qterm-probe-" + gitRepoRandomSuffix()
	if err := s.Put(ctx, probe, []byte("qterm-git-probe")); err != nil {
		return err
	}
	got, err := s.Get(ctx, probe)
	if err != nil || string(got) != "qterm-git-probe" {

		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		_ = s.Delete(cleanupCtx, probe)
		cancel()
		if err != nil {
			return err
		}
		return withTargetDetail(ErrTargetTransport, "git probe readback mismatch")
	}
	if err := s.Delete(ctx, probe); err != nil {
		return err
	}
	return nil
}

var _ Store = (*GitRepoStore)(nil)
var _ BatchStore = (*GitRepoStore)(nil)

func gitRepoUnsupportedError() error {
	return fmt.Errorf("%w: git repository backup target", ErrInvalidInput)
}

func gitRepoRandomSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

var _ = gitRepoCommitEmail
var _ = time.Second
