package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"

	"github.com/stretchr/testify/require"
)

func TestPathDecodesLegacyAndExplicitSTARFamilyKeys(t *testing.T) {
	var legacy Path
	require.NoError(t, json.Unmarshal([]byte(`{"feeder":"TESPI"}`), &legacy))
	require.Equal(t, navdata.FeederID("TESPI"), legacy.Feeder)
	require.Empty(t, legacy.STARFamily)

	var explicit Path
	require.NoError(t, json.Unmarshal([]byte(`{"starFamily":"TESPI","feederFix":"TNO","holdingToFeederSeconds":195}`), &explicit))
	require.Equal(t, navdata.FeederID("TESPI"), explicit.Feeder, "legacy runtime alias is populated")
	require.Equal(t, navdata.STARFamilyID("TESPI"), explicit.STARFamily)
	require.Equal(t, navdata.FixID("TNO"), explicit.FeederFix)
	require.NotNil(t, explicit.HoldingToFeederSeconds)
	require.EqualValues(t, 195, *explicit.HoldingToFeederSeconds)
}

func TestConfigurationDecodesLegacyRunwayGroupSpacing(t *testing.T) {
	var config Configuration
	require.NoError(t, json.Unmarshal([]byte(`{"runwayGroups":[{"id":"SOUTH","sameStarSpacing":{"enabled":true,"activationRatePerHour":20,"minimumEmptySlots":1}}]}`), &config))
	require.Nil(t, config.STARFamilyPolicies)
	require.Equal(t, &SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}, config.RunwayGroups[0].SameSTARSpacing)
}

func TestHoldingSequencePolicyDefaultsAndValidates(t *testing.T) {
	var config Configuration
	require.NoError(t, json.Unmarshal([]byte(`{"starFamilyPolicies":[{"starFamily":"TESPI","sameStarSpacing":{}}]}`), &config))
	require.Equal(t, navdata.HoldingSequenceDisabled, config.STARFamilyPolicies[0].HoldingSequencePolicy.Effective())
	require.NoError(t, config.ValidateOperationalSettings())

	config.STARFamilyPolicies[0].HoldingSequencePolicy = navdata.HoldingSequenceDisabled
	require.NoError(t, config.ValidateOperationalSettings())
	config.STARFamilyPolicies[0].HoldingSequencePolicy = navdata.HoldingSequenceLowestAltitudeFirst
	require.NoError(t, config.ValidateOperationalSettings())
	config.STARFamilyPolicies[0].HoldingSequencePolicy = "highest_first"
	require.ErrorContains(t, config.ValidateOperationalSettings(), "starFamilyPolicies[0].holdingSequencePolicy: must be disabled or lowest_altitude_first")
}

