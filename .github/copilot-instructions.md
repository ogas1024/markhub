# MarkHub Copilot Instructions

Follow [AGENTS.md](../AGENTS.md) as the single source of truth for agent conventions in this repository.

Key invariants:
- Use canonical domain terms from [GLOSSARY.md](../GLOSSARY.md).
- Keep `internal/core` free of HTTP frameworks and SQL drivers; keep `internal/transport/*` thin.
- Never commit secrets, personal data, cookies, or `.env` files to this public repository.
- Run `mise run gen` and `mise run check` after changing SQL queries, HTTP contracts, or `shared/url-rules.json`.
