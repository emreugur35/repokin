# repokin

repokin gives a coding agent the right files and lines of a repository in one call, so that a local
model reads less and starts in the right place.

One static binary answers from your current work tree. It needs no index folder, background job, model
download or network access. It finds and quotes related code. It is not a call graph and does not
replace a language server.

`repokin` is a working name.

![Animation in five steps: git lists the files of a project, repokin finds functions and words in them, links the files, ranks them for three keywords, and answers with file names and the best lines](docs/how-it-works.gif)

## What it changes

112 questions about eight public repositories, asked to a 30B-class model on a local server, with and
without repokin:

| Per question | Without | With |
| --- | --- | --- |
| Input tokens | 51,852 | 39,397 |
| Requests | 5.1 | 3.9 |
| Questions with every expected place in the answer | 68% | 82% |

This is one model and one agent. [docs/measurements.md](docs/measurements.md) has the details, other
tests, and the cases where repokin does not help. You can measure your own repository
with `repokin eval -history`.

## Quick start

You need Go 1.25 or newer to build it.

```sh
go build -o bin/repokin .
cd ~/your-project
/path/to/bin/repokin init          # prints what to add for your agent
/path/to/bin/repokin init -write   # or lets repokin add it to .mcp.json and AGENTS.md
/path/to/bin/repokin doctor        # checks the connection
```

`init` knows VS Code, Claude Code, Cursor, Codex, Zed, opencode, Kilo, Junie, Antigravity, Cline and
Continue, for example `repokin init codex`. See [docs/clients.md](docs/clients.md).

## What the agent gets

Three read-only MCP tools with plain-text answers:

| Tool | Question | Default size |
| --- | --- | --- |
| `find_context(keywords, budget?)` | Where is the code about this topic, and what does it say? | 4,500 tokens |
| `related(file, symbol?, budget?)` | What depends on this file, or which lines name this symbol? | 700 or 1,500 tokens |
| `outline(file, budget?)` | Which parts does this file have? | 900 tokens |

Shortened answer for `"trusted proxies" ClientIP "X-Forwarded-For"` in [gin](https://github.com/gin-gonic/gin):

```
doc: docs/doc.md  Don't trust all proxies 2598-2617
context.go  ClientIP 1000-1034, trustedProxy 1037-1048, Scheme 1080-1107  uses validateHeader :1024
gin.go  SetTrustedProxies 537-540, Engine 196-208 (inside 132-238), validateHeader 568-587, New 251-283, ...
...
tests: {context_test,gin_test,gin_integration_test}.go

== every line with "ClientIP": 6 in 2 code files, 44 in tests
context.go
  995 // ClientIP implements one best effort algorithm to return the real client IP.
...
== context.go 1036-1048 trustedProxy
1036 // trustedProxy reports whether forwarded headers may be trusted.
...
```

The answer names the files first and then quotes the best parts with line numbers. An agent sends its
whole context again with every request, so an answer that saves one round of opening files is cheaper
than a short one. A `budget` of 1000 gives the list alone.

A keyword can also be a text from the screen, in any language that the project is translated to. The answer
then names its key and the code that shows it.

When a keyword is an exact option or constant that few files hold, the answer also lists every line with
it. For a number it lists the lines that are close to the topic.

## Languages

| Links between files | Languages |
| --- | --- |
| Imports, routes, views, components, page names, URLs in client code | PHP (Laravel, Blade, Inertia), JavaScript, TypeScript, Vue, Svelte, Astro |
| Imports or includes, and types used from the same package | Go, Python, Java, Kotlin, Scala, C#, Rust, C, C++, Objective-C, Ruby (Rails), Swift, Dart, Elixir |
| Includes and names | Twig, Jinja, ERB, Handlebars, EJS and Go templates, CSS, SCSS, shell, Lua, Protocol Buffers, GraphQL |

Files that change together in git history, constants defined on two sides, and lists that hold the same
values in two languages are linked in every language. `repokin check` prints how many files have a link.

## Limits

- Links come from patterns, not from a compiler. Dynamic calls, dependency injection by string and
  generated code can be missing.
- Search compares words. A question in words that the code never uses finds little, so the agent should
  send names it expects in the code.
- Up to 6,000 code files, 1,500 documents and 1,000 config files. Beyond that tests are left out first,
  then the deepest files. Files above 400 kB, submodules and other repositories inside of a repository
  are not read. The answer says when one of these is the case. For a submodule, start repokin inside it.
- Config files that are data are left out without a note: lock files, fixtures, files above 130 kB (except
  YAML), and all but one language of a translation.
- For a review or a security question use the answer as a list of places and read those files in full.

## Commands

```sh
repokin find checkout discount -C ~/project     # what the agent would see
repokin related app/Models/User.php             # what a change there can touch
repokin outline app/Models/User.php             # parts of one file
repokin check                                   # what was indexed, and what could not be resolved
repokin eval -history                           # search quality, with commits as questions
repokin eval cases.json                         # search quality on your own questions
```

`cases.json` is a list of `{"name": "...", "keywords": ["..."], "must": ["path/to/file"]}`.

## More

- [docs/clients.md](docs/clients.md): how to connect each agent, and what to do when the tool is not called
- [docs/local-models.md](docs/local-models.md): less fixed load and a warm prefix cache for small local models
- [docs/how-it-works.md](docs/how-it-works.md): index, links, ranking and the shape of an answer
- [docs/measurements.md](docs/measurements.md): numbers, methods and what was tried and left out
- [docs/algorithms.md](docs/algorithms.md): about 150 ways to search text, ranked by speed
- [docs/security.md](docs/security.md): what repokin reads, never reads, and masks
