package sources

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestDedupliqueGardeLaPlusRecente(t *testing.T) {
	rows := []Row{
		{"geo_id_wmo": "07002", "validity_time": "2026-01-01T00:00:00Z", "insert_time": "2026-01-01T00:02:31Z", "ww": "0"},
		{"geo_id_wmo": "07002", "validity_time": "2026-01-01T00:00:00Z", "insert_time": "2026-01-01T00:06:42Z", "ww": "95"},
		{"geo_id_wmo": "07003", "validity_time": "2026-01-01T00:00:00Z", "insert_time": "2026-01-01T00:06:42Z", "ww": "0"},
	}
	out := deduplique(rows)
	if len(out) != 2 {
		t.Fatalf("2 lignes attendues après dédup, got %d", len(out))
	}
	for _, r := range out {
		if r["geo_id_wmo"] == "07002" && r["ww"] != "95" {
			t.Fatalf("la correction la plus récente devrait gagner, got ww=%s", r["ww"])
		}
	}
}

func TestDedupliqueOrdreFichierSiInsertVide(t *testing.T) {
	rows := []Row{
		{"geo_id_wmo": "A", "validity_time": "T1", "insert_time": "", "ww": "0"},
		{"geo_id_wmo": "A", "validity_time": "T1", "insert_time": "", "ww": "95"},
	}
	out := deduplique(rows)
	if len(out) != 1 || out[0]["ww"] != "95" {
		t.Fatalf("la dernière occurrence devrait gagner : %+v", out)
	}
}

func TestParseSynopFiltreEtChamps(t *testing.T) {
	csv := "lat;lon;geo_id_wmo;name;validity_time;ww;rr1;rr3\n" +
		"43.0;1.0;07002;ST GIRONS;2025-08-28T00:00:00Z;95;0.2;3.0\n" +
		"48.8;2.3;07149;PARIS;2025-06-01T12:00:00Z;0;0.0;0.0\n"
	brut := gzipBytes(csv)
	rows, err := parseSynop(brut, func(vt string) bool { return vt >= "2025-08-28T00:00:00Z" && vt <= "2025-08-28T23:59:59Z" })
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("1 ligne attendue après filtre, got %d", len(rows))
	}
	if rows[0]["name"] != "ST GIRONS" || rows[0]["ww"] != "95" || rows[0]["rr3"] != "3.0" {
		t.Fatalf("champs inattendus : %+v", rows[0])
	}
}

func TestAnneedeVT(t *testing.T) {
	if anneeDeVT("2025-08-28T00:00:00Z") != 2025 {
		t.Fatal("2025 attendu")
	}
	if anneeDeVT("") != 0 || anneeDeVT("XXXX") != 0 {
		t.Fatal("0 attendu pour une valeur illisible")
	}
}

func gzipBytes(contenu string) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write([]byte(contenu))
	w.Close()
	return buf.Bytes()
}
