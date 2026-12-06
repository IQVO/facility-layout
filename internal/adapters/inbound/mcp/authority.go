package mcp

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Agentic Standard v2 (AS-1, ADR-0050): every tool this server registers
// declares exactly one authority level in its Meta under authorityMetaKey.
// The levels are the strings L1..L4: L1 reads facts, L2 is a read-only
// recommendation, L3 mutates state, L4 is an autonomous write with no human
// gate. facility-layout is a read-only Open Host Service (ADR-0007): every
// tool reads the map and none recommends, so only L1 is declared as a
// constant — the repo's unused checker fails on dead ones.
const (
	// authorityMetaKey is the tools/list _meta key carrying a tool's level.
	authorityMetaKey = "com.warehouse/authority"
	// authorityL1 reads facts and changes nothing.
	authorityL1 = "L1"
)

// readAuthorityMeta is the Meta a read tool registers to declare level L1.
// The level is a declaration for callers and reviewers, not access control:
// the surface stays unauthenticated like REST (ADR-0015). It takes no level
// argument because L1 is the only level in use (unparam); a future L2/L3 tool
// adds its own constant and helper next to it.
func readAuthorityMeta() mcp.Meta { return mcp.Meta{authorityMetaKey: authorityL1} }
