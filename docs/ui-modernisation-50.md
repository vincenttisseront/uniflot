# 50 évolutions — modernisation interface Uniflot Console

Ancré sur l’existant (Nuxt, thème ops-marine, nav iconique, flotte/topologie/heatmap, wizard détecte-first, lot 23 host ops, WCAG 2.2 AA cible).  
Objectif : **UI moderne, flexible, expérience ops impeccable** — sans dashboard générique ni surcharge décorative.

Légende priorité : **P0** quick win UX · **P1** fondation design system · **P2** expérience différenciante · **P3** polish / scale

---

## A. Design system & fondations (1–10)

1. **Kit de composants Nuxt unifié** *(P1)*  
   Extraire `UfButton`, `UfField`, `UfBadge`, `UfPanel`, `UfTable`, `UfDialog`, `UfEmpty`, `UfSkeleton` depuis les styles scoped dupliqués — une API, zéro drift visuel entre Flotte / Modèles / Audit.

2. **Tokens sémantiques complets** *(P1)*  
   Étendre `main.css` : `--danger-soft`, `--surface-sunken`, `--elevation-1/2`, `--duration-fast/med`, `--z-toast/modal`. Toutes les pages consomment des tokens, plus de hex en dur (`#0891b2` dans SVG flotte).

3. **Typographie responsive fluide** *(P1)*  
   `clamp()` pour `.display` / titres de section ; échelle type 12→18 ; conserver Syne + IBM Plex (déjà distinctifs).

4. **Thème clair / sombre ops** *(P2)*  
   `[data-theme=dark]` cohérent avec la profondeur marine déjà en variables (`--bg-depth-*`) ; bascule persistée (localStorage + préférence OS).

5. **Densité 3 niveaux** *(P1)*  
   Comfort / Compact (déjà) + **Dense** pour NOC 4K ; toggle toujours visible dans le topbar, pas seulement « Confort ».

6. **Motion system intentionnel** *(P1)*  
   2–3 motions max : fade-up nav (existe), crossfade page, pulse nœud healthy. Documenter `prefers-reduced-motion` et l’appliquer partout (heatmap, topo, toasts).

7. **Iconographie unique** *(P0)*  
   Remplacer les SVG inline string du layout par un set `UfIcon` (stroke 1.75) + états hover/actif/disabled documentés.

8. **Focus ring & états interactifs** *(P0)*  
   Harmoniser `:focus-visible`, hover, pressed, disabled sur boutons/liens/lignes de table — checklist AA automatisée (axe / playwright).

9. **Empty / loading / error patterns** *(P0)*  
   Trois templates globaux : skeleton table, empty illustré sobre (pas emoji), error-box avec retry. Appliquer à Flotte, Activité, Audit, MCP.

10. **Layout shell flexible** *(P1)*  
    Shell 3 zones stables : nav | contenu | **rail contextuel optionnel** (détails hôte / incident / chat ops) — largeur contenu `minmax(0, 1280px)` ou full-bleed pour topologie.

---

## B. Navigation & information architecture (11–18)

11. **Command palette ⌘K** *(P2)*  
    Aller à : hôte, service, modèle, clé, page ; actions : drain, quarantine, sync. Raccourci clavier + fuzzy search.

12. **Breadcrumbs intelligents** *(P0)*  
    `Flotte › ubuntu-a › ollama` avec liens cliquables ; aujourd’hui souvent un seul « ← Flotte ».

13. **Favoris / pins ops** *(P2)*  
    Épingler 3–5 hôtes ou services dans la nav ou le topbar pour accès 1 clic pendant un incident.

14. **Recherche globale unifiée** *(P1)*  
    Un champ topbar qui cherche hôtes, modèles, clés API, événements audit (pas seulement filtres locaux par page).

15. **Contexte environnement proéminent** *(P0)*  
    Chip Production / Lab / Demo avec couleur sémantique + confirmation avant action destructive en Production.

16. **Nav groupée par métier** *(P1)*  
    Sections : Pilotage (Vue d’ensemble, Activité, Flotte) · Catalogue (Modèles, MCP) · Accès (Applications, Presets) · Conformité (Audit) · Chat.

