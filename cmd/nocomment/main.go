package main

import (
	"os"

	"github.com/KarthikGovindan320/nocomment/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