func TestGoldenEKCHConfigurationValidatesAndBuildsCandidate(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	require.NoError(t, config.Validate(refs))
	wantHeadings := map[aman.RunwayGroupID]int{"ARRIVAL-04L": 216, "ARRIVAL-04R": 216, "ARRIVAL-12": 298, "ARRIVAL-22L": 36, "ARRIVAL-22R": 36, "ARRIVAL-30": 118}
	for _, path := range config.Paths {
		require.NotNil(t, path.PublishedHeadingMagneticDeg, path.Feeder)
		require.Equal(t, wantHeadings[path.RunwayGroup], *path.PublishedHeadingMagneticDeg, path.Feeder)
	}
	fragment, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, []navdata.TimelineMapping{
		{ID: 1, Left: starFamilyPtr("TESPI"), Right: starFamilyPtr("TUDLO")},
		{ID: 2, Left: starFamilyPtr("MONAK"), Right: starFamilyPtr("TIDVU")},
		{ID: 3, Left: starFamilyPtr("ERNOV")},
	}, fragment.TimelineMappings)
	require.Equal(t, []navdata.STARFamilyID{"ERNOV", "MONAK", "TESPI", "TIDVU", "TUDLO"}, starFamilyPolicyIDs(fragment.STARFamilyPolicies))
	for _, policy := range fragment.STARFamilyPolicies {
		require.Equal(t, navdata.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}, policy.SameSTARSpacing, policy.STARFamily)
		require.Equal(t, navdata.HoldingSequenceLowestAltitudeFirst, policy.HoldingSequencePolicy, policy.STARFamily)
	}
	require.Len(t, fragment.Paths, len(config.Feeders)*len(config.RunwayGroups))
	require.Len(t, fragment.Holdings, len(config.OverlayHoldings))
	wantDigests := map[string]string{
		"TESPI/ARRIVAL-04L": "5ad528aafce0a02890cc593fda28847478cab4bd58f628b3c97c26fb898f306a",
		"TESPI/ARRIVAL-04R": "ec1f6a7faac8fdc8bb32921b9489f796bd2f8e66bda76d60e9821f6dc13c722e",
		"TUDLO/ARRIVAL-04L": "5c0351d62a35ba318c5f9617db80a79dba935438ed8b46ac25706de3a1c6df38",
		"TUDLO/ARRIVAL-04R": "450c110bb59ccc2de05526c83d2eb414b786e53ff6c7dc0f95e22fafeccfb42a",
		"MONAK/ARRIVAL-04L": "1bdfc1b3b5bc6136c3a6891171d5052fa780d8f8e2f0857e4df539f81f3ab4f8",
		"MONAK/ARRIVAL-04R": "ff118c87a18b1248b8a507b5c2322e59ae91c2341e759f267d13110f5cbd12a6",
		"TIDVU/ARRIVAL-04L": "4854c7b7c0d87c5d5f7ae8147a7e7d731b2e534855c3d71e5fde0567e0530f21",
		"TIDVU/ARRIVAL-04R": "446392381a36cfa8d2e3181186433df0349e823b0610998f17ad7f216b1b8665",
		"ERNOV/ARRIVAL-04L": "78ad1d300fcf66b647e36a6dba28451a8454a82c85066ff0e2f9d231744378e3",
		"ERNOV/ARRIVAL-04R": "ec2179355e537e5f9dc7d09404932dcc46878b98a4b3f40aa77af6ba86fd306c",
		"TESPI/ARRIVAL-22L": "0c4a13c7973db600830363c1e0d24548fe90641752eb99e371696f52be1650e3",
		"TESPI/ARRIVAL-22R": "39794f412a53f93f5b4a2d101c0ef1db0c813b6add508d500568fb5e9a963826",
		"TUDLO/ARRIVAL-22L": "7b509f6d8aecf173ab0fcec3f88f61a28ac96765468f56637dde9527813b415c",
		"TUDLO/ARRIVAL-22R": "1937d0840c826a35885cc6e571cf7fee4a7e16339db7292e5ce595039483b4bf",
		"MONAK/ARRIVAL-22L": "02b10551f484fa8058f2c5884887d3dfd1222f2e269b1e940be9cb26786fac15",
		"MONAK/ARRIVAL-22R": "de5b3a6b5b0acd746be307b0d498ba211ede2acccf2f1e31b87223f993387bad",
		"TIDVU/ARRIVAL-22L": "65d019fbcd12c50bd78e6ceb9e1861136e0273ffc817ddac31cdd05102a0924d",
		"TIDVU/ARRIVAL-22R": "a9bc01fa2613363bd3e8d055a0b5f6959cf120b74dd7b2e96121384c53d6c3f1",
		"ERNOV/ARRIVAL-22L": "722e47eebe35ba8b5f44c2b92bbee1fdc632f5ebb8f0bf8a1b44a1cfbb7975a2",
		"ERNOV/ARRIVAL-22R": "90d7d0dd2f92cabd8850c8f7eef1b77088c452e6a218bc7645e0effa6f77477f",
		"TESPI/ARRIVAL-12":  "a284f72b1d2e01dd7c02b8bd39e2a34fadb614e2cb6962124b4e16ad44eedebb",
		"TUDLO/ARRIVAL-12":  "27384396a7ff513f3dfe8077655df1e0ae3d22e655a93db3dd7ed7596f279082",
		"MONAK/ARRIVAL-12":  "15826e7be504e1693befa1a6dbaba8f69c4e1016d4c592f1063216a362fb30d7",
		"TIDVU/ARRIVAL-12":  "2fb34c4b7a017292740c3f98a5846cce4318af439a5942cf4c26006ef76651b5",
		"ERNOV/ARRIVAL-12":  "4367eaa72d7f990dff53648f25070ee5c564edd14cf21a967a81fc1b1d2ac68c",
		"TESPI/ARRIVAL-30":  "a3e3944bb6e8aeebcea9ba4d1ecd124cc76344fdbd95b208b6537fbe538eba89",
		"TUDLO/ARRIVAL-30":  "795ea8d8e300acb6fc002c046679a38c233b78e029d2b4686fa2cd6957abbc26",
		"MONAK/ARRIVAL-30":  "f0b1541d1200f3a1bf4cd679bf8805c58af17540c6a6967da2a14cf6bf9d1dcd",
		"TIDVU/ARRIVAL-30":  "2ce155c432783d38819ec7118d4e5dd9e61dee03cc8ce6ea46040c15ec675d3a",
		"ERNOV/ARRIVAL-30":  "13cd96c648ce6fff84e015757808502953286d22a7d561e4084e320bf9c37279",
	}
	for _, path := range fragment.Paths {
		key := string(path.STARFamily) + "/" + string(path.RunwayGroup)
		require.Len(t, path.HoldingIDs, 1)
		require.Equal(t, wantDigests[key], path.Digest, key)
		require.GreaterOrEqual(t, len(path.Legs), 2)
		require.Contains(t, path.Legs[len(path.Legs)-2].ID, "FINAL-APPROACH-FIX")
		require.Contains(t, path.Legs[len(path.Legs)-1].ID, "-RUNWAY")
		require.Contains(t, string(*path.Legs[len(path.Legs)-1].ToFix), "RWY-")
		require.NotNil(t, path.Legs[len(path.Legs)-1].ToPosition)
		for _, group := range config.RunwayGroups {
			if group.ID == path.RunwayGroup {
				require.Equal(t, "RWY-"+string(group.Runways[0]), string(*path.Legs[len(path.Legs)-1].ToFix))
			}
		}
		require.NotNil(t, path.PublishedHeadingMagneticDeg, path.Feeder)
		require.Equal(t, wantHeadings[path.RunwayGroup], *path.PublishedHeadingMagneticDeg, path.Feeder)
	}
}

func TestLegacyFeederConfigurationMaterializesWithoutExplicitMetadata(t *testing.T) {
	config := goldenConfig(t)
	require.NotEmpty(t, config.Paths)
	for i := range config.Paths {
		config.Paths[i].Feeder = navdata.FeederID(config.Paths[i].STARFamily)
		config.Paths[i].STARFamily = ""
		config.Paths[i].FeederFix = ""
		config.Paths[i].FeederEntrySTAR = ""
		config.Paths[i].HoldingToFeederSeconds = nil
	}
	require.Equal(t, navdata.FeederID("TESPI"), config.Paths[0].Feeder)
	require.Empty(t, config.Paths[0].STARFamily)
	require.Empty(t, config.Paths[0].FeederFix)
	require.Nil(t, config.Paths[0].HoldingToFeederSeconds)

	fragment, err := config.Candidate(referencesFor(t, config), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, navdata.FeederID("TESPI"), fragment.Paths[0].Feeder)
	require.Empty(t, fragment.Paths[0].STARFamily)
	require.Empty(t, fragment.Paths[0].FeederFix)
	require.Nil(t, fragment.Paths[0].HoldingToFeederDuration)
}