17. **Deep links stables** *(P0)*  
    URL query pour filtres flotte (`?q=&state=drain&quarantine=1`), wizard (`?agent_base_url=`), audit time range — partageables / bookmarkables.

18. **Mode « incident »** *(P2)*  
    Un switch qui réduit la nav aux vues ops critiques + ouvre le rail timeline + masque chat/presets.

---

## C. Vue d’ensemble & activité (19–24)

19. **Hero ops unique** *(P1)*  
    Première viewport : marque + **une** phrase d’état flotte (« 3/4 nœuds admitting ») + 1 CTA (Ouvrir flotte / Sync). Pas de bandeau de stats concurrent.

20. **Sparklines incidents 24h** *(P2)*  
    Mini courbes (refus, drain, 429) sous l’activité — pas de cards décoratives, une composition timeline + sparkline.

21. **Filtres activité persistés** *(P0)*  
    Type d’événement, hôte, gravité — mémorisés ; chips amovibles au-dessus de la timeline.

22. **Virtualisation timeline** *(P1)*  
    Liste activité / audit virtuelle (1000+ events) sans lag ; « jump to live ».

23. **Corrélation incident → hôte** *(P2)*  
    Clic sur `fleet_agent_offline` ouvre le rail hôte avec health score + quarantine + dernier heartbeat.

24. **Bandeau chat ops enrichi** *(P1)*  
    Sur `/chat` : état flotte condensé (nœuds drain, queue depth) avec lien « Voir flotte » — déjà partiel, à rendre actionnable.

---

## D. Flotte & topologie (25–34)

25. **Topologie interactive** *(P2)*  
    Hover nœud → tooltip VRAM/admission ; clic → fiche hôte ; drag léger pour réordonner (persistance locale).

26. **Légende + filtres liés** *(P0)*  
    Clic légende healthy/drain/down/canary = filtre table + topo synchronisés.

27. **Heatmap lisible mobile** *(P1)*  
    Alternative « liste par heure » sous 720px ; tooltips accessibles clavier.

28. **Colonnes table personnalisables** *(P1)*  
    Afficher/masquer Santé, Labels, Fingerprint, GPU vendor ; preset « NOC » vs « Onboarding ».

29. **Bulk actions UI** *(P1)*  
    Sélection multi-hôtes + actions lot 23 (`hosts-bulk` quarantine/drain) avec confirmation claire.

30. **Badges santé composites** *(P0)*  
    Score 0–100 + pastille + tooltip composants (agent, GPU, services, quarantine) — déjà en data, pas assez visible.

31. **Split view hôte** *(P2)*  
    Liste flotte à gauche, fiche `/flotte/{host}` à droite sans quitter la page (rail ou split 40/60).

32. **VRAM / power gauges live** *(P2)*  
    Remplacer JSON brut télémétrie par jauges compactes (temp, util, power) sur fiche hôte.

33. **Drift badge one-click** *(P1)*  
    Badge « drift » dans la liste ; clic → diff desired/observed + bouton remédier (API déjà là).

34. **Carte discover intégrée** *(P1)*  
    Embed scan CIDR dans Flotte (onglet) plutôt que page isolée seule — garder `/flotte/discover` comme deep link.

---

## E. Onboarding & host lifecycle (35–40)

35. **Wizard full-bleed détecte** *(P1)*  
    Étape 1 immersive : un champ URL/CIDR + CTA détection ; résultats en « fiche machine » avant tout formulaire (déjà engagé — pousser plus loin, moins de noise).

36. **Checklist visuelle post-detect** *(P0)*  
    6 cases : identité · healthz · fingerprint · GPU · services · capacité — vert/ambre/gris.

37. **Progress install temps réel** *(P2)*  
    Après copie one-liner : poll `/healthz` toutes les 3s jusqu’à OK puis auto-avance Test.

38. **Comparateur ré-enroll** *(P1)*  
    Si fingerprint connu : écran « C’est le même hôte que X » avec merge / rename.

39. **Guide TLS / SSH en drawers** *(P1)*  
    Panneaux latéraux pour SSH bootstrap et TLS enroll (pas des blocs monospaces interminables dans le flux principal).

