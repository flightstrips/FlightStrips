package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- matchesControllers ----

func TestMatchesControllers_NoMutation(t *testing.T) {
	// matchesControllers must not mutate the required slice between calls.
	online := []*Position{
		{Name: "EKCH_SP_GND", Frequency: "B_FREQ", Section: "GND"},
	}
	variant := []string{"EKCH_AA_GND", "EKCH_SP_GND"}

	// First call — should match (both B is online)
	matchesControllers(online, variant, false)

	// Second call on same slice — must still see both entries (no corruption from first call).
	assert.Equal(t, []string{"EKCH_AA_GND", "EKCH_SP_GND"}, variant, "required slice must not be mutated")
}

func TestMatchesControllers_OfflineAll(t *testing.T) {
	// offline=true: all required positions must be absent from controllers.
	controllers := []*Position{
		{Name: "EKCH_AA_GND", Frequency: "A_FREQ", Section: "GND"},
	}
	// A is online — so "A is offline" condition fails.
	assert.False(t, matchesControllers(controllers, []string{"EKCH_AA_GND"}, true))
	// B is not in controllers, so "B is offline" is satisfied.
	assert.True(t, matchesControllers(controllers, []string{"EKCH_SP_GND"}, true))
}

func TestMatchesControllers_EmptyRequired(t *testing.T) {
	controllers := []*Position{{Name: "X", Frequency: "F", Section: "TWR"}}
	assert.True(t, matchesControllers(controllers, []string{}, false))
	assert.True(t, matchesControllers(controllers, []string{}, true))
}

func TestGetLayoutsByFrequency_UsesConfiguredFrequencyRole(t *testing.T) {
	t.Cleanup(SetPositionsForTest([]Position{
		{Name: "EKCH_A_TWR", Frequency: "118.105", Section: "TWR"},
		{Name: "EKCH_SP_GND", Frequency: "121.905", Section: "GND"},
	}))
	t.Cleanup(SetLayoutsForTest(map[string][]LayoutVariant{
		"EKCH_A_TWR": {{Layout: "TWTE"}},
		"EKCH_SP_GND": {{Layout: "SEQPLN"}},
	}))

	layouts := GetLayoutsByFrequency([]*Position{
		{Name: "EKCH_A_TWR", Frequency: "121.905", Section: "TWR"},
	}, []string{"22R"})

	require.NotNil(t, layouts["121.905"])
	assert.Equal(t, "SEQPLN", *layouts["121.905"])
}

// ---- GetLayouts — EKCH apron single-controller AAAD ----

func makePos(name, freq, section string) *Position {
	return &Position{Name: name, Frequency: freq, Section: section}
}

// ekchApronLayouts mirrors the relevant subset of the EKCH layouts config used in apron tests.
func ekchApronLayouts() map[string][]LayoutVariant {
	return map[string][]LayoutVariant{
		"EKCH_CL_DEL": {
			{Online: []string{}, Offline: []string{}, Layout: "SEQPLN"},
			{Online: []string{"EKCH_AA_GND", "EKCH_SP_GND", "EKCH_AD_GND"}, Offline: []string{}, Layout: "CLX"},
		},
		"EKCH_AA_GND": {
			{Online: []string{"EKCH_SP_GND", "EKCH_AD_GND"}, Offline: []string{}, Layout: "AA"},
			{Online: []string{"EKCH_SP_GND"}, Offline: []string{"EKCH_AD_GND"}, Layout: "AA"},
			{Online: []string{}, Offline: []string{"EKCH_SP_GND", "EKCH_AD_GND"}, Layout: "AAAD"},
		},
		"EKCH_SP_GND": {
			{Online: []string{"EKCH_AD_GND"}, Offline: []string{}, Layout: "SEQPLN"},
			{Online: []string{"EKCH_AA_GND"}, Offline: []string{"EKCH_AD_GND"}, Layout: "AD"},
			{Online: []string{}, Offline: []string{"EKCH_AA_GND", "EKCH_AD_GND"}, Layout: "AAAD"},
		},
		"EKCH_AD_GND": {
			{Online: []string{"EKCH_AA_GND", "EKCH_SP_GND"}, Offline: []string{}, Layout: "AD"},
			{Online: []string{"EKCH_SP_GND"}, Offline: []string{"EKCH_AA_GND"}, Layout: "AD"},
			{Online: []string{"EKCH_AA_GND"}, Offline: []string{"EKCH_SP_GND"}, Layout: "AD"},
			{Online: []string{}, Offline: []string{"EKCH_AA_GND", "EKCH_SP_GND"}, Layout: "AAAD"},
		},
	}
}

