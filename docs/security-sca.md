# SCA / dépendances (Scanoria)

## Go (gateway)

Toolchain `go 1.26` ; bumps ciblés : `golang.org/x/crypto` ≥ 0.56.0, `golang.org/x/text` ≥ 0.39.0 (résolu 0.41.0 via crypto), `jackc/pgx/v5` ≥ 5.9.2.

## npm (console)

- Overrides pnpm : `tar` ≥ 8.0.2, `minimatch` ≥ 10.2.1.
- **Nuxt** reste en **3.x** (lock actuel 3.21.11). Les correctifs Scanoria pour certains `@nuxt/*` sont indiqués en **4.6.x** ; une migration Nuxt 3→4 est reportée (risque de régression console / Nitro / routing). À planifier séparément ; mitigations actuelles = overrides transitive + Dependabot hebdo.

## Secrets démo

Valeurs `demo-*` / `uniflot-demo-secret` dans compose, `.env.example`, README et scripts = **placeholders** documentés (faux positifs gitleaks/Sonar), pas des secrets réels.
