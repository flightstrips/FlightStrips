package airportworkflow

// runwayOccupancyPolicy is implemented by workflows with a bay for the strips on
// a runway. Without it, nothing is reported for the airport.
type runwayOccupancyPolicy interface {
	occupiesRunway(Snapshot) bool
}

// ReportsRunwayOccupancy reports whether the airport tracks strips on runways.
func (b *Bound) ReportsRunwayOccupancy() bool {
	if b == nil {
		return false
	}
	_, ok := b.handler.(runwayOccupancyPolicy)
	return ok
}

// OccupiesRunway reports whether the strip's aircraft is on a runway.
func (b *Bound) OccupiesRunway(s Snapshot) bool {
	if b == nil || !s.Exists {
		return false
	}
	policy, ok := b.handler.(runwayOccupancyPolicy)
	return ok && policy.occupiesRunway(s)
}
