# Which search algorithm is the fastest?

January 2027, Apple M2, Go 1.27. Before we made repokin faster, we built about 150 variants of the steps that
search, count, mask and rank text, and let them run against each other. This page ranks them and says
which ones we took.

**The short answer:** an index over the text of the code is up to 1,000 times faster than reading the
lines, and repokin does not have one. Looking up one name took half a millisecond without it, while a
question took 29 ms. Most of that was git, hiding secrets and copying lines, so we worked on those. Now it
takes 15 ms.

## The test

Six public repositories in memory: caddy, excalidraw, composer, fmt, trpc and hexpm, together 4,680 files
and 34 MB. Every variant had to give the same result as repokin did, or it was thrown out. The times are
for all six repositories together, one thread unless the name says otherwise. "Before" is repokin in
December 2026. "Build" is the time to prepare the data, which an edit makes necessary again at least for
the changed file.

## One name as a whole word

44 names in every repository, 264 lookups.

| Rank | Algorithm | ms | Speed | Build, ms | Memory, MB |
| --- | --- | --- | --- | --- | --- |
| 1 | Index of whole names with their lines | 0.13 | 1,024 | 207 | 54 |
| 2 | Trigrams with their places, as in Zoekt | 3.75 | 36 | 102 | 179 |
| 3 | Suffix array | 4.5 | 30 | 1,098 | 210 |
| 4 | Trigram lists with masks | 9.3 | 14.5 | 324 | 41 |
| 5 | Sparse n-grams | 9.3 | 14.4 | 1,277 | 119 |
| 6 | Trigram lists, as in codesearch | 12 | 11 | 299 | 52 |
| 7 | Trigram Bloom filter for each file | 12 | 11 | 36 | 6 |
| 8 | Bloom filter of names, then the rarest pair of bytes with NEON | 16 | 8.1 | 151 | 1.4 |
| 9 | FM-index | 25 | 5.4 | 1,209 | 109 |
| 10 | Rarest pair of bytes with `memchr` | 44 | 3.0 | 0 | 0 |
| 11 | BNDM | 66 | 2.0 | 0 | 0 |
| 12 | Raita, Horspool, Sunday | 72-76 | 1.8 | 0 | 0 |
| 13 | Shift-Or | 125 | 1.1 | 0 | 0 |
| 14 | **Before: lines and `strings.Index`** | 132 | 1 | | 53 |
| 15 | Rabin-Karp | 229 | 0.6 | 0 | 0 |
| 16 | Two-Way | 243 | 0.5 | 0 | 0 |

Ranks 10 to 16 first ask which files hold the words of the name, which repokin knows anyway.
**Not taken:** the best possible gain is 0.5 ms for one name, 2-4% of a question.

## The same in any case

| Rank | Algorithm | ms | Speed |
| --- | --- | --- | --- |
| 1 | Index of whole names with their lines | 4.6 | 911 |
| 2 | Bloom filter, then the rarest pair with NEON | 18 | 231 |
| 3 | Bloom filter, then `memchr` for both cases | 23 | 183 |
| 4 | Trigram lists, then the rarest pair | 73 | 58 |
| 5 | `memchr` for both cases | 140 | 30 |
| 6 | A second copy of the text in lower case | 139 | 30 |
| 7 | BNDM, Horspool, Sunday | 170-181 | 23-25 |
| 8 | **Taken: look for the rarest letter before a line is copied** | 604 | 7 |
| 9 | Before, with its filter of files | 1,260 | 3.3 |
| 10 | Before: every line in lower case | 4,200 | 1 |

Rank 8 is a few lines of code and needs no memory. What is left is 2 ms for one name.

## A part of a word or a sentence

28 texts in every repository.

| Rank | Algorithm | ms | Speed |
| --- | --- | --- | --- |
| 1 | Suffix array | 5.3 | 245 |
| 2 | Trigrams with their places (Zoekt) | 8.6 | 150 |
| 3 | Index of whole names with their lines | 19 | 68 |
| 4 | Sparse n-grams | 23 | 56 |
| 5 | Trigram Bloom filter for each file | 26 | 50 |
| 6 | Trigram lists (codesearch) | 29 | 45 |
| 7 | Bit-sliced trigrams | 31 | 42 |
| 8 | FM-index | 51 | 25 |
| 9 | Rarest byte, files side by side | 68 | 19 |
| 10 | Rarest byte | 237 | 5.4 |
| 11 | `strings.Index` over the whole file | 965 | 1.3 |
| 12 | Before: `strings.Contains` for every line | 1,291 | 1 |

repokin asks this only about files that are not indexed. It started `git grep` for it. **Taken:** its own
search over those files, side by side. It needs about 5 ms where `git grep` needed 40.

