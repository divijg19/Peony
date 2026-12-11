package main

import (
	"os"
	"path/filepath"

	"github.com/divijg19/peony/internal/cli"
)

func main() {
	args := os.Args[1:]
	if filepath.Base(os.Args[0]) == "bloom" {
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			args = []string{"help", "tui"}
		} else {
			args = append([]string{"tui"}, args...)
		}
	}
	os.Exit(cli.Run(args))
}
