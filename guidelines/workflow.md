# Workflow

> The method: how work happens in this project — source-of-truth precedence, the normal workflow for a change, and the standing rules. Frozen once bootstrap is complete. It does not cover project content (the Brief in `AGENTS.md`, the other guidelines, `docs/`) nor how documentation is organized (`guidelines/documentation.md`).

## Source of truth

- **Intent:** the Brief (`AGENTS.md`) and the guidelines state what the project should be. Only the project owner changes the Brief.
- **Reality:** the code and `docs/` state what the project is.
- **Plans** describe a future change and are disposable. They are never a source of truth.
- **Conflicts:** code vs `docs/` and code vs `guidelines/` are resolved as described in `guidelines/documentation.md`, under "When code and documentation disagree".

## Normal workflow

If a plan diverges from reality during implementation, update the plan — never bend the project to match it. Nothing outside `plans/` may link to a plan: plans get deleted.

1. **Decide whether the change needs a plan** (see "Non-trivial changes" below). Check `plans/` for an open plan covering the same ground; if one exists, extend it instead of starting a parallel one. Otherwise create `plans/<slug>/plan.md` from `plans/_template/plan.md`, with a short kebab-case slug (e.g. `add-oauth-login`) and the size that fits (the template defines S, M and L).
2. **Check the change against the Brief.** It must serve the Scope and touch no Non-goal. If it doesn't, stop and raise it with the owner: the Brief is revised first.
3. **Pull only the context you need** from `guidelines/` and `docs/`. Don't load everything.
4. **Implement** according to the plan, ticking its checklist as steps complete so another session can resume.
5. **Verify.** Run the relevant commands from `Commands` in `AGENTS.md`, meet the coverage expected in `guidelines/testing.md`, respect any target in `guidelines/non_functional.md` that the change affects, and check the plan's acceptance criteria. Fix the cause of any failure before continuing. A check that cannot be run is reported as not run, never as passed.
6. **Update documentation and guidelines.** Apply the test and the routing rule in `guidelines/documentation.md`, then walk this checklist:
   - Did something that `docs/` describes (or now needs to describe) change, appear, get renamed or get removed? → update `docs/`.
   - Did the change introduce a domain term? → add it to the Glossary in `guidelines/architecture.md` before naming anything with it.
   - Did a component, boundary, data model or external dependency change? → update `guidelines/architecture.md`.
   - Did a lasting convention appear? → update the guideline that owns it (`code_style.md`, `testing.md`, `design.md`, `delivery.md`, `non_functional.md`).
   If none applies, leave documentation alone.
7. **Harvest.** Re-read the plan. Move anything that meets the harvest criterion into `guidelines/` or `docs/`, as routed by `guidelines/documentation.md`. Everything else is discarded with the plan.
8. **Delete `plans/<slug>/`.** Git history is the archive.

## Definition of done

A change is done only when steps 4–8 are complete and the plan's acceptance criteria pass. For a change made without a plan, the same standard applies directly: implement, verify, update documentation where required, and record the decisions the change introduced.

A session is done when every change in it is done and nothing is left waiting silently: owner input the work still needs stays recorded where it waits (see "Pending owner input").

## Standing rules

- **Method freeze.** The method is `guidelines/workflow.md`, `guidelines/documentation.md`, the templates under `plans/_template/` and the folder layout. Once bootstrap is complete, it changes only when the user explicitly asks. A decision that would change the method is proposed to the user, never applied silently or harvested. Everything else (the Brief, the other guidelines, `docs/`) evolves through the normal workflow. Deleting `guidelines/bootstrap.md` at the end of bootstrap is part of the method, not a change to it.
- **Harvest criterion.** A decision from a plan is written into `guidelines/` or `docs/` only if it would change how someone (agent or human) should reason about the code going forward. Implementation trivia is discarded with the plan.
- **Decisions without a plan.** When a decision is made outside a plan and meets the harvest criterion, record one line of *why* in the relevant file under `guidelines/` at the moment of the decision. A deleted plan and an ended session are not archives.
- **Placeholders.** In a template, a field to complete is wrapped in double curly braces and fill-in guidance is an HTML comment. A completed file contains neither: it holds content, an explicit statement that the section doesn't apply (e.g. "No build step yet", "N/A — no persistence"), or a pending marker. `plans/_template/` is exempt, because templates are meant to carry both. Check with `grep -rnE '\{\{|<![-][-]' AGENTS.md README.md guidelines docs`, which must print nothing. Never invent content to fill a field.
- **Pending owner input.** When something needs the project owner and can't be resolved now, record it and move on — nothing waits silently:
  - If a plan covers it, put it under "Risks / open questions" in that plan.
  - If a file waits on it, leave this marker in that file: `> **PENDING (owner):** <the concrete question>`. `grep -rn "PENDING (owner)" . --exclude=workflow.md` lists everything waiting.
  - Otherwise, write it to `plans/_pending/questions.md` using `plans/_template/questions.md`.
  Delete the file or marker once the answer has been incorporated.
- **Proportionality.** Guidelines scale with the project, like `docs/`. A section with nothing to say gets one line ("N/A — <reason>"), not filler.
- **Guideline files.** Each guideline has an H1 title, a blockquote saying what it covers and what it does not (that is what tells an agent whether to read it), then its sections. Add a guideline only when the aspect is project-wide and has no natural section in an existing file; otherwise extend the file that owns it. The "Where to find things" table in `AGENTS.md` lists exactly the files under `guidelines/`, each in one row, and is updated in the same change that adds, splits or removes a guideline.
- **Domain terms.** When `guidelines/architecture.md` has a Glossary, use its terms for the concepts it defines. When a term is missing or ambiguous, add it there before choosing a name.
- **One copy of each file.** A template becomes the project's file by being completed in place. Never keep a blank template and a filled file side by side.
- **Non-trivial changes.** A change needs a plan when it adds or alters a component boundary, a public interface, a data model, or a technical decision that would need defending — or when it spans several concerns. Copy fixes and small isolated fixes don't. When in doubt, write the plan and size it to match; an `S` plan is still a plan and should stay small.
- **Hierarchical plans are the exception.** Split a plan into sub-plans only when it has two or more genuinely independent parts that could be implemented, tested and harvested separately. A long but sequential plan stays one file.
- **Optional guidelines.** `guidelines/design.md` exists only if the project has a user interface; the no-UI decision is recorded in the Brief's Non-goals and deletes that file. `guidelines/delivery.md` exists only if a pipeline builds or deploys the project, and `guidelines/non_functional.md` only if non-functional requirements matter to it. If one of them becomes relevant later, create it following the "Guideline files" rule.
