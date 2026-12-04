package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"runtime/debug"

	qtermapp "changeme/internal/app"
	"changeme/internal/datadir"
	"changeme/internal/legacydata"
	"changeme/internal/update"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	defer func() {
		if recovered := recover(); recovered != nil {
			_, _ = fmt.Fprintf(os.Stderr, "qterm: panic: %v\n%s\n", recovered, debug.Stack())
			os.Exit(1)
		}
	}()

	if handled, err := update.RunRelaunchHelperIfRequested(os.Args[1:]); handled {
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "qterm: 重启助手失败：%v\n", err)
			os.Exit(1)
		}
		return
	}

	if handled, err := qtermapp.RunUpdateHelperIfRequested(os.Args[1:]); handled {
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "qterm: 更新助手失败：%v\n", err)
			os.Exit(1)
		}
		return
	}

	if handled, err := legacydata.RunHelper(os.Args[1:]); handled {
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "qterm: 迁移助手失败：%v\n", err)
			os.Exit(1)
		}
		return
	}

	arguments, _ := legacydata.ParseRelaunch(os.Args[1:])
	dataDirectory, _, err := datadir.ParseOverride(arguments)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "qterm: %v\n", err)
		os.Exit(2)
	}
	if err := qtermapp.Run(assets, dataDirectory); err != nil {
		log.Fatal(err)
	}
	_, _ = fmt.Fprintln(os.Stderr, "qterm: 应用主循环已退出（Run 返回 nil）")
}
