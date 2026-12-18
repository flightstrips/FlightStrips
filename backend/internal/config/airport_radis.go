package config

import "fmt"

// RADISSettings contains explicit activation inputs. No prototype/ENGM operating
// constants are defaults. One compiled implementation serves independent boards.
type RADISSettings struct {
	AutomaticReappearance    bool                      `yaml:"automatic_reappearance"`
	DisconnectRemovalSeconds float64                   `yaml:"disconnect_removal_seconds"`
	DepartureInitialBay      string                    `yaml:"departure_initial_bay"`
	ArrivalInitialBay        string                    `yaml:"arrival_initial_bay"`
	BayGroundStates          map[string]RADISBayStates `yaml:"bay_ground_states"`
	AdmissionDistanceNM      float64                   `yaml:"admission_distance_nm"`
	DepartureAdmissionAGLFT  int32                     `yaml:"departure_admission_agl_ft"`
	// ArrivalAdmissionMinAltitudeFT is the altitude (ft, as reported by
	// EuroScope) an arrival must be at or above to be admitted automatically.
	// Nil admits arrivals at any altitude.
	ArrivalAdmissionMinAltitudeFT *int32   `yaml:"arrival_admission_min_altitude_ft,omitempty"`
	RemovalDistanceNM             *float64 `yaml:"removal_distance_nm"`
	DepartureRemovalAGLFT         *int32   `yaml:"departure_removal_agl_ft"`
	AutomaticATDAGLFT             *int32   `yaml:"automatic_atd_agl_ft,omitempty"`
	RecoverySeconds               int      `yaml:"recovery_seconds"`
	TimestampSemantics            string   `yaml:"timestamp_semantics"`
}

type RADISBayStates struct {
	Departure string `yaml:"departure"`
	Arrival   string `yaml:"arrival"`
}

// ACTIVE is the upper ACTIVE section, which stacks from the top; ACTIVE_BOTTOM
// is the lower one, which stacks from the bottom.
var RADISBays = []string{"ACTIVE", "ACTIVE_BOTTOM", "RUNWAY", "PASSIVE_TOP", "PASSIVE_BOTTOM"}

func RADISDescriptor() HandlerDescriptor {
	return HandlerDescriptor{ID: "radis/v1", View: "radis", Layouts: []string{"RADIS"}, RequiredBays: RADISBays,
		DecodeSettings: TypedAirportSettings[RADISSettings], Validate: func(d *AirportDocument) error {
			s, ok := d.Workflow.Settings.(RADISSettings)
			if !ok {
				return fmt.Errorf("workflow.settings: expected RADISSettings")
			}
			if d.Ownership.Strips != "none" || d.Ownership.Sectors != "none" {
				return fmt.Errorf("RADIS requires ownership disabled")
			}
			if len(d.Workflow.Bays) != len(RADISBays) {
				return fmt.Errorf("RADIS requires exactly %d bays", len(RADISBays))
			}
			known := func(value string) bool {
				for _, b := range RADISBays {
					if b == value {
						return true
					}
				}
				return false
			}
			if !known(s.DepartureInitialBay) || !known(s.ArrivalInitialBay) {
				return fmt.Errorf("unknown RADIS initial bay")
			}
			if len(s.BayGroundStates) != len(RADISBays) {
				return fmt.Errorf("RADIS requires explicit bay mappings")
			}
			for b := range s.BayGroundStates {
				if !known(b) {
					return fmt.Errorf("unknown RADIS bay mapping %s", b)
				}
			}
			if s.RemovalDistanceNM != nil && *s.RemovalDistanceNM < s.AdmissionDistanceNM || s.DepartureRemovalAGLFT != nil && *s.DepartureRemovalAGLFT <= s.DepartureAdmissionAGLFT {
				return fmt.Errorf("RADIS removal bounds must exceed admission bounds")
			}
			if d.Services.PDC != nil && d.Services.PDC.Availability != ServiceDisabled || d.Services.AMAN != nil && d.Services.AMAN.Availability != ServiceDisabled {
				return fmt.Errorf("RADIS PDC and AMAN must be disabled")
			}
			return nil
		}}
}
