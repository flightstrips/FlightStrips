package frontend

import (
	internalModels "FlightStrips/internal/models"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOtherControllerLayouts_ExcludesOwnPositionAndDeduplicates(t *testing.T) {
	layouts := map[string]string{
		"121.630": "AD",
		"121.905": "SEQPLN",
		"119.905": "SEQPLN",
		"118.105": "",
	}

	assert.Equal(t, []string{"SEQPLN"}, otherControllerLayouts(layouts, "121.630"))
	assert.Equal(t, []string{"AD", "SEQPLN"}, otherControllerLayouts(layouts, "118.105"))
	assert.Equal(t, []string{}, otherControllerLayouts(map[string]string{}, "121.630"))
}

func TestSnapshotBuilder_OnlineLayouts_SkipsObserversAndUnsetLayouts(t *testing.T) {
	seqPln := "SEQPLN"
	apron := "AD"
	observerLayout := "CLX"

	builder := NewSnapshotBuilder(SnapshotBuilderDependencies{})
	got := builder.onlineLayouts("121.630", []*internalModels.Controller{
		{Callsign: "EKCH_AA_GND", Position: "121.630", Layout: &apron},
		{Callsign: "EKCH_SP_GND", Position: "121.905", Layout: &seqPln},
		{Callsign: "EKCH_OBS", Position: "199.998", Layout: &observerLayout, Observer: true},
		{Callsign: "EKCH_A_TWR", Position: "118.105"},
		nil,
	})

	assert.Equal(t, []string{"SEQPLN"}, got)
}
