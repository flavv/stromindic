package zone

import (
	"math"
	"testing"
)

func TestBBox(t *testing.T) {
	z := NewBBox(43.0, 3.0, 44.0, 4.0)
	if !z.Contient(43.5, 3.5) {
		t.Fatal("43.5,3.5 devrait être dans la bbox")
	}
	if z.Contient(44.5, 3.5) {
		t.Fatal("44.5,3.5 ne devrait pas être dans la bbox")
	}
}

func TestPointRayon(t *testing.T) {
	z := NewPoint(43.0, 4.0, 120)
	if !z.Contient(43.9, 4.0) {
		t.Fatal("43.9,4.0 devrait être dans le rayon de 120 km")
	}
	if z.Contient(44.2, 4.0) {
		t.Fatal("44.2,4.0 ne devrait pas être dans le rayon de 120 km")
	}
}

func TestDistanceKm(t *testing.T) {
	d := DistanceKm(43.65, 7.21, 43.01, 1.11)
	if d < 480 || d > 520 {
		t.Fatalf("distance Nice–St-Girons attendue ~490-510 km, got %.1f", d)
	}
	if math.Abs(DistanceKm(48.0, 2.0, 48.0, 2.0)) > 1e-9 {
		t.Fatal("distance nulle attendue")
	}
}

func TestPointDansAnneauCarre(t *testing.T) {
	carre := [][]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}
	if !PointDansAnneau(5, 5, carre) {
		t.Fatal("(5,5) devrait être dans le carré")
	}
	if PointDansAnneau(15, 5, carre) {
		t.Fatal("(15,5) ne devrait pas être dans le carré")
	}
}

func TestPointDansPolygoneAvecTrou(t *testing.T) {
	carre := [][][]float64{
		{{0, 0}, {10, 0}, {10, 10}, {0, 10}},
		{{4, 4}, {6, 4}, {6, 6}, {4, 6}},
	}
	if !PointDansPolygone(2, 2, carre) {
		t.Fatal("(2,2) devrait être dans le polygone")
	}
	if PointDansPolygone(5, 5, carre) {
		t.Fatal("(5,5) est dans le trou")
	}
}

func TestParseZoneFormats(t *testing.T) {
	z, err := ParseZone("bbox:43.0,3.0,44.0,4.0", 50)
	if err != nil {
		t.Fatal(err)
	}
	if !z.Contient(43.5, 3.5) {
		t.Fatal("bbox mal interprétée")
	}
	z2, err := ParseZone("point:43.95,4.8", 30)
	if err != nil {
		t.Fatal(err)
	}
	if !z2.Contient(43.95, 4.8) || z2.Contient(44.5, 5.5) {
		t.Fatal("point+rayon mal interprété")
	}
	if _, err := ParseZone("dept:999", 50); err == nil {
		t.Fatal("un département inconnu devrait lever une erreur")
	}
	if _, err := ParseZone("nimporte:quoi", 50); err == nil {
		t.Fatal("un type inconnu devrait lever une erreur")
	}
}
