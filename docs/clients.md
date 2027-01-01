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
| Junie | `.junie/mcp/mcp.json` | no |
| Antigravity | `.agents/mcp_config.json` | no |
| Cline | command in a terminal | no |
| Continue (no longer maintained) | `.continue/mcpServers/context.yaml` | no |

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
`CLAUDE.md` has a text of its own. Copilot shows the tool as `context-find_context`. Every agent builds
that name in another way, so the section for the others, and for a project with several agents, says only
`find_context`.

## Notes for single agents

**VS Code.** The agent host can hide the tools of a server until the model searches for them. The key
`deferTools` is meant to prevent that and works in the Copilot runtime, but VS Code 1.151 drops it when
it reads `.mcp.json`. That is why the section in `AGENTS.md` also names `tool_search_tool`. VS Code also
keeps a copy of the tool descriptions: after an update of repokin the first call may fail once with
"tool catalog changed". Ask again in a new chat. An entry in `.vscode/mcp.json` belongs to the older
Local agent; new Copilot sessions read `.mcp.json`.

**Claude Code** reads `AGENTS.md` since version 2.1.277, but only when the project has no `CLAUDE.md`,
`.claude/CLAUDE.md` or `CLAUDE.local.md`. With one of these, `init claude -write` puts the section there.
For older versions link the file: `ln -s AGENTS.md CLAUDE.md`. A `CLAUDE.md` that imports `@AGENTS.md`
also works, but VS Code then loads the text twice.

**Cursor** may start a server in your user folder, which repokin refuses to index. The entry of
`init cursor` therefore names the project with `"-C", "${workspaceFolder}"`.

**Cline** cuts the middle out of every answer above 8,000 characters. `init cline` prints the variable
that raises this limit. Set it where Cline, or the editor with Cline, is started.

**Codex** reads `.codex/config.toml` only in projects that you trust. For a model that it does not know,
such as most local ones, it cuts the middle out of answers above 12,000 bytes. Since version 0.180 you can
raise that for this tool:

```toml
[mcp_servers.context.tools.find_context]
output_token_limit = 6000
```

**opencode** hides tools behind its Code Mode unless `codemode` is `false`. `init opencode` sets it.

**Several repositories in one window.** Start repokin in a folder that holds them, or give each its own
entry with `"args": ["mcp", "-C", "/path/to/repo"]`. repokin refuses to index your home folder.

**Another server is already named `context`.** `init` then uses the name `repokin` for its own entry.

**The program was moved.** Run `repokin init -write` with the program at its new place. It replaces the
old path in `.mcp.json`.

## When the tool is not called

1. Run `repokin doctor` in the project. It reads the files of the table above in this project, but not
   the settings of your user account and not those of Cline.
2. Ask the agent which tools it has. If `find_context` is missing, look at the chat first. In VS Code
   choose Agent: Ask has a fixed list of tools without any MCP server. An agent of your own with a
   `tools` list needs `'context/*'` in it. Trust the folder, and open a new chat after each change.
   Then test the server in the project, with the path from the entry:

   ```sh
   echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}' | repokin mcp
   ```

   It prints one line with `"result"` and ends. If it does, the server works and the editor does not use it.
   Older versions of repokin print nothing here, although they work in an editor: update first.
3. If the tool is there but not used, check that the section is near the top of `AGENTS.md`, and that no
   other instruction file tells the model to search with grep first.
