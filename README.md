# repokin

repokin tells a coding agent which files and lines of a git repository belong together, so that a
local model reads less and starts in the right place. It works on any git repository, needs no
configuration, and never writes to it.

`repokin` is a working name.

## What the agent gets

Three read-only MCP tools with plain-text answers:

| Tool | Question | Default size |
| --- | --- | --- |
| `find_context(keywords, budget?)` | Where is the code about this topic, and what does it say? | 4500 tokens |
| `related(file, symbol?, budget?)` | What depends on this file, and which lines use this symbol? | 600 tokens |
| `outline(file, budget?)` | Which parts does this file have? | 400 tokens |

```
app/Http/Controllers/OrderController.php  show 24-61, refund 88-120  - Order pages for customers
app/Models/Order.php  FREE_ORDER_LIMIT 12  (same constant FREE_ORDER_LIMIT as in limits)
tests: tests/Feature/OrderTest.php

== app/Http/Controllers/OrderController.php 88-120 refund
88     public function refund(Order $order)
89     {
...
```

`find_context` lists files first (up to 1000 tokens) and then quotes the best matches with line numbers:
the document about the topic, the functions that fit best and one place where each is used. The agent
sends its whole context again with every request, so an answer that saves one round of opening files
is cheaper than a short one. Pass `budget` 1000 to get the list alone.

## Build and connect

```sh
go build -o bin/repokin .
```

`.mcp.json` in the root of your project:

```json
{ "mcpServers": { "context": { "type": "stdio", "command": "/path/to/repokin", "args": ["mcp"] } } }
```

Then put this near the top of `AGENTS.md`, as a section of its own. In our tests a line inside a
table was followed in 3 of 6 questions, a separate section in 6 of 6.

```md
## Finding code (first step)

Before any grep, glob or file read, call the MCP tool `context-find_context` once with 3-8 English keywords.
It returns the files and line ranges for a topic, with the exact current text of the best matches.
Answer from that text when it is enough. Otherwise open only listed ranges it did not show, and use grep for what is missing.
If the tool is not in your tool list, load it first with `tool_search_tool` (query: find_context).
```

After an update that changes a tool description, VS Code may refuse the first call once with "tool
catalog changed", because it keeps a copy of the old description. Ask again in a new chat.

## How it stays current

There is no cache on disk and no background job. Every question compares the file list, sizes and
modification times with the last answer and reads only what changed, so the result is right after a
merge, pull, rebase, branch switch or an uncommitted edit.

## What it reads

- Tracked files, and new files that git does not ignore. Links in PHP (Laravel routes, Blade, Inertia)
  and JavaScript/TypeScript are resolved; other languages get symbols and name matches only.
- Files that usually hold credentials (`.env*`, keys, `wp-config*.php`, SQL dumps) are never opened,
  symbolic links are not followed, and values that look like secrets are masked in answers. A file
  that contains a private key is listed but never quoted.
- Up to 5,000 files. Above that, the deepest files are left out and the answer says so.

## Commands

```sh
repokin find -C ~/project checkout discount      # what the agent would see
repokin related -C ~/project app/Models/User.php
repokin check -C ~/project                       # what was indexed, and what could not be resolved
repokin eval -C ~/project cases.json             # search quality on your own questions
```

`cases.json` is a list of `{"name": "...", "keywords": ["..."], "must": ["path/to/file"]}`.

## Tests

```sh
go vet ./... && go test -race ./...
go test ./internal/extract -run '^$' -fuzz FuzzParse -fuzztime 20s
```
