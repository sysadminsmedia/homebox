---
name: plan-review-pr-fix-merge
description: >-
  Default end-to-end engineering workflow for this repository: plan changes,
  get cross-model-family review from a stronger model, implement in incremental
  commits, open a PR, watch and fix CI and Codex Review issues, and merge once
  green. Use by default for feature work, refactors, and bug fixes unless the
  user explicitly opts out (e.g. read-only research or local-only edits).
---

# Plan → Review → PR → Fix → Merge

Use this workflow **by default** for changes in this repository unless the user explicitly asks for a different workflow (such as read-only analysis, a draft only, or local uncommitted edits).

## Core Rule: Cross-Model-Family, Stronger-Model Reviews

Every review (especially the plan review, and code review when warranted) **must** follow these rules:

1. **Different model family:** The reviewer must belong to a **different model family** than the model that authored the plan or code (e.g. **Claude** vs. **Gemini** vs. **GPT** vs. **DeepSeek** vs. **GLM**). Never self-review with the same model family.
   - Authored by **Gemini** → reviewed by **Claude** or **GPT**.
   - Authored by **Claude** → reviewed by **GPT** or **Gemini**.
   - Authored by **GPT** → reviewed by **Claude** or **Gemini**.
2. **Stronger model for plan reviews:** Pick a **stronger / top-tier frontier model** from that different family for the plan review (using high reasoning effort when available) rather than a lighter/smaller tier than the authoring model.
3. **Prefer native harnesses:** When multiple providers expose the target reviewer model, prefer the **native harness** (**Codex**, **Claude Code**, **Antigravity**) over wrapper, proxy, or third-party aggregator providers.
4. **No silent fallback:** Check available providers/models before delegating. If no stronger cross-family model is available in the current environment, tell the user rather than silently falling back to the same family.

## Workflow Steps

### 1. Plan
- Research all relevant parts of the repository (frontend, backend, build/config, and tests) before proposing changes.
- Write a concrete implementation plan covering goals, affected files, key design decisions, edge cases, and a verification plan.
- Clarify genuinely ambiguous requirements with the user before proceeding.

### 2. Cross-Model Plan Review
- Delegate the plan to a read-only reviewer subagent following the Core Rule above.
- Ask the reviewer to inspect the codebase, validate assumptions, check for regressions or missed edge cases, and return an explicit verdict (**APPROVED** or **CHANGES REQUESTED**).
- If changes are requested, revise the plan to address every blocking finding and re-review (including prior findings and how they were resolved) until approved.

### 3. Implement in Incremental Commits
- Begin implementation only after the plan is approved.
- Group changes into logical, self-contained incremental commits (e.g. dependencies/config → core engine → feature integrations → tests).
- Follow repository guidelines in `.github/AGENTS.md` (regenerate Swagger and TypeScript types when API contracts change, run linters, typecheck, and run relevant unit and E2E tests).

### 4. Push & Open Pull Request
- Push the feature branch and open a PR against the default branch with a concise summary, notable design decisions, and verification results.
- Link the PR to the current thread/session if your environment tracks PRs.

### 5. Watch CI & Codex Review, Then Fix
- Watch the PR for CI checks and automated Codex Review feedback.
- On CI failures: inspect failing logs, reproduce locally when possible, fix the root cause, verify, commit, and push.
- On Codex Review (or human reviewer) comments: evaluate each finding carefully, fix valid issues cleanly (no band-aids), commit, and push.
- Continue watching until **all required CI checks and Codex Review are green** with no unresolved blocking feedback or merge conflicts.

### 6. Merge
- Confirm the branch is up to date, CI is green, Codex Review is green/clear, and no blocking issues remain.
- Merge the PR cleanly and stop any active PR watch before returning a concise summary.
