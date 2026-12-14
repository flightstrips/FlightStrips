package config

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

type CdmDeicePlatformConfig struct {
	Name string `yaml:"name"`
	Time int    `yaml:"time"`
}

type CdmDeiceConfig struct {
	Light    int                      `yaml:"light"`
	Medium   int                      `yaml:"medium"`
	Heavy    int                      `yaml:"heavy"`
	Super    int                      `yaml:"super"`
	Platform []CdmDeicePlatformConfig `yaml:"platform"`
}

type CdmConfig struct {
	Rate            int            `yaml:"rate"`
	RateLvo         int            `yaml:"rateLvo"`
	RateUri         string         `yaml:"rateUri"`
	SidIntervalUri  string         `yaml:"sidIntervalUri"`
	TaxizonesUri    string         `yaml:"taxizonesUri"`
	DefaultTaxiTime int            `yaml:"defaultTaxiTime"`
	Deice           CdmDeiceConfig `yaml:"deice"`
	// Viff is "master" (default) or "ctot_only": exchange only AOBT/ATOT and CTOTs.
	Viff string `yaml:"viff"`
}

type Config struct {
	Latitude               float64                     `yaml:"latitude"`
	Longitude              float64                     `yaml:"longitude"`
	Routes                 []Route                     `yaml:"routes"`
	AirborneRoutes         []AirborneRoutes            `yaml:"airborne_routes"`
	Positions              []Position                  `yaml:"positions"`
	OwnerCallsignPrefixes  []string                    `yaml:"owner_callsign_prefixes"`
	Sectors                []Sector                    `yaml:"sectors"`
	AirborneOwners         []string                    `yaml:"airborne_owners"`
	AirborneFallbackLayout string                      `yaml:"airborne_fallback_layout"`
	AirborneAltitudeAGL    int64                       `yaml:"airborne_altitude_agl"`
	Layouts                map[string][]LayoutVariant  `yaml:"layouts"`
	Runways                []string                    `yaml:"runways"`
	MessageAreas           map[string][]string         `yaml:"message_areas"`
	PDCValidation          PDCValidationConfig         `yaml:"pdc_validation"`
	TaxiwayTypeValidation  TaxiwayTypeValidationConfig `yaml:"taxiway_type_validation"`
	MissedApproachHandover map[string]string           `yaml:"missed_approach_handover"`
	MissedApproachFallback map[string][]string         `yaml:"missed_approach_fallback,omitempty"`
	TransitionAltitude     int                         `yaml:"transition_altitude"`
	RunwayInitialCFL       map[string]int              `yaml:"runway_initial_cfl"`
	Cdm                    CdmConfig                   `yaml:"cdm"`
	ClxValidation          ClxValidationConfig         `yaml:"clx_validation"`
}

// TestModeConfig holds test/replay mode configuration
type TestModeConfig struct {
	Enabled       bool
	RecordMode    bool
	RecordingPath string
}

var testMode TestModeConfig

var cdmConfig CdmConfig

var sectors []Sector
var regions []Region
var runwayRegions []Region
var finalApproachRegions []Region
var positions []Position
var ownerCallsignPrefixes []string
var airborneOwners []string
var airborneRoutes []AirborneRoutes
var airborneFallbackLayout string
var airborneAltitudeAGL int64
var layouts map[string][]LayoutVariant
var runways []string
var messageAreas map[string][]string
var airportLatitude float64
var airportLongitude float64

// runwayRoutes maps a runway to all available routes for that runway.
var runwayRoutes = map[string][]Route{}

// standRoutes lists all stand-based routes (ranges are matched at runtime).
var standRoutes []Route

// missedApproachHandover maps a landing runway to the approach controller position that should
// receive a missed approach handover for that runway.
var missedApproachHandover map[string]string
var missedApproachFallback map[string][]string
var transitionAltitude int
var runwayInitialCFL map[string]int

func loadAirportConfig(r io.Reader) error {
	var cfg Config
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return fmt.Errorf("decode routes YAML: %w", err)
	}
	return installEKCHDomainConfig(cfg)
}