func TestCandidateMaterializesExplicitTerminalPathMetadata(t *testing.T) {
	config := goldenConfig(t)
	seconds := int64(3*60 + 15)
	config.Paths[0].HoldingToFeederSeconds = &seconds

	fragment, err := config.Candidate(referencesFor(t, config), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	path := fragment.Paths[0]
	require.Equal(t, navdata.FeederID("TESPI"), path.Feeder, "legacy family remains populated")
	require.Equal(t, navdata.STARFamilyID("TESPI"), path.STARFamily)
	require.Equal(t, navdata.FixID("TNO"), path.FeederFix)
	require.NotNil(t, path.HoldingToFeederDuration)
	require.Equal(t, 3*time.Minute+15*time.Second, *path.HoldingToFeederDuration)
	require.NoError(t, path.Validate())
}

func TestGoldenEKCHConfigurationMatchesIndependentOfficialContent(t *testing.T) {
	config := goldenConfig(t)
	require.Equal(t, "EKCH-AIP-2613-V1", config.ConfigVersion)
	require.Equal(t, "2613", config.Dataset.Cycle)
	require.Equal(t, time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), config.ApplicabilityFrom)
	require.Equal(t, time.Date(2027, 1, 21, 0, 0, 0, 0, time.UTC), config.ApplicabilityUntil)
	require.Equal(t, config.ApplicabilityFrom, config.Dataset.EffectiveFrom)
	require.Equal(t, config.ApplicabilityUntil, config.Dataset.EffectiveUntil)
	require.Equal(t, []aman.RunwayGroupID{"ARRIVAL-04L", "ARRIVAL-04R", "ARRIVAL-22L", "ARRIVAL-22R", "ARRIVAL-12", "ARRIVAL-30"}, groupIDs(config.RunwayGroups))
	for _, group := range config.RunwayGroups {
		require.Equal(t, &SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}, group.SameSTARSpacing, group.ID)
	}
	require.Equal(t, []navdata.STARFamilyID{"ERNOV", "MONAK", "TESPI", "TIDVU", "TUDLO"}, configuredSTARFamilyPolicyIDs(config.STARFamilyPolicies))
	for _, policy := range config.STARFamilyPolicies {
		require.Equal(t, SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}, policy.SameSTARSpacing, policy.STARFamily)
		require.Equal(t, navdata.HoldingSequenceLowestAltitudeFirst, policy.HoldingSequencePolicy, policy.STARFamily)
	}

	wantFinals := map[navdata.RunwayID]struct{ latitude, longitude, course float64 }{
		"04L": {55.5922, 12.6035361111, 41.2}, "04R": {55.6031, 12.6330472222, 41.2},
		"22L": {55.6254111111, 12.6675805556, 221.2}, "22R": {55.6124777778, 12.6348916667, 221.2},
		"12": {55.62415, 12.6391166667, 123.2}, "30": {55.6138527778, 12.6669472222, 303.2},
	}
	wantFinalApproachFixes := map[navdata.RunwayID]navdata.FixID{
		"04L": "BUDIQ", "04R": "CATWU", "12": "CH12F", "22L": "EXTAR", "22R": "RUCCI", "30": "CH30F",
	}
	actualFinals := map[navdata.RunwayID]FinalApproachDefinition{}
	for _, group := range config.RunwayGroups {
		for _, final := range group.FinalApproaches {
			actualFinals[final.Runway] = final
		}
	}
	require.Len(t, actualFinals, len(wantFinals))
	for runway, want := range wantFinals {
		actual := actualFinals[runway]
		require.Equal(t, want.latitude, actual.Threshold.Position.LatitudeDeg, runway)
		require.Equal(t, want.longitude, actual.Threshold.Position.LongitudeDeg, runway)
		require.Equal(t, want.course, actual.CourseTrueDeg, runway)
		require.Equal(t, wantFinalApproachFixes[runway], actual.FinalApproachFix, runway)
		require.NotNil(t, actual.Threshold.CourseTrueDeg, runway)
		require.Equal(t, want.course, *actual.Threshold.CourseTrueDeg, runway)
	}

	runways, err := config.Runways(context.Background(), navdata.DatasetVersion{Cycle: config.Dataset.Cycle, SourceRevision: "test", EffectiveFrom: config.Dataset.EffectiveFrom, EffectiveUntil: config.Dataset.EffectiveUntil}, "EKCH")
	require.NoError(t, err)
	lengths := map[navdata.RunwayID]float64{}
	for _, runway := range runways {
		lengths[runway.ID] = runway.LengthNM * 1852
	}
	require.Equal(t, 3001.0, lengths["04L"])
	require.Equal(t, 3302.0, lengths["04R"])
	require.Equal(t, 3302.0, lengths["22L"])
	require.Equal(t, 3571.0, lengths["22R"])
	require.Equal(t, 2800.0, lengths["12"])
	require.Equal(t, 2365.0, lengths["30"])

	wantHoldings := map[navdata.HoldingID]struct {
		fix     navdata.FixID
		course  float64
		turn    navdata.TurnDirection
		seconds int64
		minimum int
		maximum int
		hasMax  bool
		speed   int
	}{
		"EKCH-TIDVU-PRIMARY-LOW": {"TIDVU", 298, navdata.TurnRight, 90, 5000, 0, false, 230},
		"EKCH-OLPIB-PRIMARY-LOW": {"OLPIB", 34, navdata.TurnRight, 60, 3500, 14000, true, 230},
		"EKCH-LUGAS-PRIMARY-LOW": {"LUGAS", 77, navdata.TurnLeft, 60, 3500, 14000, true, 230},
		"EKCH-ROSBI-PRIMARY-LOW": {"ROSBI", 107, navdata.TurnLeft, 60, 3500, 14000, true, 230},
		"EKCH-ERNOV-PRIMARY":     {"ERNOV", 183, navdata.TurnLeft, 90, 10000, 0, false, 230},
	}
	require.Len(t, config.OverlayHoldings, len(wantHoldings))
	wantMagnetic := map[navdata.FixID]int{"TIDVU": 293, "OLPIB": 29, "LUGAS": 72, "ROSBI": 102, "ERNOV": 178}
	for _, holding := range config.OverlayHoldings {
		want, found := wantHoldings[holding.ID]
		require.True(t, found, holding.ID)
		require.Equal(t, want.fix, holding.Fix)
		require.Equal(t, want.course, holding.InboundCourseTrueDeg)
		require.NotNil(t, holding.InboundCourseMagneticDeg)
		require.Equal(t, wantMagnetic[holding.Fix], *holding.InboundCourseMagneticDeg)
		require.Equal(t, want.turn, holding.TurnDirection)
		require.NotNil(t, holding.LegTimeSeconds)
		require.Equal(t, want.seconds, *holding.LegTimeSeconds)
		require.NotNil(t, holding.MinimumAltitudeFt)
		require.Equal(t, want.minimum, *holding.MinimumAltitudeFt)
		if want.hasMax {
			require.NotNil(t, holding.MaximumAltitudeFt)
			require.Equal(t, want.maximum, *holding.MaximumAltitudeFt)
		} else {
			require.Nil(t, holding.MaximumAltitudeFt)
		}
		require.NotNil(t, holding.MaximumSpeedKt)
		require.Equal(t, want.speed, *holding.MaximumSpeedKt)
		require.Equal(t, navdata.HoldingManual, holding.Termination)
		require.Equal(t, "NAVIAIR-AIP-DK", holding.Provenance.SourceID)
		require.Equal(t, "AD2-EKCH-17-AMDT-11-26", holding.Provenance.SourceRevision)
	}

	wantPaths := map[string]struct {
		fixes []navdata.FixID
		hold  navdata.HoldingID
	}{
		"TESPI/ARRIVAL-04": {fixIDs("TESPI", "ROSBI", "TNO", "CH750", "CH742", "CH734", "CH727", "ERPUK"), "EKCH-ROSBI-PRIMARY-LOW"},
		"TUDLO/ARRIVAL-04": {fixIDs("TUDLO", "LUGAS", "KOR", "CH751", "CH740", "CH734", "CH727", "ERPUK"), "EKCH-LUGAS-PRIMARY-LOW"},
		"MONAK/ARRIVAL-04": {fixIDs("MONAK", "OLPIB", "NEKSO", "CH731", "CH724", "DOPEM"), "EKCH-OLPIB-PRIMARY-LOW"},
		"TIDVU/ARRIVAL-04": {fixIDs("TIDVU", "ESJAH", "CH743", "CH737", "CH731", "CH724", "DOPEM"), "EKCH-TIDVU-PRIMARY-LOW"},
		"ERNOV/ARRIVAL-04": {fixIDs("ERNOV", "CH744", "CH727", "ERPUK"), "EKCH-ERNOV-PRIMARY"},
		"TESPI/ARRIVAL-22": {fixIDs("TESPI", "ROSBI", "TNO", "CH653", "CH645", "CH638", "CH631", "CH626", "ABEGI"), "EKCH-ROSBI-PRIMARY-LOW"},
		"TUDLO/ARRIVAL-22": {fixIDs("TUDLO", "LUGAS", "KOR", "CH654", "CH645", "CH638", "CH631", "CH626", "ABEGI"), "EKCH-LUGAS-PRIMARY-LOW"},
		"MONAK/ARRIVAL-22": {fixIDs("MONAK", "OLPIB", "NEKSO", "CH643", "CH636", "CH630", "CH625", "ADOVI"), "EKCH-OLPIB-PRIMARY-LOW"},
		"TIDVU/ARRIVAL-22": {fixIDs("TIDVU", "ESJAH", "CH641", "CH636", "CH630", "CH625", "ADOVI"), "EKCH-TIDVU-PRIMARY-LOW"},
		"ERNOV/ARRIVAL-22": {fixIDs("ERNOV", "CH647", "CH637", "CH631", "CH626", "ABEGI"), "EKCH-ERNOV-PRIMARY"},
		"TESPI/ARRIVAL-12": {fixIDs("TESPI", "ROSBI", "TNO", "CH553", "CH542", "CH533", "CH525", "AGTIC"), "EKCH-ROSBI-PRIMARY-LOW"},
		"TUDLO/ARRIVAL-12": {fixIDs("TUDLO", "LUGAS", "KOR", "CH543", "CH533", "CH525", "AGTIC"), "EKCH-LUGAS-PRIMARY-LOW"},
		"MONAK/ARRIVAL-12": {fixIDs("MONAK", "OLPIB", "NEKSO", "CH546", "CH530", "CH525", "AGTIC"), "EKCH-OLPIB-PRIMARY-LOW"},
		"TIDVU/ARRIVAL-12": {fixIDs("TIDVU", "WUPJA", "CH545", "CH535", "CH524", "FEDJO"), "EKCH-TIDVU-PRIMARY-LOW"},
		"ERNOV/ARRIVAL-12": {fixIDs("ERNOV", "CH532", "CH524", "FEDJO"), "EKCH-ERNOV-PRIMARY"},
		"TESPI/ARRIVAL-30": {fixIDs("TESPI", "ROSBI", "TNO", "CH969", "CH949", "CH941", "CH932", "CH925", "HOFFO"), "EKCH-ROSBI-PRIMARY-LOW"},
		"TUDLO/ARRIVAL-30": {fixIDs("TUDLO", "LUGAS", "KOR", "CH947", "CH930", "COPHO"), "EKCH-LUGAS-PRIMARY-LOW"},
		"MONAK/ARRIVAL-30": {fixIDs("MONAK", "OLPIB", "KUBIS", "CH930", "COPHO"), "EKCH-OLPIB-PRIMARY-LOW"},
		"TIDVU/ARRIVAL-30": {fixIDs("TIDVU", "WUPJA", "CH940", "CH932", "CH925", "HOFFO"), "EKCH-TIDVU-PRIMARY-LOW"},
		"ERNOV/ARRIVAL-30": {fixIDs("ERNOV", "CH956", "CH949", "CH941", "CH932", "CH925", "HOFFO"), "EKCH-ERNOV-PRIMARY"},
	}
	wantFeederFixes := map[navdata.STARFamilyID]navdata.FixID{
		"TESPI": "TNO", "TUDLO": "KOR", "MONAK": "NEKSO", "TIDVU": "ESJAH", "ERNOV": "ERNOV",
	}
	wantHoldingToFeederSeconds := map[navdata.STARFamilyID]int64{
		"TESPI": 195, "TUDLO": 255, "MONAK": 200, "TIDVU": 140, "ERNOV": 0,
	}
	missingHoldingToFeederDuration := map[string]navdata.FixID{
		"MONAK/ARRIVAL-30": "KUBIS", "TIDVU/ARRIVAL-12": "WUPJA", "TIDVU/ARRIVAL-30": "WUPJA",
	}
	require.Len(t, config.Paths, len(wantPaths)+2*len(config.Feeders))
	for _, path := range config.Paths {
		group := string(path.RunwayGroup)
		if strings.HasPrefix(group, "ARRIVAL-04") {
			group = "ARRIVAL-04"
		} else if strings.HasPrefix(group, "ARRIVAL-22") {
			group = "ARRIVAL-22"
		}
		want, found := wantPaths[string(path.Feeder)+"/"+group]
		require.True(t, found, path.Feeder)
		require.Equal(t, want.fixes, path.Fixes)
		require.Equal(t, want.hold, path.SelectedHolding)
		require.Equal(t, navdata.STARFamilyID(path.Feeder), path.STARFamily)
		key := string(path.STARFamily) + "/" + string(path.RunwayGroup)
		if feederFix, missing := missingHoldingToFeederDuration[key]; missing {
			require.Equal(t, feederFix, path.FeederFix, key)
			require.Nil(t, path.HoldingToFeederSeconds, key)
		} else {
			require.Equal(t, wantFeederFixes[path.STARFamily], path.FeederFix, key)
			require.NotNil(t, path.HoldingToFeederSeconds, key)
			require.Equal(t, wantHoldingToFeederSeconds[path.STARFamily], *path.HoldingToFeederSeconds, key)
		}
	}
	require.Len(t, config.FixAliases, 1)
	require.Equal(t, navdata.FixID("CDA"), config.FixAliases[0].Alias)
	require.Equal(t, navdata.FixID("OLPIB"), config.FixAliases[0].Canonical)
	require.Equal(t, "NAVIAIR-AIP-DK", config.FixAliases[0].Source.ID)
	require.Equal(t, time.Date(2024, 11, 28, 0, 0, 0, 0, time.UTC), config.FixAliases[0].Source.EffectiveFrom)
	require.Equal(t, config.ApplicabilityUntil, config.FixAliases[0].Source.EffectiveUntil)
	require.Contains(t, config.FixAliases[0].Source.Document, "CDA withdrawn")
	require.Len(t, config.OverlayFixes, 1)
	require.Equal(t, navdata.FixID("CH647"), config.OverlayFixes[0].ID)
	require.InDelta(t, 55.9381416667, config.OverlayFixes[0].Position.LatitudeDeg, 0.0000001)
	require.InDelta(t, 12.4659444444, config.OverlayFixes[0].Position.LongitudeDeg, 0.0000001)
}

