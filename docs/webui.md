# WebUI Uniflot — composants et accessibilité

Console d’exploitation (thème clair ops). Pas d’assistant IA dans l’admin. Cible **WCAG 2.2 AA**.

## Variables CSS (`assets/css/main.css`)

| Jeton | Rôle |
|---|---|
| `--bg` / `--surface` / `--text` / `--muted` / `--border` | Fond gris clair, surfaces blanches, texte anthracite |
| `--accent` | Action principale / liens (bleu unique) |
| `--ok` / `--warn` / `--err` | Statuts (toujours avec libellé texte) |
| `--focus` | Contour `:focus-visible` |
| `--space-*` | Pas 4 / 8 px |
| `--font` / `--mono` | Police système ; IDs en chasse fixe |
| `.tabular` | Chiffres tabulaires |

## Composants réutilisés

| Composant | Usage |
|---|---|
| En-tête | Marque, environnement (« Démonstration »), compte · rôle |
| Navigation latérale | Rubriques selon le rôle ; repliable &lt; 768 px |
| `.panel` | Surface de section (pas de cartes décoratives) |
| `.table` | Listes flotte / modèles / clés / audit ; scroll horizontal local |
| `.badge` + libellé | Santé / admission / statut clé |
| `.btn` / `.btn-primary` | Actions ; désactivés pendant soumission |
| `.field` | Libellé + contrôle associés |
| `.error-box` | Erreur persistante près du contexte (`role="alert"`) |
| Dialogue natif `<dialog>` | Confirmation révocation clé ; focus retour |

## Navigation par rôle

| Rubrique | Admin | Opérateur | Utilisateur chat |
|---|---|---|---|
| Vue d’ensemble / Activité | oui | oui | non → redirect `/chat` |
| Flotte / Modèles / MCP | oui | oui | non |
| Applications (clés) | gestion | lecture | non |
| Audit / export refus | oui | oui | non |
| Backup / restore | oui | non | non |
| Chat | oui | oui | **seul** espace |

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

## États dégradés

- Liste vide / recherche sans résultat
- Accès refusé (403 rôle)
- Données périmées (TTL inventaire) libellées
- Perte API : message d’erreur persistant ; pas d’action sensible sur état figé
- GPU non mesuré → « non disponible », jamais 0
