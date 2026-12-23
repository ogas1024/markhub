---
name: next-slice
description: >-
  Temporary milestone-phase slice runner for MarkHub. Use when the user invokes
  next-slice or asks to continue the roadmap ("继续", "下一步", "做 S3", "做 #4",
  "看看进度") to pick the primary unblocked task from docs/plan.md, execute the
  full branch-to-squash-merge loop, and re-rank docs/plan.md. Retire once
  planned milestone slices wrap up.
---

# MarkHub Next-Slice Runner (Temporary)

Execute one planned roadmap slice from `docs/plan.md` end-to-end and leave `main` and `docs/plan.md` ready for the next session.

## Steps

### 1. Sync `main` and select target
1. Run `git checkout main && git pull --ff-only`.
2. Read `docs/plan.md` (`## 0. 当前状态与待办队列`) and cross-check open issues via `GH_PAGER=cat gh issue list --state open --json number,title`.
3. Select the task:
   - **Status only** (e.g. "看看进度"): summarize completed slices, current primary task, and unlocked slices, then stop.
   - **Explicit target** (e.g. `S4b`, `#5`, "做备份"): match it in `docs/plan.md`; if any DAG prerequisite is still open, report the blocker and stop.
   - **No target specified** (e.g. `/next-slice`, "继续", "下一步"): immediately select the **#1 首要任务** from `docs/plan.md` without asking for confirmation.
4. **Auto-title session (Antigravity)**: if `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID` are set, use the built-in `conversations` skill (`UpdateConversation`) to rename `$ANTIGRAVITY_CONVERSATION_ID` to `<SliceID> (#<N>) <短标题>` (keep concise so the sidebar does not truncate, e.g. `S4b (#8) 远程 CLI 与 MCP`). Best-effort: skip without failing if unavailable.

**Done when**: one unblocked slice (with its Issue `#N` and branch name) is locked in and the session title reflects it when running in Antigravity.

### 2. Load slice context and cut branch
1. Read `AGENTS.md`, `GLOSSARY.md`, `docs/architecture.md`, and the target slice brief in `docs/plan.md`.
2. Load branch-specific docs when relevant:
   - `docs/research.md` for platform importers or external APIs (`S3`, `M3-2`).
   - `docs/requirements.md` for acceptance cases (`A01–A12`) or UI flows (`S5b`, `M2-*`, `M3-*`).
3. Fetch issue details with `GH_PAGER=cat gh issue view <N> --json number,title,body,labels,milestone`.
4. Cut the slice branch from `main`: `git checkout -b <branch-from-plan>`.

**Done when**: all relevant contracts and acceptance criteria are read and the slice branch is checked out.

### 3. Implement, test, and sync contracts
1. Stay strictly inside the chosen slice; leave downstream slices untouched.
2. Implement code and tests covering every item and acceptance case in the slice brief. Update `GLOSSARY.md` inline if a domain term is added or sharpened.
3. Run `mise run gen` and `mise run check` (plus `go test -race -count=1 ./...` and `pnpm --dir web run build` when Go/Web/OpenAPI changed).

**Done when**: `mise run gen` produces no further drift, `golangci-lint` reports 0 issues, and all Go race tests and Web checks pass.

### 4. Re-organize `docs/plan.md`
Before committing, update `## 0. 当前状态与待办队列` in `docs/plan.md` (and mark the slice completed in its section header):
1. Record the finished slice under **已完成** (with Issue `#N`).
2. Re-evaluate the DAG and promote the next highest-priority unblocked slice to **首要任务（#1）**.
3. Refresh the **其他已解锁** and **后续待解锁** lists.
4. If all slices in the current milestone are complete, note that the milestone is ready to release and this temporary skill can be retired.

**Done when**: `docs/plan.md` accurately reflects post-merge state and clearly names the new `#1` primary task.

### 5. PR, CI, Squash Merge, and clean local `main`
1. Commit on the slice branch, push with `-u origin <branch>`, and open a PR referencing `Closes #N` (applying the issue's label and milestone).
2. Watch CI checks until completion: `GH_PAGER=cat gh pr checks <PR> --watch --interval 10`. Fix any failure and re-run checks until all checks (CI + CodeQL) are green.
3. Squash-merge and delete branch: `GH_PAGER=cat gh pr merge <PR> --squash --delete-branch`.
4. Sync local `main`: `git checkout main && git pull --ff-only && git fetch --prune` and confirm `git status` is clean.

**Done when**: PR is squash-merged, Issue `#N` is closed, remote/local feature branch is deleted, and local `main` is clean and up to date.

### 6. Concise handoff
Report in a short summary:
- PR link, key changes, and verification status.
- The updated **#1 首要任务** and any other unlocked slices from `docs/plan.md` (remind the user they can just say `继续` or `做 <切片>` in the next session—no copy-paste prompt needed).