func TestCurrentSTARDesignatorsMatchTheirRunway(t *testing.T) {
	config := goldenConfig(t)
	wantSuffixes := map[navdata.FeederID]map[string]string{
		"TESPI": {"04": "4A", "22": "4C", "12": "3B", "30": "4D"},
		"TUDLO": {"04": "4A", "22": "4C", "12": "3B", "30": "3D"},
		"MONAK": {"04": "5A", "22": "5C", "12": "5B", "30": "4D"},
		"TIDVU": {"04": "3A", "22": "3C", "12": "2B", "30": "3D"},
		"ERNOV": {"04": "3A", "22": "4C", "12": "2B", "30": "3D"},
	}
	for _, path := range config.Paths {
		group := strings.TrimPrefix(string(path.RunwayGroup), "ARRIVAL-")[:2]
		require.Equal(t, wantSuffixes[path.Feeder][group], path.STARSuffix)
		var feeder Feeder
		for _, candidate := range config.Feeders {
			if candidate.ID == path.Feeder {
				feeder = candidate
			}
		}
		require.NotEmpty(t, path.STARSuffix)
		require.True(t, MatchesSTAR(feeder, path, string(feeder.ID)+path.STARSuffix))
		require.True(t, MatchesSTAR(feeder, path, string(feeder.Aliases[0])+path.STARSuffix))
		require.True(t, MatchesSTAR(feeder, path, string(feeder.ID)))
		require.False(t, MatchesSTAR(feeder, path, string(feeder.ID)+"99Z"))
	}
}

