<!--
PLAN TEMPLATE — guidance for whoever creates a plan. Delete this comment when creating it.

A plan is a disposable working document, not the source of truth: while implementing, code and docs/ decide. If reality diverges, update the plan — never bend the project to match it. Nothing outside plans/ may link to it. Delete it after implementation, once its contents are harvested (see guidelines/workflow.md).

Size (when between two, pick the smaller and grow the plan if the work proves it wrong):
- S: one concern inside one component; no change to a public interface, component boundary or data model. Keep Objective, Implementation plan (one line is enough), Acceptance criteria and Harvest notes; delete the other sections.
- M: changes a public interface or data model, touches several files inside one component, or involves a decision that would need defending. Keep every section; for one that doesn't apply, write "N/A" and why.
- L: spans several components or has independent parts. Keep every section; list the independent parts in Scope and group the implementation steps by part.

Sub-plans: split into 01-<sub-slug>.md, 02-<sub-slug>.md, ... in this folder only for genuinely independent parts. Each sub-plan uses this same template, sized on its own. This file then becomes the summary: keep Objective, Scope, links to the sub-plans, the global Acceptance criteria and Harvest notes.

Replace every {{field}} and delete every comment. A finished plan contains neither.
-->

# Plan: {{short descriptive title}}

**Size:** {{S | M | L}}

## Objective
{{What is being built and why, in 1-2 sentences.}}

**Fit with the Brief:** {{Which part of the Brief's Scope this serves, and confirmation that it touches no Non-goal. If it doesn't fit, the Brief is revised first, with the owner.}}

## Scope
{{What this change touches: files, components, interfaces, data.}}

## Necessary context
<!-- Curated links to the specific sections of guidelines/ and docs/ relevant to this task, not everything. Write "none yet" if the project is too new to have any. -->
{{Links.}}

## Technical decisions
<!-- State decisions as plain fact. Justify only the non-obvious or questionable ones. This section is reread during harvest: write it for that reader, not to make a case for the work. -->
{{Decisions.}}

## Implementation plan
<!-- Checklist, ticked as steps complete so another session can resume. Nest only if it genuinely helps. -->
- [ ] {{step}}

## Risks / open questions
<!-- Anything uncertain, tradeoffs not yet resolved, and anything that needs the owner's decision. -->
{{Risks and questions.}}

## Acceptance criteria
<!-- Checks, not adjectives. For each: the command to run (or observation to make) and the result that must be seen. Include the coverage expected by guidelines/testing.md. If something can't be checked mechanically, say how it will be checked. -->
- {{check — command or observation — expected result}}

## Documentation & guidelines impact
<!-- Which parts of docs/ and which guidelines this change will touch, using the routing in guidelines/documentation.md — or "none — nothing new needs explaining". -->
{{Impact.}}

---

## Post-implementation: harvest notes
<!-- Filled in at the end, before deleting the plan. For every decision, resolved risk and deviation: does it meet the harvest criterion (would it change how someone should reason about the code going forward)? If yes, note where it moved (e.g. "moved to guidelines/architecture.md"). If no, note that it was discarded. -->
{{Harvest notes.}}
