// Package frames contains the oak frame templates shipped with the museum.
package frames

import "embed"

// Templates contains the portrait, landscape and square frame models.
//
//go:embed oak_frame_*.glb
var Templates embed.FS