func groupIDs(groups []RunwayGroup) []aman.RunwayGroupID {
	result := make([]aman.RunwayGroupID, len(groups))
	for i, group := range groups {
		result[i] = group.ID
	}
	return result
}

func configuredSTARFamilyPolicyIDs(policies []STARFamilyPolicy) []navdata.STARFamilyID {
	result := make([]navdata.STARFamilyID, len(policies))
	for i, policy := range policies {
		result[i] = policy.STARFamily
	}
	return result
}

func starFamilyPolicyIDs(policies []navdata.STARFamilyPolicy) []navdata.STARFamilyID {
	result := make([]navdata.STARFamilyID, len(policies))
	for i, policy := range policies {
		result[i] = policy.STARFamily
	}
	return result
}

func fixIDs(values ...string) []navdata.FixID {
	result := make([]navdata.FixID, len(values))
	for i, value := range values {
		result[i] = navdata.FixID(value)
	}
	return result
}

func TestEKCHConfigurationReportsEveryInvalidFieldPath(t *testing.T) {
	config := goldenConfig(t)
	config.Sources[0].Document = ""
	config.Paths = config.Paths[1:]
	config.Paths[0].Fixes = append(config.Paths[0].Fixes, config.Paths[0].Fixes[0])
	config.Paths[0].SelectedHolding = "MISSING"
	config.RunwayGroups[0].Runways[0] = "MISSING"
	refs := referencesFor(t, config)
	refs.Version.Cycle = "2604"
	err := config.Validate(refs)
	var all ValidationErrors
	require.True(t, errors.As(err, &all))
	message := err.Error()
	for _, path := range []string{"sources[0]", "paths: missing enabled path", "paths[0].fixes", "paths[0].selectedHolding", "runwayGroups[0].runways[0]", "dataset"} {
		require.Contains(t, message, path)
	}
}

func TestSameSTARSpacingValidation(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)

	config.RunwayGroups[0].SameSTARSpacing = nil
	require.NoError(t, config.Validate(refs), "omitted spacing disables the rule")
	config.RunwayGroups[0].SameSTARSpacing = &SameSTARSpacing{Enabled: false}
	require.NoError(t, config.Validate(refs), "disabled spacing does not require thresholds")

	config.RunwayGroups[0].SameSTARSpacing = &SameSTARSpacing{Enabled: true}
	err := config.Validate(refs)
	require.ErrorContains(t, err, "sameStarSpacing.activationRatePerHour")
	require.ErrorContains(t, err, "sameStarSpacing.minimumEmptySlots")
}

func TestSTARFamilyPolicyValidationAndDeterministicDigest(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	baseline, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	slices.Reverse(config.STARFamilyPolicies)
	reordered, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, baseline.Digest, reordered.Digest)
	require.Equal(t, baseline.STARFamilyPolicies, reordered.STARFamilyPolicies)

	config.STARFamilyPolicies[0].HoldingSequencePolicy = navdata.HoldingSequenceDisabled
	disabled, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NotEqual(t, baseline.Digest, disabled.Digest)
	require.Equal(t, navdata.HoldingSequenceDisabled, disabled.STARFamilyPolicies[4].HoldingSequencePolicy)

	config.STARFamilyPolicies[0].SameSTARSpacing = SameSTARSpacing{Enabled: true}
	err = config.Validate(refs)
	require.ErrorContains(t, err, "starFamilyPolicies[0].sameStarSpacing.activationRatePerHour")
	require.ErrorContains(t, err, "starFamilyPolicies[0].sameStarSpacing.minimumEmptySlots")

	config = goldenConfig(t)
	config.STARFamilyPolicies = config.STARFamilyPolicies[1:]
	require.ErrorContains(t, config.Validate(refs), "starFamilyPolicies: is missing configured STAR family ERNOV")
}

