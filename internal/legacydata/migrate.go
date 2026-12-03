package legacydata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"changeme/internal/security"
)

const stagingDataDirectoryName = "data"

type Manifest struct {
	Source string `json:"source"`

	CreatedAt string `json:"createdAt"`

	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`

	KeyImported bool `json:"keyImported"`

	Skipped []string `json:"skipped,omitempty"`

	Sizes map[string]int64 `json:"sizes,omitempty"`

	Hashes map[string]string `json:"hashes,omitempty"`
}

func Stage(ctx context.Context, options Options, legacyKey func(context.Context, string) ([]byte, error)) (Manifest, error) {

	if _, err := options.stat()(filepath.Join(options.DataRoot, "qterm.db")); err == nil {
		return Manifest{}, ErrTargetNotEmpty
	}
	detection, err := Detect(options)
	if err != nil {
		return Manifest{}, err
	}
	if !detection.Found() {
		legacyRoot, rootErr := LegacyRoot(options)
		if rootErr != nil {
			return Manifest{}, rootErr
		}
		return Manifest{}, fmt.Errorf("%w: %s", os.ErrNotExist, legacyRoot)
	}
	staging := stagingPath(options.DataRoot)
	if err := os.RemoveAll(staging); err != nil {
		return Manifest{}, fmt.Errorf("reset staging directory %s: %w", staging, err)
	}
	destination := filepath.Join(staging, stagingDataDirectoryName)
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("create staging directory %s: %w", destination, err)
	}
	manifest := Manifest{
		Source:    detection.Root,
		CreatedAt: options.now().UTC().Format(time.RFC3339),
		Sizes:     make(map[string]int64, len(applyOrder)),
		Hashes:    make(map[string]string, len(applyOrder)),
	}
	if err := copyTree(destination, detection.Root, "", &manifest, options); err != nil {
		return Manifest{}, err
	}
	if legacyKey != nil {
		dek, keyErr := legacyKey(ctx, detection.Root)
		switch {
		case keyErr == nil && len(dek) > 0:
			if writeErr := writeStagedKey(destination, dek); writeErr != nil {
				return Manifest{}, writeErr
			}
			if err := recordStagedFile(&manifest, destination, filepath.Join("security", LegacyKeyEncodedFileName)); err != nil {
				return Manifest{}, err
			}
			manifest.KeyImported = true
		case keyErr == nil:

		default:

			manifest.KeyImported = false
		}
	}
	if manifest.Files == 0 {
		_ = os.RemoveAll(staging)
		return Manifest{}, ErrStagingEmpty
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Manifest{}, fmt.Errorf("encode migration manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(staging, ManifestFileName), append(encoded, '\n'), 0o600); err != nil {
		return Manifest{}, fmt.Errorf("write migration manifest: %w", err)
	}
	return manifest, nil
}

func writeStagedKey(destination string, dek []byte) error {
	directory := filepath.Join(destination, "security")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create staged security directory %s: %w", directory, err)
	}

	encoded, err := security.EncodeDataKey(dek)
	if err != nil {
		return err
	}
	path := filepath.Join(directory, LegacyKeyEncodedFileName)
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return fmt.Errorf("write staged data key %s: %w", path, err)
	}
	return nil
}

func copyTree(destination, source, relative string, manifest *Manifest, options Options) error {
	entries, err := options.readDir()(filepath.Join(source, relative))
	if err != nil {
		return fmt.Errorf("read %s: %w", filepath.Join(source, relative), err)
	}
	for _, entry := range sortedEntries(entries) {
		name := entry.Name()
		childRelative := filepath.Join(relative, name)
		if relative == "" && (skipTopLevel[name] || name == "cli.json" || name == "app-lock.json") {
			manifest.Skipped = append(manifest.Skipped, name)
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return fmt.Errorf("stat %s: %w", filepath.Join(source, childRelative), infoErr)
		}
		if shouldSkip(childRelative, info.IsDir()) {
			if relative == "" {
				manifest.Skipped = append(manifest.Skipped, name)
			}
			continue
		}
		target := filepath.Join(destination, childRelative)
		if info.IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return fmt.Errorf("create directory %s: %w", target, err)
			}
			if err := copyTree(destination, source, childRelative, manifest, options); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {

			continue
		}
		if isIgnorableAppleDouble(entry, filepath.Join(source, childRelative)) {

			continue
		}
		copied, digest, copyErr := copyFile(target, filepath.Join(source, childRelative), info.Mode().Perm())
		if copyErr != nil {
			return copyErr
		}
		manifest.Files++
		manifest.Bytes += copied
		relativePath := filepath.ToSlash(childRelative)
		manifest.Sizes[relativePath] = copied
		manifest.Hashes[relativePath] = digest
	}
	return nil
}

func copyFile(target, source string, mode os.FileMode) (int64, string, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return 0, "", fmt.Errorf("create directory for %s: %w", target, err)
	}
	from, err := os.Open(source)
	if err != nil {
		return 0, "", fmt.Errorf("open %s: %w", source, err)
	}
	defer from.Close()

	permissions := os.FileMode(0o600)
	if mode&0o100 != 0 {
		permissions = 0o700
	}
	to, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, permissions)
	if err != nil {
		return 0, "", fmt.Errorf("create %s: %w", target, err)
	}
	digest := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(to, digest), from)
	syncErr := to.Sync()
	closeErr := to.Close()
	if copyErr != nil {
		return 0, "", fmt.Errorf("copy %s -> %s: %w", source, target, copyErr)
	}
	if syncErr != nil {
		return 0, "", fmt.Errorf("sync %s: %w", target, syncErr)
	}
	if closeErr != nil {
		return 0, "", fmt.Errorf("close %s: %w", target, closeErr)
	}
	return written, hex.EncodeToString(digest.Sum(nil)), nil
}

func recordStagedFile(manifest *Manifest, destination, relative string) error {
	path := filepath.Join(destination, filepath.FromSlash(relative))
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("stat staged file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("staged file %s is not regular", path)
	}
	digest, err := hashRegularFile(path)
	if err != nil {
		return fmt.Errorf("hash staged file %s: %w", path, err)
	}
	key := filepath.ToSlash(relative)
	manifest.Sizes[key] = info.Size()
	manifest.Hashes[key] = digest
	return nil
}

func hashRegularFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

var applyOrder = []string{
	"qterm.db-wal", "qterm.db-shm", "qterm.db",
	"preferences.db-wal", "preferences.db-shm", "preferences.db",
	"vault.db-wal", "vault.db-shm", "vault.db",
}

func ApplyPending(options Options) (*Record, error) {
	staging := stagingPath(options.DataRoot)
	if !stagingExists(options.DataRoot, options.stat()) {
		return nil, nil
	}
	data := filepath.Join(staging, stagingDataDirectoryName)
	manifest, err := readManifest(staging)
	if err != nil {
		return nil, err
	}
	if err := preflightStaged(manifest, data, options.DataRoot); err != nil {
		return nil, err
	}
	moved, moveErr := moveStaged(data, options.DataRoot, manifest)
	if moveErr != nil {
		return nil, moveErr
	}
	record := Record{
		Mode:        ModeImported,
		Source:      manifest.Source,
		At:          options.now().UTC().Format(time.RFC3339),
		Files:       moved,
		Skipped:     manifest.Skipped,
		KeyImported: manifest.KeyImported,
	}
	if err := writeRecord(options.DataRoot, record); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(staging); err != nil {
		return nil, fmt.Errorf("remove staging directory %s: %w", staging, err)
	}
	return &record, nil
}

func readManifest(staging string) (Manifest, error) {
	content, err := os.ReadFile(filepath.Join(staging, ManifestFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, nil
		}
		return Manifest{}, fmt.Errorf("read migration manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(content, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse migration manifest: %w", err)
	}
	return manifest, nil
}

func preflightStaged(manifest Manifest, data, dataRoot string) error {
	if len(manifest.Hashes) == 0 {
		if _, err := os.Lstat(filepath.Join(dataRoot, "qterm.db")); err == nil {
			return fmt.Errorf("%w: %s", ErrTargetNotEmpty, filepath.Join(dataRoot, "qterm.db"))
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat target database: %w", err)
		}
		return preflightLegacyFiles(data, dataRoot)
	}
	if err := preflightManagedTargets(manifest, dataRoot); err != nil {
		return err
	}

	actual, err := stagedFiles(data)
	if err != nil {
		return err
	}
	for relative := range actual {
		if _, ok := manifest.Hashes[relative]; !ok {
			return fmt.Errorf("%w: unexpected staged file %s", ErrTargetNotEmpty, relative)
		}
	}
	for relative, expected := range manifest.Hashes {
		clean, err := cleanRelativePath(relative)
		if err != nil {
			return err
		}
		source := filepath.Join(data, clean)
		target := filepath.Join(dataRoot, clean)
		sourceInfo, sourceErr := os.Lstat(source)
		targetInfo, targetErr := os.Lstat(target)
		switch {
		case sourceErr == nil:
			if !sourceInfo.Mode().IsRegular() {
				return fmt.Errorf("%w: staged file %s is not regular", ErrTargetNotEmpty, relative)
			}
			actualDigest, hashErr := hashRegularFile(source)
			if hashErr != nil {
				return fmt.Errorf("hash staged file %s: %w", source, hashErr)
			}
			if actualDigest != expected {
				return fmt.Errorf("%w: staged file %s changed", ErrTargetNotEmpty, relative)
			}
			if targetErr == nil {
				if err := verifyTargetFile(target, targetInfo, expected); err != nil {
					return err
				}
			} else if !errors.Is(targetErr, os.ErrNotExist) {
				return fmt.Errorf("stat target file %s: %w", target, targetErr)
			}
		case errors.Is(sourceErr, os.ErrNotExist):

			if targetErr != nil {
				if errors.Is(targetErr, os.ErrNotExist) {
					return fmt.Errorf("%w: staged file %s is missing", ErrTargetNotEmpty, relative)
				}
				return fmt.Errorf("stat target file %s: %w", target, targetErr)
			}
			if err := verifyTargetFile(target, targetInfo, expected); err != nil {
				return err
			}
		default:
			return fmt.Errorf("stat staged file %s: %w", source, sourceErr)
		}
	}
	return nil
}

func preflightManagedTargets(manifest Manifest, dataRoot string) error {
	for _, relative := range append([]string{filepath.Join("security", LegacyKeyEncodedFileName)}, applyOrder...) {
		target := filepath.Join(dataRoot, relative)
		if _, err := os.Lstat(target); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat target file %s: %w", target, err)
		}
		expected, ok := manifest.Hashes[filepath.ToSlash(relative)]
		if !ok || expected == "" {
			return fmt.Errorf("%w: target %s is outside staged manifest", ErrTargetNotEmpty, target)
		}
	}
	return nil
}

func preflightLegacyFiles(data, dataRoot string) error {
	if err := preflightLegacyTarget(dataRoot); err != nil {
		return err
	}
	files, err := stagedFiles(data)
	if err != nil {
		return err
	}
	for relative := range files {
		target := filepath.Join(dataRoot, filepath.FromSlash(relative))
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%w: %s", ErrTargetNotEmpty, target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat target file %s: %w", target, err)
		}
	}
	return nil
}

func preflightLegacyTarget(dataRoot string) error {
	staging := stagingPath(dataRoot)
	walkErr := filepath.WalkDir(dataRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dataRoot {
			return nil
		}
		if path == staging {
			return filepath.SkipDir
		}

		if isIgnorableAppleDouble(entry, path) {
			return nil
		}
		relative, relErr := filepath.Rel(dataRoot, path)
		if relErr != nil {
			return relErr
		}
		if skipTopLevel[relative] || shouldSkip(relative, entry.IsDir()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		return fmt.Errorf("%w: target already contains %s", ErrTargetNotEmpty, path)
	})
	if walkErr != nil {
		return fmt.Errorf("scan target data root: %w", walkErr)
	}
	return nil
}

func isAppleDoubleMetadata(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	var header [8]byte
	_, readErr := io.ReadFull(file, header[:])
	closeErr := file.Close()
	return readErr == nil && closeErr == nil && header == [8]byte{0, 5, 22, 7, 0, 2, 0, 0}
}

func isIgnorableAppleDouble(entry os.DirEntry, path string) bool {
	if entry.IsDir() || !strings.HasPrefix(entry.Name(), "._") {
		return false
	}
	return isAppleDoubleMetadata(path)
}

func stagedFiles(data string) (map[string]struct{}, error) {
	files := make(map[string]struct{})
	walkErr := filepath.WalkDir(data, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if isIgnorableAppleDouble(entry, path) {

			return nil
		}
		relative, relErr := filepath.Rel(data, path)
		if relErr != nil {
			return relErr
		}
		clean, cleanErr := cleanRelativePath(filepath.ToSlash(relative))
		if cleanErr != nil {
			return cleanErr
		}
		info, infoErr := os.Lstat(path)
		if infoErr != nil {
			return infoErr
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: staged file %s is not regular", ErrTargetNotEmpty, relative)
		}
		files[filepath.ToSlash(clean)] = struct{}{}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("scan staging directory: %w", walkErr)
	}
	return files, nil
}

func cleanRelativePath(relative string) (string, error) {
	path := filepath.Clean(filepath.FromSlash(relative))
	if path == "." || filepath.IsAbs(path) || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: invalid staged path %q", ErrTargetNotEmpty, relative)
	}
	return path, nil
}

func verifyTargetFile(path string, info os.FileInfo, expected string) error {
	if info == nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: target %s is not a regular file", ErrTargetNotEmpty, path)
	}
	actual, err := hashRegularFile(path)
	if err != nil {
		return fmt.Errorf("hash target file %s: %w", path, err)
	}
	if actual != expected {
		return fmt.Errorf("%w: target file %s does not match staged data", ErrTargetNotEmpty, path)
	}
	return nil
}

func moveStaged(data, dataRoot string, manifest Manifest) (int, error) {
	var files []string
	walkErr := filepath.WalkDir(data, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if isIgnorableAppleDouble(entry, path) {

			return nil
		}
		relative, relErr := filepath.Rel(data, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, relative)
		return nil
	})
	if walkErr != nil {
		return 0, fmt.Errorf("scan staging directory: %w", walkErr)
	}
	rank := func(relative string) int {
		for index, name := range applyOrder {
			if filepath.Clean(relative) == name {
				return index
			}
		}
		return len(applyOrder) + 1
	}
	sort.SliceStable(files, func(i, j int) bool {
		left, right := rank(files[i]), rank(files[j])
		if left != right {
			return left < right
		}
		return files[i] < files[j]
	})
	moved := 0
	for _, relative := range files {
		source := filepath.Join(data, relative)
		target := filepath.Join(dataRoot, relative)
		if err := ensureTargetParent(dataRoot, relative); err != nil {
			return moved, fmt.Errorf("create directory for %s: %w", target, err)
		}
		expected := manifest.Hashes[filepath.ToSlash(relative)]
		sourceInfo, sourceErr := os.Lstat(source)
		if errors.Is(sourceErr, os.ErrNotExist) {
			continue
		}
		if sourceErr != nil {
			return moved, fmt.Errorf("stat staged file %s: %w", source, sourceErr)
		}
		if !sourceInfo.Mode().IsRegular() {
			return moved, fmt.Errorf("%w: staged file %s is not regular", ErrTargetNotEmpty, source)
		}
		if expected != "" {
			actual, hashErr := hashRegularFile(source)
			if hashErr != nil {
				return moved, fmt.Errorf("hash staged file %s: %w", source, hashErr)
			}
			if actual != expected {
				return moved, fmt.Errorf("%w: staged file %s changed", ErrTargetNotEmpty, source)
			}
		}
		if targetInfo, statErr := os.Lstat(target); statErr == nil {
			if expected == "" {
				return moved, fmt.Errorf("%w: %s", ErrTargetNotEmpty, target)
			}
			if err := verifyTargetFile(target, targetInfo, expected); err != nil {
				return moved, err
			}
			if err := os.Remove(source); err != nil {
				return moved, fmt.Errorf("remove duplicate staged file %s: %w", source, err)
			}
			continue
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return moved, fmt.Errorf("stat target file %s: %w", target, statErr)
		}

		moveErr := renameNoReplace(source, target)
		if errors.Is(moveErr, errors.ErrUnsupported) {
			moveErr = copyStagedNoReplace(source, target, expected)
		}
		if err := moveErr; err != nil {
			if errors.Is(err, os.ErrExist) {
				if expected == "" {
					return moved, fmt.Errorf("%w: %s", ErrTargetNotEmpty, target)
				}
				info, statErr := os.Lstat(target)
				if statErr != nil {
					return moved, fmt.Errorf("stat target file %s: %w", target, statErr)
				}
				if verifyErr := verifyTargetFile(target, info, expected); verifyErr != nil {
					return moved, verifyErr
				}
				if removeErr := os.Remove(source); removeErr != nil {
					return moved, fmt.Errorf("remove duplicate staged file %s: %w", source, removeErr)
				}
				continue
			}
			return moved, fmt.Errorf("move staged file %s -> %s: %w", source, target, err)
		}
		moved++
	}
	return moved, nil
}

func ensureTargetParent(dataRoot, relative string) error {
	rootInfo, err := os.Lstat(dataRoot)
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: data root is not a real directory", ErrTargetNotEmpty)
	}
	parent := filepath.Dir(filepath.Join(dataRoot, relative))
	relativeParent, err := filepath.Rel(dataRoot, parent)
	if err != nil {
		return err
	}
	if relativeParent == "." {
		return nil
	}
	current := dataRoot
	for _, part := range strings.Split(relativeParent, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if errors.Is(statErr, os.ErrNotExist) {
			if mkdirErr := os.Mkdir(current, 0o700); mkdirErr != nil && !errors.Is(mkdirErr, os.ErrExist) {
				return mkdirErr
			}
			info, statErr = os.Lstat(current)
		}
		if statErr != nil {
			return statErr
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: target parent %s is not a real directory", ErrTargetNotEmpty, current)
		}
	}
	return nil
}
