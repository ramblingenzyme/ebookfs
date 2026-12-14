---
status: proposed
date: 2026-12-08
---

# Hooks are registered on an opened library before it starts, and never after

## Context and Problem Statement

`library.Open` opens the storage (root lock, index, startup reconcile) and returns a library that is already live. Every mutation is available the moment it returns, and `AddHook` stays callable for the library's whole lifetime.

A hook consumer needs a phase the API does not have: initialised from the library's current state, and only then hearing events. The 9P frontend builds it by call order. It registers its book registry, then loads it from a full search, so an edit landing between the search and the load is overwritten by a stale snapshot until that book's next event. The kosync frontend rebuilds its document-ID index inside `Setup`, which `AddHook` runs before registering. No event reaches the index mid-rebuild, but a mutation during `Setup` reaches kosync not at all. A book ingested then gets no sidecar until the next restart. Nothing can mutate at either point today, since every frontend starts serving later, but only the ordering of `main` guarantees that.

The `Hook` doc already describes `Setup` as running "during library initialization", so the intended contract is narrower than the API. `Setup(root, stateDir)` cannot do the initialisation by itself, since it gets paths and no library to read from. kosync implements it only by keeping its own library reference, and ignores both arguments.

## Considered Options

- Split the library's lifetime into a builder and a started library
- Hooks passed as an `Open` option
- A runtime freeze, with `AddHook` returning an error after a `Start` call

## Decision Outcome

Split the library's lifetime into two types.

- `library.Open(cfg, opts...)` opens the storage as now, and returns a `*Builder`. It offers `AddHook` and the reads a hook needs to initialise: `Search`, `Get`, `Content`, `ReadSidecar` and `WithSidecars`.
- `AddHook(h)` calls `h.Setup(b)` and registers the hook once it returns. `Setup` receives the `*Builder` in place of `root` and `stateDir`.
- `b.Start()` freezes the hook set and returns the `*Library`. Only `*Library` carries `Edit`, `Update`, `Delete` and `CreateIngest`. `*Library` has no `AddHook`.

So no outside mutation exists while any `Setup` runs, and a late registration does not compile. A consumer registers on the builder, and serves from the `*Library` that `Start` returns.

Hooks passed as an `Open` option give one type and no window. But a hook is then constructed before any library exists, and the 9P registry's construction already needs the library's data.

A runtime freeze is the smallest change, but it is today's ordering convention reported at runtime, not ruled out.

### Consequences

Good:

- A consumer initialises from a library nothing else can change. kosync's `Setup` keeps its index restore, now with no window, and the 9P registry loads in its `Setup`.
- The startup order lives in the types, so a new frontend cannot get it wrong.
- A future "before serving" step has a place to go, with no new option.

Bad:

- A breaking change to the public `pkg/library` API. `Open` returns a different type, and `Hook.Setup` changes signature.
- Read methods appear on both types. They share one implementation, but the method set doubles.
- `fs.New` and `kosync.New` each split in two. One half registers on the builder, and the other serves from the started library. `main` gains the `Start` call between them.
- A hook cannot be added to a running library. No caller does this today.
