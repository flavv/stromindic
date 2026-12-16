package detector

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"detecteur-orages-go/internal/sources"
)

var CodesWWOrage = map[int]bool{
	17: true, 18: true, 19: true, 29: true,
	87: true, 88: true, 89: true,
	91: true, 92: true, 93: true, 94: true,
	95: true, 96: true, 97: true, 98: true, 99: true,
}

const (
	RafaleMsForte     = 20.0
	RafaleMsModeree   = 15.0
	PluieMmH1         = 8.0
	PluieMmH3         = 15.0
	PluieMmH6         = 25.0
	ChutePressionPa3h = -250.0
	TdOrageK          = 289.0
	TChaleurK         = 293.0

	NiveauRAS      = "RAS"
	NiveauSuspect  = "SUSPECT"
	NiveauProbable = "PROBABLE"
	NiveauOrage    = "ORAGE"
)

func f(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	return v, err == nil
}

func i(s string) (int, bool) {
	v, ok := f(s)
	return int(v), ok
}

func dt(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.Replace(s, "Z", "+00:00", 1))
	return t, err == nil
}

func arrondi1(v float64) float64 { return math.Round(v*10) / 10 }

// SignalDirect retourne la description du signal orage explicite, ou "".
func SignalDirect(obs sources.Row) string {
	if ww, ok := i(obs["ww"]); ok && CodesWWOrage[ww] {
		return "ww=" + obs["ww"] + " (temps présent orageux)"
	}
	for _, champ := range []string{"w1", "w2"} {
		if v, ok := i(obs[champ]); ok && v == 9 {
			return champ + "=9 (orage dans les 6 dernières heures)"
		}
	}
	for _, champ := range []string{"phenspe1", "phenspe2", "phenspe3", "phenspe4"} {
		if code, ok := i(obs[champ]); ok && CodesWWOrage[code] {
			return champ + "=" + obs[champ] + " (phénomène spécial orageux)"
		}
	}
	return ""
}

// Resultat est le verdict d'évaluation d'une observation.
type Resultat struct {
	Score  float64
	Niveau string
	Signaux []string
	Rr3    float64
	Rafper float64
}

// Evaluer évalue une observation : signaux indirects, score 0-100, niveau.
func Evaluer(obs sources.Row) Resultat {
	var signaux []string
	score := 0.0
	rr3, _ := f(obs["rr3"])
	rr1, _ := f(obs["rr1"])
	rr6, _ := f(obs["rr6"])
	maxRr3 := 0.0

	if rr3 >= PluieMmH3 {
		signaux = append(signaux, "rr3="+strconv.FormatFloat(rr3, 'f', -1, 64)+" mm")
		score += math.Min(40, rr3*2)
		maxRr3 = rr3
	} else if rr1 >= PluieMmH1 {
		signaux = append(signaux, "rr1="+strconv.FormatFloat(rr1, 'f', -1, 64)+" mm")
		score += math.Min(30, rr1*2.5)
	} else if rr6 >= PluieMmH6 {
		signaux = append(signaux, "rr6="+strconv.FormatFloat(rr6, 'f', -1, 64)+" mm")
		score += math.Min(25, rr6*0.8)
	}

	rafper, _ := f(obs["rafper"])
	raf10, _ := f(obs["raf10"])
	maxRaf := 0.0
	if rafper >= RafaleMsForte {
		signaux = append(signaux, fmtRafale("rafper", rafper))
		score += 30
		maxRaf = rafper
	} else if raf10 >= RafaleMsModeree {
		signaux = append(signaux, fmtRafale("raf10", raf10))
		score += 15
	}

	tend, _ := f(obs["tend"])
	if tend <= ChutePressionPa3h {
		signaux = append(signaux, "tend="+strconv.FormatFloat(tend/100, 'f', 1, 64)+" hPa/3h")
		score += math.Min(15, math.Abs(tend)/100*4)
	}

	t, tOk := f(obs["t"])
	td, tdOk := f(obs["td"])
	if tOk && tdOk && t >= TChaleurK && td >= TdOrageK {
		signaux = append(signaux, fmt.Sprintf("t=%.0f°C td=%.0f°C (atmosphère lourde)", t-273.15, td-273.15))
		score += 15
	}

	for _, champ := range []string{"cl", "cm", "ch"} {
		if code, ok := i(obs[champ]); ok && code == 9 {
			signaux = append(signaux, champ+"=9 (cumulonimbus)")
			score += 10
		}
	}

	if score > 100 {
		score = 100
	}

	if direct := SignalDirect(obs); direct != "" {
		signaux = append([]string{direct}, signaux...)
		return Resultat{Score: 100, Niveau: NiveauOrage, Signaux: signaux, Rr3: maxRr3, Rafper: maxRaf}
	}

	niveau := NiveauRAS
	switch {
	case score >= 50:
		niveau = NiveauProbable
	case score >= 25:
		niveau = NiveauSuspect
	}
	return Resultat{Score: arrondi1(score), Niveau: niveau, Signaux: signaux, Rr3: maxRr3, Rafper: maxRaf}
}

