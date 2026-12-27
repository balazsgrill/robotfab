package schemas

import "embed"

// FS embeds the versioned robotfab JSON Schemas so the binary can validate
// artifacts headlessly from any working directory.
//
//go:embed v0.1/*.schema.json
var FS embed.FS
