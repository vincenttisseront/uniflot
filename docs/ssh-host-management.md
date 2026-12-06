# Pilotage hôte par SSH

Alternative au `uniflot-host-agent` (:9100). La **passerelle** ouvre des sessions SSH (mot de passe ou clé) pour inventaire, actions allow-list et **terminal live**.

## Migration

`019_ssh_hosts.sql` — colonnes `management_mode`, `ssh_*` sur `hosts`.

## Découverte automatique (onboard)

`POST /api/admin/host-ssh-onboard` enchaîne, sans étape manuelle :

1. enregistrement hôte (`management_mode=ssh`)
2. test SSH (hostname / whoami)
3. **discovery** : CPU/GPU/driver/VRAM (nvidia-smi, ROCm, amdgpu sysfs, lspci, `modinfo`), fingerprint, units/ports LLM, modèles Ollama
   - Catalogue modèles + télémétrie GPU via SSH (pas d’agent :9100)
4. **enroll** des services détectés dans la flotte (`base_url=http://{ssh_host}:{port}`)
5. sync inventaire modèles (best-effort)

Fiche hôte : **Vue d’ensemble** (inventaire + ops) · **Configuration** (labels/SSH) · **Terminal**.

Flags optionnels : `run_discovery` (défaut `true`), `enroll_services` (défaut `true`).

`POST /api/admin/hosts/{host}/discover-services` utilise le même chemin SSH si l’hôte est en mode SSH.

## API

| Méthode | Chemin | Rôle |
|---|---|---|
| POST | `/api/admin/host-ssh-onboard` | crée/maj hôte + test + découverte + enroll |
| GET/PUT | `/api/admin/hosts/{host}/ssh` | lire / enregistrer la config SSH |
| POST | `/api/admin/hosts/{host}/ssh/test` | echo/hostname/whoami |
| POST | `/api/admin/hosts/{host}/ssh/exec` | allow-list (`inventory`/`discover`, `ollama-*`, …) |
| POST | `/api/admin/hosts/{host}/discover-services` | rediscovery SSH (ou agent) |
| GET (WS) | `/api/admin/hosts/{host}/ssh/ws?token=` | terminal interactif (xterm) |

Secrets (`ssh_password`, `ssh_private_key`) jamais renvoyés en JSON.

## Console

- Wizard `/flotte/onboarding` : **Ajouter + découverte auto**
- Fiche `/flotte/{host}` : Relancer découverte, ops SSH, `UfSSHTerminal`

## Réseau / firewall

- **TCP 22** (ou port SSH) **passerelle → hôte** (pilotage)
- Ports LLM (ex. **11434**) **passerelle → hôte** (trafic modèles une fois le service enrollé)

Plus besoin d’ouvrir :9100 pour le pilotage SSH.

## Erreurs TLS / x509

En mode `management_mode=ssh`, le sync **ne sonde plus** `agent_base_url` (évite les `x509: certificate signed by unknown authority` d’une ancienne URL agent HTTPS). L’UI n’affiche que `ssh_last_error`.

## Sécurité

- Host key : `InsecureIgnoreHostKey` en lab — à durcir (`known_hosts`) en prod
- Terminal live = shell complet pour admin/opérateur authentifié
- Préférer clé SSH à mot de passe ; rotation des secrets après partage accidentel
