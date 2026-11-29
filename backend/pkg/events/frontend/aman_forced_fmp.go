package frontend

const (
	// AMANForceFMPType asks the server to give the sending controller forced
	// FMP authority. It takes the grant from any current holder.
	AMANForceFMPType EventType = "aman.force_fmp"
	// AMANReleaseForcedFMPType gives back the sender's forced FMP authority.
	AMANReleaseForcedFMPType EventType = "aman.release_forced_fmp"
	// AMANFMPAuthorityType tells one client its FMP authority and who, if
	// anyone, currently holds forced FMP in its session.
	AMANFMPAuthorityType EventType = "aman.fmp_authority"
	// AMANForcedFMPResultType acknowledges a successful force or release.
	AMANForcedFMPResultType EventType = "aman.forced_fmp_result"
)

type AMANForcedFMPRequest struct {
	CommandID string `json:"command_id"`
}

type AMANForcedFMPMessage struct {
	Type    EventType            `json:"type"`
	Version int                  `json:"version"`
	Data    AMANForcedFMPRequest `json:"data"`
}

// AMANFMPAuthorityEvent describes the receiving client's authority and
// the session's FMP presence.
type AMANFMPAuthorityEvent struct {
	Type    EventType        `json:"type"`
	Version int              `json:"version"`
	Data    AMANFMPAuthority `json:"data"`
}

type AMANFMPAuthority struct {
	HasFMPAuthority bool `json:"has_fmp_authority"`
	// Forced is true when the client's authority comes from a forced grant.
	Forced bool `json:"forced"`
	// ForcedHolder is the callsign holding forced FMP, or null.
	ForcedHolder *string `json:"forced_holder"`
	// FMPOnline is true when an FMP position is logged on in the session.
	FMPOnline bool `json:"fmp_online"`
	// CanForce is true when the client may force FMP now.
	CanForce                     bool     `json:"can_force"`
	ControllerSequencingFamilies []string `json:"controller_sequencing_families"`
}

func (e AMANFMPAuthorityEvent) Marshal() ([]byte, error) { return marshall(e) }
func (AMANFMPAuthorityEvent) GetType() EventType         { return AMANFMPAuthorityType }

type AMANForcedFMPResultEvent struct {
	Version int                  `json:"version"`
	Data    AMANForcedFMPRequest `json:"data"`
}

func (e AMANForcedFMPResultEvent) Marshal() ([]byte, error) { return marshall(e) }
func (AMANForcedFMPResultEvent) GetType() EventType         { return AMANForcedFMPResultType }
