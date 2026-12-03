package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	RootDirectoryName = "Qterm"

	PortableDirectoryName = RootDirectoryName

	PortableMarkerName = "portable"

	DataDirectoryFlag = "--data-dir"

	DataDirectoryEnvironment = "QTERM_DATA_DIR"
)

var (
	ErrEmptyOverride = errors.New("data directory override is empty")

	ErrNotAbsolute = errors.New("data directory must be absolute")

	ErrUnsafeRoot = errors.New("data directory points at a protected location")

	ErrPortableCollidesWithProgram = errors.New("portable data directory would replace the program file itself")

	ErrPortableOutsideProgram = errors.New("portable data directory escapes the program directory")

	ErrPortableMarkerRedirect = errors.New("portable marker points at a missing data directory")

	ErrPortableMarkerInvalid = errors.New("portable marker content is invalid")

	ErrInvalidMarkerPath = errors.New("portable marker path is empty")
)

type Kind string

const (
	KindDefault Kind = "default"

	KindFlag Kind = "flag"

	KindEnvironment Kind = "environment"

	KindPortable Kind = "portable"
)

type Resolution struct {
	Root string

	Kind Kind

	Portable bool

	ExecutableDirectory string

	MarkerPath string

	Redirected bool

	MarkerRestored bool

	MarkerCleared bool
}

func DefaultRoot() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(base) == "" {
		return "", errors.New("user config directory is empty")
	}
	return filepath.Join(base, RootDirectoryName), nil
}

func DefaultRootFunc() func() (string, error) {
	return DefaultRoot
}

func RootFunc(root string) func() (string, error) {
	return func() (string, error) { return root, nil }
}

type Options struct {
	Override string

	Environment string

	ExecutablePath string

	UserConfigDir func() (string, error)

	UserHomeDir func() (string, error)

	Stat         func(string) (os.FileInfo, error)
	EvalSymlinks func(string) (string, error)

	Remove func(string) error

	InstallRoots []string
}

func Resolve(options Options) (Resolution, error) {
	userConfigDir := options.UserConfigDir
	if userConfigDir == nil {
		userConfigDir = os.UserConfigDir
	}
	userHomeDir := options.UserHomeDir
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	stat := options.Stat
	if stat == nil {
		stat = os.Stat
	}
	evalSymlinks := options.EvalSymlinks
	if evalSymlinks == nil {
		evalSymlinks = filepath.EvalSymlinks
	}
	remove := options.Remove
	if remove == nil {
		remove = os.Remove
	}

	executablePath := options.ExecutablePath
	if strings.TrimSpace(executablePath) == "" {
		resolved, err := os.Executable()
		if err != nil {
			return Resolution{}, fmt.Errorf("resolve executable path: %w", err)
		}
		executablePath = resolved
	}
	executableDirectory, err := resolveDirectory(filepath.Dir(executablePath), evalSymlinks)
	if err != nil {
		return Resolution{}, fmt.Errorf("resolve executable directory: %w", err)
	}

	home, homeErr := userHomeDir()
	if homeErr != nil {

		home = ""
	}

	markerPath, markerFound := findPortableMarker(executableDirectory, stat)

	installRoots := options.InstallRoots
	if len(installRoots) == 0 {
		installRoots = systemInstallRoots(home)
	}
	markerCleared := false
	if markerFound && isInstallLocation(filepath.Dir(markerPath), installRoots) {
		markerCleared = remove(markerPath) == nil
		markerFound, markerPath = false, ""
	}

	markerRestored := false
	if !markerFound {
		if recovered, ok := recoverPortableMarker(executableDirectory, stat, installRoots); ok {
			markerPath, markerFound, markerRestored = recovered, true, true
		}
	}

	portableBase := executableDirectory
	if markerFound {
		portableBase = filepath.Dir(markerPath)
	}

	switch {
	case strings.TrimSpace(options.Override) != "":
		root, err := normalizeRoot(options.Override, home, evalSymlinks)
		if err != nil {
			return Resolution{}, err
		}
		portable := markerFound && isWithinPortableBase(portableBase, executableDirectory, root)
		return Resolution{
			Root:                root,
			Kind:                KindFlag,
			Portable:            portable,
			ExecutableDirectory: executableDirectory,
			MarkerPath:          markerPathIf(markerFound, markerPath),
			MarkerRestored:      markerRestored,
			MarkerCleared:       markerCleared,
		}, nil

	case strings.TrimSpace(options.Environment) != "":
		root, err := normalizeRoot(options.Environment, home, evalSymlinks)
		if err != nil {
			return Resolution{}, err
		}
		portable := markerFound && isWithinPortableBase(portableBase, executableDirectory, root)
		return Resolution{
			Root:                root,
			Kind:                KindEnvironment,
			Portable:            portable,
			ExecutableDirectory: executableDirectory,
			MarkerPath:          markerPathIf(markerFound, markerPath),
			MarkerRestored:      markerRestored,
			MarkerCleared:       markerCleared,
		}, nil

	case markerFound:

		if target, redirectErr := ReadMarkerTarget(markerPath); redirectErr != nil {
			return Resolution{}, redirectErr
		} else if target != "" {
			root, err := normalizeRoot(target, home, evalSymlinks)
			if err != nil {
				return Resolution{}, err
			}

			if _, statErr := stat(root); statErr != nil {
				return Resolution{}, fmt.Errorf("%w：%s（标记文件 %s）", ErrPortableMarkerRedirect, root, markerPath)
			}
			return Resolution{
				Root:                root,
				Kind:                KindPortable,
				Portable:            true,
				ExecutableDirectory: executableDirectory,
				MarkerPath:          markerPath,
				Redirected:          true,
				MarkerRestored:      markerRestored,
				MarkerCleared:       markerCleared,
			}, nil
		}
		candidate := filepath.Join(portableBase, PortableDirectoryName)

		if collidesWithProgram(executablePath, candidate) {
			return Resolution{}, fmt.Errorf("%w：%s 与数据目录在同一文件夹且大小写不敏感的系统上会被当成同一个路径，请重命名程序文件，或用 %s 指定别处的数据目录",
				ErrPortableCollidesWithProgram, filepath.Base(executablePath), DataDirectoryFlag)
		}
		root, err := normalizeRoot(candidate, home, evalSymlinks)
		if err != nil {
			return Resolution{}, err
		}

		if !isWithin(portableBase, root) {
			return Resolution{}, fmt.Errorf("%w: %s resolves to %s, outside %s",
				ErrPortableOutsideProgram, PortableDirectoryName, root, portableBase)
		}
		return Resolution{
			Root:                root,
			Kind:                KindPortable,
			Portable:            true,
			ExecutableDirectory: executableDirectory,
			MarkerPath:          markerPath,
			MarkerRestored:      markerRestored,
			MarkerCleared:       markerCleared,
		}, nil
	}

	base, err := userConfigDir()
	if err != nil {
		return Resolution{}, fmt.Errorf("resolve user config directory: %w", err)
	}
	if strings.TrimSpace(base) == "" {
		return Resolution{}, errors.New("user config directory is empty")
	}
	root, err := normalizeRoot(filepath.Join(base, RootDirectoryName), home, evalSymlinks)
	if err != nil {
		return Resolution{}, err
	}
	return Resolution{
		Root:                root,
		Kind:                KindDefault,
		ExecutableDirectory: executableDirectory,
		MarkerCleared:       markerCleared,
	}, nil
}

