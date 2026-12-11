package config

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// AircraftPOBType is one aircraft type from the RADIS persons-on-board table.
// Crew is fixed; only the passenger load is randomized.
type AircraftPOBType struct {
	ICAO          string
	Seats, Pilots int
	CabinCrew     int
	Name          string
}

func (t AircraftPOBType) Crew() int { return t.Pilots + t.CabinCrew }

// AircraftPOBTable is read once at startup and never mutated afterwards.
type AircraftPOBTable struct {
	LoadFactorMin, LoadFactorMax int
	types                        map[string]AircraftPOBType
}

func DefaultAircraftPOBFile() string {
	if path := strings.TrimSpace(os.Getenv("RADIS_AIRCRAFT_POB_FILE")); path != "" {
		return path
	}
	return filepath.Join(GetConfigDir(), "data", "radis-aircraft-pob.txt")
}

func LoadAircraftPOBFile(path string) (*AircraftPOBTable, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseAircraftPOB(f)
}

// ParseAircraftPOB reads "ICAO SEATS PILOTS CABIN NAME..." rows plus the
// LOAD_FACTOR_MIN / LOAD_FACTOR_MAX settings. Comments start with #.
func ParseAircraftPOB(r io.Reader) (*AircraftPOBTable, error) {
	t := &AircraftPOBTable{LoadFactorMin: -1, LoadFactorMax: -1, types: map[string]AircraftPOBType{}}
	scanner := bufio.NewScanner(r)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		switch fields[0] {
		case "LOAD_FACTOR_MIN", "LOAD_FACTOR_MAX":
			if len(fields) != 2 {
				return nil, fmt.Errorf("line %d: %s needs one value", line, fields[0])
			}
			v, err := strconv.Atoi(fields[1])
			if err != nil || v < 0 || v > 100 {
				return nil, fmt.Errorf("line %d: %s must be 0-100", line, fields[0])
			}
			if fields[0] == "LOAD_FACTOR_MIN" {
				t.LoadFactorMin = v
			} else {
				t.LoadFactorMax = v
			}
			continue
		}
		if len(fields) < 4 {
			return nil, fmt.Errorf("line %d: expected ICAO SEATS PILOTS CABIN NAME", line)
		}
		icao := strings.ToUpper(fields[0])
		numbers := [3]int{}
		for i := range numbers {
			v, err := strconv.Atoi(fields[i+1])
			if err != nil || v < 0 {
				return nil, fmt.Errorf("line %d: %q is not a valid count", line, fields[i+1])
			}
			numbers[i] = v
		}
		if numbers[0] == 0 || numbers[1] == 0 {
			return nil, fmt.Errorf("line %d: %s needs seats and pilots", line, icao)
		}
		if _, duplicate := t.types[icao]; duplicate {
			return nil, fmt.Errorf("line %d: duplicate aircraft type %s", line, icao)
		}
		t.types[icao] = AircraftPOBType{ICAO: icao, Seats: numbers[0], Pilots: numbers[1], CabinCrew: numbers[2], Name: strings.Join(fields[4:], " ")}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if t.LoadFactorMin < 0 || t.LoadFactorMax < 0 || t.LoadFactorMin > t.LoadFactorMax {
		return nil, fmt.Errorf("LOAD_FACTOR_MIN and LOAD_FACTOR_MAX are required, with MIN <= MAX")
	}
	return t, nil
}

// Lookup accepts an ICAO designator, also as found in flight plan aircraft
// fields such as "B738/M" or "H/B77W/L".
func (t *AircraftPOBTable) Lookup(aircraft string) (AircraftPOBType, bool) {
	if t == nil {
		return AircraftPOBType{}, false
	}
	for _, part := range strings.Split(strings.ToUpper(strings.TrimSpace(aircraft)), "/") {
		if v, ok := t.types[strings.TrimSpace(part)]; ok {
			return v, true
		}
	}
	return AircraftPOBType{}, false
}

// POB returns fixed crew plus a passenger load drawn from the table's load
// factor range. random must return a value in [0, 1).
func (t *AircraftPOBTable) POB(aircraft string, random func() float64) (int, bool) {
	v, ok := t.Lookup(aircraft)
	if !ok {
		return 0, false
	}
	percent := float64(t.LoadFactorMin) + random()*float64(t.LoadFactorMax-t.LoadFactorMin)
	passengers := int(math.Round(float64(v.Seats) * percent / 100))
	return v.Crew() + min(passengers, v.Seats), true
}
