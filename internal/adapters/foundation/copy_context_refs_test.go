package foundation

import (
	"context"
	"fmt"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = It("T-014-05-07 verifies a rev 30 format-1 export and rejects explicit null refs", Label("unit"), func() {
	fsys := memfs.New()
	root := "/export-root"
	payload := path.Join(root, "payload")
	Expect(fsys.MkdirAll(payload, 0700)).To(Succeed())
	const id = "00000000-0000-4000-8000-000000000001"
	inventory := "versions/" + id + "/inventory.jsonl"
	Expect(fsys.MkdirAll(path.Dir(path.Join(root, inventory)), 0700)).To(Succeed())
	Expect(fsys.WriteFile(path.Join(root, inventory), nil, 0600)).To(Succeed())
	index := path.Join(root, "export-index.json")
	for _, fields := range []string{"", `"context_refs":[],`, `"context_refs":null,`} {
		raw := fmt.Sprintf(`{"format_version":1,"library_id":"%[1]s","versions":[{%[2]s"document_id":"%[1]s","version_id":"%[1]s","payload_sha256":"%[3]s","manifest_sha256":"%[3]s","payload_root":".","inventory_path":"%[4]s","metadata_root":null}]}`, id, fields, app.EmptyInventorySHA256, inventory)
		Expect(fsys.WriteFile(index, []byte(raw), 0600)).To(Succeed())
		out, err := VerifyExportFS(context.Background(), memExportFS{fs: fsys}, payload, index)
		if fields == `"context_refs":null,` {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
			Expect(out["valid"]).To(BeTrue())
		}
	}
})