40. **Success state célébré sobrement** *(P0)*  
    Enroll OK → composition courte + 2 CTA (Gérer hôte / Voir flotte), motion légère, pas de confetti.

---

## F. Modèles, MCP, applications, chat (41–46)

41. **Catalogue modèles en grille flexible** *(P1)*  
    Toggle liste/grille ; filtre par hôte/engine ; actions pull/delete depuis la grille (lot 23).

42. **Fiche modèle unifiée** *(P2)*  
    Replicas, canary, warm-pin, rights — un seul écran plutôt que tables dispersées.

43. **MCP playground safe** *(P2)*  
    `tools/list` + appel test avec args redactés + circuit breaker visible.

44. **Applications / clés : inventaire clair** *(P1)*  
    Tableau + drawer détail (scopes, RPM, CIDR, fingerprint) ; create flow en 3 champs max.

45. **Chat streaming UX** *(P1)*  
    Interrupt visible, modèle sélectionné sticky, indicateur nœud/admission, erreur 429 compréhensible (« file VIP / quota »).

46. **Presets IDE copy-perfect** *(P0)*  
    Blocs copy avec état « Copié ✓ » unifié (même pattern que one-liner onboarding).

---

## G. Accessibilité, perf, flexibilité ops (47–50)

47. **Parcours clavier impeccable** *(P0)*  
    Skip-link, order tab logique, dialogs focus-trap, tables navigables ; recette 390/768/1440 automatisée.

48. **i18n-ready + locale fr/en** *(P2)*  
    Extraire chaînes ; dates toujours `Europe/Paris` affichées avec label zone (déjà partiel).

49. **Offline / stale banner** *(P0)*  
    Si sync/API down : bandeau non bloquant « données figées depuis … » + disable actions destructives.

50. **Personnalisation workspace** *(P3)*  
    Layout sauvé par user (colonnes, densité, thème, pins, filtres) — export/import JSON pour partages d’équipe NOC.

---

## Vague de livraison suggérée

| Vague | Items | Effet |
|---|---|---|
| **V1 polish** | 7, 8, 9, 12, 15, 17, 21, 26, 30, 36, 40, 46, 47, 49 | UX immédiate, peu de risque |
| **V1.5 system** | 1, 2, 3, 5, 6, 10, 14, 16, 19, 22, 28, 29, 33, 35, 41, 44, 45 | Design system + IA cohérente |
| **V2 différenciant** | 4, 11, 13, 18, 20, 23–25, 31, 32, 34, 37–39, 42, 43 | Expérience « console ops moderne » |
| **V3 scale** | 48, 50 | Multi-équipe / international |

## Hors-scope volontaire

Réécrire en autre framework, dashboard marketing générique, cards décoratives en hero, dark-purple glow, assistant IA dans l’admin (déjà exclu `docs/webui.md`).

## Statut d’implémentation (PR UI-50)

Livré sur la branche `cursor/ui-modernisation-50-248b` — MVP / stubs acceptés pour V2–V3 quand le backend manquait.

| # | Item | Statut |
|---|---|---|
| 1–10 | Design system / shell / tokens / thème / densité / motion / icons / focus / empty / rail | Fait |
| 11–18 | ⌘K, breadcrumbs, pins, search, env chip, nav métiers, deep links, mode incident | Fait |
| 19–24 | Hero ops, sparklines, filtres persistés, fenêtre timeline, rail offline, bandeau chat | Fait |
| 25–34 | Topo/légende/heatmap/colonnes/bulk/badges/gauges/drift/discover link | Fait (MVP) |
| 35–40 | Wizard détecte-first, checklist, poll healthz, ré-enroll, drawers TLS/SSH, success | Fait |
| 41–46 | Grille modèles, MCP breakers/catalogue, apps copy, chat liens, presets copy | Fait (MVP) |
| 47–50 | Skip-link / focus, i18n fr/en, stale banner, workspace export/import | Fait |

## Prochaine étape

Itérer polish (fiche modèle unifiée, playground MCP args, virtualisation audit complète) après merge.
