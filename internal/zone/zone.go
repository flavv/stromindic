package zone

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Zone est un prédicat géographique avec description lisible.
type Zone interface {
	Contient(lat, lon float64) bool
	Description() string
}

// DistanceKm retourne la distance orthodromique en km.
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	phi1, phi2 := radians(lat1), radians(lat2)
	dphi := radians(lat2 - lat1)
	dlmb := radians(lon2 - lon1)
	a := math.Sin(dphi/2)*math.Sin(dphi/2) +
		math.Cos(phi1)*math.Cos(phi2)*math.Sin(dlmb/2)*math.Sin(dlmb/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

func radians(deg float64) float64 { return deg * math.Pi / 180 }

// bboxZone : rectangle lat/lon.
type bboxZone struct {
	latMin, lonMin, latMax, lonMax float64
	desc                           string
}

func (z *bboxZone) Contient(lat, lon float64) bool {
	return lat >= z.latMin && lat <= z.latMax && lon >= z.lonMin && lon <= z.lonMax
}
func (z *bboxZone) Description() string { return z.desc }

// NewBBox crée une zone rectangulaire.
func NewBBox(latMin, lonMin, latMax, lonMax float64) Zone {
	return &bboxZone{latMin, lonMin, latMax, lonMax,
		fmt.Sprintf("bbox lat[%g, %g] lon[%g, %g]", latMin, latMax, lonMin, lonMax)}
}

// pointZone : disque autour d'un point (orthodromie).
type pointZone struct {
	lat, lon, rayonKm float64
}

func (z *pointZone) Contient(lat, lon float64) bool {
	return DistanceKm(z.lat, z.lon, lat, lon) <= z.rayonKm
}
func (z *pointZone) Description() string {
	return fmt.Sprintf("point (%g, %g) rayon %g km", z.lat, z.lon, z.rayonKm)
}

// NewPoint crée une zone disque autour d'un point.
func NewPoint(lat, lon, rayonKm float64) Zone { return &pointZone{lat, lon, rayonKm} }

// PointDansAnneau : ray casting sur un anneau GeoJSON ([lon, lat]).
func PointDansAnneau(lat, lon float64, anneau [][]float64) bool {
	dedans := false
	n := len(anneau)
	for i := 0; i < n; i++ {
		lon1, lat1 := anneau[i][0], anneau[i][1]
		lon2, lat2 := anneau[(i+1)%n][0], anneau[(i+1)%n][1]
		if (lat1 > lat) != (lat2 > lat) {
			x := (lon2-lon1)*(lat-lat1)/(lat2-lat1) + lon1
			if lon < x {
				dedans = !dedans
			}
		}
	}
	return dedans
}

// PointDansPolygone : polygone GeoJSON = [extérieur, trous…].
func PointDansPolygone(lat, lon float64, polygone [][][]float64) bool {
	if len(polygone) == 0 || !PointDansAnneau(lat, lon, polygone[0]) {
		return false
	}
	for _, trou := range polygone[1:] {
		if PointDansAnneau(lat, lon, trou) {
			return false
		}
	}
	return true
}

// PointDansGeometrie accepte Polygon et MultiPolygon.
func PointDansGeometrie(lat, lon float64, geom *Geometry) bool {
	switch geom.Type {
	case "Polygon":
		var poly [][][]float64
		if err := json.Unmarshal(geom.Coordinates, &poly); err != nil {
			return false
		}
		return PointDansPolygone(lat, lon, poly)
	case "MultiPolygon":
		var multi [][][][]float64
		if err := json.Unmarshal(geom.Coordinates, &multi); err != nil {
			return false
		}
		for _, poly := range multi {
			if PointDansPolygone(lat, lon, poly) {
				return true
			}
		}
	}
	return false
}

// Geometry est une géométrie GeoJSON aux coordonnées brutes.
type Geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}

