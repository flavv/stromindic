package sources

import "detecteur-orages-go/internal/zone"

// NewZoneTest : bbox Sud-Est partagée par les tests du paquet sources.
func NewZoneTest() zone.Zone {
	return zone.NewBBox(43.5, 3.0, 45.0, 5.5)
}
