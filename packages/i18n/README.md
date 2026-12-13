# i18n — centralized translations

`locales/{es,en,pt}.json` are the single source of truth for user-facing text
in every KB-CLOUD product (spec §3). Components must reference keys, never
hard-coded strings.

- `es` is the reference catalog; `en` and `pt` must contain exactly the same keys.
- API errors are shown through `errors.<code>` (see `packages/api-contracts`).
- Platform resources (Android `strings.xml`, WPF `.resx`) will be **generated**
  from these files at build time (Phases 06–07), never edited by hand.

Check consistency: `node scripts/check-contracts.mjs`.
