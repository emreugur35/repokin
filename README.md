# repokin

repokin gives a coding agent the right files and lines of a repository in one call, so that a local
model reads less and starts in the right place.

One static binary answers from your current work tree. It needs no index folder, background job, model
download or network access. It finds and quotes related code. It is not a call graph and does not
replace a language server.

`repokin` is a working name.

## What it changes

Six questions about a private Laravel and React project (about 650 code files), asked to a 30B-class
model on a local server, with and without repokin:

| Per question | Without | With |
| --- | --- | --- |
| Input tokens | 68,148 | 40,999 |
| Requests | 5.5 | 3.6 |
| Time | 23.6 s | 17.1 s |
| Expected files named in the answer | 77% | 84% |

This is one project and one model. [docs/measurements.md](docs/measurements.md) has the details, the
public repositories, and the cases where repokin does not help. You can measure your own repository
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

Shortened answer for `"session cookie" signature "secret key"` in [flask](https://github.com/pallets/flask):

```
src/flask/sessions.py  lines 284-301, NullSession 83-97, open_session 323-335, SecureCookieSession 57-80
src/flask/ctx.py  copy_current_request_context 154-206, _get_session 381-393  uses open_session :388, :438
...
weaker matches: examples/tutorial/flaskr/{__init__,auth}.py src/flask/{cli,templating,logging}.py
tests: tests/test_reqctx.py, tests/test_basic.py, tests/test_config.py

== src/flask/sessions.py 284-301
284 class SecureCookieSessionInterface(SessionInterface):
285     """The default session interface that stores sessions in signed cookies
...
291     salt = "cookie-session"
```

The answer names the files first and then quotes the best parts with line numbers. An agent sends its
whole context again with every request, so an answer that saves one round of opening files is cheaper
than a short one. A `budget` of 1000 gives the list alone.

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
- Config files that are data are left out without a note: lock files, fixtures, files above 130 kB, and
  all but one language of a translation.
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
- [docs/security.md](docs/security.md): what repokin reads, never reads, and masks