// setupApronLayouts sets the global layouts var to the EKCH apron test data and restores it on cleanup.
func setupApronLayouts(t *testing.T) {
	t.Helper()
	original := layouts
	layouts = ekchApronLayouts()
	t.Cleanup(func() { layouts = original })
}

func TestGetLayouts_SingleApronA_GetsAAD(t *testing.T) {
	setupApronLayouts(t)
	// Only EKCH_AA_GND online — should get AAAD.
	controllers := []*Position{
		makePos("EKCH_AA_GND", "121.630", "GND"),
	}
	active := []string{"04R", "04L"}
	result := GetLayouts(controllers, active)
	require.NotNil(t, result["121.630"], "EKCH_AA_GND should have a layout")
	assert.Equal(t, "AAAD", *result["121.630"])
}

func TestGetLayouts_SingleApronB_GetsAAD(t *testing.T) {
	setupApronLayouts(t)
	// Only EKCH_SP_GND online — should get AAAD.
	controllers := []*Position{
		makePos("EKCH_SP_GND", "121.905", "GND"),
	}
	active := []string{"04R", "04L"}
	result := GetLayouts(controllers, active)
	require.NotNil(t, result["121.905"], "EKCH_SP_GND should have a layout")
	assert.Equal(t, "AAAD", *result["121.905"])
}

func TestGetLayouts_SingleApronC_GetsAAD(t *testing.T) {
	setupApronLayouts(t)
	// Only EKCH_AD_GND online — should get AAAD.
	controllers := []*Position{
		makePos("EKCH_AD_GND", "121.730", "GND"),
	}
	active := []string{"04R", "04L"}
	result := GetLayouts(controllers, active)
	require.NotNil(t, result["121.730"], "EKCH_AD_GND should have a layout")
	assert.Equal(t, "AAAD", *result["121.730"])
}

func TestGetLayouts_ApronAandB_SplitViews(t *testing.T) {
	setupApronLayouts(t)
	// EKCH_AA_GND + EKCH_SP_GND online → AA and AD split.
	controllers := []*Position{
		makePos("EKCH_AA_GND", "121.630", "GND"),
		makePos("EKCH_SP_GND", "121.905", "GND"),
	}
	active := []string{"04R", "04L"}
	result := GetLayouts(controllers, active)
	require.NotNil(t, result["121.630"], "EKCH_AA_GND should have a layout")
	assert.Equal(t, "AA", *result["121.630"])
	require.NotNil(t, result["121.905"], "EKCH_SP_GND should have a layout")
	assert.Equal(t, "AD", *result["121.905"])
}

func TestGetLayouts_AllThreeAprons_SplitViews(t *testing.T) {
	setupApronLayouts(t)
	// All three apron controllers online.
	controllers := []*Position{
		makePos("EKCH_AA_GND", "121.630", "GND"),
		makePos("EKCH_SP_GND", "121.905", "GND"),
		makePos("EKCH_AD_GND", "121.730", "GND"),
	}
	active := []string{"04R", "04L"}
	result := GetLayouts(controllers, active)
	require.NotNil(t, result["121.630"])
	assert.Equal(t, "AA", *result["121.630"])
	require.NotNil(t, result["121.905"])
	assert.Equal(t, "SEQPLN", *result["121.905"])
	require.NotNil(t, result["121.730"])
	assert.Equal(t, "AD", *result["121.730"])
}

func TestGetLayouts_SequencePlanningCoverage(t *testing.T) {
	setupApronLayouts(t)
	for _, test := range []struct {
		name      string
		positions []*Position
		expected  map[string]string
	}{
		{
			name: "B ground gets sequence planning with C ground while A ground is offline",
			positions: []*Position{
				makePos("EKCH_SP_GND", "121.905", "GND"),
				makePos("EKCH_AD_GND", "121.730", "GND"),
			},
			expected: map[string]string{"121.905": "SEQPLN", "121.730": "AD"},
		},
		{
			name: "delivery before all apron positions are primed",
			positions: []*Position{
				makePos("EKCH_CL_DEL", "119.905", "DEL"),
				makePos("EKCH_SP_GND", "121.905", "GND"),
			},
			expected: map[string]string{"119.905": "SEQPLN"},
		},
		{
			name: "delivery after all apron positions are primed",
			positions: []*Position{
				makePos("EKCH_CL_DEL", "119.905", "DEL"),
				makePos("EKCH_AA_GND", "121.630", "GND"),
				makePos("EKCH_SP_GND", "121.905", "GND"),
				makePos("EKCH_AD_GND", "121.730", "GND"),
			},
			expected: map[string]string{"119.905": "CLX"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := GetLayouts(test.positions, []string{"22L", "22R"})
			for frequency, expected := range test.expected {
				require.NotNil(t, result[frequency])
				assert.Equal(t, expected, *result[frequency])
			}
		})
	}
}

