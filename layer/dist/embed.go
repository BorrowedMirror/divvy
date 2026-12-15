// Package dist holds Divvy's Vulkan layer once `task layer` has built it here; a build that
// skipped that embeds no layer.
package dist

import "embed"

// FS holds libdivvy_layer.so and divvy_layer.json once the layer is built.
//
//go:embed *
var FS embed.FS
