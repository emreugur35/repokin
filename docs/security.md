# Security

repokin reads a repository and hands parts of it to a model. It has no network code: it never sends
anything anywhere itself. Your agent does send the answers to the model that you chose. This page says
what can be in them.

## What it reads

- Files that git tracks, and new files that git does not ignore. Only known code, document and
  config types.
- Never files that hold credentials by their name: `.env*`, keys and certificates, `.npmrc`, `.netrc`,
  `wp-config*`, `credentials.json` and similar, database files and SQL dumps. Read are `.env.example`
  and its relatives, and SQL files that only describe tables.
- Never outside of the project folder. Symbolic links are not followed.
- Never your home folder as a whole, also when it is a git repository.
- Never another folder that the git settings of the project point to.

A question about an exact name or option also searches the other text files of the repository, and the
answer names such a file without its text.

It writes nothing, except when you run `repokin init -write`, which changes `.mcp.json` and `AGENTS.md`
or `CLAUDE.md` in the project. A link that leads out of the project is not followed there either.

## What it masks

Every text that leaves the program is masked: private keys, tokens in known formats, hashes of passwords,
long random words, passwords in addresses and commands, and values that stand next to names such as
`password`, `secret`, `token` or `access_key`, also on the line below. Config files give values in more
ways, so there it also looks at values without quotes, in XML, in lists under such a name, and in pairs
such as `name: DB_PASSWORD` with `value: ...` on the next line. Kubernetes manifests of the kind `Secret`
and SQL files with rows of tables are not indexed. A file with a private key can be listed but is never
quoted. Invisible characters, which can carry hidden instructions, are removed.

**Masking catches most secrets, not all.** A password in a sentence, or a key under a harmless name, goes
through. Do not rely on it for a repository that holds real credentials. Remove those and change them.

## A repository from somebody else

The settings inside a repository can make git start programs. repokin switches those settings off for its
own git calls, takes no locks, never asks for a password and never fetches. It ignores environment
variables that point git at another repository.

The text of a repository can still hold instructions meant for your model. repokin quotes text as it is.
Treat the answers of an agent in an unknown repository with care, as with any other tool that reads files.

`repokin doctor` only reads files. It does not start the program that `.mcp.json` names.

## Reporting a problem

Please report security problems privately to the owner of the repository, not in a public issue.
