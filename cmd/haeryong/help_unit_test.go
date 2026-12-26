package main

import (
	"bytes"
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("CLI help and subcommand usage hints", Label("unit"), func() {
	It("prints grouped command help for --help, -h, help, and subcommand --help with exit 0", func() {
		for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}, {"projects", "--help"}} {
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
})
