package sources

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	CacheTTL = 15 * time.Minute

	SynopURLFmt   = "https://meteofrance.s3.sbg.io.cloud.ovh.net/data/OBS/SYNOP/synop_%d.csv.gz"
	StationsURL   = "https://meteofrance.s3.sbg.io.cloud.ovh.net/data/synchro_ftp/OBS/SYNOP/postes_synop.geojson"
	VigilanceBase = "https://files.data.gouv.fr/meteofrance/data/vigilance/metropole"

	userAgent = "detecteur-orages-go/0.1 (+data.gouv.fr ; opendata meteo-france)"
)

var slotRe = regexp.MustCompile(`href="[^"]*/(\d{6})/"`)

func CacheDir() string {
	if dir := os.Getenv("ORAGE_CACHE_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.TempDir()
	}
	return filepath.Join(home, ".cache", "detecteur-orages")
}

func cachePath(url string) string {
	safe := regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(
		strings.TrimPrefix(url, "https://"), "_")
	return filepath.Join(CacheDir(), safe)
}

// httpGet télécharge url avec cache disque ; ttl==0 met en cache indéfiniment.
func httpGet(url string, ttl time.Duration) ([]byte, error) {
	path := cachePath(url)
	if err := os.MkdirAll(CacheDir(), 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil {
		if ttl == 0 || time.Since(info.ModTime()) < ttl {
			return os.ReadFile(path)
		}
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	rep, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d sur %s", rep.StatusCode, url)
	}
	data, err := io.ReadAll(rep.Body)
	if err != nil {
		return nil, err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, err
	}
	return data, os.Rename(tmp, path)
}

// Row est une ligne SYNOP : champ -> valeur brute.
type Row map[string]string

func deduplique(rows []Row) []Row {
	type cle struct{ wmo, vt string }
	meilleures := make(map[cle]Row, len(rows))
	for _, r := range rows {
		k := cle{r["geo_id_wmo"], r["validity_time"]}
		if prec, ok := meilleures[k]; !ok || r["insert_time"] >= prec["insert_time"] {
			meilleures[k] = r
		}
	}
	out := make([]Row, 0, len(meilleures))
	for _, r := range meilleures {
		out = append(out, r)
	}
	return out
}

// parseSynop lit un CSV SYNOP (séparateur « ; ») et garde les lignes dont
// validity_time vérifie predicat (comparaison lexicographique ISO 8601).
func parseSynop(brut []byte, predicat func(vt string) bool) ([]Row, error) {
	gz, err := gzip.NewReader(bytes.NewReader(brut))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	r := csv.NewReader(gz)
	r.Comma = ';'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	entetes, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("entêtes SYNOP : %w", err)
	}
	var rows []Row
	for {
		champs, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		row := make(Row, len(entetes))
		for i, c := range champs {
			if i < len(entetes) {
				row[entetes[i]] = c
			}
		}
		if predicat(row["validity_time"]) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func anneeCourante() int { return time.Now().UTC().Year() }

func anneeDeVT(vt string) int {
	if len(vt) < 4 {
		return 0
	}
	n := 0
	for _, c := range vt[:4] {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// FetchSynop télécharge les années nécessaires et ne garde que les
// observations de la période [debut, fin] (format "2006-01-02T15:04:05Z").
func FetchSynop(debut, fin string) ([]Row, error) {
	aD, aF := anneeDeVT(debut), anneeDeVT(fin)
	maxA := anneeCourante()
	if aF > maxA {
		aF = maxA
	}
	var toutes []Row
	for a := aD; a <= aF; a++ {
		url := fmt.Sprintf(SynopURLFmt, a)
		ttl := time.Duration(0)
		if a == maxA {
			ttl = CacheTTL
		}
		brut, err := httpGet(url, ttl)
		if err != nil {
			return nil, err
		}
		rows, err := parseSynop(brut, func(vt string) bool { return vt >= debut && vt <= fin })
		if err != nil {
			return nil, err
		}
		toutes = append(toutes, rows...)
	}
	return deduplique(toutes), nil
}

type Station struct {
	Nom      string
	Lat, Lon float64
	Altitude float64
}

func FetchStations() (map[string]Station, error) {
	brut, err := httpGet(StationsURL, 0)
	if err != nil {
		return nil, err
	}
	var geo struct {
		Features []struct {
			Properties struct {
				Id       string  `json:"Id"`
				Nom      string  `json:"Nom"`
				Altitude float64 `json:"Altitude"`
			} `json:"properties"`
			Geometry struct {
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(brut, &geo); err != nil {
		return nil, err
	}
	stations := make(map[string]Station, len(geo.Features))
	for _, f := range geo.Features {
		if f.Properties.Id == "" || len(f.Geometry.Coordinates) < 2 {
			continue
		}
		stations[f.Properties.Id] = Station{
			Nom:      f.Properties.Nom,
			Lon:      f.Geometry.Coordinates[0],
			Lat:      f.Geometry.Coordinates[1],
			Altitude: f.Properties.Altitude,
		}
	}
	return stations, nil
}

type TimelapsItem struct {
	BeginTime string `json:"begin_time"`
	EndTime   string `json:"end_time"`
	ColorID   int    `json:"color_id"`
}

type VigilanceDep struct {
	Departement string
	Echeance    string
	Couleur     string
}

type Vigilance struct {
	Bulletin     string
	Departements []VigilanceDep
}

var couleurs = map[int]string{1: "vert", 2: "jaune", 3: "orange", 4: "rouge"}

// FetchVigilanceOrage retourne les vigilances Orages (phenomenon_id=3) en cours.
func FetchVigilanceOrage() (*Vigilance, error) {
	now := time.Now().UTC()
	for delta := 0; delta < 2; delta++ {
		jour := now.AddDate(0, 0, -delta)
		base := fmt.Sprintf("%s/%04d/%02d/%02d", VigilanceBase, jour.Year(), int(jour.Month()), jour.Day())
		indexHTML, err := httpGet(base+"/", time.Minute)
		if err != nil {
			continue
		}
		slots := slotRe.FindAllStringSubmatch(string(indexHTML), -1)
		if len(slots) == 0 {
			continue
		}
		tranches := make([]string, 0, len(slots))
		for _, s := range slots {
			tranches = append(tranches, s[1])
		}
		sort.Sort(sort.Reverse(sort.StringSlice(tranches)))
		for _, tranche := range tranches {
			brut, err := httpGet(base+"/"+tranche+"/CDP_CARTE_EXTERNE.json", time.Minute)
			if err != nil {
				continue
			}
			return parseVigilance(brut)
		}
		break
	}
	return &Vigilance{}, nil
}

func parseVigilance(brut []byte) (*Vigilance, error) {
	var cdp struct {
		Product struct {
			UpdateTime string `json:"update_time"`
			Periods    []struct {
				Echeance string `json:"echeance"`
				Timelaps struct {
					DomainIDs []struct {
						DomainID        string `json:"domain_id"`
						PhenomenonItems []struct {
							PhenomenonID  string `json:"phenomenon_id"`
							TimelapsItems []TimelapsItem `json:"timelaps_items"`
						} `json:"phenomenon_items"`
					} `json:"domain_ids"`
				} `json:"timelaps"`
			} `json:"periods"`
		} `json:"product"`
	}
	if err := json.Unmarshal(brut, &cdp); err != nil {
		return nil, err
	}
	v := &Vigilance{Bulletin: cdp.Product.UpdateTime}
	for _, periode := range cdp.Product.Periods {
		for _, domaine := range periode.Timelaps.DomainIDs {
			for _, phen := range domaine.PhenomenonItems {
				if phen.PhenomenonID != "3" {
					continue
				}
				for _, tl := range phen.TimelapsItems {
					couleur, ok := couleurs[tl.ColorID]
					if !ok {
						couleur = fmt.Sprint(tl.ColorID)
					}
					if couleur == "vert" {
						continue
					}
					v.Departements = append(v.Departements, VigilanceDep{
						Departement: domaine.DomainID,
						Echeance:    periode.Echeance,
						Couleur:     couleur,
					})
				}
			}
		}
	}
	return v, nil
}

var ErrIndisponible = errors.New("données indisponibles")
