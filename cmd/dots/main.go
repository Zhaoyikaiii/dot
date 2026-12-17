package main

import (
	"os"

	"github.com/Zhaoyikaiii/dot/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
