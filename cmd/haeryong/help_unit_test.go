package main

import (
	"bytes"
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CLI help and subcommand usage hints", Label("unit"), func() {
	It("prints grouped command help for --help, -h, help, and subcommand --help with exit 0", func() {
		for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}, {"projects", "--help"}, {"documents", "--help"}} {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), args, &stdout, &stderr)
			Expect(code).To(Equal(0))
			Expect(stderr.String()).To(BeEmpty())
			out := stdout.String()
			for _, want := range []string{
				"auth connect",
				"projects list",
				"projects register",
				"documents list",
				"drafts publish",
				"authoring open",
				"context refs",
			} {
				Expect(out).To(ContainSubstring(want))
			}
		}
	})

	It("points bare invocation to haeryong --help with exit 2", func() {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), nil, &stdout, &stderr)
		Expect(code).To(Equal(2))
		Expect(stderr.String()).To(ContainSubstring("haeryong --help"))
	})

	It("rejects incomplete or unknown projects and documents subcommands locally with exit 2 before credential or daemon lookup", func() {
		cases := []struct {
			args []string
			hint string
		}{
			{[]string{"projects"}, "use projects list or projects register --name NAME"},
			{[]string{"projects", "bogus"}, "use projects list or projects register --name NAME"},
			{[]string{"projects", "list", "extra"}, "use projects list or projects register --name NAME"},
			{[]string{"documents"}, "use documents list or documents show ID"},
			{[]string{"documents", "show"}, "use documents list or documents show ID"},
			{[]string{"documents", "bogus"}, "use documents list or documents show ID"},
		}
		for _, tc := range cases {
			var stdout, stderr bytes.Buffer
			code := run(newMemWorld().Context(), tc.args, &stdout, &stderr)
			Expect(code).To(Equal(2), "args=%v stderr=%q", tc.args, stderr.String())
			Expect(stderr.String()).To(ContainSubstring(tc.hint), "args=%v", tc.args)
		}
	})
})
