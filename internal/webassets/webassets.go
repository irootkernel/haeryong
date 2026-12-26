// Package webassets embeds only the unprivileged renderer loader script served
// at /__haeryong/loader.js. Trusted web shell and screen assets were detached
// from the headless binary in TASK-015-02 (EPIC-015).
package webassets

import "embed"

//go:embed dist/renderer/loader.js
var embedded embed.FS

// RendererLoader returns the separately bundled, unprivileged page integration.
func RendererLoader() ([]byte, error) {
	return embedded.ReadFile("dist/renderer/loader.js")
}
