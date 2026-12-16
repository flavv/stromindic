# Détecteur d'orages — version Go

Portage Go de [detecteur-orages](../detecteur-orages) (Python) : détecte les orages
**dans une zone géographique pendant une période**, à partir des données ouvertes
Météo-France (SYNOP + vigilance) publiées sur data.gouv.fr.

En option, densifie la détection avec les observations du **réseau Infoclimat**
(clé API personnelle requise, voir plus bas).

Go ≥ 1.21, **aucune dépendance externe** (stdlib uniquement).

## Build

```bash
go build -o detecteur-orages .
```

## Utilisation

```bash
# Orages dans un département pendant une période
./detecteur-orages recherche --zone dept:30,34 --debut 2025-09-01 --fin 2025-09-05

# Orages autour d'un point (rayon en km)
./detecteur-orages recherche --zone point:43.65,7.21 --rayon 100 \
    --debut 2025-08-26 --fin 2025-08-28 --json rapport.json

# Orages dans un rectangle
./detecteur-orages recherche --zone bbox:43.0,1.0,46.0,7.5 --debut 2025-08-28 --fin 2025-08-28

# Détail de chaque observation
./detecteur-orages recherche --zone dept:06 --debut 2025-08-28 --fin 2025-08-28 --detail

# Densifier avec le réseau Infoclimat (clé API requise)
# Les stations sont sélectionnées automatiquement dans la zone demandée
export INFOCLIMAT_TOKEN="votre-clé"
./detecteur-orages recherche --zone dept:30,34 --debut 2025-08-28 --fin 2025-08-28 --infoclimat

# Ou forcer une liste de stations (ID, ou ID:lat:lon)
./detecteur-orages recherche --zone point:43.65,7.21 --rayon 80 \
    --debut 2025-08-28 --fin 2025-08-28 --infoclimat \
    --ic-stations "00002,00003"

# Détection temps réel (dernières 12 h + vigilance en cours)
./detecteur-orages temps-reel
```

Exemple (`dept:09,06`, 28/08/2025) :

```
=== Orages détectés : 4 observation(s) orageuse(s) ===
• 2025-08-28 : 2 station(s), 4 confirmé(s), 0 probable(s) — 00:00→21:00 UTC
   stations : [NICE ST GIRONS]

⛈️ 2025-08-28T00:00:00Z  ST GIRONS  (43.01, 1.11)  score=100.0  [ww=95 (temps présent orageux)]
```

## Détection (identique à la version Python)

- **Confirmé** : codes WMO explicites — `ww` ∈ {17,18,19,29,87–99}, `w1`/`w2` = 9,
  `phenspe1–4` (table 3778) orageux.
- **Probable** : score 0–100 — précipitations (`rr3 ≥ 15 mm`…), rafales
  (`rafper ≥ 20 m/s`…), chute de pression (`tend ≤ −2,5 hPa/3h`), atmosphère lourde
  (t ≥ 20 °C, td ≥ 16 °C), cumulonimbus (`cl`/`cm`/`ch` = 9). Seuil par défaut : 50.

## Réseau Infoclimat (optionnel)

L'API [opendata Infoclimat](https://www.infoclimat.fr/opendata/) (v2) complète le réseau
SYNOP (~65 stations) avec les stations de particuliers. Prérequis :

1. une clé API générée sur votre compte Infoclimat, avec **l'adresse IP de votre machine
   autorisée** (leur API verrouille chaque clé par IP) ;
2. la variable d'environnement `INFOCLIMAT_TOKEN`.

**Sélection des stations** : par défaut, l'annuaire officiel (~1 275 stations, avec
département et coordonnées) est récupéré automatiquement et seules les stations
**actives situées dans la zone** sont interrogées — `--zone dept:30,34 --infoclimat`
suffit, aucune liste à fournir. Pour cibler explicitement des stations,
utilisez `--ic-stations "ID,ID:lat:lon"`. Les requêtes partent par lots de 10 stations.

Les observations Infoclimat alimentent les signaux **indirects** (pluie, rafales) ;
elles n'emportent pas les codes `ww` orageux du réseau SYNOP. Horodatages convertis
de l'heure de Paris vers l'UTC (DST géré via `time/tzdata` embarqué).

## Architecture

```
main.go                        CLI (recherche, temps-reel)
internal/sources/              téléchargement + cache + parsing SYNOP/vigilance/stations
internal/detector/             règles orage, scoring, balayage, événements, résumés
internal/zone/                 bbox, point+rayon (orthodromie), départements (GeoJSON)
```

Cache disque : `~/.cache/detecteur-orages` (15 min pour l'année courante, permanent
pour les archives) ; surchargeable via `ORAGE_CACHE_DIR`.

## Limites connues

- ~65 stations SYNOP en métropole : un orage entre deux stations peut être manqué.
- Le flux annuel de l'année courante est republié avec ~9 h de décalage : la fenêtre
  par défaut de `temps-reel` est de 12 h pour en tenir compte.
- Pas de foudre dans les données ouvertes Météo-France ; Infoclimat exige une clé API.

## Tests

```bash
go test ./...
go vet ./...
```
