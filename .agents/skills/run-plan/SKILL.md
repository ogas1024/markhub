---
name: run-plan
description: >-
  Execute the next unblocked vertical slice from docs/plan.md end-to-end
  (worktree isolation, implement, test, re-rank docs/plan.md, PR, CI,
  squash-merge, and cleanup). Use when docs/plan.md has active multi-session
  milestone or refactor slices, or when the user invokes run-plan for a planned
  slice ("按计划继续", "做 S3").
---

# MarkHub Multi-Slice Plan Runner

Execute one planned vertical slice from `docs/plan.md` end-to-end inside an isolated `git worktree` and leave `main` and `docs/plan.md` re-ranked and clean for the next slice.

## Steps

### 1. Sync `origin/main` and select target slice
1. Run `git fetch origin --prune` (and `git pull --ff-only` if the primary checkout is on clean `main`; keep the primary checkout on `main`).
2. Read `docs/plan.md` (`## 0. 当前状态与待办队列`) and cross-check open issues via `GH_PAGER=cat gh issue list --state open --json number,title,labels`.
3. Select target:
   - **No active slices in `docs/plan.md`**: report in Simplified Chinese that the current staged plan is complete and recommend `iterate` for day-to-day open GitHub Issues, then stop.
   - **Status only** ("看看计划进度"): summarize completed slices, `#1` primary slice, and unlocked slices in Simplified Chinese, then stop.
   - **Explicit target** (e.g., `S4b`, `#5`, `M4-1`): match it in `docs/plan.md`; if any DAG prerequisite is still open, report the blocker and stop.
   - **No target specified** ("按计划继续", `/run-plan`): immediately select the **#1 首要任务** from `docs/plan.md` (skipping any slice already labeled `in-progress`).
4. **Auto-title Antigravity session** (whenever `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID` are set):
   - Read the built-in `conversations` skill and call `UpdateConversation` on `$ANTIGRAVITY_CONVERSATION_ID` to set `<SliceID> (#<N>) <中文短标题>` (keep concise so the sidebar stays readable, e.g. `M3-2 (#44) Telegram Bot 与导入`).
   - If the terminal sandbox blocks the localhost HTTP call, rerun only that `curl` with `BypassSandbox: true`. Skip only when `ANTIGRAVITY_LS_ADDRESS` is unset.

**Done when**: one unblocked slice (with its Issue `#N` and branch name) is locked in and the Antigravity session title reflects it.

### 2. Claim issue, load context, and create isolated `git worktree`
1. Add `in-progress` label to Issue `#N` and leave a brief claim comment noting branch and slice ID.
2. Read `AGENTS.md`, `GLOSSARY.md`, `docs/architecture.md`, and the target slice brief in `docs/plan.md`.
3. Load `docs/research.md` for external platform importers and `docs/requirements.md` for acceptance cases or UI flows when relevant.
4. Fetch issue details with `GH_PAGER=cat gh issue view <N> --json number,title,body,labels,milestone`.
5. Create an isolated worktree off `origin/main`:
   `git worktree add .worktrees/<slice-slug> -b <branch-from-plan> origin/main`
   Bootstrap JS deps inside the worktree when running `web/` or `extension/` checks (`pnpm --dir web install --frozen-lockfile --prefer-offline && pnpm --dir extension install --frozen-lockfile --prefer-offline`).

**Done when**: Issue `#N` is claimed, relevant contracts and acceptance criteria are read, and the isolated worktree is ready.

### 3. Implement, test, and sync contracts & docs (inside the worktree)
1. Stay inside the chosen slice while taking a holistic view of the latest codebase (treat file hints in the brief/issue as non-binding starting points); leave downstream slices for subsequent sessions.
2. Implement code and tests covering every item and acceptance case in the slice brief. Update `GLOSSARY.md`, `docs/requirements.md`, and `docs/architecture.md` inline whenever domain terms or design assumptions change.
3. Run `mise run gen` and `mise run check` (plus `pnpm --dir web run build` when `web/` changed) inside the worktree.

**Done when**: `mise run gen` leaves zero drift and `mise run check` passes completely inside the worktree.

### 4. Re-rank `docs/plan.md`
Before committing, update `## 0. 当前状态与待办队列` in `docs/plan.md` and mark the slice completed:
1. Move the finished slice into **已完成** (with Issue `#N` and PR link/number).
2. Re-evaluate the DAG and promote the next highest-priority unblocked slice to **首要任务（#1）**.
3. Refresh **其他已解锁** and **后续待解锁**; when all planned slices finish, note that the milestone/refactor is ready to tag.

**Done when**: `docs/plan.md` reflects post-merge state and clearly names the new `#1` primary slice (or completion).

### 5. PR, rebase if needed, CI, squash-merge, and mandatory cleanup
1. Commit in the worktree, push `-u origin <branch>`, and open a PR referencing `Closes #N` with matching labels and milestone.
2. Watch CI checks (`GH_PAGER=cat gh pr checks <PR> --watch --interval 10`). If `origin/main` advanced or conflicts appear, rebase inside the worktree (`git fetch origin main && git rebase origin/main`), regenerate contract outputs via `mise run gen` if needed, re-run `mise run check`, push `--force-with-lease`, and wait for green CI.
3. Squash-merge and delete remote branch: `GH_PAGER=cat gh pr merge <PR> --squash --delete-branch`.
4. **Mandatory cleanup** (also clear `in-progress` and worktree if aborting):
   - Remove `in-progress` label: `gh issue edit <N> --remove-label in-progress`.
   - From the primary repo root, remove the worktree and merged local branch:
     `git worktree remove --force .worktrees/<slice-slug> && git worktree prune && git branch -D <branch-from-plan> 2>/dev/null || true`
   - Sync primary `main`: `git fetch origin --prune && git pull --ff-only`.

**Done when**: PR is squash-merged, Issue `#N` is closed with `in-progress` removed, the worktree and local/remote branch are deleted, and primary `main` is clean and up to date.

### 6. Concise handoff
Report in **Simplified Chinese (简体中文)**: PR link, key changes, verification status, and the updated **#1 首要任务** (or milestone readiness to tag) from `docs/plan.md`.
