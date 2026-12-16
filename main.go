package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"detecteur-orages-go/internal/detector"
	"detecteur-orages-go/internal/sources"
	"detecteur-orages-go/internal/zone"
)

const fmtAPI = "2006-01-02T15:04:05Z"

var niveauIcone = map[string]string{
	detector.NiveauRAS:      "·",
	detector.NiveauSuspect:  "🟡",
	detector.NiveauProbable: "🟠",
	detector.NiveauOrage:    "⛈️",
}

func cmdRecherche(args []string) int {
	fs := flag.NewFlagSet("recherche", flag.ExitOnError)
	zoneSpec := fs.String("zone", "", "bbox:lat_min,lon_min,lat_max,lon_max | point:lat,lon | dept:30,34")
	rayon := fs.Float64("rayon", 50, "rayon en km pour point:")
	debut := fs.String("debut", "", "date de début (YYYY-MM-DD, UTC)")
	fin := fs.String("fin", "", "date de fin (YYYY-MM-DD, UTC, incluse)")
	seuil := fs.Float64("seuil", 50, "score minimal pour un orage « probable » sans signal direct")
	detail := fs.Bool("detail", false, "afficher chaque observation")
	jsonOut := fs.String("json", "", "écrire le rapport JSON dans ce fichier")
	infoclimat := fs.Bool("infoclimat", false, "ajouter les observations du réseau Infoclimat (nécessite INFOCLIMAT_TOKEN)")
	icStations := fs.String("ic-stations", "", "stations Infoclimat : ID ou ID:lat:lon, séparés par des virgules")
	fs.Parse(args)

	if *zoneSpec == "" || *debut == "" || *fin == "" {
		fmt.Fprintln(os.Stderr, "usage : detecteur-orages recherche --zone … --debut AAAA-MM-JJ --fin AAAA-MM-JJ")
		return 2
	}
	z, err := zone.ParseZone(*zoneSpec, *rayon)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		return 1
	}
	d0, err := time.Parse("2006-01-02", *debut)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur : début illisible (attendu AAAA-MM-JJ) :", err)
		return 1
	}
	d1, err := time.Parse("2006-01-02", *fin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur : fin illisible (attendu AAAA-MM-JJ) :", err)
		return 1
	}
	d1 = d1.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	if d0.After(d1) {
		fmt.Fprintln(os.Stderr, "Erreur : la date de début est postérieure à la date de fin.")
		return 1
	}

	fmt.Printf("Zone : %s\n", z.Description())
	fmt.Printf("Période : %s → %s (UTC)\n", *debut, *fin)
	rows, err := sources.FetchSynop(d0.UTC().Format(fmtAPI), d1.UTC().Format(fmtAPI))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		return 1
	}
	fmt.Printf("%d observations chargées.\n", len(rows))

	if *infoclimat {
		token := os.Getenv("INFOCLIMAT_TOKEN")
		var stationsIC []sources.ICStation

		specifiees := strings.Split(strings.ReplaceAll(*icStations, " ", ""), ",")
		if *icStations != "" {
			for _, l := range specifiees {
				if l == "" {
					continue
				}
				parties := strings.Split(l, ":")
				st := sources.ICStation{ID: parties[0]}
				if len(parties) >= 3 {
					st.Lat, _ = strconv.ParseFloat(parties[1], 64)
					st.Lon, _ = strconv.ParseFloat(parties[2], 64)
					st.LastReport = "0001-01-01 00:00:00"
				}
				stationsIC = append(stationsIC, st)
			}
		}

		annuaire, errAnnuaire := sources.FetchInfoclimatStations()
		if errAnnuaire == nil {
			parID := map[string]sources.ICStation{}
			for _, s := range annuaire {
				parID[s.ID] = s
			}
			for i := range stationsIC {
				if ref, ok := parID[stationsIC[i].ID]; ok {
					if stationsIC[i].Lat == 0 && stationsIC[i].Lon == 0 {
						stationsIC[i].Lat, stationsIC[i].Lon = ref.Lat, ref.Lon
					}
					stationsIC[i].Libelle = ref.Libelle
				}
			}
			if *icStations == "" {
				stationsIC = sources.SelectionnerStations(annuaire, z.Contient)
				if len(stationsIC) == 0 {
					fmt.Println("Aucune station Infoclimat active dans la zone.")
				}
			}
		} else if *icStations == "" {
			fmt.Fprintln(os.Stderr, "Avertissement : annuaire Infoclimat indisponible, --ic-stations requis :", errAnnuaire)
		}

		if len(stationsIC) > 0 {
			noms := make([]string, 0, len(stationsIC))
			for _, s := range stationsIC {
				nom := s.Libelle
				if nom == "" {
					nom = s.ID
				}
				noms = append(noms, nom)
			}
			if len(noms) > 5 {
				noms = append(noms[:5], fmt.Sprintf("… (%d stations)", len(stationsIC)))
			}
			fmt.Printf("Stations Infoclimat sélectionnées (%d) : %s\n", len(stationsIC), strings.Join(noms, ", "))

			lignes, err := sources.FetchInfoclimat(stationsIC, d0.UTC().Format("2006-01-02"), d1.UTC().Format("2006-01-02"), token)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Avertissement : Infoclimat indisponible :", err)
			} else {
				rows = append(rows, lignes...)
				fmt.Printf("%d observations Infoclimat ajoutées.\n", len(lignes))
			}
		}
	}

	evts := detector.Evenements(rows, z, d0.UTC(), d1.UTC(), *seuil)
	resume := detector.ResumeParJour(evts)

	fmt.Printf("\n=== Orages détectés : %d observation(s) orageuse(s) ===\n", len(evts))
	if len(resume) == 0 {
		fmt.Println("Aucun orage détecté dans la zone sur cette période.")
	}
	for _, r := range resume {
		fmt.Printf("• %s : %d station(s), %d confirmé(s), %d probable(s) — %s→%s UTC, max rr3=%.1f mm, max rafale=%.0f km/h\n",
			r.Date, len(r.Stations), r.Confirmes, r.Probables,
			r.Premier[11:16], r.Dernier[11:16], r.MaxRr3, r.MaxRafper*3.6)
		fmt.Printf("   stations : %v\n", r.Stations)
	}
	if *detail && len(evts) > 0 {
		fmt.Println("\n--- Détail des observations ---")
		for _, evt := range evts {
			icone := "?"
			if evt.Type == "confirme" {
				icone = "⛈️"
			} else if evt.Type == "probable" {
				icone = "🟠"
			}
			fmt.Printf("%s %s  %-16s (%.2f, %.2f)  score=%5.1f  [%s]  %v\n",
				icone, evt.ValidityTime, evt.Station, evt.Lat, evt.Lon, evt.Score, evt.Source, premiers(evt.Signaux, 3))
		}
	}

	if *jsonOut != "" {
		rapport := map[string]any{
			"genere_le":       time.Now().UTC().Format(time.RFC3339),
			"zone":            z.Description(),
			"debut":           *debut,
			"fin":             *fin,
			"resume_par_jour": resume,
			"evenements":      evts,
		}
		if err := ecrireJSON(*jsonOut, rapport); err != nil {
			fmt.Fprintln(os.Stderr, "Erreur JSON :", err)
			return 1
		}
		fmt.Printf("\nRapport JSON écrit : %s\n", *jsonOut)
	}
	return 0
}

