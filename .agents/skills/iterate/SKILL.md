---
name: iterate
description: >-
  Autonomously rank open MarkHub GitHub Issues, pack one cohesive session-sized
  batch, and ship it end-to-end (branch, tests, doc sync, PR, CI, squash-merge,
  and release tag). Use when the user asks what is queued or starts an
  improvement round ("看看积压", "开工", "迭代", "修一批").
---

# MarkHub Iterative Batch Runner

Pick the highest-value cohesive batch of open GitHub Issues, implement and verify it in one clean PR, merge to `main`, and decide whether to tag a release for VPS auto-update.

## Steps

### 1. Sync `main` and survey open issues
1. Run `git checkout main && git pull --ff-only`.
2. Load open issues:
   `GH_PAGER=cat gh issue list --state open --limit 100 --json number,title,labels,body,createdAt`

**Done when**: local `main` is up to date and all open issues, labels, and `depends-on` links are inspected.

### 2. Rank and pack one cohesive batch
1. Rank unblocked issues in priority order:
   1. Blocking or data-risk `bug` issues (`P0`);
   2. User-`pinned` issues (pulling in any prerequisite `depends-on: #N` first and noting why);
   3. High-leverage unblockers (changes that simplify or supersede other queued issues);
   4. Highest pain-to-effort same-area cluster.
2. Pack **one** cohesive batch shape for this session (keep unrelated risk tracks separated):
   - **Hotfix**: 1 blocking `bug` → isolated PR.
   - **Same-area polish batch**: 3–6 `size:S` issues in the same `area:*` → 1 combined PR.
   - **Focused feature**: 1 `size:M` issue (+ at most 1–2 `size:S` fixes in the exact same files) → 1 PR.
   - **Structural refactor**: 1 `size:L` or `refactor` issue strictly alone → 1 PR. If larger than one session, break it into an ordered DAG in `docs/plan.md` and switch to `run-plan`.
3. Follow the user's branch:
   - **Queue preview only** ("看看积压", "下一步打算做什么"): report the ranked backlog and proposed next batch with rationale, then stop.
   - **Unaligned design**: if the top issue still has unresolved design questions, pause and align with the user before editing code.
   - **Execute** ("开工", "迭代", "修一批", `/iterate`, honoring any user scope/budget hint): state the selected `#N` issues and batch rationale concisely in Simplified Chinese, and cut a branch (`fix/...`, `polish/...`, `feat/...`, or `refactor/...`).
4. **Auto-title Antigravity session** (whenever `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID` are set, on Execute):
   - Read the built-in `conversations` skill and call `UpdateConversation` on `$ANTIGRAVITY_CONVERSATION_ID` to set a concise Chinese title reflecting the selected batch (single issue: `#<N> <中文短标题>`, e.g. `#52 简化单主名标签模型`; multi-issue batch: `#<N1>,#<N2> <中文短标题>` or `批次(#<N1>等) <中文短标题>`, ~16–22 chars so the sidebar stays readable).
   - If the terminal sandbox blocks the localhost HTTP call, rerun only that `curl` with `BypassSandbox: true`. Skip only when `ANTIGRAVITY_LS_ADDRESS` is unset.

**Done when**: one cohesive batch is locked in on a dedicated branch from `main` and the Antigravity session title reflects the chosen batch (or preview/design-alignment cleanly stopped).

### 3. Implement, test, and sync contracts & docs
1. Implement all issues in the batch with focused tests:
   - For SQLite schema migrations, add a test upgrading from the previous schema with realistic seeded data.
   - For radical domain/schema overhauls, transform via versioned `export.json` rather than brittle multi-table SQLite rebuild DDL.
   - For Web UI changes, verify via tests/build and visual inspection when available.
2. Sync documentation in the same PR whenever domain terms, user-facing behavior, or architecture assumptions change (`GLOSSARY.md`, `docs/requirements.md`, `docs/architecture.md`).
3. Run `mise run gen` (when `sqlc`, Huma OpenAPI, or `shared/url-rules.json` changed) and `mise run check` (plus `pnpm --dir web run build` when `web/` changed).

**Done when**: `mise run gen` leaves zero drift, `mise run check` passes completely, and docs accurately match the updated behavior.

### 4. PR, CI, squash-merge, and release decision
1. Commit on the batch branch, push `-u origin <branch>`, and open a PR listing `Closes #N` for every issue in the batch with matching labels.
2. Watch CI checks until all checks pass: `GH_PAGER=cat gh pr checks <PR> --watch --interval 10`. Fix any failure before proceeding.
3. Squash-merge and delete branch: `GH_PAGER=cat gh pr merge <PR> --squash --delete-branch`.
4. Sync local `main`: `git checkout main && git pull --ff-only && git fetch --prune` and confirm clean `git status`.
5. Decide whether to cut a semver tag (`git tag vX.Y.Z && git push origin vX.Y.Z`) on `main`:
   - **Tag now** (Patch `vX.Y.(Z+1)` for fixes/polish/small tweaks; Minor `vX.(Y+1).0` for notable features or schema migrations): default for backward-compatible runtime changes; triggers `.github/workflows/release.yml` to publish GHCR `:latest` for VPS auto-update.
   - **Skip tag**: docs, skills, or CI-only changes with no runtime effect.
   - **Hold tag**: changes requiring manual VPS prep (such as a new `.env` variable or logical export/re-import switch) or an incomplete multi-PR refactor. Tell the user the exact VPS prep step and wait for confirmation before tagging.

**Done when**: PR is squash-merged, local `main` is clean and synced, and release tagging is executed, skipped, or explicitly held per rule.

### 5. Concise handoff
Report in **Simplified Chinese (简体中文)**:
- PR link, closed `#N` issues, and key changes;
- Release tag status (pushed tag, skipped, or held with exact VPS prep instructions) and whether local CLI or Zen/Firefox `.xpi` also needs updating;
- Remaining top queued work for the next round.
