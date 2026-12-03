package legacydata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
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
		copied, copyErr := copyFile(target, filepath.Join(source, childRelative), info.Mode().Perm())
		if copyErr != nil {
			return copyErr
		}
		manifest.Files++
		manifest.Bytes += copied
		manifest.Sizes[filepath.ToSlash(childRelative)] = copied
	}
	return nil
}

func copyFile(target, source string, mode os.FileMode) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return 0, fmt.Errorf("create directory for %s: %w", target, err)
	}
	from, err := os.Open(source)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", source, err)
	}
	defer from.Close()

	permissions := os.FileMode(0o600)
	if mode&0o100 != 0 {
		permissions = 0o700
	}
	to, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, permissions)
	if err != nil {
		return 0, fmt.Errorf("create %s: %w", target, err)
	}
	written, copyErr := io.Copy(to, from)
	syncErr := to.Sync()
	closeErr := to.Close()
	if copyErr != nil {
		return 0, fmt.Errorf("copy %s -> %s: %w", source, target, copyErr)
	}
	if syncErr != nil {
		return 0, fmt.Errorf("sync %s: %w", target, syncErr)
	}
	if closeErr != nil {
		return 0, fmt.Errorf("close %s: %w", target, closeErr)
	}
	return written, nil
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
	targetDatabase := filepath.Join(options.DataRoot, "qterm.db")
	if existing, statErr := options.stat()(targetDatabase); statErr == nil {

		if !stagedAlreadyApplied(manifest, existing) {
			return nil, ErrTargetNotEmpty
		}
	}
	moved, moveErr := moveStaged(data, options.DataRoot)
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

func stagedAlreadyApplied(manifest Manifest, target os.FileInfo) bool {
	expected, ok := manifest.Sizes["qterm.db"]
	if !ok {
		return false
	}
	return target.Size() == expected
}

func moveStaged(data, dataRoot string) (int, error) {
	var files []string
	walkErr := filepath.WalkDir(data, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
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
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return moved, fmt.Errorf("create directory for %s: %w", target, err)
		}
		if targetInfo, statErr := os.Lstat(target); statErr == nil {

			sourceInfo, sourceErr := os.Lstat(source)
			if sourceErr == nil && targetInfo.Size() == sourceInfo.Size() {
				_ = os.Remove(source)
				continue
			}
			return moved, fmt.Errorf("%w: %s", ErrTargetNotEmpty, target)
		}
		if err := os.Rename(source, target); err != nil {
			if errors.Is(err, os.ErrNotExist) {

				continue
			}
			return moved, fmt.Errorf("move %s -> %s: %w", source, target, err)
		}
		moved++
	}
	return moved, nil
}
