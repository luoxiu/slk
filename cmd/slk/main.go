// Command slk reads and writes Slack from the command line, with the
// user's own Slack session. Its commands are in agentcmd*.go.
package main

import (
	"fmt"
	"os"

	"github.com/luoxiu/slk/internal/debuglog"
	versionpkg "github.com/luoxiu/slk/internal/version"
)

// Build-time version info, injected via -ldflags by scripts/agent-release.sh.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	dropLeakyEnv()

	// SLK_DEBUG=1 writes slk-debug.log in the current directory; without
	// it the standard logger is silenced, so stderr stays the command's.
	if debugFile, err := debuglog.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "slk: could not open debug log: %v\n", err)
	} else if debugFile != nil {
		defer debugFile.Close()
		debuglog.General("=== slk debug session started ===")
	}

	if len(os.Args) < 2 {
		printHelp()
		return
	}
	switch os.Args[1] {
	case "--version", "-v", "version":
		fmt.Println(versionpkg.Line(version, commit, date))
		fmt.Println("Unofficial Slack client. Not affiliated with Slack Technologies, LLC.")
		fmt.Println("Uses Slack's internal browser protocol; may violate Slack's TOS. Use at your own risk.")
	case "--help", "-h", "help":
		printHelp()
	case "--add-workspace", "--browser":
		browser, err := addWorkspaceArgs(os.Args[1:])
		if err == nil {
			err = addWorkspace(browser)
		}
		exitOnError(err)
	case "--remove-workspace":
		exitOnError(removeWorkspace())
	case "--list-workspaces":
		exitOnError(listWorkspaces())
	case "message", "thread", "channel", "user", "search", "unreads", "listen", "auth", "later":
		os.Exit(runAgentCommand(os.Args[1:]))
	default:
		os.Exit(unknownCommand(os.Args[1:], os.Stderr))
	}
}

func exitOnError(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Printf(`slk %s -- Slack from the command line, for AI agents

Usage:
  slk --add-workspace     Add a Slack workspace (interactive)
  slk --add-workspace --browser
                          Add one from a browser session (no desktop app)
  slk --remove-workspace  Remove a configured workspace (interactive)
  slk --list-workspaces   List configured workspaces (TeamID, Slug, Name)
  slk --version           Print version and exit
  slk --help              Show this help

Config:  ~/.config/slk/config.toml
Data:    ~/.local/share/slk/

Docs:    https://github.com/luoxiu/slk

`, version)
	printAgentCommands(os.Stdout)
}
