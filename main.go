// Command repokin tells a coding agent which files and lines belong together.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"repokin/internal/index"
	"repokin/internal/mcpserver"
)

const version = "0.1.0-dev"

const usage = `repokin finds related code in a git repository.

  repokin mcp                          run as an MCP server on stdin/stdout
  repokin find <keyword>...            files and line ranges for a topic
  repokin related <file> [symbol]      what a change there can touch
  repokin outline <file>               parts of one file
  repokin check                        what was indexed, and what could not be resolved
  repokin eval <cases.json>            measure search quality on your own questions

Options go before the arguments: -C <folder>, -budget <tokens>`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dir := fs.String("C", ".", "folder inside the repository")
	tokens := fs.Int("budget", 0, "answer size in tokens")
	verbose := fs.Bool("v", false, "more detail")
	_ = fs.Parse(os.Args[2:])
	args := fs.Args()
	if err := run(cmd, *dir, *tokens, *verbose, args); err != nil {
		fmt.Fprintln(os.Stderr, "repokin:", err)
		os.Exit(1)
	}
}

func run(cmd, dir string, tokens int, verbose bool, args []string) error {
	switch cmd {
	case "mcp":
		return mcpserver.Serve(context.Background(), dir, version)
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "version", "--version":
		fmt.Println(version)
		return nil
	}
	ix, err := index.Open(dir)
	if err != nil {
		return err
	}
	var out string
	switch cmd {
	case "find":
		out, err = ix.FindContext(args, tokens)
	case "related":
		if len(args) == 0 {
			return fmt.Errorf("related needs a file")
		}
		out, err = ix.Related(args[0], strings.Join(args[1:], ""), tokens)
	case "outline":
		if len(args) == 0 {
			return fmt.Errorf("outline needs a file")
		}
		out, err = ix.Outline(args[0], tokens)
	case "check":
		return check(ix, verbose)
	case "eval":
		if len(args) == 0 {
			return fmt.Errorf("eval needs a file with cases")
		}
		return eval(ix, args[0], tokens, verbose)
	default:
		return fmt.Errorf("unknown command %q, try: repokin help", cmd)
	}
	if err == nil {
		fmt.Println(out)
	}
	return err
}