func cmdTempsReel(args []string) int {
	fs := flag.NewFlagSet("temps-reel", flag.ExitOnError)
	heures := fs.Int("heures", 12, "fenêtre d'analyse (h ; le flux SYNOP est republié avec ~9 h de décalage)")
	top := fs.Int("top", 15, "nombre d'alertes affichées")
	jsonOut := fs.String("json", "", "écrire le rapport JSON dans ce fichier")
	fs.Parse(args)

	now := time.Now().UTC()
	from := now.Add(-time.Duration(*heures) * time.Hour)
	fmt.Println("Téléchargement du flux SYNOP (temps réel)…")
	rows, err := sources.FetchSynop(from.Format(fmtAPI), now.Format(fmtAPI))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		return 1
	}
	fmt.Printf("%d observations reçues, fenêtre de %d h.\n", len(rows), *heures)

	fmt.Println("\n=== Vigilance Météo-France : Orages ===")
	vigilance, err := sources.FetchVigilanceOrage()
	if err != nil {
		fmt.Println("Bulletin de vigilance indisponible :", err)
	} else if vigilance.Bulletin != "" {
		fmt.Printf("Bulletin du %s\n", vigilance.Bulletin)
		if len(vigilance.Departements) == 0 {
			fmt.Println("Aucun département en vigilance orage (au moins jaune).")
		}
		for _, dep := range vigilance.Departements {
			fmt.Printf("  - %s : %s (%s)\n", dep.Departement, dep.Couleur, dep.Echeance)
		}
	} else {
		fmt.Println("Bulletin de vigilance indisponible.")
	}

	alertes := detector.Balayage(rows)
	fmt.Printf("\n=== Détection sol SYNOP (%d stations en alerte) ===\n", len(alertes))
	if len(alertes) == 0 {
		fmt.Println("Aucun signal orageux sur les stations SYNOP.")
	}
	for i, a := range alertes {
		if i >= *top {
			break
		}
		fmt.Printf("%s %-16s %-9s score=%5.1f  %s  %v\n",
			niveauIcone[a.Niveau], a.Station, a.Niveau, a.Score, a.ValidityTime, premiers(a.Signaux, 3))
	}

	if *jsonOut != "" {
		rapport := map[string]any{
			"genere_le":      time.Now().UTC().Format(time.RFC3339),
			"fenetre_heures": *heures,
			"vigilance":      vigilance,
			"alertes":        alertes,
		}
		if err := ecrireJSON(*jsonOut, rapport); err != nil {
			fmt.Fprintln(os.Stderr, "Erreur JSON :", err)
			return 1
		}
		fmt.Printf("\nRapport JSON écrit : %s\n", *jsonOut)
	}
	return 0
}

func premiers(signaux []string, n int) []string {
	if len(signaux) > n {
		return signaux[:n]
	}
	return signaux
}

func ecrireJSON(chemin string, contenu any) error {
	data, err := json.MarshalIndent(contenu, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(chemin, data, 0o644)
}

func usage() {
	fmt.Fprintln(os.Stderr, `Détecteur d'orages — données ouvertes Météo-France (SYNOP + vigilance)

Usage :
  detecteur-orages recherche --zone dept:30,34 --debut 2025-08-26 --fin 2025-08-28 [options]
      --zone   bbox:lat_min,lon_min,lat_max,lon_max | point:lat,lon | dept:30,34
      --rayon  rayon en km pour point: (défaut 50)
      --seuil  score minimal pour un orage « probable » (défaut 50)
      --detail affiche chaque observation
      --json   fichier de sortie JSON
  detecteur-orages temps-reel [--heures 6] [--top 15] [--json fichier]`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var code int
	switch os.Args[1] {
	case "recherche":
		code = cmdRecherche(os.Args[2:])
	case "temps-reel":
		code = cmdTempsReel(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintln(os.Stderr, "Commande inconnue :", os.Args[1])
		usage()
		os.Exit(2)
	}
	os.Exit(code)
}
