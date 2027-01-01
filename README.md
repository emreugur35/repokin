# repokin

repokin gives a coding agent the right files and lines of a repository in one call, so that the agent
reads less and starts in the right place. It was built for local models and measured with one of about 30B
parameters. It also works in agents with large hosted models, but we have no numbers for them and expect
less gain there.

Your agent starts it as an MCP server on your machine. It is one program that reads your files as they are
now, with the changes you have not committed. It needs git, but no index folder, model download or network
access. Its tools only read. What they quote goes to the model of your agent, with known kinds of secrets
masked ([docs/security.md](docs/security.md)). It finds and quotes related code, and does not replace grep
or a language server.

## What it changes

112 questions about eight public repositories, asked to a 30B-class model on a local server, with and
without repokin:

| Per question | Without | With |
| --- | --- | --- |
| Input tokens, all requests together | 51,852 | 39,397 |
| Requests to the model | 5.1 | 3.9 |
| Questions where the model named every expected place in the code | 68% | 82% |

This is one model and one agent. A question that a single grep answers gains nothing.
[docs/measurements.md](docs/measurements.md) has the details and other tests.

`repokin eval -history` checks the search in your own repository: how often it finds the files of past
commits. It does not measure tokens.

## How it works

One question, step by step. [docs/how-it-works.md](docs/how-it-works.md) explains each step.

![Animation in five steps: git lists the files of a project, repokin finds functions and words in them, links the files, ranks them for three keywords, and answers with file names and the best lines](docs/how-it-works.gif)

## Quick start

You need git, and Go 1.25 or newer to build it.

```sh
git clone https://github.com/emreugur35/repokin
cd repokin
go install .             # puts repokin into ~/go/bin, which must be on your PATH

cd ~/your-project
repokin init -write      # for VS Code with Copilot: changes .mcp.json and AGENTS.md
repokin doctor           # checks these files, does not start the server
```

