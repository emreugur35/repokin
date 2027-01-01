# Small local models

A local model of about 30B parameters reads its whole context again with every request. Two things
decide how long an answer takes: how much text is in the context, and how many requests it needs.
repokin lowers the second. This page is about the first, and about the cache of the server.

## Less fixed load

Before your question arrives, the agent already sends its own instructions and the description of every
tool. We measured 9,140 tokens for the Copilot runtime with repokin, without the tools that the VS Code
window adds. repokin's three tools are about 500 of them.

**Use an agent with fewer tools.** In VS Code, save this as `.github/agents/local.agent.md` in your
project and pick "local" in the chat:

```md
---
name: local
description: Small tool set for a local model
tools: ['read', 'search', 'edit', 'execute', 'context/*']
---
Start every code question with context-find_context.
```

This lowered the first request from 9,140 to 6,704 tokens in the Copilot runtime. We did not measure it
inside the VS Code window.

**Keep `AGENTS.md` short.** It is sent with every request. `repokin doctor` warns above 4,000 tokens.
Move details to `docs/`: repokin finds and quotes them when a question is about them.

**Switch off servers that you do not use.** Each adds its tools to every request.

## A warm prefix cache

vLLM, llama.cpp and similar servers can keep the part of a prompt that did not change. For this, the
start of the prompt has to stay the same.

- Keep prefix caching on (`--enable-prefix-caching` in vLLM).
- Choose the agent, the tools and the servers before the first message, and do not change them during a
  chat.
- The cache helps inside one chat. Between chats much less is shared.
- It saves the time for reading the prompt. It does not make the context smaller, and it does not make
  writing faster.

To check it in vLLM, divide `vllm:prefix_cache_hits_total` by `vllm:prefix_cache_queries_total` on the
`/metrics` page.

## Size of the answers

The default of 4,500 tokens is large on purpose: the quoted code often saves the round in which the
model opens files. If your context is very small, tell the model in `AGENTS.md` to pass a smaller
`budget`: 1000 gives the file list without any code.

VS Code moves a tool result above 20,480 bytes to a file and shows the model only its start. repokin
stays below that size, whatever `budget` the model asks for. Other agents cut earlier; see the notes on
Cline and Codex in [clients.md](clients.md).
