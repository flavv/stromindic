package detector

import (
	"detecteur-orages-go/internal/zone"
)

// NewBBoxTest crée la zone de test partagée (Sud-Est de la France).
func NewBBoxTest() zone.Zone {
	return zone.NewBBox(43.0, 3.0, 45.0, 5.0)
}
