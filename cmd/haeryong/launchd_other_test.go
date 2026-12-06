//go:build !darwin

package main

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T-016-04 non-Darwin manageOSService returns exit 5 OS service management is unavailable", Label("unit"), func() {
	for _, action := range []string{"service install", "service start", "service uninstall"} {
		err := manageOSService(context.Background(), action, options{}, "", func(any) error { return nil })
		var cliErr commandError
		Expect(errors.As(err, &cliErr)).To(BeTrue())
		Expect(cliErr.code).To(Equal(5))
		Expect(cliErr.Error()).To(ContainSubstring("OS service management is unavailable"))
	}
})
