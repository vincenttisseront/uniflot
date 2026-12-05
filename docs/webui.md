# WebUI Uniflot — composants et accessibilité

Console d’exploitation (thème ops-marine clair/sombre). Pas d’assistant IA dans l’admin. Cible **WCAG 2.2 AA**.
Feuille de route UI : [`docs/ui-modernisation-50.md`](ui-modernisation-50.md).

## Variables CSS (`assets/css/main.css`)

| Jeton | Rôle |
|---|---|
| `--bg` / `--surface` / `--text` / `--muted` / `--border` | Fond, surfaces, texte |
| `--surface-sunken` / `--surface-raised` / `--elevation-*` | Profondeur |
| `--accent` / `--accent-cyan` / `--accent-amber` | Actions / liens / alertes soft |
| `--ok` / `--warn` / `--err` / `--danger-soft` | Statuts (toujours avec libellé texte) |
| `--focus` | Contour `:focus-visible` |
| `--space-*` / `--duration-*` / `--z-*` | Espacement, motion, empilement |
| `--font` / `--font-display` / `--mono` | IBM Plex + Syne ; IDs en chasse fixe |
| `.tabular` | Chiffres tabulaires |
| `[data-theme=dark]` / `[data-density=…]` | Thème et densité (comfort / compact / dense) |

## Composants réutilisés

| Composant | Usage |
|---|---|
| `Uf*` (Button, Badge, Icon, Breadcrumb, CommandPalette, ContextRail, CopyButton, Dialog, Empty, EnvChip, Gauge, HealthBadge, Skeleton, Sparkline, StaleBanner) | Kit Nuxt unifié |
| En-tête | Marque, chip env, recherche, ⌘K, thème, densité, locale, mode incident |
| Navigation latérale | Groupes Pilotage / Catalogue / Accès / Conformité ; pins ; mode incident |
| `.panel` | Surface de section (pas de cartes décoratives) |
| `.table` | Listes flotte / modèles / clés / audit ; scroll horizontal local |
| `.badge` + libellé | Santé / admission / statut clé |
| `.btn` / `.btn-primary` | Actions ; désactivés pendant soumission / stale |
| `.field` | Libellé + contrôle associés |
| `.error-box` | Erreur persistante près du contexte (`role="alert"`) |
| Dialogue natif `<dialog>` | Confirmation révocation clé ; palette ⌘K |

## Navigation par rôle

| Rubrique | Admin | Opérateur | Utilisateur chat |
|---|---|---|---|
| Vue d’ensemble / Activité | oui | oui | non → redirect `/chat` |
| Flotte / Modèles / MCP | oui | oui | non |
| Applications (clés) | gestion | lecture | non |
| Audit / export refus | oui | oui | non |
| Backup / restore | oui | non | non |
| Chat | oui | oui | **seul** espace |
| Pilotage distant (stop/restart) | si agent | si agent | jamais |

Masquage UI ≠ contrôle serveur (RBAC sur `/api/admin/*` et arrêt distant).

## Viewports de recette

1440 · 768 · 390 px. Tableaux larges : scroll dans la zone, pas toute la page.

## Accessibilité — automatisé vs manuel

### Automatisé (ce lot)

- Tests Go RBAC / quota / OIDC mock (pas de secrets dans les assertions)
- Build Nuxt (`pnpm run build`) — pages livrées compilent
- Contraste / focus : variables CSS + `:focus-visible` dans le design system

### Manuel (reste à valider sous navigateur)

- Parcours clavier complet (nav, drain, annuler dialogue, chat Interrompre)
- Retour du focus après `<dialog>` de révocation
- `prefers-reduced-motion`
- Vérification contrastes WCAG AA sur badges d’état
- Lecteur d’écran : libellés français des incidents et actions
- Capture profil démo aux trois viewports

## Pilotage distant (fiche service)

- Boutons Arrêter / Drainer puis redémarrer / Démarrer actifs seulement si `remote_configured`
- Sinon libellé **Pilotage distant non configuré** (drain / rotation restent disponibles)
- Confirmation nomme la cible et le nombre de requêtes ; timeout drainage → pas d’arrêt forcé
- Étapes serveur affichées ; phase `accepted` ≠ `completed` ≠ prêt au trafic (rotation après santé)

## États dégradés

- Liste vide / recherche sans résultat
- Accès refusé (403 rôle)
- Données périmées (TTL inventaire) libellées
- Perte API : message d’erreur persistant ; pas d’action sensible sur état figé
- GPU non mesuré → « non disponible », jamais 0
