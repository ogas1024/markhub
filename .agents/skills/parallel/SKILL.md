---
name: parallel
description: Run 2 (or N) unrelated MarkHub issue batches concurrently in one session via isolated subagent workspaces, sequential PR merges, and on-demand unified release tagging.
disable-model-invocation: true
---

# MarkHub Parallel Coordinator

Coordinate `N` (default `2`) unrelated issue batches in one session. The coordinator owns all shared global state (issue ranking, `in-progress` claiming, Antigravity session title, sequential PR merges, cleanup, and one unified release tag); each worker subagent owns only its isolated implementation inner loop up to a CI-green PR.

## Steps

### 1. Sync `origin/main` and survey open issues (stay thin)
1. Run `git fetch origin --prune`. If the primary checkout is on clean `main`, also run `git pull --ff-only`; leave the primary checkout untouched on `main`.
2. Load open issues and open PRs:
   - `GH_PAGER=cat gh issue list --state open --limit 100 --json number,title,labels,body,comments,createdAt`
   - `GH_PAGER=cat gh pr list --state open --json number,title,headRefName,body,files`
3. Exclude issues labeled `in-progress`, referenced by open PRs (`Closes #N`), or blocked by unresolved `depends-on: #N`.
4. Keep coordinator context lean: inspect issue metadata and high-level layout only; leave deep source reading to worker subagents.

**Done when**: unclaimed, unblocked candidate issues and active external claims are loaded.

### 2. Partition into `N` unrelated batches, claim upfront, and title session
1. Determine target batch count `N` (default `2`, or an explicit number supplied with `/parallel <N>`).
2. Pack up to `N` **unrelated, low-overlap** cohesive batches (Hotfix / 3–6 same-area `size:S` polish / 1 `size:M` feature / 1 isolated `size:L` or `refactor`):
   - Keep batches in disjoint subsystems/files; avoid scheduling two batches that rewrite the same core UI component or DB table concurrently.
   - **Cap at safe independent tracks**: if fewer than `N` low-overlap tracks exist, dispatch only the safe count and explain why in Simplified Chinese rather than forcing colliding workers.
   - Skip or pause on issues with unresolved design questions rather than guessing.
3. **Claim all selected issues upfront** (prevents worker races and external collisions):
   - Add `in-progress` to every selected issue (`gh issue edit <N> --add-label in-progress`) and post a brief 2-line claim comment with assigned branch name and a non-binding tentative area hint.
   - Re-check claim comments once to verify no earlier concurrent external window claimed the same issue; drop and re-pick if contested.
4. **Auto-title Antigravity session** (whenever `ANTIGRAVITY_LS_ADDRESS` and `ANTIGRAVITY_CONVERSATION_ID` are set):
   - Read the built-in `conversations` skill and call `UpdateConversation` on `$ANTIGRAVITY_CONVERSATION_ID` (rerun only that `curl` outside the sandbox if localhost is blocked).
   - Use **direct issue numbers + concise Chinese semantics**—omit generic prefixes like `"并行"` or `"并行2批"` (e.g., `#48,#50 侧栏与平台 + #49 改用户名` or `#59 视图改版 + #64 扩展截图`).
5. Summarize the planned batches and branches concisely to the user in Simplified Chinese.

**Done when**: 1–`N` unrelated batches are claimed with `in-progress` and the Antigravity session title carries concrete issue numbers and Chinese semantics.