func TestGetLayouts_NoMutationAcrossCalls(t *testing.T) {
	setupApronLayouts(t)
	// Calling GetLayouts multiple times must produce consistent results.
	controllers := []*Position{
		makePos("EKCH_AA_GND", "121.630", "GND"),
	}
	active := []string{"04R", "04L"}

	result1 := GetLayouts(controllers, active)
	result2 := GetLayouts(controllers, active)

	require.NotNil(t, result1["121.630"])
	require.NotNil(t, result2["121.630"])
	assert.Equal(t, *result1["121.630"], *result2["121.630"], "layout must be the same across repeated calls")
}

func ekchTowerLayouts() map[string][]LayoutVariant {
	return map[string][]LayoutVariant{
		"EKCH_GW_TWR": {
			{Online: []string{"EKCH_A_TWR", "EKCH_D_TWR", "_GND"}, Offline: []string{}, Layout: "GEGW"},
			{Online: []string{"EKCH_A_TWR", "_GND"}, Offline: []string{"EKCH_D_TWR"}, Layout: "GEGW"},
			{Online: []string{"EKCH_D_TWR", "_GND"}, Offline: []string{"EKCH_A_TWR"}, Layout: "GEGW"},
			{Online: []string{"_GND"}, Offline: []string{"EKCH_A_TWR", "EKCH_D_TWR"}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"_GND"}, Layout: "TWTE"},
			{Online: []string{"EKCH_A_TWR", "EKCH_D_TWR"}, Offline: []string{}, Layout: "GEGW"},
			{Online: []string{"EKCH_A_TWR"}, Offline: []string{"EKCH_D_TWR"}, Layout: "GEGW"},
			{Online: []string{"EKCH_D_TWR"}, Offline: []string{"EKCH_A_TWR"}, Layout: "GEGW"},
			{Online: []string{}, Offline: []string{"EKCH_A_TWR", "EKCH_D_TWR", "_GND"}, Layout: "TWRGND"},
		},
		"EKCH_A_TWR": {
			{Active: []string{"22L", "22R"}, Online: []string{"EKCH_D_TWR"}, Offline: []string{}, Layout: "TWTE"},
			{Active: []string{"04L", "04R"}, Online: []string{"EKCH_D_TWR"}, Offline: []string{}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"EKCH_D_TWR"}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"EKCH_D_TWR", "_GND"}, Layout: "TWRGND"},
		},
		"EKCH_D_TWR": {
			{Active: []string{"22L", "22R"}, Online: []string{"EKCH_A_TWR"}, Offline: []string{}, Layout: "TWTE"},
			{Active: []string{"04L", "04R"}, Online: []string{"EKCH_A_TWR"}, Offline: []string{}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"EKCH_A_TWR"}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"EKCH_A_TWR", "_GND"}, Layout: "TWRGND"},
		},
	}
}

func setupTowerLayouts(t *testing.T) {
	t.Helper()
	original := layouts
	layouts = ekchTowerLayouts()
	t.Cleanup(func() { layouts = original })
}

