package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/ack3rs/burnrate/internal/cli"
)

func main() {
	base := filepath.Base(os.Args[0])
	if strings.HasPrefix(base, "burnrate-hook-") {
		cli.HookMain(strings.TrimPrefix(base, "burnrate-hook-"))
		return
	}
	if err := cli.Execute(); err != nil {
		os.Exit(cli.ExitCode(err))
	}
}