func TestTimelineMappingValidationAndDeterministicDigest(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	baseline, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	slices.Reverse(config.TimelineMappings)
	reordered, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, baseline.Digest, reordered.Digest)
	require.Equal(t, baseline.TimelineMappings, reordered.TimelineMappings)

	changedFamily := navdata.STARFamilyID("MONAK")
	config.TimelineMappings[0].Left = &changedFamily
	changed, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NotEqual(t, baseline.Digest, changed.Digest)

	tests := []struct {
		name   string
		mutate func(*Configuration)
		want   string
	}{
		{"zero ID", func(c *Configuration) { c.TimelineMappings[0].ID = 0 }, "timelineMappings[0].id: must be greater than zero"},
		{"duplicate ID", func(c *Configuration) { c.TimelineMappings[1].ID = c.TimelineMappings[0].ID }, "timelineMappings[1].id: is duplicated"},
		{"empty mapping", func(c *Configuration) { c.TimelineMappings[0].Left, c.TimelineMappings[0].Right = nil, nil }, "timelineMappings[0]: must configure at least one side"},
		{"unknown family", func(c *Configuration) { c.TimelineMappings[0].Left = starFamilyPtr("UNKNOWN") }, "timelineMappings[0].left: must name a configured STAR family"},
		{"noncanonical family", func(c *Configuration) { c.TimelineMappings[0].Left = starFamilyPtr("tespi") }, "timelineMappings[0].left: must name a configured STAR family"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := goldenConfig(t)
			test.mutate(&candidate)
			require.ErrorContains(t, candidate.Validate(refs), test.want)
		})
	}
}

func TestConfigurationRejectsTerminalSafetyViolations(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Configuration, *ReferenceSet)
		want   string
	}{
		{"first fix differs from feeder", func(c *Configuration, _ *ReferenceSet) { c.Paths[0].Fixes[0] = "ROSBI" }, "paths[0].fixes[0]"},
		{"explicit feeder fix requires family", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].STARFamily = ""
			c.Paths[0].FeederFix = "TNO"
		}, "paths[0].starFamily: is required"},
		{"explicit family requires feeder fix", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].STARFamily = "TESPI"
			c.Paths[0].FeederFix = ""
		}, "paths[0].feederFix: is required"},
		{"explicit family matches legacy feeder", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].STARFamily = "TUDLO"
			c.Paths[0].FeederFix = "TNO"
		}, "paths[0].starFamily: must match the legacy feeder"},
		{"feeder fix occurs on path", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].STARFamily = "TESPI"
			c.Paths[0].FeederFix = "MISSING"
		}, "paths[0].feederFix: must occur exactly once"},
		{"feeder fix follows selected holding", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].STARFamily = "TESPI"
			c.Paths[0].FeederFix = "TESPI"
		}, "paths[0].feederFix: must not precede the selected holding fix"},
		{"holding transit cannot be negative", func(c *Configuration, _ *ReferenceSet) {
			seconds := int64(-1)
			c.Paths[0].STARFamily = "TESPI"
			c.Paths[0].FeederFix = "TNO"
			c.Paths[0].HoldingToFeederSeconds = &seconds
		}, "paths[0].holdingToFeederSeconds: must be a non-negative"},
		{"duplicate overlay ID", func(c *Configuration, _ *ReferenceSet) {
			c.OverlayHoldings = append(c.OverlayHoldings, c.OverlayHoldings[0])
		}, "overlayHoldings[5].id"},
		{"duplicate overlay fix", func(c *Configuration, _ *ReferenceSet) {
			c.OverlayFixes = append(c.OverlayFixes, c.OverlayFixes[0])
		}, "overlayFixes[1].id"},
		{"invalid overlay fix coordinate", func(c *Configuration, _ *ReferenceSet) {
			c.OverlayFixes[0].Position.LatitudeDeg = 100
		}, "overlayFixes[0]: invalid_argument: coordinate is outside WGS84 bounds"},
		{"duplicate group runway", func(c *Configuration, _ *ReferenceSet) {
			c.RunwayGroups[0].Runways = append(c.RunwayGroups[0].Runways, "04L")
		}, "runwayGroups[0].runways[1]"},
		{"duplicate final runway", func(c *Configuration, _ *ReferenceSet) {
			c.RunwayGroups[0].FinalApproaches = append(c.RunwayGroups[0].FinalApproaches, c.RunwayGroups[0].FinalApproaches[0])
		}, "runwayGroups[0].finalApproaches[1].runway"},
		{"missing final runway", func(c *Configuration, _ *ReferenceSet) {
			c.RunwayGroups[0].FinalApproaches = nil
		}, "runwayGroups[0]: requires exactly one runway and final approach"},
		{"empty active runway group set", func(c *Configuration, _ *ReferenceSet) {
			c.ActiveRunwayGroupSets = append(c.ActiveRunwayGroupSets, nil)
		}, "activeRunwayGroupSets[8]: cannot be empty"},
		{"unknown active runway group", func(c *Configuration, _ *ReferenceSet) {
			c.ActiveRunwayGroupSets[0] = []aman.RunwayGroupID{"MISSING"}
		}, "activeRunwayGroupSets[0][0]: must name a configured runway group"},
		{"duplicate active runway group", func(c *Configuration, _ *ReferenceSet) {
			c.ActiveRunwayGroupSets[0] = []aman.RunwayGroupID{"ARRIVAL-04L", "ARRIVAL-04L"}
		}, "activeRunwayGroupSets[0][1]: must be unique within the set"},
		{"duplicate active runway group set", func(c *Configuration, _ *ReferenceSet) {
			c.ActiveRunwayGroupSets = append(c.ActiveRunwayGroupSets, []aman.RunwayGroupID{"ARRIVAL-04R", "ARRIVAL-04L"})
		}, "activeRunwayGroupSets[8]: duplicates another configured set"},
		{"absent selected holding", func(c *Configuration, _ *ReferenceSet) { c.Paths[0].SelectedHolding = "MISSING" }, "paths[0].selectedHolding: is missing"},
		{"off-path selected holding", func(c *Configuration, _ *ReferenceSet) { c.Paths[0].SelectedHolding = "EKCH-ERNOV-PRIMARY" }, "paths[0].selectedHolding: holding fix must occur"},
		{"conflicting overlay holding", func(c *Configuration, refs *ReferenceSet) {
			published := c.OverlayHoldings[0].canonical()
			c.OverlayHoldings[0].InboundCourseTrueDeg = 1
			refs.Procedures = []navdata.Procedure{{ID: "PUBLISHED", Airport: "EKCH", Kind: navdata.ProcedureSTAR, Holdings: []navdata.HoldingPattern{published}, Provenance: published.Provenance}}
		}, "overlayHoldings[0]: conflicts"},
		{"missing feeder group path", func(c *Configuration, _ *ReferenceSet) { c.Paths = c.Paths[1:] }, "paths: missing enabled path"},
		{"duplicate feeder group path", func(c *Configuration, _ *ReferenceSet) { c.Paths = append(c.Paths, c.Paths[0]) }, "paths[30]: duplicates feeder/runway group"},
		{"cycle", func(c *Configuration, _ *ReferenceSet) {
			c.Paths[0].Fixes = append(c.Paths[0].Fixes, c.Paths[0].Fixes[0])
		}, "paths[0].fixes[8]: forms a cycle"},
		{"final intercept", func(_ *Configuration, refs *ReferenceSet) { setFixPosition(refs.Fixes, "ERPUK", 56, 13) }, "does not connect plausibly to final approach"},
		{"alias collision", func(c *Configuration, _ *ReferenceSet) {
			c.FixAliases = append(c.FixAliases, FixAlias{Alias: "OLPIB", Canonical: "TIDVU", Source: c.FixAliases[0].Source})
		}, "fixAliases[1].alias: collides"},
		{"dataset mismatch", func(_ *Configuration, refs *ReferenceSet) { refs.Version.Cycle = "2604" }, "dataset: does not match active dataset"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := goldenConfig(t)
			refs := referencesFor(t, config)
			test.mutate(&config, &refs)
			require.ErrorContains(t, config.Validate(refs), test.want)
		})
	}
}

