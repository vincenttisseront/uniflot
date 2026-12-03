# SCA / dépendances (Scanoria)

## Go (gateway)

Toolchain `go 1.26` ; bumps ciblés : `golang.org/x/crypto` ≥ 0.56.0, `golang.org/x/text` ≥ 0.39.0 (résolu 0.41.0 via crypto), `jackc/pgx/v5` ≥ 5.9.2.

## npm (console)

- Overrides pnpm : `tar` ≥ 8.0.2, `minimatch` ≥ 10.2.1.
- **Nuxt** console : **4.6.4** (pin exact) — absorbe les correctifs Scanoria / advisories `@nuxt/*` et Nitro documentés pour **≥ 4.6.4**. Structure `console/app/` (layout Nuxt 4). Overrides build : `vite@8.3.8` + `rolldown@1.2.19` (peer Nuxt 4.6.4 ; Vite 8.4+ tire `rolldown@1.3` et casse le build SSR — corrigé en amont dans Nuxt 4.7.1). Mitigations transitive `tar`/`minimatch` conservées + Dependabot npm hebdo.

## Secrets démo

Valeurs `demo-*` / `uniflot-demo-secret` dans compose, `.env.example`, README et scripts = **placeholders** documentés (faux positifs gitleaks/Sonar), pas des secrets réels.
