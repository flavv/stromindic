package detector

import (
	"testing"
	"time"

	"detecteur-orages-go/internal/sources"
)

func obs(kv ...string) sources.Row {
	o := sources.Row{
		"geo_id_wmo":    "07015",
		"name":          "PARIS-MONSOURIS",
		"lat":           "48.82",
		"lon":           "2.34",
		"validity_time": "2026-07-01T15:00:00Z",
	}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i]] = kv[i+1]
	}
	return o
}

func TestSignalDirectWW(t *testing.T) {
	if got := SignalDirect(obs("ww", "97")); got == "" {
		t.Fatal("ww=97 devrait donner un signal direct")
	}
	if got := SignalDirect(obs("ww", "61")); got != "" {
		t.Fatalf("ww=61 ne devrait pas être orageux, got %q", got)
	}
}

func TestSignalDirectW1(t *testing.T) {
	got := SignalDirect(obs("w1", "9"))
	if got == "" || !contains(got, "w1=9") {
		t.Fatalf("w1=9 attendu, got %q", got)
	}
}

func TestSignalDirectPhenspe(t *testing.T) {
	if got := SignalDirect(obs("phenspe1", "95")); got == "" {
		t.Fatal("phenspe1=95 devrait donner un signal direct")
	}
}

func TestEvaluerOrageSurWW(t *testing.T) {
	r := Evaluer(obs("ww", "95", "rr3", "20.0", "rafper", "22.0"))
	if r.Niveau != NiveauOrage || r.Score != 100 {
		t.Fatalf("attendu ORAGE/100, got %s/%.1f", r.Niveau, r.Score)
	}
	if r.Rr3 != 20.0 || r.Rafper != 22.0 {
		t.Fatalf("maxima attendus 20/22, got %.1f/%.1f", r.Rr3, r.Rafper)
	}
}

func TestEvaluerProbable(t *testing.T) {
	r := Evaluer(obs("rr3", "18.0", "rafper", "21.0", "tend", "-300"))
	if r.Niveau != NiveauProbable || r.Score < 50 {
		t.Fatalf("attendu PROBABLE >= 50, got %s/%.1f", r.Niveau, r.Score)
	}
}

func TestEvaluerRAS(t *testing.T) {
	r := Evaluer(obs("rr1", "0.2", "ff", "3.0"))
	if r.Niveau != NiveauRAS || r.Score != 0 {
		t.Fatalf("attendu RAS/0, got %s/%.1f", r.Niveau, r.Score)
	}
}

func TestEvaluerValeursManquantes(t *testing.T) {
	r := Evaluer(sources.Row{"validity_time": "2026-07-01T15:00:00Z"})
	if r.Niveau != NiveauRAS {
		t.Fatalf("attendu RAS, got %s", r.Niveau)
	}
}

func TestBalayageAlerteEtTri(t *testing.T) {
	alertes := Balayage([]sources.Row{obs("ww", "97")})
	if len(alertes) != 1 || alertes[0].Niveau != NiveauOrage {
		t.Fatalf("1 alerte ORAGE attendue, got %+v", alertes)
	}
	if alertes[0].Station != "PARIS-MONSOURIS" {
		t.Fatalf("station inattendue : %s", alertes[0].Station)
	}
	if vides := Balayage([]sources.Row{obs("ww", "0")}); len(vides) != 0 {
		t.Fatalf("aucune alerte attendue, got %+v", vides)
	}
}

func TestBalayageDerniereParStation(t *testing.T) {
	alertes := Balayage([]sources.Row{
		obs("ww", "0", "validity_time", "2026-07-01T12:00:00Z"),
		obs("ww", "95", "validity_time", "2026-07-01T14:00:00Z"),
	})
	if len(alertes) != 1 || alertes[0].ValidityTime != "2026-07-01T14:00:00Z" {
		t.Fatalf("la dernière observation devrait gagner : %+v", alertes)
	}
}

func TestEvenementsZoneEtPeriode(t *testing.T) {
	z := NewBBoxTest()
	debut := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	fin := time.Date(2026, 7, 1, 23, 59, 59, 0, time.UTC)

	dans := Evenements([]sources.Row{obs("ww", "95", "lat", "43.5", "lon", "4.0")}, z, debut, fin, 50)
	if len(dans) != 1 || dans[0].Type != "confirme" {
		t.Fatalf("1 événement confirmé attendu, got %+v", dans)
	}

	hors := Evenements([]sources.Row{obs("ww", "95", "lat", "48.5", "lon", "2.0")}, z, debut, fin, 50)
	if len(hors) != 0 {
		t.Fatalf("aucun événement hors zone attendu, got %+v", hors)
	}

	apres := Evenements([]sources.Row{obs("ww", "95", "lat", "43.5", "lon", "4.0",
		"validity_time", "2026-07-02T16:00:00Z")}, z, debut, fin, 50)
	if len(apres) != 0 {
		t.Fatalf("aucun événement hors période attendu, got %+v", apres)
	}

	probable := Evenements([]sources.Row{obs("rr3", "18.0", "rafper", "21.0", "tend", "-300",
		"lat", "43.5", "lon", "4.0")}, z, debut, fin, 50)
	if len(probable) != 1 || probable[0].Type != "probable" {
		t.Fatalf("1 événement probable attendu, got %+v", probable)
	}
}

func TestResumeParJour(t *testing.T) {
	z := NewBBoxTest()
	debut := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	fin := time.Date(2026, 7, 1, 23, 59, 59, 0, time.UTC)
	evts := Evenements([]sources.Row{obs("ww", "95", "rr3", "16.0", "lat", "43.5", "lon", "4.0")},
		z, debut, fin, 50)
	resume := ResumeParJour(evts)
	if len(resume) != 1 {
		t.Fatalf("1 journée attendue, got %+v", resume)
	}
	r := resume[0]
	if r.Date != "2026-07-01" || r.Confirmes != 1 || r.MaxRr3 != 16.0 {
		t.Fatalf("resume inattendu : %+v", r)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && index(s, sub) >= 0)
}

func index(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
