package main

import (
	"fmt"
	"os"
)

const version = "0.1.0-dev"

func run(args []string) int {
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Printf("dnsbench %s\n", version)
		return 0
	}
	fmt.Println("dnsbench: long-running DNS benchmark & telemetry CLI")
	fmt.Println("Usage: dnsbench [--version]")
	return 0
}

func main() {
	os.Exit(run(os.Args[1:]))
}
