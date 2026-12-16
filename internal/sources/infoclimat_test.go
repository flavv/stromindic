package sources

import (
	"reflect"
	"strings"
	"testing"
)

// Format v2 : horodatages (heure de Paris) au premier niveau, une seule station.
const fixtureUneStation = `{
  "2025-08-28 00:00:00": {
    "temperature": {"2m": {"sol": 293.15}},
    "vent_moyen": {"10m": 4.2},
    "vent_rafales": {"10m": 22.5},
    "pluie": {"3h": 16.0},
    "stn_name": "MA STATION"
  },
  "2025-08-27 20:00:00": {
    "temperature": {"2m": {"sol": 290.0}},
    "vent_moyen": {"10m": 3.0},
    "pluie": {"1h": 0.2}
  }
}`

// Format multi-stations : identifiants de station au premier niveau.
const fixtureMultiStations = `{
  "000NX": {
    "2025-08-28 00:00:00": {"vent_rafales": {"10m": 24.0}, "pluie": {"cumul": 18.0}},
    "2025-08-28 01:00:00": {"vent_rafales": {"10m": 25.0}}
  },
  "000Z2": {
    "2025-08-28 00:00:00": {"vent_moyen": {"10m": 5.0}}
  }
}`

func lignes(rows []Row, champ string) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r[champ])
	}
	return out
}

func TestParseInfoclimatUneStation(t *testing.T) {
	var raw map[string]any
	if err := jsonUnmarshal([]byte(fixtureUneStation), &raw); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseInfoclimat(raw, "2025-08-27T00:00:00Z", "2025-08-29T23:59:59Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("2 observations attendues, got %d : %+v", len(rows), rows)
	}
	// 2025-08-28 00:00:00 heure de Paris = 2025-08-27T22:00:00Z (CEST, été)
	premiere := rows[0]
	if premiere["validity_time"] != "2025-08-27T18:00:00Z" {
		t.Fatalf("première observation attendue à 18:00Z (20:00 heure de Paris), got %s", premiere["validity_time"])
	}
	derniere := rows[1]
	if derniere["validity_time"] != "2025-08-27T22:00:00Z" {
		t.Fatalf("conversion Paris→UTC inattendue : %s", derniere["validity_time"])
	}
	if derniere["rafper"] != "22.5" || derniere["rr3"] != "16" || derniere["t"] != "293.15" {
		t.Fatalf("champs attendus rafper=22.5 rr3=16 t=293.15, got %+v", derniere)
	}
	if derniere["source"] != "infoclimat" || derniere["name"] != "MA STATION" {
		t.Fatalf("métadonnées inattendues : %+v", derniere)
	}
}

func TestParseInfoclimatMultiStations(t *testing.T) {
	var raw map[string]any
	if err := jsonUnmarshal([]byte(fixtureMultiStations), &raw); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseInfoclimat(raw, "2025-08-27T00:00:00Z", "2025-08-29T23:59:59Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("3 observations attendues, got %d : %+v", len(rows), rows)
	}
	stations := lignes(rows, "geo_id_wmo")
	if !reflect.DeepEqual(stations, []string{"ic_000NX", "ic_000Z2", "ic_000NX"}) {
		t.Fatalf("stations inattendues : %v", stations)
	}
	if rows[0]["rr3"] != "18" {
		t.Fatalf("pluie cumul→rr3 attendu, got %s", rows[0]["rr3"])
	}
}

