---
name: feedback
description: >-
  Critically review MarkHub usage feedback (bugs, UI paper-cuts, feature ideas,
  or design/refactor thoughts), verify against the codebase, align with the user,
  and file deduplicated GitHub Issues without editing code.
---

# MarkHub Feedback & Issue Grooming

Turn raw usage observations into verified, critically vetted, deduplicated GitHub Issues. Stay strictly in investigation, discussion, and issue-management mode; leave all code changes to `iterate` or `run-plan`.

## Steps

### 1. Verify against codebase and open issues
1. Inspect the relevant source files, UI components, and docs (`docs/requirements.md`, `docs/architecture.md`, `GLOSSARY.md`) to verify actual behavior versus reported impression.
2. Fetch current open issues:
   `GH_PAGER=cat gh issue list --state open --limit 100 --json number,title,labels,body`

**Done when**: every reported item is verified against the actual codebase and checked against all open issues for duplicates or shared root causes.

### 2. Critically evaluate and classify each item
1. Evaluate every item honestly rather than agreeing by default:
   - Distinguish UI/UX presentation issues from underlying data-model or architecture changes.
   - Push back with concrete reasons when an idea duplicates existing behavior, breaks an architecture invariant in `AGENTS.md`, or adds unnecessary complexity.
   - Concede and propose a clean fix when real usage exposes a genuine bug or flawed original assumption.
2. Classify each validated item:
   - **Type label**: `bug` | `polish` | `enhancement` | `refactor`
   - **Size label**: `size:S` (small, batchable) | `size:M` (focused single-PR work) | `size:L` (large or structural, isolated PR)
   - **Area label**: `area:web` | `area:core` | `area:ext` | `area:ops`
   - **Priority**: add `pinned` when the user flags strong frustration or explicitly asks to prioritize it.
   - **Dependencies**: note `depends-on: #N` whenever an item should wait for another issue (e.g., avoid polishing UI slated for redesign).
3. Present a structured summary per item in **Simplified Chinese (简体中文)**: verified reality, critical opinion (agree / refine / push back), proposed classification, and any open questions needing alignment.
4. **Auto-title Antigravity session** (only when the session opened with a bare command like `/feedback` and `ANTIGRAVITY_LS_ADDRESS` + `ANTIGRAVITY_CONVERSATION_ID` are set): once the feedback topics are clear, call `conversations` skill's `UpdateConversation` (retrying outside sandbox if localhost is blocked) with a concise Chinese title such as `反馈：<核心主题>`.

**Done when**: every reported item has a clear verified assessment and any design trade-offs or disagreements are surfaced to the user before creating tickets.

### 3. Align and file deduplicated GitHub Issues
1. Wait for user confirmation on disputed points or design/refactor scope before filing those issues. (Once aligned—or when the user explicitly asks to file directly—proceed.)
2. For duplicates or same-root-cause reports, update the existing issue (`gh issue comment` / `gh issue edit`) instead of opening a new one.
3. Create concise, self-contained issues (`gh issue create`) containing:
   - Verified current behavior and target behavior;
   - Initial scope/file hints (explicitly non-binding—implementing agents should inspect the latest codebase with a wider view and adopt a cleaner design when appropriate) and concrete acceptance check;
   - `depends-on: #N` links when ordered;
   - Accurate type, size, area, and optional `pinned` labels.
4. Keep the git working tree untouched.

**Done when**: every agreed item is tracked in a clean, deduplicated GitHub Issue and the reply lists all created or updated `#N` numbers with their labels.