func ParseOverride(args []string) (override string, remaining []string, err error) {
	remaining = make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch {
		case arg == DataDirectoryFlag:
			if index+1 >= len(args) {
				return "", nil, fmt.Errorf("%s requires a value", DataDirectoryFlag)
			}
			override = args[index+1]
			index++
		case strings.HasPrefix(arg, DataDirectoryFlag+"="):
			override = strings.TrimPrefix(arg, DataDirectoryFlag+"=")
		default:
			remaining = append(remaining, arg)
		}
	}
	if override != "" && strings.TrimSpace(override) == "" {
		return "", nil, ErrEmptyOverride
	}
	return override, remaining, nil
}

func EnvironmentOverride() string {
	return os.Getenv(DataDirectoryEnvironment)
}

func ReadMarkerTarget(markerPath string) (string, error) {
	content, err := os.ReadFile(markerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("read portable marker %s: %w", markerPath, err)
	}
	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return "", nil
	}

	line := strings.TrimSpace(strings.SplitN(trimmed, "\n", 2)[0])
	if strings.HasPrefix(line, "#") {
		return "", nil
	}
	if !filepath.IsAbs(line) {
		return "", fmt.Errorf("%w：%q 不是绝对路径（标记文件 %s 应留空，或只写一行绝对路径）", ErrPortableMarkerInvalid, line, markerPath)
	}
	return filepath.Clean(line), nil
}

func WriteMarkerTarget(markerPath, root string) error {
	if strings.TrimSpace(markerPath) == "" {
		return ErrInvalidMarkerPath
	}
	cleaned := strings.TrimSpace(root)
	if cleaned == "" {
		return os.WriteFile(markerPath, nil, 0o644)
	}
	if !filepath.IsAbs(cleaned) {
		return fmt.Errorf("%w: %s", ErrNotAbsolute, cleaned)
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Clean(cleaned)); err == nil {
		cleaned = resolved
	}
	if err := os.WriteFile(markerPath, []byte(filepath.Clean(cleaned)+"\n"), 0o644); err != nil {
		return fmt.Errorf("write portable marker %s: %w", markerPath, err)
	}
	return nil
}

func markerPathIf(found bool, path string) string {
	if !found {
		return ""
	}
	return path
}

