package cdm

import "testing"

func TestDeiceMinutesUseConfiguredZero(t *testing.T) {
	onStand := &CdmAirportConfig{}
	for _, wtc := range []string{"L", "M", "H", "J"} {
		if got := deiceTypeToMinutes(onStand, wtc); got != 0 {
			t.Fatalf("configured 0 for %s gave %d minutes", wtc, got)
		}
	}
	configured := &CdmAirportConfig{DeiceConfig: CdmDeiceConfig{Light: 5, Medium: 5, Heavy: 5, Super: 5}}
	if got := deiceTypeToMinutes(configured, "M"); got != 5 {
		t.Fatalf("configured medium gave %d, want 5", got)
	}
	if got := deiceTypeToMinutes(nil, "M"); got != 10 {
		t.Fatalf("no configuration gave %d, want the built-in 10", got)
	}
	if got := deiceTypeToMinutes(configured, ""); got != 0 {
		t.Fatalf("no de-icing gave %d, want 0", got)
	}
}
