package main

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T06REPORT CLI builds closed read routes without operations or generation selectors", Label("unit"), func() {
	id := "11111111-2222-4333-8444-555555555555"
	for _, v := range []struct{ verb, resource string }{{"report", "maintenance-report"}, {"members", "members"}, {"items", "items"}} {
		o := options{command: []string{"scan", v.verb, id}, flags: map[string]string{"credential": "owner", "client-dir": "private"}}
		r, e := maintenanceReadCLIInput(o)
		Expect(e).NotTo(HaveOccurred())
		Expect(r).To(Equal("/api/v1/jobs/" + id + "/" + v.resource))
		if v.verb != "report" {
			o.flags["cursor"] = "opaque+cursor"
			r, e = maintenanceReadCLIInput(o)
			Expect(e).NotTo(HaveOccurred())
			Expect(r).To(ContainSubstring("cursor=opaque%2Bcursor"))
		}
	}
	valid := options{command: []string{"scan", "members", id}, flags: map[string]string{"impact": "reviewed"}}
	r, e := maintenanceReadCLIInput(valid)
	Expect(e).NotTo(HaveOccurred())
	Expect(r).To(HaveSuffix("/members?impact=reviewed"))
	for _, o := range []options{{command: []string{"scan", "report", id}, flags: map[string]string{"cursor": "x"}}, {command: []string{"scan", "items", id}, flags: map[string]string{"impact": "reviewed"}}, {command: []string{"scan", "members", id}, flags: map[string]string{"impact": "all"}}, {command: []string{"scan", "members", "bad"}}, {command: []string{"scan", "members", id}, flags: map[string]string{"operation-id": id}}} {
		_, e := maintenanceReadCLIInput(o)
		Expect(e).To(HaveOccurred())
	}
})
