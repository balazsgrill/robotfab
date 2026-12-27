package main

import (
	"os"

	"github.com/robotfab/robotfab/internal/cli"
	"github.com/robotfab/robotfab/internal/mcp"
)

func main() {
	code := cli.Run(os.Args[1:], os.Stdout, os.Stderr, func() error {
		return mcp.NewServer(os.Stdin, os.Stdout).Serve()
	})
	os.Exit(code)
}
