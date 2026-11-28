package main

import (
	"fmt"
	"io"
	"os"
)

const version = "0.1.0-dev"

func run(args []string) int {
	return runWithIO(args, os.Stdout, os.Stderr)
}

func runWithIO(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "--version", "-v":
			fmt.Fprintf(stdout, "dnsbench %s\n", version)
			return 0
		case "run":
			return runDaemon(args[1:], stdout, stderr)
		case "report":
			return runReport(args[1:], stdout, stderr)
		case "export":
			return runExport(args[1:], stdout, stderr)
		case "serve":
			return runServe(args[1:], stdout, stderr)
		case "--help", "-h", "help":
			printUsage(stdout)
			return 0
		}
	}
	printUsage(stdout)
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "dnsbench: long-running DNS benchmark & telemetry CLI")
	fmt.Fprintln(w, "Usage: dnsbench [--version] <command> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  run       Run continuous DNS and GeoDNS probe daemon")
	fmt.Fprintln(w, "  report    Aggregate probe samples from SQLite and print statistics")
	fmt.Fprintln(w, "  export    Export probe or GeoDNS samples as CSV or JSON")
	fmt.Fprintln(w, "  serve     Start local HTTP dashboard and JSON API")
}

func main() {
	os.Exit(run(os.Args[1:]))
}
