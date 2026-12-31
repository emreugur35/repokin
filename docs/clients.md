# Connecting an agent

`repokin init <agent>` prints the entry for your agent with the full path of the program already filled
in. With `-write` it changes `.mcp.json` and `AGENTS.md` (or `CLAUDE.md`) itself. It never writes the
configuration files of the other agents, and never anything outside the project.

| Agent | File | Written by `-write` |
| --- | --- | --- |
| VS Code with Copilot, Claude Code | `.mcp.json` | yes |
| Cursor | `.cursor/mcp.json` | no |
| Codex | `.codex/config.toml` | no |
| Zed | `.zed/settings.json` | no |
| opencode | `opencode.json` | no |
| Kilo | `kilo.jsonc` | no |
| Cline | command in a terminal | no |
| Continue | `.continue/mcpServers/context.yaml` | no |

## Two parts are needed

**1. The server entry.** For VS Code and Claude Code this is `.mcp.json` in the root of the project:

```json
{
  "mcpServers": {
    "context": { "type": "stdio", "command": "/path/to/repokin", "args": ["mcp"], "tools": ["*"], "deferTools": "never", "alwaysLoad": true }
  }
}
```

The path contains your user folder, so do not commit this file in a shared repository unless `repokin`
is on everybody's `PATH` and `command` is just `repokin`.

**2. The instruction.** Without it, models tend to start with grep. `init` adds a section of its own
near the top of `AGENTS.md`. In our tests a separate section was followed in 6 of 6 questions and a line
inside a table in 3 of 6.

The section stands between two comment lines. Run `init -write` again after an update of repokin and it
replaces only that part. `repokin doctor` tells you when the section is from another version. The section
goes into `CLAUDE.md` when the project has no `AGENTS.md`, or with `init claude` when both files exist and
`CLAUDE.md` has a text of its own.

## Notes for single agents

**VS Code.** The agent host can hide the tools of a server until the model searches for them. The key
`deferTools` is meant to prevent that and works in the Copilot runtime, but VS Code 1.151 drops it when
it reads `.mcp.json`. That is why the section in `AGENTS.md` also names `tool_search_tool`. VS Code also
keeps a copy of the tool descriptions: after an update of repokin the first call may fail once with
"tool catalog changed". Ask again in a new chat.

**Claude Code** reads `CLAUDE.md`, not `AGENTS.md`. If your project has only `AGENTS.md`, link it:
`ln -s AGENTS.md CLAUDE.md`. A `CLAUDE.md` that imports `@AGENTS.md` also works, but VS Code then loads
the text twice.

**opencode** hides tools behind its Code Mode unless `codemode` is `false`. `init opencode` sets it.

**Several repositories in one window.** Start repokin in a folder that holds them, or give each its own
entry with `"args": ["mcp", "-C", "/path/to/repo"]`. repokin refuses to index your home folder.

**Another server is already named `context`.** `init` then uses the name `repokin` for its own entry.

**The program was moved.** Run `repokin init -write` with the program at its new place. It replaces the
old path in `.mcp.json`.

## When the tool is not called

1. Run `repokin doctor` in the project. It reads the files of the table above in this project, but not
   the settings of your user account and not those of Cline.
2. Ask the agent which tools it has. If `find_context` is missing, the server did not start: run the
   command of the entry in a terminal. It should wait for input without printing anything.
3. If the tool is there but not used, check that the section is near the top of `AGENTS.md`, and that no
   other instruction file tells the model to search with grep first.
