package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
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

// ICStation est une station du réseau opendata Infoclimat.
type ICStation struct {
	ID          string
	Libelle     string
	Departement string
	Genre       string
	LastReport  string
	Lat, Lon    float64
}

// FetchInfoclimatStations récupère l'annuaire des stations opendata
// (id, libellé, département, coordonnées, activité). Cache 7 jours.
func FetchInfoclimatStations() ([]ICStation, error) {
	req, err := http.NewRequest(http.MethodGet, "https://www.infoclimat.fr/opendata/stations_xhr.php", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "application/json, text/html")
	rep, err := icClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d sur l'annuaire des stations Infoclimat", rep.StatusCode)
	}
	return ParseInfoclimatStations(rep.Body)
}

// ParseInfoclimatStations lit le JSON de l'annuaire (tableau de stations).
func ParseInfoclimatStations(r io.Reader) ([]ICStation, error) {
	var brut []struct {
		ID          string  `json:"id"`
		Libelle     string  `json:"libelle"`
		Departement string  `json:"departement"`
		Latitude    float64 `json:"latitude"`
		Longitude   float64 `json:"longitude"`
		Altitude    float64 `json:"altitude"`
		Genre       string  `json:"genre"`
		LastReport  string  `json:"last_report"`
	}
	if err := json.NewDecoder(r).Decode(&brut); err != nil {
		return nil, err
	}
	liste := make([]ICStation, 0, len(brut))
	for _, s := range brut {
		liste = append(liste, ICStation{
			ID: s.ID, Libelle: s.Libelle, Departement: s.Departement,
			Genre: s.Genre, LastReport: s.LastReport,
			Lat: s.Latitude, Lon: s.Longitude,
		})
	}
	return liste, nil
}

// SelectionnerStations garde les stations actives situées dans la zone.
func SelectionnerStations(liste []ICStation, contient func(lat, lon float64) bool) []ICStation {
	var out []ICStation
	for _, s := range liste {
		if s.LastReport == "" || s.LastReport == "0000-00-00 00:00:00" {
			continue
		}
		if contient(s.Lat, s.Lon) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// FetchInfoclimat interroge l'API opendata v2 (token requis, IP autorisée côté
// Infoclimat) et retourne les observations au format Row compatible détecteur.
// Token : clé personnelle Infoclimat ; timestamp renvoyés en heure de Paris.
func FetchInfoclimat(stations []ICStation, start, end, token string) ([]Row, error) {
	if token == "" {
		return nil, fmt.Errorf("token Infoclimat manquant (variable d'environnement INFOCLIMAT_TOKEN)")
	}
	if len(stations) == 0 {
		return nil, fmt.Errorf("aucune station Infoclimat demandée")
	}
	var rows []Row
	const lot = 10
	debutUTC, finUTC := normaliserPeriodeUTC(start, end)
	for debutLot := 0; debutLot < len(stations); debutLot += lot {
		finLot := debutLot + lot
		if finLot > len(stations) {
			finLot = len(stations)
		}
		partiel, err := fetchInfoclimatLot(stations[debutLot:finLot], debutUTC, finUTC, token)
		if err != nil {
			return nil, err
		}
		rows = append(rows, partiel...)
	}
	return rows, nil
}

// normaliserPeriodeUTC étend des dates seules (« 2025-08-28 ») en bornes
// RFC3339 complètes couvrant toute la journée, en UTC.
func normaliserPeriodeUTC(start, end string) (string, string) {
	if len(start) == 10 {
		start += "T00:00:00Z"
	}
	if len(end) == 10 {
		end += "T23:59:59Z"
	}
	return start, end
}

// tronquerDate garde la partie date (« 2025-08-28 ») d'une borne RFC3339.
func tronquerDate(borne string) string {
	if len(borne) >= 10 {
		return borne[:10]
	}
	return borne
}

func fetchInfoclimatLot(stations []ICStation, start, end, token string) ([]Row, error) {
	startURL, endURL := tronquerDate(start), tronquerDate(end)
	var b strings.Builder
	b.WriteString(InfoclimatURL)
	b.WriteString("?version=2&method=get&format=json")
	for _, s := range stations {
		b.WriteString("&stations[]=")
		b.WriteString(url.QueryEscape(s.ID))
	}
	b.WriteString("&start=")
	b.WriteString(url.QueryEscape(startURL))
	b.WriteString("&end=")
	b.WriteString(url.QueryEscape(endURL))
	b.WriteString("&token=")
	b.WriteString(url.QueryEscape(token))

	req, err := http.NewRequest(http.MethodGet, b.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	rep, err := icClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer rep.Body.Close()
	corps, _ := io.ReadAll(io.LimitReader(rep.Body, 2000))
	if os.Getenv("ORAGE_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "[debug] %d stations, HTTP %d, corps : %s\n",
			len(stations), rep.StatusCode, strings.TrimSpace(string(corps)))
	}
	if rep.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("HTTP %d sur l'API Infoclimat (%d station(s) dans ce lot)", rep.StatusCode, len(stations))
		if len(corps) > 0 {
			msg += " — " + strings.TrimSpace(string(corps))
		}
		if strings.Contains(string(corps), "Wrong IP address") {
			msg += " (autorisez l'adresse IP publique de cette machine sur votre clé API : infoclimat.fr → compte → API OpenData)"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	var raw map[string]any
	if err := json.Unmarshal(corps, &raw); err != nil {
		return nil, err
	}
	rows, err := ParseInfoclimat(raw, start, end)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]ICStation, len(stations))
	for _, s := range stations {
		refs[s.ID] = s
	}
	for _, r := range rows {
		if _, ok := r["geo_id_wmo"]; !ok {
			r["geo_id_wmo"] = "ic"
		}
		ref, ok := refs[strings.TrimPrefix(r["geo_id_wmo"], "ic_")]
		if !ok {
			continue
		}
		if r["name"] == "" {
			r["name"] = ref.Libelle
		}
		r["lat"] = fmtFlottant(ref.Lat)
		r["lon"] = fmtFlottant(ref.Lon)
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