func fmtRafale(champ string, v float64) string {
	return fmt.Sprintf("%s=%s m/s (%.0f km/h)", champ,
		strconv.FormatFloat(v, 'f', -1, 64), v*3.6)
}

// Alerte est une station en alerte dans la fenêtre temps réel.
type Alerte struct {
	Station      string  `json:"station"`
	IdWmo        string  `json:"id_wmo"`
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	ValidityTime string  `json:"validity_time"`
	Score        float64 `json:"score"`
	Niveau       string  `json:"niveau"`
	Signaux      []string `json:"signaux"`
}

// Balayage analyse les observations récentes et retourne les alertes par station.
func Balayage(rows []sources.Row) []Alerte {
	meilleures := make(map[string]sources.Row)
	dernieres := make(map[string]time.Time)
	for _, obs := range rows {
		ident := obs["geo_id_wmo"]
		if ident == "" {
			ident = obs["name"]
		}
		vt, ok := dt(obs["validity_time"])
		if !ok {
			continue
		}
		if prec, ok := dernieres[ident]; !ok || vt.After(prec) {
			dernieres[ident] = vt
			meilleures[ident] = obs
		}
	}
	alertes := make([]Alerte, 0, len(meilleures))
	for ident, obs := range meilleures {
		res := Evaluer(obs)
		if res.Niveau == NiveauRAS {
			continue
		}
		lat, _ := f(obs["lat"])
		lon, _ := f(obs["lon"])
		nom := obs["name"]
		if nom == "" {
			nom = ident
		}
		alertes = append(alertes, Alerte{
			Station: nom, IdWmo: ident, Lat: lat, Lon: lon,
			ValidityTime: obs["validity_time"],
			Score: res.Score, Niveau: res.Niveau, Signaux: res.Signaux,
		})
	}
	sort.Slice(alertes, func(a, b int) bool {
		if alertes[a].Score != alertes[b].Score {
			return alertes[a].Score > alertes[b].Score
		}
		return alertes[a].Station < alertes[b].Station
	})
	return alertes
}

// Evenement est une observation orageuse dans la zone et la période demandées.
type Evenement struct {
	Station      string   `json:"station"`
	IdWmo        string   `json:"id_wmo"`
	Source       string   `json:"source"`
	Lat          float64  `json:"lat"`
	Lon          float64  `json:"lon"`
	ValidityTime string   `json:"validity_time"`
	Type         string   `json:"type"`
	Score        float64  `json:"score"`
	Signaux      []string `json:"signaux"`
	Rr3          float64  `json:"max_rr3"`
	Rafper       float64  `json:"max_rafper"`
}