const departementsURL = "https://raw.githubusercontent.com/gregoiredavid/france-geojson/master/departements-version-simplifiee.geojson"

type deptZone struct {
	geoms map[string]*Geometry
	codes []string
}

func (z *deptZone) Contient(lat, lon float64) bool {
	for _, code := range z.codes {
		if PointDansGeometrie(lat, lon, z.geoms[code]) {
			return true
		}
	}
	return false
}
func (z *deptZone) Description() string { return "départements " + join(z.codes) }

func join(codes []string) string {
	s := ""
	for i, c := range codes {
		if i > 0 {
			s += ", "
		}
		s += c
	}
	return s
}

// NewDepartements crée une zone à partir de codes département INSEE.
func NewDepartements(codes []string) (Zone, error) {
	req, err := http.NewRequest(http.MethodGet, departementsURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "detecteur-orages-go/0.1")
	client := &http.Client{Timeout: 120 * time.Second}
	rep, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d sur les contours des départements", rep.StatusCode)
	}
	var geo struct {
		Features []struct {
			Properties struct {
				Code string `json:"code"`
			} `json:"properties"`
			Geometry Geometry `json:"geometry"`
		} `json:"features"`
	}
	if err := json.NewDecoder(rep.Body).Decode(&geo); err != nil {
		return nil, err
	}
	geoms := make(map[string]*Geometry, len(geo.Features))
	for _, f := range geo.Features {
		g := f.Geometry
		geoms[f.Properties.Code] = &g
	}
	for _, c := range codes {
		if _, ok := geoms[c]; !ok {
			return nil, fmt.Errorf("département inconnu : %s", c)
		}
	}
	return &deptZone{geoms: geoms, codes: codes}, nil
}

// ParseZone interprète `bbox:lat_min,lon_min,lat_max,lon_max`,
// `point:lat,lon` (+ rayon km) ou `dept:30,34`.
func ParseZone(spec string, rayonKm float64) (Zone, error) {
	type_, corps, ok := split2(spec, ":")
	if !ok {
		return nil, fmt.Errorf("zone illisible %q (formats : bbox:…, point:…, dept:…)", spec)
	}
	switch type_ {
	case "bbox":
		v, err := parseFloats(corps, 4)
		if err != nil {
			return nil, fmt.Errorf("bbox attendu : lat_min,lon_min,lat_max,lon_max")
		}
		return NewBBox(v[0], v[1], v[2], v[3]), nil
	case "point":
		v, err := parseFloats(corps, 2)
		if err != nil {
			return nil, fmt.Errorf("point attendu : lat,lon")
		}
		return NewPoint(v[0], v[1], rayonKm), nil
	case "dept", "departement", "departements":
		var codes []string
		for _, c := range splitComma(corps) {
			if c != "" {
				codes = append(codes, upper(c))
			}
		}
		if len(codes) == 0 {
			return nil, fmt.Errorf("dept attendu : codes séparés par des virgules (ex. dept:30,34)")
		}
		return NewDepartements(codes)
	}
	return nil, fmt.Errorf("type de zone inconnu : %s (bbox, point, dept)", type_)
}

func split2(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return trim(s[:i]), trim(s[i+len(sep):]), true
		}
	}
	return "", "", false
}

func trim(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}

func splitComma(s string) []string {
	var out []string
	cur := ""
	for _, c := range s {
		if c == ',' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(c)
		}
	}
	out = append(out, cur)
	return out
}

func upper(s string) string {
	out := []rune(s)
	for i, c := range out {
		if c >= 'a' && c <= 'z' {
			out[i] = c - 32
		}
	}
	return string(out)
}

func parseFloats(s string, n int) ([]float64, error) {
	var out []float64
	for _, part := range splitComma(s) {
		v, err := strconv.ParseFloat(trim(part), 64)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if len(out) != n {
		return nil, fmt.Errorf("%d valeurs attendues, %d trouvées", n, len(out))
	}
	return out, nil
}
