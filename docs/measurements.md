# Measurements

January 2027, Apple M2. Every number here is from our own tests. They were done by the people who built
repokin, partly on the repositories that were used to choose its settings. Treat them as a hint and
measure your own repository:

```sh
repokin eval -history          # commits as questions
repokin check -v               # links, unresolved references, times
```

## With a model

A 30B-class open-weight model on vLLM, driven by the Copilot runtime of VS Code without its shell tool.
112 questions about eight public repositories that were not used to choose anything: axum, fzf, httpx,
javalin, koel, phoenix, svelte.dev and tmux. Every question ran once without repokin, once with the
version of December 2026 and twice with the current one.

| Mean of 112 questions | Without | December 2026 | Now |
| --- | --- | --- | --- |
| Input tokens, all requests of a question | 51,852 | 46,524 | 39,397 |
| Requests | 5.1 | 4.3 | 3.9 |
| Expected files named in the answer | 97% | 97% | 98% |
| Expected places named in the answer | 87% | 93% | 94% |
| Questions with every expected place named | 68% | 82% | 82% |

- The two runs of the current version had 38,127 and 40,666 input tokens, and 85% and 79% of the
  questions with every place. The versions differed a little, but with the same keywords they showed
  equally many expected places in 95% of the calls. So most of this is chance, and a difference of five
  points means nothing.
- Since December the same questions need 15% fewer tokens. The answers of the model did not get better.
- "Where is it" gains the most: 44,043 tokens without repokin, 31,110 with it. "What has to change" gains
  the least: 51,938 and 43,906.

An older test, December 2026, with a private Laravel and React project of about 650 code files. Six
questions, 30 runs without repokin and 54 with it:

| Mean of the six questions | Without | With | Change |
| --- | --- | --- | --- |
| Input tokens, all requests of a question | 68,148 | 40,999 | -40% |
| Requests | 5.5 | 3.6 | -34% |
| Seconds | 23.6 | 17.1 | -28% |
| Expected files named in the answer | 77% | 84% | |
| Expected facts in the answer | 98% | 98% | |

- Here the gain was largest for "what must change together": 84,816 tokens became 44,474.
- A question that one grep answers gains nothing: 30,811 tokens became 30,526.
- Single runs differ by a factor of three or more, and the mean of 24 runs of nearly the same program was
  35,402 one time and 44,918 another time. Compare two versions only with many runs in alternating order.