// Evenements filtre les observations : dans la zone, dans la période,
// signal direct (confirmé) ou score >= seuil (probable).
func Evenements(rows []sources.Row, zone Zone, debut, fin time.Time, seuil float64) []Evenement {
	var evts []Evenement
	for _, obs := range rows {
		vt, ok := dt(obs["validity_time"])
		if !ok || vt.Before(debut) || vt.After(fin) {
			continue
		}
		lat, latOk := f(obs["lat"])
		lon, lonOk := f(obs["lon"])
		if !latOk || !lonOk || !zone.Contient(lat, lon) {
			continue
		}
		res := Evaluer(obs)
		typ := ""
		if SignalDirect(obs) != "" {
			typ = "confirme"
		} else if res.Score >= seuil {
			typ = "probable"
		} else {
			continue
		}
		nom := obs["name"]
		if nom == "" {
			nom = obs["geo_id_wmo"]
		}
		source := obs["source"]
		if source == "" {
			source = "synop"
		}
		evts = append(evts, Evenement{
			Station: nom, IdWmo: obs["geo_id_wmo"], Source: source,
			Lat: lat, Lon: lon,
			ValidityTime: obs["validity_time"],
			Type: typ, Score: res.Score, Signaux: res.Signaux,
			Rr3: res.Rr3, Rafper: res.Rafper,
		})
	}
	sort.Slice(evts, func(a, b int) bool {
		if evts[a].ValidityTime != evts[b].ValidityTime {
			return evts[a].ValidityTime < evts[b].ValidityTime
		}
		return evts[a].Station < evts[b].Station
	})
	return evts
}

// ResumeJour agrège les événements d'une journée.
type ResumeJour struct {
	Date        string   `json:"date"`
	Observations int     `json:"observations"`
	Stations    []string `json:"stations"`
	Confirmes   int      `json:"confirmes"`
	Probables   int      `json:"probables"`
	MaxRr3      float64  `json:"max_rr3"`
	MaxRafper   float64  `json:"max_rafper"`
	Premier     string   `json:"premier"`
	Dernier     string   `json:"dernier"`
}

// ResumeParJour agrège les événements par journée, triées par date.
func ResumeParJour(evts []Evenement) []ResumeJour {
	index := make(map[string]int)
	var resumes []ResumeJour
	for _, evt := range evts {
		jour := ""
		if len(evt.ValidityTime) >= 10 {
			jour = evt.ValidityTime[:10]
		}
		idx, ok := index[jour]
		if !ok {
			idx = len(resumes)
			index[jour] = idx
			resumes = append(resumes, ResumeJour{
				Date: jour, Premier: evt.ValidityTime, Dernier: evt.ValidityTime,
				Stations: []string{},
			})
		}
		r := &resumes[idx]
		r.Observations++
		r.Stations = append(r.Stations, evt.Station)
		if evt.Type == "confirme" {
			r.Confirmes++
		} else {
			r.Probables++
		}
		r.MaxRr3 = math.Max(r.MaxRr3, evt.Rr3)
		r.MaxRafper = math.Max(r.MaxRafper, evt.Rafper)
		r.Premier = minStr(r.Premier, evt.ValidityTime)
		r.Dernier = maxStr(r.Dernier, evt.ValidityTime)
	}
	for idx := range resumes {
		r := &resumes[idx]
		uniques := make(map[string]bool, len(r.Stations))
		noms := r.Stations[:0]
		for _, s := range r.Stations {
			if !uniques[s] {
				uniques[s] = true
				noms = append(noms, s)
			}
		}
		r.Stations = noms
		sort.Strings(r.Stations)
	}
	sort.Slice(resumes, func(a, b int) bool { return resumes[a].Date < resumes[b].Date })
	return resumes
}

func minStr(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func maxStr(a, b string) string {
	if a > b {
		return a
	}
	return b
}

// Zone est le prédicat géographique utilisé par Evenements.
type Zone interface {
	Contient(lat, lon float64) bool
	Description() string
}
