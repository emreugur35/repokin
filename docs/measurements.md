# Measurements

December 2026, Apple M2. Every number here is from our own tests. They were done by the people who built
repokin, partly on the repositories that were used to choose its settings. Treat them as a hint and
measure your own repository:

```sh
repokin eval -history          # commits as questions
repokin check -v               # links, unresolved references, times
```

## With a model

A 30B-class open-weight model on vLLM, driven by the Copilot runtime of VS Code 1.151 without its shell
tool. Six questions about a private Laravel and React project with about 650 code files: two "where is
it", two "what must change together", two "how does it work". 30 runs without repokin, 54 with it.

| Mean of the six questions | Without | With | Change |
| --- | --- | --- | --- |
| Input tokens, all requests of a question | 68,148 | 40,999 | -40% |
| Requests | 5.5 | 3.6 | -34% |
| Seconds | 23.6 | 17.1 | -28% |
| Expected files named in the answer | 77% | 84% | |
| Expected facts in the answer | 98% | 98% | |

- The gain is largest for "what must change together": 84,816 tokens became 44,474.
- A question that one grep answers gains nothing: 30,811 tokens became 30,526.
- Single runs differ by a factor of three or more, and the mean of 24 runs of nearly the same program was
  35,402 one time and 44,918 another time. Compare two versions only with many runs in alternating order.
- One project, one model, one agent. We have no numbers for large hosted models. Expect less there: a
  [study](https://arxiv.org/html/2610.33958v1) of structured search tools found that the gain in finding
  the right function shrinks from 17-21 points with models of 1.7B-4B to 4-5 points with 32B.

## Finding files

The commits of public repositories as questions: the title is the query, the files of the commit are the
expected answer. Links from the history use only older commits. R@10 is the share of expected files among
the first ten. The last column is a plain baseline: files ordered by how many different search words they
hold.

| Repository | Language | Code files | With a link | Questions | R@10 | Word count |
| --- | --- | --- | --- | --- | --- | --- |
| [Alamofire](https://github.com/Alamofire/Alamofire) e2b7fd3 | Swift | 112 | 89% | 20 | .458 | .441 |
| [bloc](https://github.com/felangel/bloc) 57a0226 | Dart | 873 | 95% | 48 | .678 | .505 |
| [cli](https://github.com/httpie/cli) 5b604c3 | Python | 141 | 89% | 54 | .527 | .526 |
| [eShopOnWeb](https://github.com/dotnet-architecture/eShopOnWeb) 4da8212 | C# | 275 | 90% | 59 | .404 | .436 |
| [flask](https://github.com/pallets/flask) 49943b5 | Python | 105 | 95% | 69 | .702 | .763 |
| [gin](https://github.com/gin-gonic/gin) 151065a | Go | 107 | 98% | 30 | .821 | .761 |
| [hexpm](https://github.com/hexpm/hexpm) d572c70 | Elixir | 1154 | 79% | 146 | .674 | .503 |
| [jq](https://github.com/jqlang/jq) d5574cd | C | 66 | 98% | 46 | .790 | .772 |
| [leveldb](https://github.com/google/leveldb) 2946558 | C++ | 133 | 100% | 53 | .688 | .565 |
| [lobsters](https://github.com/lobsters/lobsters) 063b69d | Ruby | 697 | 57% | 150 | .468 | .481 |
| [nowinandroid](https://github.com/android/nowinandroid) 2982e63 | Kotlin | 357 | 87% | 71 | .407 | .470 |
| [ripgrep](https://github.com/BurntSushi/ripgrep) 496a9db | Rust | 110 | 87% | 55 | .755 | .726 |
| [spring-petclinic](https://github.com/spring-projects/spring-petclinic) 3be767b | Java | 67 | 82% | 49 | .622 | .581 |
| [trpc](https://github.com/trpc/trpc) a2e9af9 | TypeScript | 1346 | 93% | 73 | .789 | .606 |
| mean | | | | | .63 | .58 |

repokin is better in nine repositories, equal in one (cli), and **worse in four**: eShopOnWeb, flask,
lobsters and nowinandroid. Commit titles are harder than real questions, because an agent sends several
names that it expects in the code.

"With a link" counts files of the main language with at least one link to another file. Ruby is low
because Rails loads most classes without naming a file. In Elixir nearly all files without a link are
database migrations, which nothing names.

## Finding lines

The same repositories, 710 commits, measured by line: `git blame` tells which lines of today's code a
commit wrote. Those lines are the expected answer to its title.

| | Share |
| --- | --- |
| Expected files that are in the list | 83% |
| ... whose listed line ranges hold an expected line | 83% |
| Questions with at least one quoted part that holds an expected line | 59% |
| Expected lines that are quoted in the answer | 42% |

When the agent already knows a name, the answer is much closer. For 252 random functions of the same
repositories we asked for the name and three words of neighbouring functions. The file was in the list
every time. The lines of the function were in the list and quoted in 96% of the answers. Most of the
others are classes too long to quote.

## Is a list of uses complete?

For 390 random symbols of eight repositories we compared `related <file> <symbol>` with `git grep -w`.
No code line was missing in the indexed files. A second check on 676 lists of 14 public repositories gave
the same result. Two things are shortened on purpose: import lines are left out, and for a file with more
than 30 uses only the first line numbers are printed and the rest is counted. Such a list does not say that
a grep gives the same lines. Folders such as `vendor` are not indexed. The answer names other files that hold the word but are
not indexed, except those in such folders.

## Time

| | First question | Unchanged project |
| --- | --- | --- |
| gin, 107 code files | 55 ms | 15 ms |
| trpc, 1,346 code files | 195 ms | 28 ms |
| a WordPress project, 22,500 files in git | 700 ms | 80 ms |

Memory: about 65 MB for a project with 650 code files, 370 MB for the WordPress project.

## Tried and left out

| Idea | Result |
| --- | --- |
| Embeddings | Need a model or a service. The agent can already send likely names as keywords. Not measured here |
| Generated map in Markdown, kept fresh by a git hook | Saves no tokens, because the agent reads it on top. It goes stale between commits, and a hook has to be installed by everybody |
| Commit titles as extra search text | +0.01 to +0.02 in R@10 |
| Ranking by how often a file changes | Looked good only because the test questions are commits |
| Bonus for words that stand next to each other | No clear effect |
| Bonus for a name that holds several of the search words | Better on questions recorded from a model, worse on real tasks: fewer of the right lines were quoted |
| Quoting a place where a function is used | Never improved the lines found, so the space goes to more functions |
| Merging neighbouring small functions in a quote | No clear effect |
| Shorter quotes of documents that explain the code | 12 questions about a private project: with 1,600 instead of 2,200 tokens the quoted text named or held 79% of the expected files instead of 96% |
| Files that change together, removed from the ranking | No clear effect in either direction, so they stay |
