# MarkHub Agent Guide

## References

- [GLOSSARY.md](./GLOSSARY.md) — Canonical domain terms; consult before naming any Go type, SQL column, API field, YAML key, or UI label.
- [docs/requirements.md](./docs/requirements.md) — Product scope, milestone cutlines (M1–P3), and acceptance cases (A01–A12); consult when scoping work or resolving product behavior.
- [docs/architecture.md](./docs/architecture.md) — Deep-module seams, SQLite schema, `shared/url-rules.json`, `structure.yaml`, OpenAPI 3.1 / MCP contracts, and CI/CD; consult before changing packages, migrations, contracts, or workflows.
- [docs/plan.md](./docs/plan.md) — Session-sized vertical slices (S2a–S5b, M2–M3), dependency DAG, and per-session kickoff briefs; consult when starting a new slice or planning next work.
- [docs/research.md](./docs/research.md) — External platform API quirks (GitHub GraphQL, Bilibili WBI/BiliShelf, YouTube, X, Discourse); consult when building or debugging an importer.

## Architecture Invariants

- **Deep seams**: Keep `internal/core` free of HTTP frameworks and SQL drivers; keep `internal/transport/*` thin; inject real SQLite (`modernc.org/sqlite`) + external mocks to test observable behavior across `core` interfaces.
- **Public-repo security**: Never commit personal data, cookies, tokens, or `.env` files. Encrypt DB-stored third-party secrets with `MARKHUB_SECRET_KEY` (AES-256-GCM) and exclude sessions/tokens/secrets from plain JSON exports. Keep Cookie-gated platform extraction strictly client-side.
- **Agent safety redlines**: Keep hard-delete (`purge`), credential/2FA/token administration, and full-DB restore restricted to Web Session auth. Keep `structure.yaml` and batch Agent endpoints structurally incapable of overwriting personal `note` fields or hard-deleting items.
- **Contract sync**: Treat `sqlc` queries, Go Huma OpenAPI structs, and `shared/url-rules.json` as single sources of truth. After modifying any of them, regenerate with `mise run gen` and verify everything passes with `mise run check`.
- **Schema evolution**: Use forward-only SQL migrations (`internal/store/migrations/`) for routine changes (`store.Open` automatically snapshots `markhub.db` to `pre-migrate-backups/` via `VACUUM INTO` before applying pending migrations). For radical data-model overhauls, migrate via a unit-tested logical transformer over versioned `export.json` rather than brittle multi-table rebuild DDL; keep irreplaceable user data strictly separated from rebuildable derived fields (`platform`/`kind`/FTS/thumbnails/AI summaries).
- **Toolchain**: Use `mise` (`mise.toml`) for all local and CI commands.

## Workflow

- **User communication language**: Always converse, discuss, and deliver status or handoff reports to the user in **Simplified Chinese (简体中文)**—even when the user opens a session with a bare English slash command like `/iterate`, `/feedback`, or `/run-plan` (code, comments, commits, PRs, issues, and internal reasoning may remain in English).
- **Feedback & issue grooming**: Follow [.agents/skills/feedback/SKILL.md](./.agents/skills/feedback/SKILL.md) when the user shares bugs, UI polish, feature ideas, or refactor thoughts — inspect code, challenge assumptions critically, deduplicate against open issues, and file clean GitHub Issues without editing code.
- **Iterative delivery**: Follow [.agents/skills/iterate/SKILL.md](./.agents/skills/iterate/SKILL.md) for day-to-day improvement rounds — autonomously claim open issues with `in-progress`, work inside an isolated `.worktrees/<slug>` git worktree, pack one cohesive session-sized batch, ship via PR + rebase/CI + squash-merge, clean up the worktree/branch/label, and defer release tagging by default so multiple rounds can batch into one release (cut a release tag only when explicitly requested by the user or for an urgent hotfix, and always hold if manual VPS prep is required). For single-window parallel batches, the user invokes `/parallel` ([.agents/skills/parallel/SKILL.md](./.agents/skills/parallel/SKILL.md)).
- **Multi-slice plans**: Follow [.agents/skills/run-plan/SKILL.md](./.agents/skills/run-plan/SKILL.md) when `docs/plan.md` holds an active multi-session milestone or refactor DAG.
- Handle all Git and GitHub operations (`git`, `gh`, PR creation, CI verification, squash-merge, release tagging, local `main` sync) autonomously; never ask the user to click GitHub UI buttons.
- Sync [GLOSSARY.md](./GLOSSARY.md), [docs/requirements.md](./docs/requirements.md), and [docs/architecture.md](./docs/architecture.md) in the same PR whenever domain terms, user-facing behavior, or design assumptions change so repo docs never drift from reality.