func TestGetLayouts_SingleTowerA_GetsTwrGndWhenGroundOffline(t *testing.T) {
	setupTowerLayouts(t)

	controllers := []*Position{
		makePos("EKCH_A_TWR", "118.105", "TWR"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["118.105"])
	assert.Equal(t, "TWRGND", *result["118.105"])
}

func TestGetLayouts_SingleTowerA_WithGroundOnlineKeepsTwte(t *testing.T) {
	setupTowerLayouts(t)

	controllers := []*Position{
		makePos("EKCH_A_TWR", "118.105", "TWR"),
		makePos("EKCH_AA_GND", "121.630", "GND"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["118.105"])
	assert.Equal(t, "TWTE", *result["118.105"])
}

func TestGetLayouts_SingleTopdown_GetsTwrGndWhenGroundOffline(t *testing.T) {
	setupTowerLayouts(t)

	controllers := []*Position{
		makePos("EKCH_GW_TWR", "118.580", "TWR"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["118.580"])
	assert.Equal(t, "TWRGND", *result["118.580"])
}

func TestGetLayouts_SingleTopdown_WithGroundOnlineKeepsTwte(t *testing.T) {
	setupTowerLayouts(t)

	controllers := []*Position{
		makePos("EKCH_GW_TWR", "118.580", "TWR"),
		makePos("EKCH_AA_GND", "121.630", "GND"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["118.580"])
	assert.Equal(t, "TWTE", *result["118.580"])
}

func TestGetLayouts_AirborneOwner_GetsTwrGndWhenGroundOffline(t *testing.T) {
	originalLayouts := layouts
	t.Cleanup(func() {
		layouts = originalLayouts
	})
	t.Cleanup(SetAirborneOwnersForTest([]string{"EKCH_W_APP"}))
	t.Cleanup(SetAirborneFallbackLayoutForTest("TWTE"))

	layouts = map[string][]LayoutVariant{
		"EKCH_W_APP": {
			{Online: []string{"_GND"}, Offline: []string{}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"_GND"}, Layout: "TWRGND"},
		},
	}

	controllers := []*Position{
		makePos("EKCH_W_APP", "119.805", "APP"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["119.805"])
	assert.Equal(t, "TWRGND", *result["119.805"])
}

func TestGetLayouts_AirborneOwner_WithGroundOnlineKeepsTwte(t *testing.T) {
	originalLayouts := layouts
	t.Cleanup(func() {
		layouts = originalLayouts
	})
	t.Cleanup(SetAirborneOwnersForTest([]string{"EKCH_W_APP"}))
	t.Cleanup(SetAirborneFallbackLayoutForTest("TWTE"))

	layouts = map[string][]LayoutVariant{
		"EKCH_W_APP": {
			{Online: []string{"_GND"}, Offline: []string{}, Layout: "TWTE"},
			{Online: []string{}, Offline: []string{"_GND"}, Layout: "TWRGND"},
		},
	}

	controllers := []*Position{
		makePos("EKCH_W_APP", "119.805", "APP"),
		makePos("EKCH_AA_GND", "121.630", "GND"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["119.805"])
	assert.Equal(t, "TWTE", *result["119.805"])
}

func TestGetLayouts_AirborneOwnerGetsTwteFallback(t *testing.T) {
	originalLayouts := layouts
	t.Cleanup(func() {
		layouts = originalLayouts
	})
	t.Cleanup(SetAirborneOwnersForTest([]string{"EKCH_W_APP"}))
	t.Cleanup(SetAirborneFallbackLayoutForTest("TWTE"))

	layouts = map[string][]LayoutVariant{}

	controllers := []*Position{
		makePos("EKCH_W_APP", "119.805", "APP"),
	}

	result := GetLayouts(controllers, []string{"22L", "22R"})
	require.NotNil(t, result["119.805"], "airborne owner should receive fallback layout")
	assert.Equal(t, airborneFallbackLayout, *result["119.805"])
}

func TestGetLayouts_AirborneFallbackDoesNotOverrideSpecificLayout(t *testing.T) {
	originalLayouts := layouts
	t.Cleanup(func() {
		layouts = originalLayouts
	})
	t.Cleanup(SetAirborneOwnersForTest([]string{"EKCH_W_APP"}))
	t.Cleanup(SetAirborneFallbackLayoutForTest("TWTE"))

	layouts = map[string][]LayoutVariant{
		"EKCH_W_APP": {
			{Online: []string{}, Offline: []string{}, Layout: "CUSTOM"},
		},
	}

	controllers := []*Position{
		makePos("EKCH_W_APP", "119.805", "APP"),
	}

	result := GetLayouts(controllers, []string{"22L"})
	require.NotNil(t, result["119.805"])
	assert.Equal(t, "CUSTOM", *result["119.805"])
}

func TestGetLayouts_AirborneFallbackUsesConfiguredValue(t *testing.T) {
	originalLayouts := layouts
	t.Cleanup(func() {
		layouts = originalLayouts
	})
	t.Cleanup(SetAirborneOwnersForTest([]string{"EKCH_W_APP"}))
	t.Cleanup(SetAirborneFallbackLayoutForTest("TETW"))

	layouts = map[string][]LayoutVariant{}

	controllers := []*Position{
		makePos("EKCH_W_APP", "119.805", "APP"),
	}

	result := GetLayouts(controllers, []string{"22L"})
	require.NotNil(t, result["119.805"])
	assert.Equal(t, "TETW", *result["119.805"])
}
