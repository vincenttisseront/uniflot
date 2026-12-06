# Pilotage hôte par SSH

Alternative au `uniflot-host-agent` (:9100). La **passerelle** ouvre des sessions SSH (mot de passe ou clé) pour inventaire, actions allow-list et **terminal live**.

## Migration

`019_ssh_hosts.sql` — colonnes `management_mode`, `ssh_*` sur `hosts`.

## API

| Méthode | Chemin | Rôle |
|---|---|---|
| POST | `/api/admin/host-ssh-onboard` | crée/maj hôte en mode SSH + test + inventaire |
| GET/PUT | `/api/admin/hosts/{host}/ssh` | lire / enregistrer la config SSH |
| POST | `/api/admin/hosts/{host}/ssh/test` | echo/hostname/whoami |
| POST | `/api/admin/hosts/{host}/ssh/exec` | commande allow-list (`inventory`, `ollama-status`, …) |
| GET (WS) | `/api/admin/hosts/{host}/ssh/ws?token=` | terminal interactif (xterm) |

Secrets (`ssh_password`, `ssh_private_key`) jamais renvoyés en JSON.

## Console

- Wizard `/flotte/onboarding` : bloc **Onboarding SSH** en tête
- Fiche `/flotte/{host}` : config SSH, boutons ops, `UfSSHTerminal`

## Réseau / firewall

Ouvrir **TCP 22** (ou le port SSH choisi) **depuis la passerelle Uniflot → hôte**.  
Plus besoin d’ouvrir :9100 pour le pilotage SSH.

## Sécurité

- Host key : `InsecureIgnoreHostKey` en lab — à durcir (`known_hosts`) en prod
- Terminal live = shell complet pour admin/opérateur authentifié
- Préférer clé SSH à mot de passe ; rotation des secrets après partage accidentel