## Many words at once

| Rank | Algorithm | ms | Speed |
| --- | --- | --- | --- |
| 1 | Index from words to lines | 1.0 | 107 |
| 2 | Table of three letters, six positions at a time | 10.5 | 10 |
| 3 | Blocks of 64 bytes, pairs at the start of a word | 13.6 | 7.9 |
| 4 | Teddy with byte tables | 13.6 | 7.9 |
| 5 | Wu-Manber | 17.5 | 6.1 |
| 6 | Shift-And with buckets (FDR) | 17.9 | 6.0 |
| 7 | Aho-Corasick | 34 | 3.2 |
| 8 | Commentz-Walter | 49 | 2.2 |
| 9 | Before: split every word, look it up in a map | 108 | 1 |

**Not taken:** only the files that are shown are searched like this, which is a part of a millisecond.

## The best files of a BM25 search

14 questions in every repository.

| Rank | Algorithm | ms | Speed |
| --- | --- | --- | --- |
| 1 | Scores worked out in advance (BM25S) | 6.4 | 12.5 |
| 2 | Window of 4,096 files with a bit for each (Tantivy) | 6.8 | 11.8 |
| 3 | **Taken: one array of scores, 30 best in order** | 8.0 | 9.9 |
| 4 | 16-bit scores, then exact ones | 12 | 6.4 |
| 5 | MaxScore | 17 | 4.6 |
| 6 | File by file (DAAT) | 19 | 4.3 |
| 7 | By impact (JASS) | 29 | 2.8 |
| 8 | WAND | 37 | 2.1 |
| 9 | Block-Max WAND | 41 | 2.0 |
| 10 | Threshold algorithm of Fagin | 65 | 1.2 |
| 11 | Before: a map of scores, sorted | 80 | 1 |
| 12 | No index, ask the words of each file | 165 | 0.5 |

WAND and its relatives skip files that cannot win. They were made for millions of documents. With a few
thousand files the bookkeeping costs more than it saves.

## Hiding secrets

Every line of the six repositories.

| Rank | Algorithm | ms | Speed |
| --- | --- | --- | --- |
| 1 | Teddy finds candidates, a lazy DFA checks them | 24 | 207 |
| 2 | Lazy DFA of all patterns | 39 | 126 |
| 3 | Teddy, then single patterns and a look at the value | 62 | 80 |
| 4 | Aho-Corasick, Wu-Manber or Shift-And as a gate | 418-422 | 12 |
| 5 | **Taken: table of first bytes as a gate** | 473 | 10 |
| 6 | One pattern of all words first | 2,510 | 2 |
| 7 | Before: all patterns on every line | 4,940 | 1 |
| 8 | All patterns in one | 5,618 | 0.9 |

An answer has a few hundred lines. With the gate they take less than 1 ms, so the simple gate is enough.
A wrong automaton would show a credential, and nobody would notice.

## Reading and counting

| Reading all files | ms | Speed |
| --- | --- | --- |
| Open once below the project folder, 4 readers | 27 | 5.3 |
| The same, 8 readers | 40 | 3.5 |
| `os.ReadFile`, which follows links out of the project | 41 | 3.5 |
| `mmap` | 42 | 3.4 |
| `git cat-file --batch` | 128 | 1.1 |
| Before and now: `os.Root` | 143 | 1 |

| Counting all words | ms | Speed |
| --- | --- | --- |
| Blocks of 64 bytes and an open table | 101 | 3.3 |
| Table of byte classes and an open table | 123 | 2.8 |
| Before: a map | 338 | 1 |

Both happen once for each file. **Not taken** for reading, because only `os.Root` is the same and safe on
every system. For counting, repokin now remembers each spelling instead, which was enough.

## What made repokin faster

Milliseconds after each step, the mean of 14 public repositories. The last column is the time to take in
one changed file in trpc, which has 1,346 code files.

| Step | A question | First index | After an edit |
| --- | --- | --- | --- |
| Before | 28.7 | 85 | 57 |
| Start the real git. `/usr/bin/git` on a Mac is a small program that first looks for it | 20.3 | 76 | 48 |
| Count words with a table that remembers each spelling, run patterns only on lines that can match | 19.4 | 51 | 32 |
| No table of all words of the project, each file keeps its own | 19.9 | 48 | 23 |
| Mask only lines that speak of a credential | 14.0 | 48 | 23 |
| Own search instead of `git grep`, and the check before a line is copied | 14.2 | 50 | 23 |
| Scores in an array instead of a map | 13.6 | 50 | 23 |
| Better answers and the texts of the interface, which cost a little again | 14.7 | 54 | 24 |

Of the 15 ms, 10 are spent on asking git for changes. Nothing on this page can make that part faster.
