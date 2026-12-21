package aman

import (
	"strings"
	"time"
)

// Rows are leaders and columns are followers, both in WakeCategories order.
const WakeCategories = "LMHJ"
const MaxWakeSeconds = 600

type WakeSpacing [4][4]int

func DefaultWakeSpacing() WakeSpacing {
	return WakeSpacing{
		{180, 0, 0, 0},
		{180, 0, 0, 0},
		{180, 120, 120, 120},
		{180, 180, 180, 180},
	}
}

// The runway policies share one session setting. Missing values in older
// sessions mean the original CPH intervals.
func (s AirportState) WakeSpacing() WakeSpacing {
	for _, group := range s.RunwayGroups {
		if group.WakeSpacing != nil {
			return *group.WakeSpacing
		}
	}
	return DefaultWakeSpacing()
}

func (s *AirportState) SetWakeSpacing(spacing WakeSpacing) {
	for i := range s.RunwayGroups {
		s.RunwayGroups[i].WakeSpacing = &spacing
	}
}

func wakeIndex(category string) int {
	if len(category) != 1 {
		return -1
	}
	return strings.IndexByte(WakeCategories, category[0])
}

func (m WakeSpacing) Minimum(leader, follower string) time.Duration {
	i, j := wakeIndex(leader), wakeIndex(follower)
	if i >= 0 && j >= 0 {
		return time.Duration(m[i][j]) * time.Second
	}
	// Match the sequence engine's conservative fallback for unknowns.
	seconds := 180
	for _, row := range m {
		for _, gap := range row {
			seconds = max(seconds, gap)
		}
	}
	return time.Duration(seconds) * time.Second
}

type WakeSpacingChange struct {
	Leader   string
	Follower string
	Seconds  *int
}

type SetWakeSpacingCommand struct {
	Metadata CommandMetadata
	Changes  []WakeSpacingChange
}

func (c SetWakeSpacingCommand) Validate() error {
	if err := validateCommandMetadata(c.Metadata); err != nil {
		return err
	}
	if len(c.Changes) == 0 {
		return commandInvalid("no wake spacing changes supplied")
	}
	var seen [4][4]bool
	for _, change := range c.Changes {
		i, j := wakeIndex(change.Leader), wakeIndex(change.Follower)
		if i < 0 || j < 0 || seen[i][j] {
			return commandInvalid("unknown or duplicate wake category pair")
		}
		if change.Seconds == nil || *change.Seconds < 0 || *change.Seconds > MaxWakeSeconds {
			return commandInvalid("wake spacing must be between 0 and 600 seconds")
		}
		seen[i][j] = true
	}
	return nil
}

func (m WakeSpacing) WithChanges(changes []WakeSpacingChange) WakeSpacing {
	for _, change := range changes {
		m[wakeIndex(change.Leader)][wakeIndex(change.Follower)] = *change.Seconds
	}
	return m
}
