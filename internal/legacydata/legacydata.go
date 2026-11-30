package legacydata

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"changeme/internal/datadir"
)

const (
	StagingDirectoryName = ".legacy-migration"

	ManifestFileName = "manifest.json"

	RecordFileName = "legacy-migration.json"

	LegacyKeyEncodedFileName = "local-data.key"
)

var ErrTargetNotEmpty = errors.New("portable data directory already contains a database")

var ErrStagingEmpty = errors.New("legacy migration staging directory is empty")

type Mode string

const (
	ModePending Mode = "pending"

	ModeImported Mode = "imported"

	ModeAdopted Mode = "adopted"

	ModeSkipped Mode = "skipped"
)

type ProbeFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Detection struct {
	Root string `json:"root"`

	Files []ProbeFile `json:"files"`

	TotalSize int64 `json:"totalSize"`

	Staged bool `json:"staged"`

	Record *Record `json:"record,omitempty"`
}

func (d Detection) Found() bool { return len(d.Files) > 0 }

func (d Detection) NeedsAttention() bool {
	if d.Staged {
		return true
	}
	if !d.Found() {
		return false
	}
	return d.Record == nil
}

type Record struct {
	Mode Mode `json:"mode"`

	Source string `json:"source"`

	At string `json:"at"`

	Files int `json:"files"`

	Skipped []string `json:"skipped,omitempty"`

	KeyImported bool `json:"keyImported,omitempty"`
}

type Options struct {
	DataRoot string

	MarkerPath string

	UserConfigDir func() (string, error)

	Stat    func(string) (os.FileInfo, error)
	ReadDir func(string) ([]os.DirEntry, error)

	Now func() time.Time
}

func (o Options) userConfigDir() func() (string, error) {
	if o.UserConfigDir != nil {
		return o.UserConfigDir
	}
	return os.UserConfigDir
}

func (o Options) stat() func(string) (os.FileInfo, error) {
	if o.Stat != nil {
		return o.Stat
	}
	return os.Stat
}

func (o Options) readDir() func(string) ([]os.DirEntry, error) {
	if o.ReadDir != nil {
		return o.ReadDir
	}
	return os.ReadDir
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

func LegacyRoot(options Options) (string, error) {
	configDir, err := options.userConfigDir()()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(configDir, datadir.RootDirectoryName), nil
}

var probeNames = []string{"qterm.db", "preferences.db", "vault.db"}

func Detect(options Options) (Detection, error) {
	detection := Detection{}
	legacyRoot, legacyErr := LegacyRoot(options)
	if legacyErr == nil && samePath(legacyRoot, options.DataRoot) {

		return detection, nil
	}
	detection.Staged = stagingExists(options.DataRoot, options.stat())
	if record, err := ReadRecord(options.DataRoot); err == nil {
		detection.Record = record
	}
	if legacyErr != nil || legacyRoot == "" {
		return detection, nil
	}
	if _, err := options.stat()(filepath.Join(options.DataRoot, "qterm.db")); err == nil {

		return detection, nil
	}
	info, err := options.stat()(legacyRoot)
	if err != nil || !info.IsDir() {
		return detection, nil
	}
	detection.Root = legacyRoot
	for _, name := range probeNames {
		fileInfo, statErr := options.stat()(filepath.Join(legacyRoot, name))
		if statErr != nil || fileInfo.IsDir() {
			continue
		}
		detection.Files = append(detection.Files, ProbeFile{Name: name, Size: fileInfo.Size()})
		detection.TotalSize += fileInfo.Size()
	}
	return detection, nil
}

func ReadRecord(dataRoot string) (*Record, error) {
	path := filepath.Join(dataRoot, "security", RecordFileName)
	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read migration record %s: %w", path, err)
	}
	var record Record
	if err := json.Unmarshal(content, &record); err != nil {
		return nil, fmt.Errorf("parse migration record %s: %w", path, err)
	}
	return &record, nil
}

func writeRecord(dataRoot string, record Record) error {
	directory := filepath.Join(dataRoot, "security")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create security directory %s: %w", directory, err)
	}
	if record.At == "" {
		record.At = time.Now().UTC().Format(time.RFC3339)
	}
	content, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode migration record: %w", err)
	}
	path := filepath.Join(directory, RecordFileName)
	if err := os.WriteFile(path, append(content, '\n'), 0o600); err != nil {
		return fmt.Errorf("write migration record %s: %w", path, err)
	}
	return nil
}

func Skip(options Options) error {
	return writeRecord(options.DataRoot, Record{
		Mode: ModeSkipped,
		At:   options.now().UTC().Format(time.RFC3339),
	})
}

func Adopt(options Options) error {
	if options.MarkerPath == "" {
		return datadir.ErrInvalidMarkerPath
	}
	legacyRoot, err := LegacyRoot(options)
	if err != nil {
		return err
	}
	info, statErr := options.stat()(legacyRoot)
	if statErr != nil || !info.IsDir() {
		return fmt.Errorf("%w: %s", datadir.ErrPortableMarkerRedirect, legacyRoot)
	}
	if err := datadir.WriteMarkerTarget(options.MarkerPath, legacyRoot); err != nil {
		return err
	}

	if err := writeRecord(legacyRoot, Record{
		Mode:   ModeAdopted,
		Source: legacyRoot,
		At:     options.now().UTC().Format(time.RFC3339),
	}); err != nil {
		return err
	}
	return nil
}

type Collection struct {
	Files   int
	Bytes   int64
	Skipped []string
}

var skipTopLevel = map[string]bool{
	"recordings":                 true,
	"logs":                       true,
	"cli.json":                   true,
	"app-lock.json":              true,
	"qterm-update":               true,
	".qterm-update-pending.json": true,
}

var skipNested = map[string]bool{
	filepath.Join("security", "lifecycle.lock"): true,
}

var skipSuffixes = []string{"-journal"}

func shouldSkip(relative string, isDir bool) bool {
	base := filepath.Base(relative)
	if base == ".DS_Store" || base == ".local-data.key.tmp" {
		return true
	}
	if strings.HasPrefix(base, ".local-data-") && strings.HasSuffix(base, ".tmp") {
		return true
	}
	if !strings.Contains(relative, string(filepath.Separator)) && isDir {
		return skipTopLevel[relative]
	}
	if isDir {

		return skipTopLevel[base]
	}
	if relative == "cli.json" || relative == "app-lock.json" {
		return true
	}
	if skipNested[relative] {
		return true
	}
	for _, suffix := range skipSuffixes {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func sortedEntries(entries []os.DirEntry) []os.DirEntry {
	sorted := append([]os.DirEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name() < sorted[j].Name() })
	return sorted
}

func samePath(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(left); err == nil {
		left = resolved
	}
	if resolved, err := filepath.EvalSymlinks(right); err == nil {
		right = resolved
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func stagingPath(dataRoot string) string {
	return filepath.Join(dataRoot, StagingDirectoryName)
}

func stagingExists(dataRoot string, stat func(string) (os.FileInfo, error)) bool {
	if dataRoot == "" {
		return false
	}
	info, err := stat(stagingPath(dataRoot))
	return err == nil && info.IsDir()
}