func TestParseInfoclimatFiltrePeriode(t *testing.T) {
	var raw map[string]any
	if err := jsonUnmarshal([]byte(fixtureUneStation), &raw); err != nil {
		t.Fatal(err)
	}
	rows, err := ParseInfoclimat(raw, "2025-08-28T00:00:00Z", "2025-08-29T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	// seule l'obs du 27/08 22:00Z est hors période ; celle du 27 18:00Z aussi
	if len(rows) != 0 {
		t.Fatalf("0 observation attendue hors période, got %d", len(rows))
	}
}

func TestNormaliserPeriodeUTC(t *testing.T) {
	d, f := normaliserPeriodeUTC("2025-08-28", "2025-08-28")
	if d != "2025-08-28T00:00:00Z" || f != "2025-08-28T23:59:59Z" {
		t.Fatalf("bornes inattendues : %s → %s", d, f)
	}
	d, f = normaliserPeriodeUTC("2025-08-28T06:00:00Z", "2025-08-29T12:00:00Z")
	if d != "2025-08-28T06:00:00Z" || f != "2025-08-29T12:00:00Z" {
		t.Fatalf("bornes déjà complètes modifiées : %s → %s", d, f)
	}
}

func TestParseInfoclimatBornesUTC(t *testing.T) {
	var raw map[string]any
	if err := jsonUnmarshal([]byte(fixtureUneStation), &raw); err != nil {
		t.Fatal(err)
	}
	// fenêtre UTC couvrant la journée de Paris du 28 (22:00Z la veille → 21:59Z)
	// : l'obs de minuit heure de Paris (27T22:00Z) doit être incluse
	rows, err := ParseInfoclimat(raw, "2025-08-27T22:00:00Z", "2025-08-28T21:59:59Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["validity_time"] != "2025-08-27T22:00:00Z" {
		t.Fatalf("1 obs attendue (27T22:00Z), got %+v", rows)
	}
	// fenêtre UTC stricte du 28 : aucune des deux obs du fixture (18:00Z, 22:00Z)
	rows, err = ParseInfoclimat(raw, "2025-08-28T00:00:00Z", "2025-08-28T23:59:59Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("0 obs attendue dans la fenêtre UTC stricte du 28, got %+v", rows)
	}
}

func TestFetchInfoclimatSansToken(t *testing.T) {
	if _, err := FetchInfoclimat([]ICStation{{ID: "000NX"}}, "2025-08-28", "2025-08-28", ""); err == nil {
		t.Fatal("une erreur est attendue sans token")
	}
	if _, err := FetchInfoclimat(nil, "2025-08-28", "2025-08-28", "x"); err == nil {
		t.Fatal("une erreur est attendue sans station")
	}
}

const fixtureAnnuaire = `[
  {"id":"00002","libelle":"Le Vigan","departement":"30","latitude":43.98956,"longitude":3.60158,"altitude":245,"last_report":"2026-01-25 13:50:00","genre":"static"},
  {"id":"VENTOUX","libelle":"Mont-Ventoux (sommet)","departement":"84","latitude":44.174607,"longitude":5.278959,"altitude":1910,"last_report":"0000-00-00 00:00:00","genre":"synop"},
  {"id":"00003","libelle":"Besse sur Issole","departement":"83","latitude":43.34,"longitude":6.17,"altitude":275,"last_report":"2026-01-24 10:00:00","genre":"static"}
]`

func TestParseInfoclimatStations(t *testing.T) {
	liste, err := ParseInfoclimatStations(strings.NewReader(fixtureAnnuaire))
	if err != nil {
		t.Fatal(err)
	}
	if len(liste) != 3 {
		t.Fatalf("3 stations attendues, got %d", len(liste))
	}
	if liste[0].ID != "00002" || liste[0].Departement != "30" || liste[0].Lat != 43.98956 {
		t.Fatalf("champs inattendus : %+v", liste[0])
	}
}

func TestSelectionnerStationsParZone(t *testing.T) {
	liste, err := ParseInfoclimatStations(strings.NewReader(fixtureAnnuaire))
	if err != nil {
		t.Fatal(err)
	}
	zone := NewZoneTest()
	selection := SelectionnerStations(liste, zone.Contient)
	// VENTOUX est inactive (last_report 0000-00-00) et doit être écartée ;
	// Le Vigan (43.99, 3.60) est dans la bbox test, Besse (43.34, 6.17) dehors.
	if len(selection) != 1 || selection[0].ID != "00002" {
		t.Fatalf("station 00002 seule attendue, got %+v", selection)
	}
}
