---
name: iterate
description: >-
  Autonomously rank open MarkHub GitHub Issues, pack one cohesive session-sized
  batch, and ship it end-to-end (worktree isolation, tests, doc sync, PR, CI,
  squash-merge, cleanup, and on-demand release tagging). Use when the user asks
  what is queued or starts an improvement round ("看看积压", "开工", "迭代", "修一批").
---

# MarkHub Iterative Batch Runner

Pick the highest-value cohesive batch of open GitHub Issues, implement and verify it inside an isolated `git worktree`, resolve any concurrent `main` drift cleanly, merge to `main`, clean up worktree/branch/labels, and report release readiness (deferring release tags by default so runtime changes batch cleanly unless the user asks to release).

## Steps

### 1. Sync `origin/main` and survey open issues & active claims
1. Run `git fetch origin --prune`. If the primary checkout is on `main` with a clean tree, also run `git pull --ff-only`; leave the primary checkout on `main` so concurrent sessions never collide.
2. Load open issues and open PRs:
   - `GH_PAGER=cat gh issue list --state open --limit 100 --json number,title,labels,body,comments,createdAt`
   - `GH_PAGER=cat gh pr list --state open --json number,title,headRefName,body,files`
   - For Dependabot PRs, also check age, CI, merge state and auto-merge. Surface security updates immediately. Once a week (oldest outstanding PR ≥ 7 days), prioritize a dedicated dependency batch after P0s and explicit user priorities. Include major upgrades and stalled updates. Refresh stale branches and rerun checks, review breaking changes and release requirements, and leave healthy queued auto-merges alone. When consolidating, verify each replacement on main before closing superseded PRs. Do not mix dependency work into a scoped feature batch.
3. Treat every issue labeled `in-progress` or referenced by an open PR (`Closes #N`) as actively claimed, and read its latest claim comment to note its tentative touched modules. (If the user asks to clear stale locks, verify no active PR exists before removing `in-progress`.)

**Done when**: `origin/main`, all open issues, open PRs, and active `in-progress` claims are loaded.

### 2. Rank, pack, claim, and isolate in a `git worktree`
1. Exclude claimed (`in-progress` or open-PR) and blocked (`depends-on` unresolved) issues. When other `in-progress` issues exist, prefer **unrelated / low-overlap** issues (avoid rewriting the same core UI component or DB table simultaneously; minor overlap in generated files, tests, or docs is fine and self-resolved on rebase).
2. Rank unblocked candidates:
   1. Blocking or data-risk `bug` issues (`P0`);
   2. User-`pinned` issues (pulling in any prerequisite `depends-on: #N` first and noting why);
   3. High-leverage unblockers (changes that simplify or supersede other queued issues);
   4. Highest pain-to-effort same-area cluster.
3. Pack **one** cohesive batch shape (keep unrelated risk tracks separated):
   - **Hotfix**: 1 blocking `bug` → isolated PR.
   - **Same-area polish batch**: 3–6 `size:S` issues in the same `area:*` → 1 combined PR.
   - **Focused feature**: 1 `size:M` issue (+ at most 1–2 `size:S` fixes in the exact same files) → 1 PR.
   - **Structural refactor**: 1 `size:L` or `refactor` issue strictly alone → 1 PR. If larger than one session, break it into an ordered DAG in `docs/plan.md` and switch to `run-plan`.
4. Follow the user's branch:
   - **Queue preview only** ("看看积压", "下一步打算做什么"): report in **Simplified Chinese** three groups — **进行中 (`in-progress`)** / **建议下一批** / **其余待办与阻塞项** — then stop.
   - **Unaligned design**: if the top issue still has unresolved design questions, pause and align in Simplified Chinese before claiming or editing code.
   - **Standard execute** ("开工", "迭代", "修一批", `/iterate`, honoring any user scope/budget hint): state the selected `#N` issues and batch rationale concisely in Simplified Chinese.
5. **Claim selected issues on GitHub** (before editing code):
   - Add the `in-progress` label to each selected issue (`gh issue edit <N> --add-label in-progress`) and post a brief 2-line claim comment with branch name, session title, and tentative touched area (**advisory for concurrent conflict avoidance only—never an edit constraint**).
   - Immediately re-read the issue's comments; if another concurrent session posted an earlier claim for the same issue, remove your `in-progress` label and pick the next uncontested batch.
6. **Auto-title Antigravity session** (whenever `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID` are set, on Execute):
   - Read the built-in `conversations` skill and call `UpdateConversation` on `$ANTIGRAVITY_CONVERSATION_ID` to set a concise Chinese title reflecting the selected batch (single issue: `#<N> <中文短标题>`, e.g. `#52 简化单主名标签模型`; multi-issue batch: `#<N1>,#<N2> <中文短标题>` or `批次(#<N1>等) <中文短标题>`, ~16–22 chars so the sidebar stays readable).
   - If the terminal sandbox blocks the localhost HTTP call, rerun only that `curl` with `BypassSandbox: true`. Skip only when `ANTIGRAVITY_LS_ADDRESS` is unset.
