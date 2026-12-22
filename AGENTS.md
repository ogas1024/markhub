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
- **Toolchain**: Use `mise` (`mise.toml`) for all local and CI commands.

## Workflow

- For planned roadmap slices, follow [.agents/skills/next-slice/SKILL.md](./.agents/skills/next-slice/SKILL.md) (temporary milestone-phase runner: picks the `#1` primary task in `docs/plan.md` by default, executes the slice end-to-end, and re-ranks `docs/plan.md`).
- Handle all Git and GitHub operations (`git`, `gh`, PR creation, CI verification, squash-merge, local `main` sync) autonomously; never ask the user to click GitHub UI buttons.
- Work on a dedicated branch, open a PR referencing the slice Issue (`Closes #N`), wait for all CI checks to pass, then squash-merge and sync local `main` so the repo is clean for the next session.
- Update [GLOSSARY.md](./GLOSSARY.md) inline whenever a domain term is added or sharpened.