func recoverPortableMarker(executableDirectory string, stat func(string) (os.FileInfo, error), installRoots []string) (string, bool) {
	bases := []string{executableDirectory}
	if bundleRoot, ok := macOSBundleRoot(executableDirectory); ok {
		bases = append(bases, bundleRoot)
	}
	for _, base := range bases {

		if isInstallLocation(base, installRoots) {
			continue
		}
		dataRoot := filepath.Join(base, PortableDirectoryName)
		info, err := stat(dataRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		if !hasPortableEvidence(dataRoot, stat) {
			continue
		}
		marker := filepath.Join(base, PortableMarkerName)

		_ = WriteMarkerTarget(marker, "")
		return marker, true
	}
	return "", false
}

var portableEvidenceFiles = []string{"qterm.db", "preferences.db", "cli.json"}

func hasPortableEvidence(dataRoot string, stat func(string) (os.FileInfo, error)) bool {
	for _, name := range portableEvidenceFiles {
		if info, err := stat(filepath.Join(dataRoot, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func findPortableMarker(executableDirectory string, stat func(string) (os.FileInfo, error)) (string, bool) {
	candidates := []string{executableDirectory}
	if bundleRoot, ok := macOSBundleRoot(executableDirectory); ok {
		candidates = append(candidates, bundleRoot)
	}
	for _, directory := range candidates {
		marker := filepath.Join(directory, PortableMarkerName)
		info, err := stat(marker)
		if err == nil && !info.IsDir() {
			return marker, true
		}
	}
	return "", false
}

func macOSBundleRoot(executableDirectory string) (string, bool) {
	cleaned := filepath.Clean(executableDirectory)
	base := filepath.Base(cleaned)
	parent := filepath.Dir(cleaned)

	var contents string
	switch {
	case base == "MacOS":
		contents = parent
	case base == "bin" && filepath.Base(parent) == "Resources":
		contents = filepath.Dir(parent)
	default:
		return "", false
	}
	if filepath.Base(contents) != "Contents" {
		return "", false
	}
	bundle := filepath.Dir(contents)
	if !strings.EqualFold(filepath.Ext(bundle), ".app") {
		return "", false
	}
	return filepath.Dir(bundle), true
}

func normalizeRoot(candidate, home string, evalSymlinks func(string) (string, error)) (string, error) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" {
		return "", ErrEmptyOverride
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("%w: %s", ErrNotAbsolute, trimmed)
	}
	cleaned := filepath.Clean(trimmed)
	root, err := resolveDirectory(cleaned, evalSymlinks)
	if err != nil {
		return "", fmt.Errorf("resolve data directory %s: %w", trimmed, err)
	}
	if isProtectedRoot(root) {
		return "", fmt.Errorf("%w: %s", ErrUnsafeRoot, root)
	}
	if strings.TrimSpace(home) != "" {
		homeRoot, err := resolveDirectory(filepath.Clean(home), evalSymlinks)
		if err == nil && samePath(root, homeRoot) {
			return "", fmt.Errorf("%w: %s", ErrUnsafeRoot, root)
		}
	}
	return root, nil
}

func resolveDirectory(path string, evalSymlinks func(string) (string, error)) (string, error) {
	if path == "" {
		return "", ErrEmptyOverride
	}
	resolved, err := evalSymlinks(path)
	if err == nil {
		return filepath.Clean(resolved), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return filepath.Clean(path), nil
	}
	resolvedParent, parentErr := resolveDirectory(parent, evalSymlinks)
	if parentErr != nil {
		return "", parentErr
	}
	return filepath.Join(resolvedParent, filepath.Base(path)), nil
}

func isProtectedRoot(path string) bool {
	volume := filepath.VolumeName(path)
	remainder := strings.TrimPrefix(path, volume)

	return strings.Trim(remainder, `/\`) == "" || isWindowsVolumeRoot(volume, remainder)
}

func isWindowsVolumeRoot(volume, remainder string) bool {
	if runtime.GOOS != "windows" && volume == "" {
		return false
	}
	return volume != "" && strings.Trim(remainder, `/\`) == ""
}

func isWithin(parent, child string) bool {
	return samePath(parent, child) || isDescendant(parent, child)
}

func isWithinPortableBase(portableBase, executableDirectory, root string) bool {
	if isWithin(portableBase, root) {
		return true
	}
	return samePath(portableBase, executableDirectory) && isWithin(executableDirectory, root)
}

func isDescendant(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	if relative == "." || strings.HasPrefix(relative, "..") {
		return false
	}
	return !filepath.IsAbs(relative)
}

func collidesWithProgram(executablePath, dataRoot string) bool {
	if strings.TrimSpace(executablePath) == "" || strings.TrimSpace(dataRoot) == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(executablePath), filepath.Clean(dataRoot))
}

func samePath(left, right string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
	}
	return filepath.Clean(left) == filepath.Clean(right)
}
