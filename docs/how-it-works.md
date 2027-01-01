# How it works

One question runs through five steps. All of them happen inside one process, in memory.

```
work tree -> file list -> parsed files -> links -> ranking -> answer
             (git)        (patterns)      (graph)  (words)    (text with a budget)
```

![Animation in five steps: git lists the files of a project, repokin finds functions and words in them, links the files, ranks them for three keywords, and answers with file names and the best lines](how-it-works.gif)

Files, links, scores and quoted lines in the animation come from a real call on
[gin](https://github.com/gin-gonic/gin) at commit 151065a. The comparison at its end is the first table in
[measurements.md](measurements.md).

## 1. File list

`git ls-files` gives the tracked files and the new files that git does not ignore. In a folder without
git, repokin walks the folder and skips hidden and generated folders. A folder that holds several
repositories works too. A repository inside of another one, such as a submodule, is only named. When git
fails for another reason than a missing repository, the answer is its error: a walk would show files that
the repository ignores.

Every call repeats this step and compares size and modification time. Only changed files are read again.
After a change the links are worked out anew, which takes 3 to 7 ms for 1,000 files. There is no table of
all words that would have to follow: a question asks every file for its words, about 1 ms for 1,000 files.
So the answer is right after an edit, a pull or a branch switch, and there is no index that could go
stale. An unchanged project costs about 10 to 25 ms per call, one with 22,500 files about 80 ms. Most of
that is git itself. [algorithms.md](algorithms.md) explains why there is no index over the text.

Three kinds of files are read: code, documents (`.md`, `.rst`, `.txt` below `docs`), and config files:
workflows, build files, settings, `.env.example`, table definitions, translations. Of config files, repokin
leaves out what no person wrote or nobody asks about: lock files, fixtures, snapshots, files above 130 kB
(except YAML), rows of tables, more than 12 files of one type in one folder, JSON that is a list, and all
but one language of a translation.

## 2. Parsed files

`internal/extract` reads each file with patterns, not with a full parser. Only Go files go through the parser
of the Go standard library. It takes from a file:

- symbols with their first and last line: functions, classes, constants, types
- references: imports, routes, views, components, types used from the same package
- all words, split at capitals and underscores (`orderTotal` counts as `order` and `total`)
- headings of documents: Markdown, reStructuredText and manual pages such as `tar.1`
- lists of string values and whole numbers, because both often exist in two places without any import

Patterns keep repokin a single static program that starts in a fraction of a second for more than 20
languages. The price: unusual syntax can lose a symbol or a link. Broken code never stops the index. If
a file makes the extractor fail, its words still count, and `repokin check` names the file.

## 3. Links

`internal/graph` resolves the references to files, with one resolver per language family: module paths
from `go.mod`, prefixes from `tsconfig.json`, package names of a workspace, Laravel and Inertia
conventions, Python packages with re-exports, modules and templates that Django settings and views name in
strings, partials and associations of Rails, Rust modules and crate names from `Cargo.toml`, C includes,
and so on. Outside of PHP and JavaScript a link counts more when the file uses the other one
often than when it names it once.

Three more links need no import:

- **changed together**: files that appear in the same commits
- **same constant**: a constant like `FREE_ORDER_LIMIT` that is defined in two or three files
- **same values**: a list that holds the same values in two languages, for example an enum in PHP and
  its copy in TypeScript

## 4. Ranking

1. BM25 over the content and the symbol names of each file, plus BM25 over path and symbol names alone.
2. The score is multiplied by the share of the search words that the file holds, weighted by how rare
   they are. A file with all words beats a file with one word many times.
3. Search words in the name of the file or of its folder add up to half of the best score. Examples,
   benchmarks, fixtures and code for old versions keep 70% of their score.
4. A keyword that is exactly the name of a symbol gives a fixed bonus, and so does a text of the
   interface that the file shows.
5. The ten best files pass a small part of their score to the files they are linked to.

There are no embeddings. They would need a model or a service, and the agent already knows likely names
and can send them as keywords.

## 5. Answer

- **Config files** in lines that start with `config:`. They are ranked on their own, so they never take a
  place from a code file. Each is split by its indentation into blocks: a key with its children, a step
  of a job, a target with its commands. The blocks that hold the largest share of the question are
  listed. They are quoted only when that share is also large compared to the best code, and then the
  document gets less space.
- **Documents** that fit, up to three, each with the lines of its best sections, because a change of an
  option often has to be made there too. Changelogs, licenses and the like are left out.
- **Files with line ranges**, best first. A range is a function, a small class, the best stretches of a
  function longer than 60 lines, or a group of matching lines outside of functions, such as the fields
  of a long class. A function that the question names exactly comes first in its file. Files with a weak
  match follow in one folded line, so that they can be found but cost little.
- **Every line** with an exact option or constant, when few files hold it. For a number only the lines
  close to the topic.
- **Texts of the interface.** Code names a text by a key, so a search for the text finds no code. A
  keyword of two or more words is also looked up in the translation files of all languages. The answer
  then names the key and the lines of code that use it: "Sepetiniz boş" leads to `cart.empty` and from
  there to the component that shows it. Files above 400 kB and keys that many files share are left out.
- **Quoted text** of the best parts with line numbers, masked for secrets. The best document comes first.
  How much of it depends on its kind: one that names three or more code files of the project explains the
  code, and is quoted in full or with its opening and its best sections. Any other is a manual for users:
  one passage of up to 24 lines when it holds half of the question, otherwise nothing. The parts of all
  listed files compete for a fixed space, so there are many short quotes and not a few long ones. They are
  printed file by file. Below a quoted function, one line names the constants and helpers of the same file
  that it uses.

`parts.go` rates the ranges with BM25, like the files. Three things differ. A word is rare when few
blocks of 20 lines in the listed files hold it, because a word that names the topic is everywhere in
them. Words that stand close together count more, and so does a part that holds more of the different
words. A word with the same beginning, such as `rotation` for `rotate`, counts a quarter. The comment
right above a function belongs to it.

The size is counted in tokens at 3.5 bytes each. An answer never exceeds 20,480 bytes, because VS Code
moves larger tool results to a file and shows the model only the start. Its older Local agent does the
same with every single part above 8,192 characters, so a long answer is sent as two or three parts.

## Code map

| Folder | Content |
| --- | --- |
| `main.go`, `check.go` | command line, `check` and `eval` |
| `internal/scan` | file list, git calls, safe reading |
| `internal/extract` | symbols, references and words of one file |
| `internal/graph` | links between files |
| `internal/index` | cache, ranking and answers; `parts.go` rates the ranges, `docs.go`, `conf.go` and `uitext.go` hold documents, config files and texts of the interface |
| `internal/mcpserver` | the three MCP tools |
| `internal/setup` | `init` and `doctor` |
| `internal/text` | word splitting, token count, masking |
