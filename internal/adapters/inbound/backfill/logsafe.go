package backfill

import (
	"strings"

	"github.com/claudioed/facility-layout/internal/application/errdesc"
)

// Use-case errors can carry stored values (a location code): strip CR and LF
// before they reach a log attribute so a crafted value cannot forge a log
// line.

// sanitizeLog strips CR and LF from s before it is logged.
func sanitizeLog(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

// sanitizeErr is sanitizeLog for an error's text ("" for a nil error).
func sanitizeErr(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeLog(errdesc.Safe(err))
}
