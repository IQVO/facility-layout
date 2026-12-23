package aisle

import (
	"errors"
	"fmt"

	"github.com/claudioed/facility-layout/internal/domain/shared"
)

// MaxLevelAccessEntries is the most levels one access profile may name
// (ADR-0054).
const MaxLevelAccessEntries = 64

// ErrInvalidLevelAccess is returned when an access profile names a level
// that is not an upper-case alphanumeric segment, or more than
// MaxLevelAccessEntries levels (ADR-0054). A class outside the vocabulary
// is shared.ErrUnknownAccessClass, wherever it appears.
var ErrInvalidLevelAccess = errors.New("access profile levels must be [A-Z0-9]+ keys, at most 64 of them")

// AccessProfile says how the locations of an aisle are reached (ADR-0054):
// a default class for the whole aisle and, per level, an override. A level
// is named by the exact text of the sixth segment of a location code
// ("06", never 6). The zero profile means "no requirement recorded", which
// is what every aisle meant before the profile existed.
type AccessProfile struct {
	// Default is the class of every level the map does not name; empty
	// means none.
	Default shared.AccessClass
	// Levels maps a level segment to its class.
	Levels map[string]shared.AccessClass
}

// IsEmpty reports whether the profile records no requirement at all.
func (p AccessProfile) IsEmpty() bool { return p.Default == "" && len(p.Levels) == 0 }

// Validate checks the profile's invariants: the default is empty or a known
// class, there are at most MaxLevelAccessEntries levels, every key matches
// [A-Z0-9]+ and every value is a known class.
func (p AccessProfile) Validate() error {
	if p.Default != "" {
		if _, err := shared.ParseAccessClass(string(p.Default)); err != nil {
			return err
		}
	}
	if len(p.Levels) > MaxLevelAccessEntries {
		return fmt.Errorf("%w: %d levels", ErrInvalidLevelAccess, len(p.Levels))
	}
	var unknown error
	for level, class := range p.Levels {
		if !isLevelKey(level) {
			return fmt.Errorf("%w: level %q", ErrInvalidLevelAccess, level)
		}
		if _, err := shared.ParseAccessClass(string(class)); err != nil && unknown == nil {
			unknown = fmt.Errorf("level %q: %w", level, err)
		}
	}
	return unknown
}

// Resolve returns the class that applies to a level: the level's own entry
// if there is one, else the default; ok is false when neither exists.
// FLOOR is a real answer ("everybody can reach it"), distinct from none.
func (p AccessProfile) Resolve(level string) (class shared.AccessClass, ok bool) {
	if c, named := p.Levels[level]; named {
		return c, true
	}
	return p.Default, p.Default != ""
}

// Equal reports whether two profiles say the same thing; a nil and an empty
// level map are the same.
func (p AccessProfile) Equal(other AccessProfile) bool {
	if p.Default != other.Default || len(p.Levels) != len(other.Levels) {
		return false
	}
	for level, class := range p.Levels {
		if c, ok := other.Levels[level]; !ok || c != class {
			return false
		}
	}
	return true
}

// clone returns a profile that shares no map with p; an empty level map
// becomes nil.
func (p AccessProfile) clone() AccessProfile {
	out := AccessProfile{Default: p.Default}
	if len(p.Levels) > 0 {
		out.Levels = make(map[string]shared.AccessClass, len(p.Levels))
		for level, class := range p.Levels {
			out.Levels[level] = class
		}
	}
	return out
}

func isLevelKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// AccessProfile returns a copy of the aisle's access profile; the zero
// profile when none was declared (ADR-0054).
func (a *Aisle) AccessProfile() AccessProfile { return a.accessProfile.clone() }

// DeclareAccessProfile replaces the aisle's access profile and reports
// whether it changed (ADR-0054). A Decommissioned aisle refuses first
// (ErrAisleDecommissioned); an invalid profile is refused and leaves the
// aisle alone; declaring the profile the aisle already has is a no-op that
// returns changed=false. An empty profile clears the requirement.
func (a *Aisle) DeclareAccessProfile(p AccessProfile) (changed bool, err error) {
	if a.status == shared.Decommissioned {
		return false, ErrAisleDecommissioned
	}
	if err := p.Validate(); err != nil {
		return false, err
	}
	if a.accessProfile.Equal(p) {
		return false, nil
	}
	a.accessProfile = p.clone()
	return true, nil
}

// WithPersistedAccessProfile restores the access profile read from storage
// onto a rehydrated aisle without re-running the invariants. Persistence
// adapters only.
func (a *Aisle) WithPersistedAccessProfile(p AccessProfile) *Aisle {
	a.accessProfile = p.clone()
	return a
}
