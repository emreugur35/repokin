# repokin

Go program that gives coding agents the right files and lines of a repository over MCP.
`docs/how-it-works.md` explains the design and has a code map. `docs/measurements.md` has the numbers.

## Commands

```sh
go build -o bin/repokin .
go vet ./... && go test ./...
go test -race ./...
go test ./internal/extract -run '^$' -fuzz FuzzParse -fuzztime 30s -fuzzminimizetime 1x
bin/repokin find -C ~/some/repo keyword "two words"    # see what the agent would see
bin/repokin eval -C ~/some/repo -history               # search quality before and after a change
```

## Rules

- Never crash and never hang: the server runs unattended in an editor. Any file can be broken or hostile.
  After a change in `internal/extract`, run the fuzz test. A new pattern must stay linear on a 400 kB file
  (`TestLargeBrokenFiles`).
- Do not run a regular expression over a whole file: Go's engine is slow there. `near` runs it only around
  a fixed word, `onLines` only on lines that can match.
- Same question, same answer: do not let map order reach the output, and do not sum floats over a map.
- Read project files for the index only through `scan.Tree` or its `Reader`, and call git only through
  `scan.git`. They keep reads inside the project and switch off settings that could start programs.
- Every text that leaves the program goes through `text.Mask`, `text.MaskCode` or, for config files,
  `text.MaskLine`.
- An answer stays at or below 20,480 bytes and is sent in parts of at most 8,000 bytes (`answer` in
  `internal/mcpserver/server.go`). VS Code hides longer answers and longer parts from the model.
- Tool names, descriptions and parameters are sent with every request: keep them short
  (`TestToolListStaysSmall`), and change them rarely, because VS Code refuses the first call after a change.
- A claim in an answer, such as "a grep gives the same lines", must be true. Models act on it.

## Changing the ranking

The constants in `internal/index` (`index.go`, `parts.go`, `docs.go`, `conf.go`) were chosen on many repositories
at once. Before you change one, run `eval -history` on at least five repositories in different languages.
A difference below 0.02 in R@10 is noise. Improving one repository usually costs another.

## Adding a language

1. Add the extension in `langs` (`internal/extract/extract.go`).
2. Extract symbols and references: `golang.go` and `python.go` are examples with their own file,
   `others.go` holds the brace languages.
3. Resolve the references in `internal/graph/langs.go`.
4. Add a small project to `internal/index/langs_test.go` with the links and symbols that you expect.

## Never commit

Names, paths, questions or results from private projects. Tests and docs use invented names or public
repositories.
