package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const webView2MinimumVersion = "86.0.616.0"

const webView2ClientStatePrefix = `Software\Microsoft\EdgeUpdate\ClientState\`

var webView2ChannelGUIDs = [...]string{
	"{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
	"{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}",
	"{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}",
	"{65C35B14-6C1D-4122-AC46-7148CC9D6497}",
}

type webView2Version [4]int

func (v webView2Version) String() string {
	parts := make([]string, 0, len(v))
	for _, part := range v {
		parts = append(parts, strconv.Itoa(part))
	}
	return strings.Join(parts, ".")
}

func parseWebView2Version(raw string) (webView2Version, bool) {
	var parsed webView2Version
	parts := strings.Split(strings.TrimSpace(raw), ".")
	if len(parts) != len(parsed) {
		return webView2Version{}, false
	}
	for index, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return webView2Version{}, false
		}
		parsed[index] = value
	}
	return parsed, true
}

func compareWebView2Version(left, right webView2Version) int {
	for index := range left {
		switch {
		case left[index] < right[index]:
			return -1
		case left[index] > right[index]:
			return 1
		}
	}
	return 0
}

func webView2BaseName(path string) string {
	trimmed := strings.TrimRight(path, `\/`)
	if index := strings.LastIndexAny(trimmed, `\/`); index >= 0 {
		return trimmed[index+1:]
	}
	return trimmed
}

func webView2ArchFolder(goarch string) (string, bool) {
	switch goarch {
	case "amd64":
		return "x64", true
	case "386":
		return "x86", true
	case "arm64":
		return "arm64", true
	default:
		return "", false
	}
}

type webView2Install struct {
	Usable bool

	Conclusive bool

	Version string

	DLLPath string

	Reason string
}

func evaluateWebView2Install(value, goarch string, statFile func(string) (os.FileInfo, error)) webView2Install {
	value = strings.TrimSpace(value)
	if value == "" {
		return webView2Install{Conclusive: true, Reason: "注册表里 EBWebView 值为空"}
	}
	base := webView2BaseName(value)
	version, ok := parseWebView2Version(base)
	if !ok {
		return webView2Install{
			Conclusive: true,
			Reason:     fmt.Sprintf("运行时目录名 %q 不是版本号", base),
		}
	}
	minimum, _ := parseWebView2Version(webView2MinimumVersion)
	if compareWebView2Version(version, minimum) < 0 {
		return webView2Install{
			Conclusive: true,
			Version:    version.String(),
			Reason:     fmt.Sprintf("运行时版本 %s 低于要求的 %s", version, minimum),
		}
	}
	arch, ok := webView2ArchFolder(goarch)
	if !ok {
		return webView2Install{
			Conclusive: true,
			Version:    version.String(),
			Reason:     fmt.Sprintf("不支持的架构 %q", goarch),
		}
	}
	dllPath := filepath.Join(value, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
	if statFile != nil {
		if _, err := statFile(dllPath); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return webView2Install{
					Version: version.String(),
					Reason: fmt.Sprintf(
						"运行时文件检查失败，可能缺少运行时文件 %s（读取错误：%v）",
						dllPath,
						err,
					),
				}
			}
			return webView2Install{
				Conclusive: true,
				Version:    version.String(),
				Reason:     fmt.Sprintf("缺少运行时文件 %s", dllPath),
			}
		}
	}
	return webView2Install{
		Usable:     true,
		Conclusive: true,
		Version:    version.String(),
		DLLPath:    dllPath,
	}
}
