---
name: markhub-inbox
description: Triage MarkHub Inbox bookmarks into folders and tags, repair placeholder or hostname-only titles via tiered local web inspection, and apply changes through a dry-run PendingPlan confirmation loop. Use when the user asks to organize MarkHub Inbox, classify unclassified bookmarks, or clean up Inbox item titles.
---

Triage unclassified MarkHub Inbox items into the user's folder tree and formal tag taxonomy, repairing broken or placeholder titles along the way through a dry-run confirmation loop.

## Transport Mode (MCP-first, CLI fallback)

Use MarkHub MCP tools whenever the `markhub` MCP server is connected. If MCP is unavailable, fall back to the `markhub` CLI (requires `MARKHUB_URL` and a `read_write` `MARKHUB_TOKEN`; verify with `markhub whoami`). If neither is configured, stop and ask the user to connect MarkHub MCP or set `MARKHUB_URL` + `MARKHUB_TOKEN`.

| Action | MCP Tool (preferred) | CLI Fallback |
|---|---|---|
| Read organization Guide | `get_guide` | `markhub guide get` |
| Export folders, tags & `base_version` | `export_structure_yaml` (`include_items: false`) | `markhub export-structure --include-items=false` |
| Export Inbox items | `export_library_digest` (`inbox: true`) | `markhub digest --inbox` |
| Inspect item Note / README | `get_item_detail` (`item_id`) | `markhub item get <id>` |
| List pending draft tags | `list_draft_tags` | `markhub tags list --draft` |
| Propose dry-run `PendingPlan` | `propose_structure_plan` (`yaml`, `title`) | `markhub plan apply <file.yaml>` |
| Apply confirmed `PendingPlan` | `apply_plan` (`plan_id`) | `markhub apply <plan_id>` |
| Update item title safely | `update_item_title` (`item_id`, `title`) | `markhub item update <id> --title "..."` |

## Step 1: Load Context

1. Read the personal `Guide`, current `structure.yaml` (without items to save context), and Inbox NDJSON digest.
2. If the Inbox is empty, report that Inbox is already clean and stop.
3. For any Inbox item with `has_note: true` or ambiguous metadata (for example, a GitHub repo whose README clarifies its purpose), read `get_item_detail` before touching the network.

**Done when**: you hold the `Guide` rules, the live `structure_version`, the full folder tree + formal/draft tag list (including aliases), and every Inbox item to triage.

## Step 2: Inspect and Classify Each Item

For every Inbox item, determine:
- **Target Folder**: match an existing folder boundary from `Guide` and `structure.yaml`.
- **Target Tags**: reuse existing **formal** tags (checking aliases before proposing anything new). Propose a new folder or tag only when nothing fits, and mark it explicitly in the proposal.
- **Title Repair**: keep clear titles as-is. Propose a concise, accurate replacement title only when the current title is a raw URL, hostname-only (e.g. `example.com`), Cloudflare/anti-bot placeholder (e.g. `Just a moment...`), or generic SPA shell title.

### Tiered Local Web Inspection

Escalate only as far as needed to classify the item and verify its title:

1. **Tier 0 — Zero network**: classify directly when existing `title`, `url`, `ai_summary`, `note`, or GitHub README already makes the topic and title clear.
2. **Tier 1 — Lightweight local fetch**: when Tier 0 is unclear or the title is a placeholder/hostname, fetch the URL locally with lightweight tools (`defuddle`, `curl`, or harness WebFetch) to extract the page `<title>` and a brief summary.
3. **Tier 2 — Local browser fallback**: when Tier 1 returns an empty SPA shell, Cloudflare/JS gate, or requires a local browser session, open the URL with the harness's browser tool (e.g. built-in browser or Chrome DevTools MCP) to read the rendered title and summary.
4. **Needs Review (stop escalating)**: if the page is blocked by login, paywall, or CAPTCHA, never bypass or guess—flag the item as **Needs Review** and leave it in Inbox.

**Done when**: every Inbox item has either (a) a concrete folder + formal-tag assignment (plus optional title repair) or (b) a **Needs Review** flag with the reason it stayed in Inbox.

## Step 3: Propose Plan and Wait for Confirmation

1. Present a concise review table to the user grouped by target folder (plus a separate **Needs Review** list):
   - Item ID, current title (and `old -> new` if repairing title), target folder, tags, 1-line rationale, and inspection tier if fetched.
   - Call out any newly proposed folders or tags separately.
2. Submit the folder and tag assignments as a dry-run `PendingPlan` using `item_mode: partial` and the exact `base_version` from Step 1 (keep all existing folders and tags intact in `structure.yaml` so nothing is unintentionally removed):
   ```yaml
   schema_version: 1
   base_version: <current_structure_version>
   intent: "Triage Inbox items"
   folders: ... # existing folder tree (+ any explicitly proposed new folders)
   tags: ...    # existing tags (+ any explicitly proposed new tags)
   item_mode: partial
   items:
     itm_01J...:
       folder: fld_01J...
       tags: [formal-tag-1, formal-tag-2]
   ```
3. Share the plan ID, diff summary, and Web preview link (`/plans/:id`), then **stop and wait for explicit user confirmation** (or requested edits).

**Done when**: the user approves the plan (and any title updates) or gives edits to revise the proposal.

## Step 4: Apply Safely and Report

After explicit user confirmation:
1. Apply the confirmed `PendingPlan` (`apply_plan` / `markhub apply <plan_id>`), which atomically saves a pre-apply `StructureSnapshot`.
2. Apply each confirmed title update (`update_item_title` / `markhub item update <id> --title "..."`).
3. Report:
   - Applied `plan_id` and auto-saved `snapshot_id` (with rollback command `markhub snapshots restore <snapshot_id>`).
   - Counts of moved/retagged items and updated titles.
   - Remaining **Needs Review** items left in Inbox.

## Safety Redlines

- **Preserve personal Notes**: organize via `structure.yaml` (`PendingPlan`) and `update_item_title` / `markhub item update --title` only; personal `note` fields remain untouched.
- **Keep operations non-destructive**: leave questionable, broken, or gated bookmarks in Inbox as **Needs Review** rather than deleting or purging items.
- **Confirm before writing**: always preview proposed changes and wait for user approval before calling `apply_plan` or updating titles.
- **Stay in library scope**: handle Inbox organization only; leave credentials, 2FA, and API token administration to the user in the Web UI.