### 3. Dispatch isolated Worker Subagents in parallel
Launch one `self` subagent per batch in parallel via `invoke_subagent` with `TypeName: "self"`, `Workspace: "branch"`, a distinct `Role` (e.g., `"Batch 1 Worker"`, `"Batch 2 Worker"`), and a clear `Prompt` assigning **inner-loop execution only**:
1. Cut `<branch>` from `origin/main` inside your isolated branch workspace (do not create nested `.worktrees/`). Bootstrap JS deps when touching `web/` or `extension/`: `pnpm --dir web install --frozen-lockfile --prefer-offline && pnpm --dir extension install --frozen-lockfile --prefer-offline`.
2. Implement ONLY your assigned `#N` issues (treat file lists in the issue body as non-binding starting hints—inspect the codebase holistically for the cleanest design), add focused tests (migration upgrade tests for SQL changes), and sync `GLOSSARY.md` / `docs/requirements.md` / `docs/architecture.md` whenever terms, behavior, or design assumptions change.
3. Run `mise run gen` (when `sqlc`, Huma OpenAPI, or `shared/url-rules.json` changed) and `mise run check` (plus `pnpm --dir web run build` when `web/` changed) until green.
4. Commit, push `-u origin <branch>`, open a PR listing `Closes #N` for every assigned issue with matching labels, and watch CI checks (`GH_PAGER=cat gh pr checks <PR> --watch --interval 10`) until all checks pass.
5. **Stop once CI is green and report back**: return the PR URL/number, branch name, summary of changes, whether CLI or `.xpi` changed, and whether any manual VPS prep is required. **Leave PR merging, release tagging, `in-progress` cleanup, primary-checkout `main` sync, and Antigravity session renaming strictly to the coordinator.**

After dispatching all workers, stop calling tools and wait reactively for their messages.

**Done when**: every dispatched worker has reported a CI-green PR (or a clear blocker).

### 4. Merge sequentially, rebase on drift, clean up, and cut one release tag
1. Order completed PRs to minimize rebase churn (merge schema/contract or smaller PR first) and merge one by one:
   - Squash-merge PR #1 and delete its remote branch: `GH_PAGER=cat gh pr merge <PR1> --squash --delete-branch`.
   - Before merging each subsequent PR, check `GH_PAGER=cat gh pr view <PR> --json mergeable,mergeStateStatus`. If `CONFLICTING` or out-of-date (or if merge rejects base drift), **resume that exact existing worker via `send_message`**: instruct it to run `git fetch origin main && git rebase origin/main`, resolve conflicts cleanly (rename colliding SQL migration numbers if needed; regenerate `sqlc`/`openapi.json`/`schema.d.ts` via `mise run gen` instead of hand-merging generated files), re-run `mise run check`, push with `git push --force-with-lease`, watch CI green, and report back. Then squash-merge and delete its remote branch.
2. **Mandatory cleanup** (run after all merges—and also clear `in-progress` for any aborted/unmerged issue):
   - Remove `in-progress` from every claimed issue: `gh issue edit <N> --remove-label in-progress`.
   - Terminate finished worker subagents via `manage_subagents` (`kill_all`) once all their PRs are merged (or explicitly abandoned) so all temporary branch workspaces are deleted cleanly.
   - Sync the primary checkout and clean up stale refs/branches/worktrees:
     `git fetch origin --prune && git pull --ff-only && git worktree prune`
     Delete any merged local feature branches if present.
3. **Release tag decision** on clean `main` (check latest tag via `git tag --sort=-v:refname | head -n 5` and unreleased commit count via `git rev-list --count <latest-tag>..origin/main`):
   - **Defer by default**: leave `main` untagged after merging routine rounds and report the unreleased commit count ahead of `<latest-tag>` plus suggested next semver so the user can trigger a single batched release when ready.
   - **Tag once now** only when the user explicitly requests releasing/deploying after this round (and at least one merged PR changed runtime code with no manual VPS prep required: Minor `vX.(Y+1).0` for notable features/schema migrations, else Patch `vX.Y.(Z+1)`).
   - **Hold tag** if any merged PR requires manual VPS prep or belongs to an incomplete multi-PR refactor; state exact VPS prep steps in Simplified Chinese.

**Done when**: all ready PRs are squash-merged, all `in-progress` labels, worker workspaces, and merged local/remote branches are deleted, primary `main` is clean and synced, and release tagging is deferred, executed, or held per rule.

### 5. Concise handoff
Report in **Simplified Chinese (简体中文)**:
- Each merged PR link, closed `#N` issues, and key changes;
- Release tag status (deferred with unreleased commit count & suggested next version, pushed tag, or held with VPS prep instructions) and whether local CLI or Zen/Firefox `.xpi` will also need updating on next release;
- Remaining top queued work.
