package main

import (
	"os"

	"github.com/henrywang/sidetrack/internal/cli"
)

// version is set when a release is built.
var version = "dev"

func main() { os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr, version)) }
