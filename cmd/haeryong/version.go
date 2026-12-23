package main

import (
	"runtime"
	"strconv"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

// Release packaging sets these through the linker.
var binaryVersion = "development"
var sourceRevision = "unrecorded"

func emitVersion(emit func(any) error) error {
	owned, err := skills.Owned()
	if err != nil {
		return err
	}
	decl := codex.Declaration()
	return emit(map[string]string{
		"binary": binaryVersion, "source_revision": sourceRevision,
		"target": runtime.GOOS + "/" + runtime.GOARCH, "go": runtime.Version(),
		"local_control_api": service.APIVersion, "product_api": domain.ProductAPIVersion,
		"package": "1.0", "sqlite_schema_revision": strconv.Itoa(sqlite.SchemaRevision),
		"skill": owned.Version, "skill_sha256": owned.SHA256, "codex_version": decl.Version,
		"codex_darwin_arm64_sha256": codex.DarwinARM64SHA,
	})
}
