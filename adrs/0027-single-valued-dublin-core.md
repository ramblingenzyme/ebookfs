---
status: accepted
date: 2026-10-01
---

# Repeatable Dublin Core elements are read as single-valued

## Context and Problem Statement

The EPUB spec allows some Dublin Core elements to repeat: description,
language, publisher, and rights are all marked as "Repeatable" in §5.5.3.2.1.
The question is whether to model them as slices.

## Considered Options

- Model them as slices, matching the spec's allowance for repetition
- Read only the first non-empty element and write to the primary element

## Decision Outcome

Single-valued. The alternative would handle edge cases like co-publishers or
multi-language descriptions, but those are rare in personal libraries. Most
books have one description, one language, one publisher, and one rights
statement. This package reads only the first non-empty element and writes to
the primary element, leaving extras untouched.

This decision applies to description, language, publisher, and rights. Other
repeatable fields (title, authors, subjects, contributors) are genuinely
multi-valued and are handled as slices.

### Consequences

A book with multiple publishers shows only the first. If that becomes a real
problem, the fields can be promoted to slices without breaking the file format:
the reconciliation logic would match subjects, preserving extras rather than
leaving them untouched.