func TestPublishedAndOverlayHoldingsNormalizeEquivalently(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	published := config.OverlayHoldings[0].canonical()
	refs.Procedures = []navdata.Procedure{{ID: "TIDVU3C", Airport: "EKCH", Kind: navdata.ProcedureSTAR, Holdings: []navdata.HoldingPattern{published}, Provenance: published.Provenance}}
	require.NoError(t, config.Validate(refs))
	first, err := navdata.HoldingDigest(published)
	require.NoError(t, err)
	second, err := navdata.HoldingDigest(config.OverlayHoldings[0].canonical())
	require.NoError(t, err)
	require.Equal(t, first, second)
	fragment, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NotContains(t, fragment.Holdings, published, "published canonical holding replaces identical AIP fallback")
	require.Len(t, fragment.Holdings, len(config.OverlayHoldings)-1)
}

func TestCandidateUsesAirportScopedFixOverrideForERNOV22(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	setFixPosition(refs.Fixes, "CH647", 26.327641, -83.227989)

	fragment, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	pathIndex := slices.IndexFunc(fragment.Paths, func(path navdata.TerminalPath) bool {
		return path.Feeder == "ERNOV" && path.RunwayGroup == "ARRIVAL-22L"
	})
	require.NotEqual(t, -1, pathIndex)
	path := fragment.Paths[pathIndex]
	require.Equal(t, navdata.FixID("CH647"), *path.Legs[0].ToFix)
	require.NotNil(t, path.Legs[0].ToPosition)
	require.InDelta(t, 55.9381416667, path.Legs[0].ToPosition.LatitudeDeg, 0.0000001)
	require.InDelta(t, 12.4659444444, path.Legs[0].ToPosition.LongitudeDeg, 0.0000001)
	require.Equal(t, navdata.FixID("CH647"), *path.Legs[1].FromFix)
	require.NotNil(t, path.Legs[1].FromPosition)
	require.Equal(t, *path.Legs[0].ToPosition, *path.Legs[1].FromPosition)
}

func TestLegacyCDAFixAliasNormalizesToCurrentOLPIB(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	for index := range config.Paths {
		if config.Paths[index].Feeder == "MONAK" {
			config.Paths[index].Fixes[1] = "CDA"
			break
		}
	}
	require.NoError(t, config.Validate(refs))
	fragment, err := config.Candidate(refs, time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	for _, path := range fragment.Paths {
		for _, leg := range path.Legs {
			require.NotEqual(t, navdata.FixID("CDA"), *leg.ToFix)
		}
	}
}

func TestResolveRunwayGroupUsesOnlyServerConfiguration(t *testing.T) {
	config := goldenConfig(t)
	explicit := aman.RunwayGroupID("22L")
	session := aman.RunwayGroupID("04R")
	selected := config.ResolveRunwayGroup(SelectionInput{ExplicitFMP: &explicit, SessionRunwayGroup: &session})
	require.Equal(t, aman.RunwayGroupID("ARRIVAL-22L"), *selected.RunwayGroup)
	selected = config.ResolveRunwayGroup(SelectionInput{SessionRunwayGroup: &session})
	require.Equal(t, aman.RunwayGroupID("ARRIVAL-04R"), *selected.RunwayGroup)
	selected = config.ResolveRunwayGroup(SelectionInput{})
	require.Nil(t, selected.RunwayGroup)
	require.Contains(t, selected.DegradedReason, "server-authoritative")
}

func TestReloadIsAtomic(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	bad := filepath.Join(dir, "bad.json")
	encoded, err := os.ReadFile(goldenConfigPath(t))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(good, encoded, 0o600))
	broken := strings.Replace(string(encoded), "EKCH-TIDVU-PRIMARY-LOW", "MISSING", 1)
	require.NoError(t, os.WriteFile(bad, []byte(broken), 0o600))
	var store Store
	require.NoError(t, store.Reload(good, refs))
	require.Equal(t, config.ConfigVersion, store.Active().ConfigVersion)
	require.Error(t, store.Reload(bad, refs))
	require.Equal(t, config.ConfigVersion, store.Active().ConfigVersion)
}