func installEKCHDomainConfig(cfg Config) error {
	if err := loadRoutes(cfg); err != nil {
		return err
	}
	if cfg.AirborneAltitudeAGL <= 0 {
		return fmt.Errorf("airborne_altitude_agl must be greater than 0")
	}

	positions = cfg.Positions
	ownerCallsignPrefixes = normalizeOwnerCallsignPrefixes(cfg.OwnerCallsignPrefixes)
	if len(ownerCallsignPrefixes) == 0 {
		ownerCallsignPrefixes = deriveOwnerCallsignPrefixes(cfg.Positions)
	}
	sectors = cfg.Sectors
	airborneOwners = cfg.AirborneOwners
	airborneRoutes = cfg.AirborneRoutes
	airborneFallbackLayout = cfg.AirborneFallbackLayout
	if airborneFallbackLayout == "" {
		airborneFallbackLayout = "TWTE"
	}
	airborneAltitudeAGL = cfg.AirborneAltitudeAGL
	layouts = cfg.Layouts
	runways = cfg.Runways
	airportLatitude = cfg.Latitude
	airportLongitude = cfg.Longitude
	messageAreas = cfg.MessageAreas
	if messageAreas == nil {
		messageAreas = make(map[string][]string)
	}
	pdcValidationConfig = cfg.PDCValidation
	taxiwayTypeValidationConfig = normalizeTaxiwayTypeValidationConfig(cfg.TaxiwayTypeValidation)
	missedApproachHandover = cfg.MissedApproachHandover
	missedApproachFallback = cfg.MissedApproachFallback
	if missedApproachHandover == nil {
		missedApproachHandover = make(map[string]string)
	}
	transitionAltitude = cfg.TransitionAltitude
	runwayInitialCFL = cfg.RunwayInitialCFL
	if runwayInitialCFL == nil {
		runwayInitialCFL = make(map[string]int)
	}
	cdmConfig = cfg.Cdm
	clxValidationConfig = normalizeClxValidationConfig(cfg.ClxValidation)

	return nil
}

func normalizeOwnerCallsignPrefixes(prefixes []string) []string {
	result := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		normalized := strings.ToUpper(strings.TrimSpace(prefix))
		if normalized == "" || slices.Contains(result, normalized) {
			continue
		}
		result = append(result, normalized)
	}

	return result
}

func deriveOwnerCallsignPrefixes(positions []Position) []string {
	result := make([]string, 0, len(positions))
	for _, position := range positions {
		prefix := identifierPrefix(position.Name)
		if prefix == "" || slices.Contains(result, prefix) {
			continue
		}
		result = append(result, prefix)
	}

	return result
}

// GetMissedApproachHandoverPosition returns the approach controller position that should receive
// a missed approach handover for the given landing runway. Returns ("", false) if not configured.
func GetMissedApproachHandoverPosition(runway string) (string, bool) {
	pos, ok := missedApproachHandover[runway]
	return pos, ok && pos != ""
}

// GetMissedApproachFallback returns the ordered alternatives for the primary approach position.
func GetMissedApproachFallback(primary string) []string {
	if fallback, ok := missedApproachFallback[primary]; ok {
		return slices.Clone(fallback)
	}
	return GetAirborneOwners()
}

// GetAirportCoordinates returns the latitude and longitude of the configured airport.
func GetAirportCoordinates() (float64, float64) {
	return airportLatitude, airportLongitude
}

// GetMessageAreas returns the area→position mapping for the configured airport.
func GetMessageAreas() map[string][]string {
	return cloneAirportValue(reflect.ValueOf(messageAreas)).Interface().(map[string][]string)
}

// GetRunways returns the list of valid runway identifiers for the configured airport.
func GetRunways() []string {
	return slices.Clone(runways)
}

func GetAirborneAltitudeAGL() int64 {
	return airborneAltitudeAGL
}

// GetLandingAltitudeAGL returns the AGL threshold (feet) below which an aircraft
// inside a runway polygon is considered to have touched down.
func GetLandingAltitudeAGL() int64 {
	return 50
}

// GetTransitionAltitude returns the transition altitude (in feet) for the configured airport.
func GetTransitionAltitude() int {
	return transitionAltitude
}

// GetCdmConfig returns the CDM configuration parsed from the airport YAML.
func GetCdmConfig() CdmConfig {
	cfg := cdmConfig
	cfg.Deice.Platform = slices.Clone(cfg.Deice.Platform)
	return cfg
}

func normalizeStringList(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		normalized := strings.ToUpper(strings.TrimSpace(value))
		if normalized == "" || slices.Contains(result, normalized) {
			continue
		}
		result = append(result, normalized)
	}
	return result
}

// GetConfigDir returns the base directory used for resolving relative CDM URIs.
func GetConfigDir() string {
	return "config"
}

// GetInitialCFLForRunway returns the initial cleared altitude (in feet) to auto-assign
// to departures entering the NOT_CLEARED bay for the given runway. Returns (0, false) if
// not configured for that runway.
func GetInitialCFLForRunway(runway string) (int, bool) {
	cfl, ok := runwayInitialCFL[runway]
	return cfl, ok
}

func GetInitialCFLByRunway() map[string]int {
	result := make(map[string]int, len(runwayInitialCFL))
	for runway, cfl := range runwayInitialCFL {
		result[runway] = cfl
	}
	return result
}