Then open a new chat and ask where something is in your code. If the agent asks whether to allow the server
`context`, allow it. The first tool call should be `find_context`. If it is not, see
[When the tool is not called](docs/clients.md#when-the-tool-is-not-called).

**Other agents.** Add the name: `repokin init claude -write` sets up Claude Code. For `cursor`, `codex`,
`zed`, `opencode`, `kilo`, `junie`, `antigravity`, `cline` and `continue`, repokin prints the server entry,
and you add it yourself. `-write` then changes only `AGENTS.md` or `CLAUDE.md`. Without `-write`, `init`
changes nothing. See [docs/clients.md](docs/clients.md).

**Shared repositories.** `.mcp.json` holds the path of the program on your computer, so do not commit it.

**Update and remove.** To update, run `git pull` and `go install .` in the clone, and the same `init` command
in your project again. To remove repokin from a project, delete the entry `context` from `.mcp.json` and the
part between the two `repokin` comments in `AGENTS.md` or `CLAUDE.md`.

## What the agent gets

Three read-only MCP tools with plain-text answers:

| Tool | Question | Default size |
| --- | --- | --- |
| `find_context(keywords, budget?)` | Where is the code about this topic, and what does it say? | 4,500 tokens |
| `related(file, symbol?, budget?)` | What depends on this file, or which lines name this symbol? | 700 or 1,500 tokens |
| `outline(file, budget?)` | Which parts does this file have? | 900 tokens |

You ask: "Which proxies may set the client IP?" The agent calls `find_context` with names that it expects in
the code: `trusted proxies`, `ClientIP`, `X-Forwarded-For`. The answer for
[gin](https://github.com/gin-gonic/gin), shortened:

```
doc: docs/doc.md  Don't trust all proxies 2598-2617
context.go  ClientIP 1000-1034, trustedProxy 1037-1048, Scheme 1080-1107  uses validateHeader :1024
gin.go  SetTrustedProxies 537-540, Engine 196-208 (inside 132-238), validateHeader 568-587, ...
...
tests: {context_test,gin_test,gin_integration_test}.go

== every line with "ClientIP": 6 in 2 code files, 44 in tests
...
== context.go 995-1034 ClientIP
...
1019 	trusted, remoteIP := c.trustedProxy()

1021 	if trusted && c.engine.ForwardedByClientIP && c.engine.RemoteIPHeaders != nil {
1022 		for _, headerName := range c.engine.RemoteIPHeaders {
...
== context.go 1036-1048 trustedProxy
1036 // trustedProxy reports whether forwarded headers may be trusted.
1037 func (c *Context) trustedProxy() (trusted bool, remoteIP net.IP) {
...
```

The answer names the files first and then quotes the best parts with line numbers. It is long on purpose: an
agent sends everything it has read again with each request, so code that is quoted now costs less than
another round of opening files. With a `budget` of 1000 it is the list alone.

Some keywords give more:

- **A text from the screen** of two or more words, in any language that the project is translated to. The
  answer names its key and the code that shows it.
- **The exact name of a function or constant**, such as `ClientIP` or `ORDER_LIMIT`, or an option from a list
  in the code. When few files hold it, the answer lists every line with it, apart from imports. A function or
  constant with a name of one word, such as `TIMEOUT`, does not get this list.
- **A number.** The answer lists the lines with it that are close to the topic.

## Languages

A link means that one file uses another. repokin ranks files with the help of links, and `related` lists them.

| Links between files | Languages |
| --- | --- |
| Imports, routes, views, components, page names, URLs in client code | PHP (Laravel, Blade, Inertia), JavaScript, TypeScript, Vue, Svelte, Astro |
| Imports or includes, and types used from the same package | Go, Python, Java, Kotlin, Scala, C#, Rust, C, C++, Objective-C, Ruby (Rails), Swift, Dart, Elixir |
| Includes and names | Twig, Jinja, ERB and Go templates, CSS, SCSS, shell, Lua, Protocol Buffers |

Handlebars, EJS and GraphQL files are searched, but their includes and types are not followed.

Some links need no import: files that often change in the same commits, a constant such as
`FREE_ORDER_LIMIT` (capitals, three or more words) that two or three files define, and a list with the same
values in two programming languages, such as an enum in PHP and its copy in TypeScript. The last two do not
work in every language. `repokin check` prints how many files have a link.

## Limits

- Links come from patterns, not from a compiler. Dynamic calls, dependency injection by string and
  generated code can be missing.
- Search compares words. A question in words that the code never uses finds little, so the agent should
  send names it expects in the code.
- Up to 6,000 code files, 1,500 documents and 1,000 config files. Beyond that tests are left out first,
  then the deepest files. Files above 400 kB, submodules and other repositories inside of a repository
  are not read. The answer says when one of these is the case, except for config files above 400 kB and
  submodules that are not checked out. For a submodule, start repokin inside it.
- Config files that are data are left out without a note: lock files, fixtures, files above 130 kB (except
  YAML), more than 12 files of one type in one folder (except in `.github`), and all but one language of a
  translation.
- For a review or a security question use the answer as a list of places and read those files in full.

## Commands

```sh
repokin find checkout discount -C ~/project     # what the agent would see
repokin related app/Models/User.php             # what a change there can touch
repokin outline app/Models/User.php             # parts of one file
repokin check                                   # what was indexed, and what could not be resolved
repokin eval -history                           # search quality, with commits as questions
repokin eval cases.json                         # search quality on your own questions
repokin help                                    # all commands and options
```

`cases.json` is a list of `{"name": "...", "keywords": ["..."], "must": ["path/to/file"]}`.

## Status

repokin is new. Its name may still change, there are no releases, and it has no license yet. It was developed
and measured on macOS. It also compiles for Linux and Windows.

## More

- [docs/clients.md](docs/clients.md): how to connect each agent, and what to do when the tool is not called
- [docs/local-models.md](docs/local-models.md): less fixed load and a warm prefix cache for small local models
- [docs/how-it-works.md](docs/how-it-works.md): index, links, ranking and the shape of an answer
- [docs/measurements.md](docs/measurements.md): numbers, methods and what was tried and left out
- [docs/algorithms.md](docs/algorithms.md): about 150 ways to search, count, mask and rank text, ordered by speed
- [docs/security.md](docs/security.md): what repokin reads, never reads, and masks
