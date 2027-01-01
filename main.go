// Command repokin tells a coding agent which files and lines belong together.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"repokin/internal/index"
	"repokin/internal/mcpserver"
	"repokin/internal/setup"
)

// version comes from the build: a tag, or the commit it was built from.
func version() string {
	if b, ok := debug.ReadBuildInfo(); ok && b.Main.Version != "" {
		return b.Main.Version
	}
	return "(devel)"
}

const usage = `repokin finds related code in a git repository.

  repokin mcp                          run as an MCP server on stdin/stdout
  repokin find <keyword>...            files and line ranges for a topic
  repokin related <file> [symbol]      what a change there can touch
  repokin outline <file>               parts of one file
  repokin check                        what was indexed, and what could not be resolved
  repokin eval <cases.json>            measure search quality on your own questions
  repokin eval -history                the same with cases from the commits of the repository
  repokin init [agent]                 how to connect an agent; -write changes the project files
  repokin doctor                       check the connection

Options: -C <folder>, -budget <tokens>, -v`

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
	write := fs.Bool("write", false, "init: change the files instead of printing")
	past := fs.Bool("history", false, "eval: take the cases from the commits")
	args := parse(fs, os.Args[2:])
	if err := run(cmd, *dir, *tokens, options{*verbose, *write, *past}, args); err != nil {
		fmt.Fprintln(os.Stderr, "repokin:", err)
		os.Exit(1)
	}
}

// parse accepts options before, between and after the arguments.
// Everything after "--" is an argument.
func parse(fs *flag.FlagSet, in []string) (args []string) {
	for {
		_ = fs.Parse(in)
		rest := fs.Args()
		if len(rest) == 0 {
			return args
		}
		if n := len(in) - len(rest); n > 0 && in[n-1] == "--" {
			return append(args, rest...)
		}
		args, in = append(args, rest[0]), rest[1:]
	}
}

type options struct{ verbose, write, history bool }

func run(cmd, dir string, tokens int, opt options, args []string) error {
	switch cmd {
	case "mcp":
		return mcpserver.Serve(context.Background(), dir, version())
	case "help", "-h", "--help":
		fmt.Println(usage)
		return nil
	case "version", "--version":
		fmt.Println(version())
		return nil
	}
	ix, err := index.Open(dir)
	if err != nil {
		return err
	}
	var out string
	switch cmd {
	case "init":
		bin, err := os.Executable()
		if err != nil {
			return err
		}
		return setup.Init(os.Stdout, ix.Root, bin, strings.Join(args, ""), opt.write)
	case "doctor":
		if !setup.Doctor(os.Stdout, ix.Root) {
			return fmt.Errorf("the agent cannot use repokin yet")
		}
		return nil
	case "find":
		if len(args) == 0 {
			return fmt.Errorf("find needs a keyword")
		}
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
		return check(ix, opt.verbose)
	case "eval":
		if opt.history {
			return evalHistory(ix, opt.verbose)
		}
		if len(args) == 0 {
			return fmt.Errorf("eval needs a file with cases")
		}
		return eval(ix, args[0], tokens, opt.verbose)
	default:
		return fmt.Errorf("unknown command %q, try: repokin help", cmd)
	}
	if err == nil {
		fmt.Println(out)
	}
	return err
}
