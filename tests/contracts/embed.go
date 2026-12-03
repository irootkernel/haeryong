// Package contracts embeds the checked-in Aquarium discovery documents.
package contracts

import _ "embed"

//go:embed schema.json
var Schema string

//go:embed operation-manifest.json
var OperationManifest string
