package sources

import (
	"reflect"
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

func TestFetchInfoclimatSansToken(t *testing.T) {
	if _, err := FetchInfoclimat([]string{"000NX"}, "2025-08-28", "2025-08-28", ""); err == nil {
		t.Fatal("une erreur est attendue sans token")
	}
	if _, err := FetchInfoclimat(nil, "2025-08-28", "2025-08-28", "x"); err == nil {
		t.Fatal("une erreur est attendue sans station")
	}
}
