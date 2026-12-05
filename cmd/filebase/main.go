package main

import (
	"os"

	"filebase/internal/cli"
)

func main() {
	code, err := cli.Execute(os.Args[1:], os.Stdin, os.Stdout)
	if err != nil {
		os.Exit(1)
	}
	os.Exit(code)
}
