package main

import (
	"os"

	"orbit/internal/cli"
)

// version is set by the Makefile.
var version = "dev"

func main() { os.Exit(cli.Run(os.Args[1:], version)) }
