package shared

// AccessClass is how the locations of an aisle are reached (ADR-0054). It
// is a structural fact about the racking, like TemperatureClass, declared on
// an Aisle. The values are not ordered and none implies another: a truck
// that covers two classes lists both.
type AccessClass string

const (
	// AccessClassFloor is reached on foot from the floor: everybody can
	// reach it, so a consumer derives no requirement from it.
	AccessClassFloor AccessClass = "FLOOR"
	// AccessClassStep is reached with a step or a low platform.
	AccessClassStep AccessClass = "STEP"
	// AccessClassLiftLow is reached with a lifting truck at low height.
	AccessClassLiftLow AccessClass = "LIFT_LOW"
	// AccessClassLiftHigh is reached with a lifting truck at high height.
	AccessClassLiftHigh AccessClass = "LIFT_HIGH"
	// AccessClassVNA is a very narrow aisle, reached with a truck built for it.
	AccessClassVNA AccessClass = "VNA"
)

// ParseAccessClass validates and converts the string form by exact match.
// The empty string is NOT valid: "no class" is the absence of a declaration,
// which AccessProfile supplies, never the caller.
func ParseAccessClass(value string) (AccessClass, error) {
	switch AccessClass(value) {
	case AccessClassFloor, AccessClassStep, AccessClassLiftLow, AccessClassLiftHigh, AccessClassVNA:
		return AccessClass(value), nil
	default:
		return "", ErrUnknownAccessClass
	}
}
