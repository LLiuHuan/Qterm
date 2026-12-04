//go:build windows

package app

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type webView2Probe struct {
	Usable bool

	Conclusive bool

	Version string

	Reason string
}

func ensureWebView2Available() error {
	probe := probeWebView2Runtime()
	if probe.Usable {
		slog.Info("WebView2 runtime available", "version", probe.Version)
		return nil
	}
	if !probe.Conclusive {
		slog.Warn("WebView2 runtime probe inconclusive, let wails decide", "reason", probe.Reason)
		return nil
	}
	slog.Error("WebView2 runtime unavailable", "version", probe.Version, "reason", probe.Reason)
	reportWebView2Missing(probe)
	return fmt.Errorf("WebView2 运行时不可用：%s", probe.Reason)
}

func probeWebView2Runtime() webView2Probe {
	if _, ok := webView2ArchFolder(runtime.GOARCH); !ok {
		return webView2Probe{Reason: fmt.Sprintf("不支持的架构 %s", runtime.GOARCH)}
	}
	roots := [...]struct {
		name string
		key  registry.Key
	}{
		{"HKLM", registry.LOCAL_MACHINE},
		{"HKCU", registry.CURRENT_USER},
	}
	registered := false
	var last webView2Install
	for _, guid := range webView2ChannelGUIDs {
		keyPath := webView2ClientStatePrefix + guid
		for _, root := range roots {
			value, err := readWebView2InstallRoot(root.key, keyPath)
			if err != nil {
				if errors.Is(err, registry.ErrNotExist) || errors.Is(err, os.ErrNotExist) {

					continue
				}

				return webView2Probe{Reason: fmt.Sprintf("读取%s WebView2 注册表失败：%v", root.name, err)}
			}
			registered = true
			last = evaluateWebView2Install(value, runtime.GOARCH, os.Stat)
			if last.Usable {
				return webView2Probe{Usable: true, Version: last.Version}
			}
			if !last.Conclusive {

				return webView2Probe{Version: last.Version, Reason: last.Reason}
			}
		}
	}
	if !registered {
		return webView2Probe{Conclusive: true, Reason: "注册表里没有任何 WebView2 运行时登记"}
	}
	return webView2Probe{Conclusive: true, Version: last.Version, Reason: last.Reason}
}

func readWebView2InstallRoot(root registry.Key, keyPath string) (string, error) {
	key, err := registry.OpenKey(root, keyPath, registry.READ|registry.WOW64_32KEY)
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := key.Close(); closeErr != nil {
			slog.Debug("close webview2 registry key failed", "error", closeErr)
		}
	}()
	value, _, err := key.GetStringValue("EBWebView")
	if err != nil {
		return "", err
	}
	return value, nil
}

func reportWebView2Missing(probe webView2Probe) {
	archFolder, _ := webView2ArchFolder(runtime.GOARCH)
	lines := []string{
		"Qterm 的界面依赖 Microsoft Edge WebView2 运行时，当前系统上没有检测到可用的版本。",
		"",
		"请安装 Evergreen WebView2 Runtime 后重新打开 Qterm：",
		"https://developer.microsoft.com/microsoft-edge/webview2/",
		"",
		"注意事项：",
		fmt.Sprintf("1. 本程序是 %s 架构，必须安装 %s 版运行时；", runtime.GOARCH, archFolder),
		"2. Windows LTSC / Server 镜像默认不预装 WebView2，需要手动安装；",
		fmt.Sprintf("3. 已装过仍报错时，多半是版本低于 %s 或安装已损坏，重装可解决。", webView2MinimumVersion),
	}
	if probe.Version != "" {
		lines = append(lines, "", "检测到的版本："+probe.Version)
	}
	if probe.Reason != "" {
		lines = append(lines, "检测详情："+probe.Reason)
	}
	lines = append(lines, "", "点击「确定」后 Qterm 将退出。")
	caption, _ := windows.UTF16PtrFromString("Qterm 无法启动：缺少 WebView2 运行时")
	text, _ := windows.UTF16PtrFromString(strings.Join(lines, "\r\n"))
	_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
