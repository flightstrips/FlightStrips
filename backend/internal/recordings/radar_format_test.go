package recordings

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func requireExact(t testing.TB, events []Event) {
	t.Helper()
	restored, err := unpackRadar(packRadar(events))
	require.NoError(t, err)
	require.NoError(t, sameEvents(events, restored))
	// The stored form goes through the same JSON as before when downloaded.
	want, err := json.Marshal(events)
	require.NoError(t, err)
	got, err := json.Marshal(restored)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

// simulatedRadar has the shape the plugin uploads: aircraft taking turns, some
// parked, with coordinates of the given precision, and controller assignments
// in between.
func simulatedRadar(aircraft, sweeps, decimals int) []Event {
	r := rand.New(rand.NewSource(1))
	at := int64(1790000000000)
	var events []Event
	for sweep := range sweeps {
		for i := range aircraft {
			at += int64(r.Intn(60))
			move := float64(sweep * (i % 4))
			lat, lon := 54+float64(i)/7+move*0.00213+r.Float64()/1e4, -3+float64(i)/3-move*0.00317+r.Float64()/1e4
			events = append(events, Event{Time: at, Type: "position", Callsign: fmt.Sprintf("SAS%d", i), Data: json.RawMessage(fmt.Sprintf(
				`{"lat":%.*f1,"lon":%.*f1,"speed":%d,"squawk":"%04d","heading":%d,"altitude":%d,"flightPlan":{"route":"BETUD \"Z%d\" 5530N","departure":"EKCH"},"pressureAltitude":%d}`,
				decimals-1, lat, decimals-1, lon, 140+i, 2000+i, (sweep*3)%360, 30000-int(move)*20, i, 30120-int(move)*20))})
			if r.Intn(20) == 0 {
				events = append(events, Event{Time: at, Type: "activity", Callsign: fmt.Sprintf("SAS%d", i), Data: json.RawMessage(fmt.Sprintf(
					`{"type":"controller_data","description":"assignment","assignedHeading":%d,"clearedAltitude":%d}`, r.Intn(360), r.Intn(40)*1000))})
			}
		}
	}
	return events
}

func TestPackedRadarIsExact(t *testing.T) {
	position := func(callsign string, at int64, data string) Event {
		return Event{Time: at, Type: "position", Callsign: callsign, Data: json.RawMessage(data)}
	}
	for name, events := range map[string][]Event{
		"empty":     {},
		"simulated": simulatedRadar(30, 40, 14),
		"time goes back, types mix, one callsign absent": {
			position("A", 500, `{"lat":1}`), {Time: 400, Type: "disconnect", Callsign: "A", Data: json.RawMessage(`{}`)},
			{Time: 400, Type: "disconnect"}, position("A", 900, `{"lat":2,"lon":3.5}`), position("B", -7, `{"lat":1}`),
		},
		"numbers written unusually": {
			position("A", 1, `{"a":-0,"b":0.10,"c":1e5,"d":1E-7,"e":-0.000001,"f":100,"g":0}`),
			position("A", 2, `{"a":0,"b":0.1,"c":100000,"d":-1.5e+3,"e":0.5,"f":1e2,"g":-1}`),
			position("A", 3, `{"a":-0.0,"b":10.0,"c":0,"d":0,"e":-12,"f":0.0,"g":1}`),
		},
		"numbers too large to scale": {
			position("A", 1, `{"a":9223372036854775807,"b":123456789012345678901234567890,"c":9000000000000000000}`),
			position("A", 2, `{"a":-9223372036854775808,"b":0.1234567890123456789012345,"c":0.000000000000000001}`),
			position("A", 3, `{"a":0,"b":1,"c":-9000000000000000000}`),
		},
		"more decimals than a column holds": {position("A", 1, `{"a":0.0000000000000000001}`), position("A", 2, `{"a":0.0000000000000000002}`)},
		"text that looks like numbers or marks": {
			position("A1", 1, `{"r":"N0450F360 \"12\" \\","1":2,"x":["-3",-3,null,true,false],"u":"\u0000 æøå"}`),
			position("A1", 2, `{"r":"N0450F360 \"12\" \\","1":3,"x":["-3",-4,null,true,false],"u":"\u0000 æøå"}`),
			position("", 3, `12`),
		},
	} {
		t.Run(name, func(t *testing.T) { requireExact(t, events) })
	}
}

func TestPackedRadarIsMuchSmaller(t *testing.T) {
	for _, decimals := range []int{6, 15} {
		events := simulatedRadar(40, 250, decimals)
		chunks, err := splitChunks(events, compactAfterEvents)
		require.NoError(t, err)
		before := 0
		for _, c := range chunks {
			before += len(c.blob)
		}
		after := len(encodePackedChunk(events))
		t.Logf("%d decimals: %d bytes before, %d packed", decimals, before, after)
		require.Less(t, after*2, before)
	}
}

func TestPackingRefusesAFormThatReadsBackDifferently(t *testing.T) {
	events := simulatedRadar(3, 5, 8)
	blob, err := packExactly(events, encodePackedChunk)
	require.NoError(t, err)
	require.NotEmpty(t, blob)
	_, err = packExactly(events, func(events []Event) []byte {
		changed := append([]Event{}, events...)
		changed[7].Data = json.RawMessage(`{"lat":1}`)
		return encodePackedChunk(changed)
	})
	require.ErrorContains(t, err, "event 7 differs")
}

func TestUnpackRadarRefusesDamagedData(t *testing.T) {
	packed := packRadar(simulatedRadar(3, 5, 8))
	for end := range packed {
		_, err := unpackRadar(packed[:end])
		require.Error(t, err, end)
	}
	_, err := unpackRadar(append(packed[:len(packed):len(packed)], 0))
	require.Error(t, err)
	r := rand.New(rand.NewSource(2))
	for range 20000 {
		damaged := append([]byte{}, packed...)
		damaged[r.Intn(len(damaged))] = byte(r.Intn(256))
		_, _ = unpackRadar(damaged) // must not panic
	}
}

func FuzzPackedRadar(f *testing.F) {
	f.Add(`{"lat":55.6,"lon":-0.1}`, `{"lat":55.61,"lon":0.1}`, "SAS1", int64(5))
	f.Add(`{"a":-0,"b":1e5}`, `[0.10,"1\"2"]`, "", int64(-5))
	f.Fuzz(func(t *testing.T, a, b, callsign string, at int64) {
		if !json.Valid([]byte(a)) || !json.Valid([]byte(b)) {
			t.Skip()
		}
		requireExact(t, []Event{{Time: at, Type: "position", Callsign: callsign, Data: json.RawMessage(a)}, {Time: 0, Type: "position", Callsign: callsign, Data: json.RawMessage(b)},
			{Time: at, Type: "position", Callsign: "X", Data: json.RawMessage(a)}, {Time: at, Type: "position", Callsign: callsign, Data: json.RawMessage(a)}})
	})
}
