package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed memory-scripts/*
var memoryScripts embed.FS

func (c *client) cmdMemory(args []string) error {
	if len(args) == 0 {
		return usageError("memory: expects collect or scripts")
	}
	switch args[0] {
	case "collect":
		if len(args) != 1 {
			return usageError("memory collect: unexpected arguments")
		}
		raw, err := c.call(http.MethodPost, "/v1/memory/collect", nil)
		if err != nil {
			return err
		}
		if !json.Valid(raw) {
			return fmt.Errorf("decode memory collection: invalid JSON response")
		}
		c.print(raw, func() {
			fmt.Fprintln(c.stdout, "memory collection complete")
		})
		return nil
	case "scripts":

		return runMemoryScripts(args[1:], c.stdout, c.stderr)
	default:
		return usageError(fmt.Sprintf("memory: unknown subcommand %q (use collect or scripts)", args[0]))
	}
}

func memoryScriptFilesFor(goos string) ([]string, error) {
	switch goos {
	case "windows":
		return []string{"windows.ps1", "windows.cmd", "README.md"}, nil
	case "darwin":
		return []string{"macos.sh", "README.md"}, nil
	case "linux":
		return []string{"linux.sh", "README.md"}, nil
	default:
		return nil, fmt.Errorf("memory scripts: unsupported platform %q", goos)
	}
}

func runMemoryScripts(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("memory scripts", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	output := fs.String("output", "", "directory to export scripts into")
	if err := fs.Parse(args); err != nil {
		return usageError(fmt.Sprintf("memory scripts: %v", err))
	}
	if fs.NArg() != 0 {
		return usageError("memory scripts: unexpected arguments")
	}
	if strings.TrimSpace(*output) == "" {
		return usageError("memory scripts: --output requires a directory")
	}

	names, err := memoryScriptFilesFor(runtime.GOOS)
	if err != nil {
		return err
	}
	outputDir := filepath.Clean(*output)
	if err := ensureMemoryScriptOutputDir(outputDir); err != nil {
		return err
	}

	contents := make(map[string][]byte, len(names))
	for _, name := range names {
		target := filepath.Join(outputDir, name)
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("memory scripts: refusing to overwrite %s", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("memory scripts: inspect %s: %w", target, err)
		}
		data, err := memoryScripts.ReadFile("memory-scripts/" + name)
		if err != nil {
			return fmt.Errorf("memory scripts: read embedded %s: %w", name, err)
		}
		contents[name] = data
	}

	for _, name := range names {
		target := filepath.Join(outputDir, name)
		mode := os.FileMode(0o644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return fmt.Errorf("memory scripts: create %s: %w", target, err)
		}
		if _, err := file.Write(contents[name]); err != nil {
			_ = file.Close()
			_ = os.Remove(target)
			return fmt.Errorf("memory scripts: write %s: %w", target, err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(target)
			return fmt.Errorf("memory scripts: close %s: %w", target, err)
		}
		fmt.Fprintln(stdout, target)
	}
	return nil
}

func ensureMemoryScriptOutputDir(path string) error {
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("memory scripts: output path is not a directory: %s", path)
		}
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("memory scripts: inspect output path %s: %w", path, err)
	default:
		if err := os.MkdirAll(path, 0o755); err != nil {
			return fmt.Errorf("memory scripts: create output directory %s: %w", path, err)
		}
		return nil
	}
}
