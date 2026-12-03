package operational

import (
	"testing"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

func TestFiledTerminalEntry(t *testing.T) {
	tespi, rosbi, tno, after := navdata.FixID("TESPI"), navdata.FixID("ROSBI"), navdata.FixID("TNO"), navdata.FixID("AFTER")
	path := navdata.TerminalPath{Legs: []navdata.ProcedureLeg{
		{FromFix: &tespi, ToFix: &rosbi},
		{FromFix: &rosbi, ToFix: &tno},
		{FromFix: &tno, ToFix: &after},
	}}
	for _, tc := range []struct {
		route string
		want  navdata.FixID
	}{
		{"AAL M725 ADSEN DCT TNO", tno},
		{"aal m725 adsen dct tno/n0250f100", tno},
		{"DCT TESPI DCT TNO TESPI1A", tno},
		{"DCT ROSBI", rosbi},
		{"DCT TESPI TESPI1A", tespi},
		{"DCT KOR", tespi}, // A fix from another arrival cannot replace this entry.
	} {
		t.Run(tc.route, func(t *testing.T) {
			entry := (starResolution{}).filedTerminalEntry(tc.route, path)
			require.NotNil(t, entry)
			require.Equal(t, tc.want, *entry)
		})
	}
	require.Nil(t, (starResolution{}).filedTerminalEntry("DCT TNO", navdata.TerminalPath{}))
}

func TestEKCHFeederEntrySTAR(t *testing.T) {
	config, err := terminal.LoadFile("../../../config/aman/ekch-terminal-2612.json")
	require.NoError(t, err)
	service := &Service{deps: Dependencies{Terminal: config}}
	for _, tc := range []struct {
		star  string
		group aman.RunwayGroupID
	}{
		{"TESPT4A", "ARRIVAL-04L"}, {"TESPT4A", "ARRIVAL-04R"},
		{"TESPT3B", "ARRIVAL-12"}, {"TESPT4C", "ARRIVAL-22L"}, {"TESPT4C", "ARRIVAL-22R"},
	} {
		resolved := service.resolveObservationSTAR(aman.FlightObservation{AssignedSTAR: &tc.star}, tc.group)
		require.Equal(t, starResolution{feeder: "TESPI", atFeederEntry: true}, resolved, tc.group)
	}
	group := aman.RunwayGroupID("ARRIVAL-22L")
	regular := service.resolveObservationSTAR(aman.FlightObservation{AssignedSTAR: stringPointer("TESPI4C")}, group)
	require.Equal(t, starResolution{feeder: "TESPI"}, regular)
	unknown := service.resolveObservationSTAR(aman.FlightObservation{AssignedSTAR: stringPointer("TESPT4D")}, "ARRIVAL-30")
	require.Equal(t, "unknown_star_family", unknown.reason)

	tespi, tno, onward := navdata.FixID("TESPI"), navdata.FixID("TNO"), navdata.FixID("CH653")
	path := navdata.TerminalPath{FeederFix: tno, Legs: []navdata.ProcedureLeg{
		{FromFix: &tespi, ToFix: &tno},
		{FromFix: &tno, ToFix: &onward},
	}}
	alias := service.resolveObservationSTAR(aman.FlightObservation{AssignedSTAR: stringPointer("TESPT4C")}, group)
	require.Equal(t, &tno, alias.filedTerminalEntry("DCT TESPI", path))
	require.Equal(t, &tno, alias.filedTerminalEntry("DCT RIVEX DCT TNO", path))
	require.Equal(t, &onward, alias.filedTerminalEntry("DCT RIVEX DCT CH653", path))
	require.Equal(t, &tespi, regular.filedTerminalEntry("DCT TESPI", path))
}
