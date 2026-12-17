package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/skills"
)

var _ = It("GSKILL01 actual CLI version binds the same single embedded portable skill bytes without loading a provider", Label("integration"), func() {
	raw := wCLI(newMemWorld(), 0, "version", "--json")
	var value struct{ Data map[string]string }
	Expect(json.Unmarshal(raw, &value)).To(Succeed())
	descriptor, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	digest := sha256.Sum256(skills.Content())
	content := string(skills.Content())
	Expect(value.Data["skill"]).To(Equal("1.4.1"))
	Expect(value.Data["skill"]).To(Equal(descriptor.Version))
	Expect(value.Data["skill_sha256"]).To(Equal(hex.EncodeToString(digest[:])))
	Expect(value.Data["skill_sha256"]).To(Equal(descriptor.SHA256))
	Expect(content).NotTo(ContainSubstring("http://127.0.0.1:9270/library"))
	Expect(content).NotTo(ContainSubstring("http://127.0.0.1:9270/documents/"))
	Expect(content).To(ContainSubstring("POST /api/v1/drafts/{id}/reject"))
	Expect(content).To(ContainSubstring("Gul cockpit"))
	Expect(content).To(ContainSubstring("Mac-local-only"))
})
