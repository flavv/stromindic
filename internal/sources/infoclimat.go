package sources

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	InfoclimatURL = "https://www.infoclimat.fr/opendata/"
	fmtAPI        = "2006-01-02T15:04:05Z"
)

var icClient = &http.Client{Timeout: 120 * time.Second}

var parisLocation = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// FetchInfoclimat interroge l'API opendata v2 (token requis, IP autorisée côté
// Infoclimat) et retourne les observations au format Row compatible détecteur.
// Token : clé personnelle Infoclimat ; timestamp renvoyés en heure de Paris.
func FetchInfoclimat(stations []string, start, end, token string) ([]Row, error) {
	if token == "" {
		return nil, fmt.Errorf("token Infoclimat manquant (variable d'environnement INFOCLIMAT_TOKEN)")
	}
	if len(stations) == 0 {
		return nil, fmt.Errorf("aucune station Infoclimat demandée")
	}
	q := url.Values{}
	q.Set("version", "2")
	q.Set("method", "get")
	q.Set("format", "json")
	for _, s := range stations {
		q.Add("stations[]", s)
	}
	q.Set("start", start)
	q.Set("end", end)
	q.Set("token", token)

	req, err := http.NewRequest(http.MethodGet, InfoclimatURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	rep, err := icClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d sur l'API Infoclimat", rep.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(rep.Body).Decode(&raw); err != nil {
		return nil, err
	}
	rows, err := ParseInfoclimat(raw, start, end)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if _, ok := r["geo_id_wmo"]; !ok {
			r["geo_id_wmo"] = "ic"
		}
	}
	return rows, nil
}

// ParseInfoclimat accepte les deux formes de réponse : horodatages au premier
// niveau (une station) ou identifiants de station au premier niveau.
func ParseInfoclimat(raw map[string]any, start, end string) ([]Row, error) {
	var rows []Row
	multi := true
	for k := range raw {
		if _, err := parseHeureParis(k); err == nil {
			multi = false
			break
		}
	}
	if multi {
		for station, v := range raw {
			obs, ok := v.(map[string]any)
			if !ok {
				continue
			}
			rows = append(rows, observationsVersRows(station, obs, start, end)...)
		}
	} else {
		rows = append(rows, observationsVersRows("ic", raw, start, end)...)
	}
	sort.Slice(rows, func(a, b int) bool {
		if rows[a]["validity_time"] != rows[b]["validity_time"] {
			return rows[a]["validity_time"] < rows[b]["validity_time"]
		}
		return rows[a]["geo_id_wmo"] < rows[b]["geo_id_wmo"]
	})
	return rows, nil
}

func observationsVersRows(station string, obs map[string]any, start, end string) []Row {
	var rows []Row
	for cle, v := range obs {
		horodatage, err := parseHeureParis(cle)
		if err != nil {
			continue
		}
		champs, ok := v.(map[string]any)
		if !ok {
			continue
		}
		vtUTC := horodatage.UTC().Format(fmtAPI)
		if vtUTC < start || vtUTC > end {
			continue
		}
		row := Row{
			"source":        "infoclimat",
			"geo_id_wmo":    "ic_" + station,
			"name":          firstString(champs, "stn_name", "nom", "station"),
			"lat":           firstString(champs, "lat", "latitude"),
			"lon":           firstString(champs, "lon", "lng", "longitude"),
			"validity_time": vtUTC,
		}
		if v, ok := numeroImbrique(champs, "vent_moyen", "10m"); ok {
			row["raf10"] = v
		}
		if v, ok := numeroImbrique(champs, "vent_rafales", "10m"); ok {
			row["rafper"] = v
		}
		if v, ok := numeroImbrique(champs, "temperature", "2m", "sol"); ok {
			row["t"] = v
		}
		for clePluie, champ := range map[string]string{
			"1h": "rr1", "3h": "rr3", "6h": "rr6", "12h": "rr12", "24h": "rr24",
			"cumul": "rr3", "total": "rr3",
		} {
			if v, ok := numeroImbrique(champs, "pluie", clePluie); ok {
				row[champ] = v
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// numeroImbrique descend dans les dictionnaires imbriqués et retourne la
// première valeur numérique trouvée, en texte compatible Row.
func numeroImbrique(m map[string]any, chemin ...string) (string, bool) {
	var courant any = m
	for _, c := range chemin {
		dict, ok := courant.(map[string]any)
		if !ok {
			return "", false
		}
		v, ok := dict[c]
		if !ok {
			return "", false
		}
		courant = v
	}
	return premiereNumerique(courant)
}

func premiereNumerique(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		if x == "" {
			return "", false
		}
		if _, err := parseFlottant(x); err == nil {
			return x, true
		}
		return "", false
	case float64:
		return fmtFlottant(x), true
	case map[string]any:
		cles := make([]string, 0, len(x))
		for k := range x {
			cles = append(cles, k)
		}
		sort.Strings(cles)
		for _, k := range cles {
			if res, ok := premiereNumerique(x[k]); ok {
				return res, true
			}
		}
	}
	return "", false
}

func firstString(m map[string]any, cles ...string) string {
	for _, c := range cles {
		if v, ok := m[c].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func parseFlottant(s string) (float64, error) {
	return strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
}

func fmtFlottant(x float64) string {
	return strconv.FormatFloat(x, 'f', -1, 64)
}

func parseHeureParis(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(s), parisLocation)
}
