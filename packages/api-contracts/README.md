# api-contracts

`openapi.yaml` is the single API contract shared by the server, the web/admin
UI, the Windows client, the Android app and Castro Labs integrations.

Rules:

- Change the contract and the server in the same commit.
- `ErrorCode` values are permanent: add new ones, never rename or reuse.
- Every new `ErrorCode` needs a translation key `errors.<code>` in all
  catalogs under `packages/i18n/locales` (checked by `scripts/check-i18n.mjs`).
- Breaking changes require a new major path (`/api/v2`) — see ADR-0001.

Lint locally:

```bash
npx --yes @redocly/cli@latest lint packages/api-contracts/openapi.yaml
```
