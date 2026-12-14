---
status: accepted
date: 2026-12-15
---

# A repeated value in a list field counts once, at its first position

## Context and Problem Statement

Authors, contributors, subjects and tags are ordered lists, and files repeat
values in them: a creator listed twice, a role repeated on one contributor
element, a tag repeated in a hand-edited `meta.toml`. The index keys each
entry on the book and the value, and the directory name joins the authors.

## Considered Options

- Keep repeats as the file holds them
- Refuse the book
- Drop each repeat, keeping the first occurrence's position

## Decision Outcome

Drop repeats, and the first occurrence wins. Keeping them breaks the index key
and files the book under a directory naming one author twice. Refusing the
book loses it over a defect that carries no information.

Authors repeat by name, contributors by name and role together, and subjects
and tags by value. The rule holds in three places. The library drops repeats
from what it reads out of the epub and `meta.toml`. `pkg/epub` writes a
repeated value once, though it reports the file as it stands (ADR-0025),
apart from a role repeated on one element. Validation refuses a repeat in an
edit, since the caller owns that input and a repeat there is a mistake.

### Consequences

A new list field needs the rule in all three places, and
`docs/adding-a-field.md` lists them. An edit to a field writes it without the
file's repeats.
