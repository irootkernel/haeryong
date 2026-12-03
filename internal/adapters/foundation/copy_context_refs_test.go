package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
)

var _ = It("T-014-05-07 verifies a rev 30 format-1 export and rejects explicit null refs", Label("unit"), func() {
	root := GinkgoT().TempDir()
	payload := filepath.Join(root, "payload")
	Expect(os.Mkdir(payload, 0700)).To(Succeed())
	const id = "00000000-0000-4000-8000-000000000001"
	inventory := "versions/" + id + "/inventory.jsonl"
	Expect(os.MkdirAll(filepath.Dir(filepath.Join(root, inventory)), 0700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(root, inventory), nil, 0600)).To(Succeed())
	index := filepath.Join(root, "export-index.json")
	for _, fields := range []string{"", `"context_refs":[],`, `"context_refs":null,`} {
		raw := fmt.Sprintf(`{"format_version":1,"library_id":"%[1]s","versions":[{%[2]s"document_id":"%[1]s","version_id":"%[1]s","payload_sha256":"%[3]s","manifest_sha256":"%[3]s","payload_root":".","inventory_path":"%[4]s","metadata_root":null}]}`, id, fields, app.EmptyInventorySHA256, inventory)
		Expect(os.WriteFile(index, []byte(raw), 0600)).To(Succeed())
		out, err := VerifyExport(context.Background(), payload, index)
		if fields == `"context_refs":null,` {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
			Expect(out["valid"]).To(BeTrue())
		}
	}
})
