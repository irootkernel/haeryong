package main

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
)

// G9: the seal wait has no time quota; a recorded error, abandonment or a
// stopped upload ends it at once.
var _ = It("TestActualCLIExpectationSealWaitEndsOnlyOnOutcome", Label("unit"), func() {
	states := func(sequence ...importer.UploadDetail) (func() (importer.UploadDetail, error), *int) {
		calls := 0
		return func() (importer.UploadDetail, error) {
			detail := sequence[len(sequence)-1]
			if calls < len(sequence) {
				detail = sequence[calls]
			}
			calls++
			return detail, nil
		}, &calls
	}
	sealing := importer.UploadDetail{}
	sealing.State = "sealing"
	sealed := importer.UploadDetail{}
	sealed.State = "sealed"
	// A slow seal keeps waiting far beyond any round count.
	long := make([]importer.UploadDetail, 0, 1001)
	for i := 0; i < 1000; i++ {
		long = append(long, sealing)
	}
	fetch, calls := states(append(long, sealed)...)
	Expect(pollUploadUntilSealed(context.Background(), fetch, time.Microsecond)).To(Succeed())
	Expect(*calls).To(Equal(1001))

	message := "worker exploded"
	failed := importer.UploadDetail{}
	failed.State = "open"
	failed.Error = &message
	fetch, calls = states(failed)
	err := pollUploadUntilSealed(context.Background(), fetch, time.Microsecond)
	Expect(err).To(MatchError(ContainSubstring("worker exploded")))
	Expect(*calls).To(Equal(1))

	stopped := importer.UploadDetail{}
	stopped.State = "open"
	fetch, calls = states(stopped)
	err = pollUploadUntilSealed(context.Background(), fetch, time.Microsecond)
	Expect(err).To(MatchError(ContainSubstring("explicit resume")))
	Expect(*calls).To(Equal(1), "a stopped upload ends the wait at once")

	abandoned := importer.UploadDetail{}
	abandoned.State = "abandoned"
	fetch, _ = states(abandoned)
	Expect(pollUploadUntilSealed(context.Background(), fetch, time.Microsecond)).To(MatchError(ContainSubstring("abandoned")))
})