func TestActiveReturnsDefensiveConfigurationClone(t *testing.T) {
	config := goldenConfig(t)
	refs := referencesFor(t, config)
	dir := t.TempDir()
	path := filepath.Join(dir, "terminal.json")
	encoded, err := os.ReadFile(goldenConfigPath(t))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, encoded, 0o600))
	var store Store
	require.NoError(t, store.Reload(path, refs))

	active := store.Active()
	active.RunwayGroups[0].Aliases[0] = "MUTATED"
	active.ActiveRunwayGroupSets[0][0] = "MUTATED"
	active.RunwayGroups[0].FinalApproaches[0].Threshold.Position.LatitudeDeg = 0
	active.Paths[0].Fixes[0] = "MUTATED"
	*active.TimelineMappings[0].Left = "MUTATED"
	active.OverlayHoldings[0].MinimumAltitudeFt = intPtr(1)

	next := store.Active()
	require.Equal(t, aman.RunwayGroupID("04L"), next.RunwayGroups[0].Aliases[0])
	require.Equal(t, aman.RunwayGroupID("ARRIVAL-04L"), next.ActiveRunwayGroupSets[0][0])
	require.Equal(t, 55.5922, next.RunwayGroups[0].FinalApproaches[0].Threshold.Position.LatitudeDeg)
	require.Equal(t, navdata.FixID("TESPI"), next.Paths[0].Fixes[0])
	require.Equal(t, navdata.STARFamilyID("TESPI"), *next.TimelineMappings[0].Left)
	require.NotNil(t, next.OverlayHoldings[0].MinimumAltitudeFt)
	require.Equal(t, 5000, *next.OverlayHoldings[0].MinimumAltitudeFt)
}

func intPtr(value int) *int                                          { return &value }
func starFamilyPtr(value navdata.STARFamilyID) *navdata.STARFamilyID { return &value }

func TestTerminalValidationHasNoSourceNetworkOrEuroScopeDependency(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	contents, err := os.ReadFile(filepath.Join(filepath.Dir(file), "config.go"))
	require.NoError(t, err)
	for _, forbidden := range []string{"net/http", "navdata/fixture", "navdata/airacnet", "internal/euroscope"} {
		require.NotContains(t, string(contents), forbidden)
	}
}

func goldenConfig(t *testing.T) Configuration {
	value, err := LoadFile(goldenConfigPath(t))
	require.NoError(t, err)
	return value
}
func goldenConfigPath(t *testing.T) string {
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "config", "aman", "ekch-terminal-2613.json"))
}

func referencesFor(t *testing.T, config Configuration) ReferenceSet {
	t.Helper()
	version := navdata.DatasetVersion{Cycle: config.Dataset.Cycle, EffectiveFrom: config.Dataset.EffectiveFrom, EffectiveUntil: config.Dataset.EffectiveUntil, SourceRevision: "fixture-cache"}
	provenance := navdata.Provenance{SourceID: "fixture-cache", SourceRevision: "fixture-cache", ImportedAt: time.Date(2026, 3, 19, 0, 0, 0, 0, time.UTC), EffectiveFrom: config.Dataset.EffectiveFrom, EffectiveUntil: config.Dataset.EffectiveUntil}
	runways := []navdata.Runway{}
	for _, group := range config.RunwayGroups {
		for _, definition := range group.FinalApproaches {
			final := definition.canonical()
			runways = append(runways, navdata.Runway{ID: final.Runway, Airport: "EKCH", Threshold: final.Threshold, LengthNM: 2, Provenance: provenance})
		}
	}
	fixIDs := []navdata.FixID{}
	for _, path := range config.Paths {
		fixIDs = append(fixIDs, path.Fixes...)
	}
	for _, group := range config.RunwayGroups {
		for _, final := range group.FinalApproaches {
			fixIDs = append(fixIDs, final.FinalApproachFix)
		}
	}
	for _, holding := range config.OverlayHoldings {
		fixIDs = append(fixIDs, holding.Fix)
	}
	fixes := []navdata.Fix{}
	for index, id := range fixIDs {
		if slices.ContainsFunc(fixes, func(f navdata.Fix) bool { return f.ID == id }) {
			continue
		}
		fixes = append(fixes, navdata.Fix{ID: id, Position: navdata.Coordinate{LatitudeDeg: 55.1 + float64(index)/100, LongitudeDeg: 12.1 + float64(index)/100}, Provenance: provenance})
	}
	// Merge points are positioned behind their associated final courses so the
	// golden fixture exercises final-intercept continuity instead of bypassing it.
	setFixPosition(fixes, "ERPUK", 55.45, 12.40)
	setFixPosition(fixes, "DOPEM", 55.44, 12.42)
	setFixPosition(fixes, "ABEGI", 55.76, 12.85)
	setFixPosition(fixes, "ADOVI", 55.75, 12.84)
	setFixPosition(fixes, "AGTIC", 55.682428, 12.176869)
	setFixPosition(fixes, "FEDJO", 55.837475, 12.351667)
	setFixPosition(fixes, "HOFFO", 55.570833, 13.073333)
	setFixPosition(fixes, "COPHO", 55.416558, 12.902131)
	setFixPosition(fixes, "BUDIQ", 55.435267, 12.362403)
	setFixPosition(fixes, "CATWU", 55.431833, 12.3695)
	setFixPosition(fixes, "CH12F", 55.706753, 12.415008)
	setFixPosition(fixes, "EXTAR", 55.781472, 12.910667)
	setFixPosition(fixes, "RUCCI", 55.785053, 12.903611)
	setFixPosition(fixes, "CH30F", 55.531728, 12.888461)
	return ReferenceSet{Version: version, Airport: navdata.Airport{ID: "EKCH", Name: "Copenhagen", Position: navdata.Coordinate{LatitudeDeg: 55.61, LongitudeDeg: 12.65}, Provenance: provenance}, Runways: runways, Fixes: fixes}
}
func setFixPosition(fixes []navdata.Fix, id navdata.FixID, lat, lon float64) {
	for i := range fixes {
		if fixes[i].ID == id {
			fixes[i].Position = navdata.Coordinate{LatitudeDeg: lat, LongitudeDeg: lon}
			return
		}
	}
}
