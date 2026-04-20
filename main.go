package main

import (
	"os"

	"github.com/ccoz/derper/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
