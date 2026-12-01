// Command scout — fast, token-efficient codebase navigation for MCP clients.
package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

const usage = `scout — fast, token-efficient codebase navigation for MCP clients

Usage:
  scout <command> [flags]

Commands:
  init     Bootstrap scout in a new project (interactive TUI)
  index    Build or update the symbol index
  reindex  Incrementally reindex specific files
  serve    Run the MCP server over stdio
  navigation observe  Classify one structured read event from stdin
  stats    Summarize local navigation telemetry as JSON
  session-stats  Summarize Scout session telemetry as JSON
  doctor   Check repository, tooling, index, client, and telemetry health
  viz      Output a call graph subgraph as Graphviz DOT

Run 'scout <command> --help' for command-specific flags.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "init":
		cmdInit(args)
	case "index":
		cmdIndex(args)
	case "reindex":
		cmdReindex(args)
	case "serve":
		cmdServe(args)
	case "navigation":
		if len(args) == 0 || args[0] != "observe" {
			fmt.Fprintln(os.Stderr, "scout navigation: expected subcommand observe")
			os.Exit(2)
		}
		cmdNavigationObserve(args[1:])
	case "stats":
		cmdStats(args)
	case "session-stats":
		cmdSessionStats(args)
	case "doctor":
		cmdDoctor(args)
	case "viz":
		cmdViz(args)
	case "help", "--help", "-h":
		fmt.Fprint(os.Stderr, usage)
	default:
		fmt.Fprintf(os.Stderr, "scout: unknown command %q\n\n%s", cmd, usage)
		os.Exit(1)
	}
}

// parseTSCommand splits a ts-command flag value like "node /path/to/cli.js"
// into the binary and extra args.
func parseTSCommand(cmd string) (string, []string) {
	return parseCommand(cmd, "ts-callgraph")
}

// parseCSCommand splits a cs-command flag value such as
// "csharp-callgraph --property EnableWindowsTargeting=true" into the binary
// and extra args, so tool flags need no Scout flag of their own.
func parseCSCommand(cmd string) (string, []string) {
	return parseCommand(cmd, "csharp-callgraph")
}

func parseCommand(cmd, fallback string) (string, []string) {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return fallback, nil
	}
	return parts[0], parts[1:]
}

func newLogger(debug bool) *slog.Logger {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}