- One model and one agent in both tests. We have no numbers for large hosted models. Expect less there: a
  [study](https://arxiv.org/html/2610.33958v1) of structured search tools found that the gain in finding
  the right function shrinks from 17-21 points with models of 1.7B-4B to 4-5 points with 32B.

## The right lines for a question

308 questions about 22 public repositories in 15 languages: "where is it", "what has to change", "how
does it work". A large model wrote them with the code at hand, and noted the files and lines of the answer.
A 30B model turned the questions into keywords, 577 sets in all. We changed repokin with the 14
repositories of the first two columns in view. The other eight chose nothing: this table was made for them
once, at the end.

| | 14 repositories, before | Now | 8 others, before | Now |
| --- | --- | --- | --- | --- |
| Expected files that the answer lists | 83% | 95% | 84% | 90% |
| Expected places that the answer quotes | 37% | 56% | 38% | 53% |
| Questions with at least one expected place quoted | 66% | 82% | 66% | 78% |
| Questions with all expected places quoted | 14% | 29% | 14% | 28% |
| Tokens of an answer | 3,179 | 2,906 | 3,372 | 2,880 |

"Before" is the version of December 2026. What helped, in the order of the gain: config files such as
workflows and `package.json`, many short quotes of the best stretches in place of a few long ones, a better
choice of documents, and links that were missing. Questions of the kind "how does it work" remain the
hardest: 43% of their places are quoted.

### Texts of the interface

300 texts from the translation files of six projects, each as the only keyword. Expected are the lines of
code that use the key of this text.

| A line that uses the key is shown | Before | Now |
| --- | --- | --- |
| 180 English texts | 48% | 89% |
| 120 Turkish texts | 2% | 97% |

"Before" is the version of this month without this step. In one of the six projects nothing changed: its
translation files are larger than 400 kB, which repokin does not read.

## Finding files

The commits of public repositories as questions: the title is the query, the files of the commit are the
expected answer. Links from the history use only older commits. R@10 is the share of expected files among
the first ten. The last column is a plain baseline: files ordered by how many different search words they
hold.

| Repository | Language | Code files | With a link | Questions | R@10 | Word count |
| --- | --- | --- | --- | --- | --- | --- |
| [Alamofire](https://github.com/Alamofire/Alamofire) e2b7fd3 | Swift | 112 | 88% | 20 | .449 | .441 |
| [bloc](https://github.com/felangel/bloc) 57a0226 | Dart | 863 | 95% | 48 | .611 | .506 |
| [cli](https://github.com/httpie/cli) 5b604c3 | Python | 141 | 89% | 54 | .560 | .526 |
| [eShopOnWeb](https://github.com/dotnet-architecture/eShopOnWeb) 4da8212 | C# | 275 | 92% | 59 | .422 | .436 |
| [flask](https://github.com/pallets/flask) 49943b5 | Python | 105 | 95% | 69 | .746 | .763 |
| [gin](https://github.com/gin-gonic/gin) 151065a | Go | 107 | 98% | 30 | .829 | .761 |
| [hexpm](https://github.com/hexpm/hexpm) d572c70 | Elixir | 1154 | 79% | 146 | .655 | .503 |
| [jq](https://github.com/jqlang/jq) d5574cd | C | 68 | 98% | 47 | .827 | .767 |
| [leveldb](https://github.com/google/leveldb) 2946558 | C++ | 133 | 100% | 53 | .743 | .565 |
| [lobsters](https://github.com/lobsters/lobsters) 063b69d | Ruby | 735 | 56% | 150 | .459 | .480 |
| [nowinandroid](https://github.com/android/nowinandroid) 2982e63 | Kotlin | 357 | 87% | 71 | .419 | .470 |
| [ripgrep](https://github.com/BurntSushi/ripgrep) 496a9db | Rust | 111 | 99% | 55 | .777 | .726 |
| [spring-petclinic](https://github.com/spring-projects/spring-petclinic) 3be767b | Java | 67 | 82% | 49 | .651 | .581 |
| [trpc](https://github.com/trpc/trpc) a2e9af9 | TypeScript | 1346 | 93% | 73 | .763 | .606 |
| mean | | | | | .64 | .58 |

repokin is better in nine repositories, equal in one (Alamofire), and **worse in four**: eShopOnWeb, flask,
lobsters and nowinandroid. Commit titles are harder than real questions, because an agent sends several
names that it expects in the code. This mean hardly moved since December (.63), although the answers hold
more of the right lines: the gain is inside of the files and not in their order.

"With a link" counts files of the main language with at least one link to another file. Ruby is low
because Rails loads most classes without naming a file. In Elixir nearly all files without a link are
database migrations, which nothing names.

### Compared with other tools

[semble](https://github.com/MinishLab/semble) publishes questions, expected files and the results of other
tools. We ran repokin on 38 of its 63 repositories, 758 questions, each as a single keyword. The numbers
of the others come from its result files for the same 38 repositories. We did not run those tools.

| Tool | NDCG@10 |
| --- | --- |
| semble, with a small embedding model | .85-.87 |
| CodeRankEmbed, an embedding model | .84 |
| **repokin** | **.84** |
| repokin, December 2026 | .81 |
| ColGREP | .73 |
| zvec-grep | .68 |
| ck | .67 |
| codebase-memory-mcp | .63 |
| grepai | .56 |
| probe | .43 |
| cs | .22 |
| ripgrep, the question as it is | .16 |

One rule of the ranking, the bonus for words in the name of a file, was also checked on these questions.
So they are not fully independent of repokin.

## Finding lines

The same 14 repositories of the first table of commits, 710 commits, measured by line: `git blame` tells
which lines of today's code a commit wrote. Those lines are the expected answer to its title.

| | Before | Now |
| --- | --- | --- |
| Expected files that are in the list | 83% | 82% |
| ... whose listed line ranges hold an expected line | 83% | 80% |
| Questions with at least one quoted part that holds an expected line | 59% | 69% |
| Expected lines that are quoted in the answer | 42% | 51% |

When the agent already knows a name, the answer is much closer. For 252 random functions of the same
repositories we asked for the name and three words of neighbouring functions. The file was in the list
every time. The lines of the function were listed in 96% of the answers and quoted in 99%.

## Are the links and symbols right?

Compared with the real tools of each language: `go/types`, Roslyn, `javac`, libclang, the TypeScript
parser, and resolvers of imports that were written for this test.

| | Before | Now |
| --- | --- | --- |
| okio (Kotlin), links that were found | 40% | 96% |
| Dapper (C#), links that were found | 66% | 88% |
| ripgrep (Rust), links that were found | 80% | 99% |
| caddy (Go), links that are right | 84% | 97% |
| gin (Go), links that are right | 77% | 98% |
| express (JavaScript), links that were found | 60 of 160 | 159 of 160 |
| jekyll (Ruby), links that were found | 285 of 399 | 377 of 399 |
| Definitions in JavaScript and TypeScript that were missing | 761 | 74 |
| Classes in Dart that were missing | 4,661 | 0 |
| C and C++ definitions that were missing | 4,639 | 537 |

## Is a list of uses complete?

For 390 random symbols of eight repositories we compared `related <file> <symbol>` with `git grep -w`.
No code line was missing in the indexed files. A second check on 676 lists of 14 public repositories gave
the same result. Two things are shortened on purpose: import lines are left out, and for a file with more
than 30 uses only the first line numbers are printed and the rest is counted. Such a list does not say that
a grep gives the same lines. Folders such as `vendor` are not indexed. The answer names other files that hold the word but are
not indexed, except those in such folders.

## Time

The running server. Each cell holds the value of December 2026 and the value now.

| | First question | Later question | Later, after an edit | Memory |
| --- | --- | --- | --- | --- |
| vueuse, 945 code files | 151 → 108 ms | 29 → 21 ms | 42 → 18 ms | 57 → 43 MB |
| caddy, 469 code files | 133 → 102 ms | 29 → 15 ms | 40 → 15 ms | 66 → 55 MB |
| excalidraw, 949 code files | 232 → 126 ms | 31 → 18 ms | 49 → 20 ms | 98 → 58 MB |
| trpc, 1,346 code files | 213 → 147 ms | 37 → 26 ms | 56 → 24 ms | 89 → 58 MB |
| a WordPress project, 22,500 files in git | 807 → 678 ms | 89 → 81 ms | 215 → 87 ms | 370 → 167 MB |

"After an edit" is the time to take in one changed file, and the answer comes on top of it: 1 to 10 ms.
[algorithms.md](algorithms.md) ranks about 150 ways to search, count, mask and sort, and shows which step
brought how much.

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
| An index over the text (trigrams, suffix array, names with lines) | Up to 1,000 times faster than reading the lines, but that is less than 1 ms of a question. See [algorithms.md](algorithms.md) |
| Sentences of the question as exact texts | +0.05 in quoted places alone, +0.02 on top of the short quotes, and a named function came first less often: 65% instead of 94% |
| More space for code in an answer | 2,500 tokens: +0.04 in quoted places for 400 tokens more. 3,000: +0.05 for 800 more |
| Config files after the code, or only when they fit much better | No gain, or worse |
| No bonus for an exact name | No clear effect |
| Reading files without `os.Root` | 5 times faster for the first index, but only safe on some systems |
