package main

import (
	"fmt"
	"os"

	"archery-desktop/internal/mcpcli"
)

var version = "dev"

func main() {
	if err := mcpcli.Run(version, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