7. **Create isolated `git worktree`**:
   - From the repo root, create `.worktrees/<branch-slug>` off `origin/main`:
     `git worktree add .worktrees/<branch-slug> -b <branch> origin/main`
   - Perform **all edits, builds, tests, and git operations inside `.worktrees/<branch-slug>`**.
   - When `web/` or `extension/` checks will run, bootstrap JS dependencies inside the worktree (fast hardlinks from pnpm store):
     `pnpm --dir web install --frozen-lockfile --prefer-offline && pnpm --dir extension install --frozen-lockfile --prefer-offline`

**Done when**: selected issues are claimed without an earlier competing claim, the Antigravity session title reflects the batch, and an isolated worktree on `<branch>` is ready (or preview/design-alignment cleanly stopped).

### 3. Implement, test, and sync contracts & docs (inside the worktree)
1. Treat any file list in the Issue body or claim comment as a **non-binding starting hint**: inspect the latest codebase with a broad view and implement the cleanest, most idiomatic solution.
2. Implement all issues in the batch with focused tests:
   - For SQLite schema migrations, add a test upgrading from the previous schema with realistic seeded data.
   - For radical domain/schema overhauls, transform via versioned `export.json` rather than brittle multi-table SQLite rebuild DDL.
   - For Web UI changes, verify via tests/build and visual inspection when available.
3. Sync documentation in the same PR whenever domain terms, user-facing behavior, or architecture assumptions change (`GLOSSARY.md`, `docs/requirements.md`, `docs/architecture.md`).
4. Run `mise run gen` (when `sqlc`, Huma OpenAPI, or `shared/url-rules.json` changed) and `mise run check` (plus `pnpm --dir web run build` when `web/` changed) inside the worktree.

**Done when**: `mise run gen` leaves zero drift, `mise run check` passes completely in the worktree, and docs accurately match the updated behavior.

### 4. PR, conflict self-resolution, CI, squash-merge, cleanup, and release tag
1. Commit inside the worktree, push `-u origin <branch>`, and open a PR listing `Closes #N` for every issue in the batch with matching labels.
2. Watch CI checks until all checks pass: `GH_PAGER=cat gh pr checks <PR> --watch --interval 10`.
3. **Self-resolve concurrent `main` advances**: if `origin/main` moved ahead or the PR shows conflicts, inside the worktree run `git fetch origin main && git rebase origin/main`, resolve conflicts cleanly (rename colliding SQL migration sequence numbers if needed; **regenerate** `sqlc` / `openapi/openapi.json` / `web/src/api/generated/schema.d.ts` via `mise run gen` rather than hand-merging generated files), re-run `mise run check`, push via `git push --force-with-lease`, and wait for CI green.
4. Squash-merge and delete remote branch: `GH_PAGER=cat gh pr merge <PR> --squash --delete-branch`.
5. **Mandatory cleanup** (run after merge—and also on abort if abandoning a claimed batch):
   - Remove the `in-progress` label from every issue in the batch: `gh issue edit <N> --remove-label in-progress`.
   - From the primary repo root, remove the worktree, prune stale worktree metadata, and delete the merged local branch:
     `git worktree remove --force .worktrees/<branch-slug> && git worktree prune && git branch -D <branch> 2>/dev/null || true`
   - Sync the primary checkout if it is on clean `main`: `git fetch origin --prune && git pull --ff-only`.
6. **Release tag decision** (check latest tag via `git tag --sort=-v:refname | head -n 5` and count unreleased commits via `git rev-list --count <latest-tag>..origin/main`):
   - **Defer by default** (avoid triggering full GHCR + Releases + VPS restarts on every routine PR): leave `main` untagged and report in the handoff how many commits `main` is ahead of `<latest-tag>`, along with the suggested next semver (`vX.Y.(Z+1)` for fixes/polish or `vX.(Y+1).0` for features/schema migrations) so the user can batch multiple rounds and trigger a release whenever ready.
   - **Tag now** only when the user explicitly requests releasing/deploying in this round (e.g., "顺便发版", "打 tag", "推 VPS") or for an urgent P0 production hotfix—and only if no manual VPS prep is required.
   - **Hold tag**: whenever changes require manual VPS prep (such as a new `.env` variable or logical export/re-import switch) or belong to an incomplete multi-PR refactor, explicitly state the exact VPS prep steps in Simplified Chinese even if the user asked to release.

**Done when**: PR is squash-merged, `in-progress` labels are cleared, the session worktree and merged local/remote branch are deleted, primary `main` is clean and synced, and release tagging is deferred, executed, or explicitly held per rule.

### 5. Concise handoff
Report in **Simplified Chinese (简体中文)**:
- PR link, closed `#N` issues, and key changes;
- Release tag status (deferred with unreleased commit count & suggested next version, pushed tag, or held with exact VPS prep instructions) and whether local CLI or Zen/Firefox `.xpi` will also need updating on next release;
- Remaining top queued work (noting any other active `in-progress` issues).
