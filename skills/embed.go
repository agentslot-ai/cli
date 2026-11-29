// Package skills embeds the official AgentSlot Agent Skills directory so the agentslot CLI can
// inspect and install skills without external network or git dependencies.
package skills

import "embed"

// FS holds the embedded AgentSlot skills tree under "agentslot/".
//
//go:embed agentslot
var FS embed.FS
