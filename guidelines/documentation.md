# Documentation

> How this project's documentation is organized and maintained, and where each kind of knowledge goes. Like the other files in `guidelines/`, this is a standing document of intent — it doesn't change with each feature. It does not cover the step-by-step workflow (`guidelines/workflow.md`).

## What documentation is for

Documentation exists so a reader can understand the project as it stands — its behavior, its interfaces, its design — without reading the code. Every candidate sentence has to pass one test:

> Does this help the reader understand the project?

If the honest answer is "it explains what changed", "it records why we chose this over something else", or "it notes that there used to be a bug", the answer is no. That material belongs to the change that produced it, not to the documentation.

## Where something goes

When a change produces a fact or decision worth keeping, route it by what it is:

1. **Describes how the system works today** (behavior, interfaces, structure as built) → `docs/`.
2. **A rule or intent that must be respected from now on** (architecture, conventions, constraints, vocabulary) → the guideline that owns it (see the table in `AGENTS.md`).
3. **The how or why of the change itself** (route taken, rejected alternatives, history, bug notes) → discarded with the plan.

A fact lives in exactly one of these places.

## When a change updates documentation

Not every change touches `docs/`. A change updates it only when, as a result of that change, something in the project — a behavior, an interface, a concept, a limit, a structure — now exists, differs or no longer exists in a way that needs text to be understood easily. Examples: a new public interface, a new configuration concept, a changed user-visible flow, a design that is no longer evident from the code, a documented feature that was removed or renamed.

A change does not touch documentation when it:

- fixes a bug and restores behavior that was already documented, or that never needed explanation;
- refactors internals without changing anything observable;
- adds implementation detail that only matters while reading the diff.

When in doubt, ask: would a reader arriving after this change be missing something they need, or be misled by something `docs/` still says? If not, don't write. Documentation stays proportional to the project: depth is added where a reader needs it, never by habit.

## What belongs here

Documentation describes the **current state of the code**: what it does and how it works today.

- State what is true now, not the route to it. `explanation/` may say why the *current* design is the way it is when that is needed to understand it; it is never a decision log or a comparison with rejected alternatives.
- Link to code, configuration and external sources instead of duplicating them — duplicated text drifts.
- Keep each fact in one place.
- Keep it proportional: cover what exists, not what might exist. More prose is not more coverage.

The harvest step in `guidelines/workflow.md` applies the same test to decisions coming from a plan: only what a future reader would need to understand the project is kept, and everything else is discarded with the plan.

## Structure

Documentation lives under `docs/`, split by audience, following [Diátaxis](https://diataxis.fr/):

```text
docs/
  user/
    tutorials/      # learning-oriented, step-by-step, for newcomers
    how-to/         # goal-oriented guides for specific tasks
    reference/      # accurate, complete technical description (APIs, config, CLI, etc.)
    explanation/    # conceptual understanding of how the system works today
  dev/
    tutorials/
    how-to/
    reference/
    explanation/
```

Only create the subfolders that actually have content — don't scaffold all eight upfront. An absent quadrant is the correct state until the project has something that belongs in it.

## Coverage

Coverage means: for every part of the project someone needs to understand or operate, the matching quadrant exists and answers its question. When the project has something to teach, guide, specify or explain, that quadrant is written; when it doesn't, the quadrant stays absent.

| Quadrant | Answers | Required when |
|---|---|---|
| `tutorials/` | "How do I get started?" | There is a surface (UI, CLI, API) a newcomer must learn step by step. |
| `how-to/` | "How do I accomplish X?" | There are recurring tasks with more than one step or non-obvious setup. |
| `reference/` | "What exactly is X?" | The project exposes interfaces: commands, APIs, configuration, data formats. |
| `explanation/` | "How does this work, and why is it like this?" | The design isn't evident from the code, or people keep asking about it. |

`docs/dev/explanation/` is also where the as-built architecture is described, as distinct from the target architecture in `guidelines/architecture.md`.

## When code and documentation disagree

- `docs/` describes the code as it is: if they disagree, `docs/` is stale and gets updated to match the code.
- `guidelines/` states intent: if the code disagrees with a guideline, either the code gets aligned, or the divergence is a real decision — in that case raise it with the project owner rather than silently rewriting the guideline.