func loadRoutes(cfg Config) error {
	newRunway, newStands, err := buildRouteIndex(cfg)
	if err != nil {
		return err
	}
	runwayRoutes, standRoutes = newRunway, newStands
	return nil
}

// buildRouteIndex validates and compiles routes without installing global state.
func buildRouteIndex(cfg Config) (map[string][]Route, []Route, error) {
	newRunway := make(map[string][]Route)
	var newStands []Route

	for i, rt := range cfg.Routes {
		runway := strings.TrimSpace(rt.ForRunway)
		hasRunway := runway != ""
		hasStands := len(rt.ForStandRanges) > 0

		if !hasRunway && !hasStands {
			return nil, nil, fmt.Errorf("route %d (%q): must specify forRunway, forStandRanges, or both", i, rt.Name)
		}
		if len(rt.Path) == 0 {
			return nil, nil, fmt.Errorf("route %d (%q): path must not be empty", i, rt.Name)
		}

		// Normalize required actives and path elements for consistency.
		for j := range rt.Active {
			rt.Active[j] = strings.TrimSpace(rt.Active[j])
		}
		for j := range rt.Path {
			rt.Path[j] = strings.ToUpper(strings.TrimSpace(rt.Path[j]))
		}
		if len(rt.OwnerOverrides) > 0 {
			normalizedOverrides := make(map[string]string, len(rt.OwnerOverrides))
			for source, target := range rt.OwnerOverrides {
				normalizedOverrides[strings.ToUpper(strings.TrimSpace(source))] = strings.ToUpper(strings.TrimSpace(target))
			}
			rt.OwnerOverrides = normalizedOverrides
		}
		for _, reference := range rt.Path {
			if !configuredSectorExists(cfg.Sectors, reference) {
				return nil, nil, fmt.Errorf("route %d (%q): route references unknown sector %q", i, rt.Name, reference)
			}
		}

		if hasRunway {
			key := normalizeRunway(runway)
			rt.ForRunway = key
			newRunway[key] = append(newRunway[key], rt)
		}
		if hasStands {
			// normalize prefixes in stand ranges
			for j := range rt.ForStandRanges {
				rt.ForStandRanges[j].Prefix = strings.ToUpper(strings.TrimSpace(rt.ForStandRanges[j].Prefix))
			}
			if !hasRunway {
				newStands = append(newStands, rt)
			}
		}
	}

	return newRunway, newStands, nil
}

func configuredSectorExists(configured []Sector, reference string) bool {
	return slices.ContainsFunc(configured, func(sector Sector) bool {
		return strings.EqualFold(sector.Name, reference) || strings.EqualFold(sector.KeyOrName(), reference)
	})
}

// InitEKCHTestConfig explicitly selects the shipped EKCH fixture for existing
// tests/harnesses running from backend. Production uses selected registries.
func InitEKCHTestConfig() error {
	initTestMode()
	root, err := filepath.Abs("..")
	if err != nil {
		return err
	}
	registry, err := LoadAirportFiles(ProductionAirportCatalog(), []string{"backend/config/airports/ekch.airport.yaml"}, AirportLoadOptions{RepositoryRoot: root})
	if err != nil {
		return err
	}
	definition, _ := registry.Lookup("EKCH")
	return installEKCHDefinition(definition)
}

// InitRuntimeMode reads only application test/recording flags, never airport files.
func InitRuntimeMode() { initTestMode() }

// initTestMode initializes test/replay mode configuration from environment variables
func initTestMode() {
	testModeEnv := os.Getenv("TEST_MODE")
	recordModeEnv := os.Getenv("RECORD_MODE")
	environment := os.Getenv("ENV")

	testMode.Enabled = testModeEnv == "true"
	testMode.RecordMode = recordModeEnv == "true"
	testMode.RecordingPath = os.Getenv("RECORDING_PATH")

	if testMode.RecordingPath == "" {
		testMode.RecordingPath = "recordings"
	}

	// Security safeguard: panic if test mode is enabled in production
	if testMode.Enabled && environment == "production" {
		panic("TEST_MODE cannot be enabled in production environment")
	}

	// Log warning if test mode is active
	if testMode.Enabled {
		slog.Warn("TEST_MODE is enabled - authentication will be bypassed")
	}

	if testMode.RecordMode {
		slog.Info("RECORD_MODE is enabled - WebSocket events will be recorded", slog.String("path", testMode.RecordingPath))
	}
}

// IsTestMode returns true if test/replay mode is enabled
func IsTestMode() bool {
	return testMode.Enabled
}

// IsRecordMode returns true if recording mode is enabled
func IsRecordMode() bool {
	return testMode.RecordMode
}

// GetRecordingPath returns the path where recordings are stored
func GetRecordingPath() string {
	return testMode.RecordingPath
}
