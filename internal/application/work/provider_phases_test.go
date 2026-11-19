package work

import (
	"encoding/json"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type sendCapacityDiagnosticTx struct {
	app.WriteTx
	config string
	runs   map[string]domain.ScanRun
}

func (tx sendCapacityDiagnosticTx) Configuration() (domain.Configuration, error) {
	return domain.Configuration{Value: json.RawMessage(tx.config)}, nil
}

func (tx sendCapacityDiagnosticTx) ScanRun(id string) (domain.ScanRun, error) {
	run, ok := tx.runs[id]
	if !ok {
		return domain.ScanRun{}, domain.ErrNotFound
	}
	return run, nil
}

func sendCapacityDiagnosticRun(id, project string) domain.ScanRun {
	return domain.ScanRun{
		JobID:           id,
		RequestedScope:  domain.ScanRequestedScope{ProjectIDs: []string{project}},
		EffectivePolicy: domain.ScanPolicySnapshot{MaxConcurrentAIJobs: 2},
	}
}

var _ = It("T00903 an unclosed unsent provider keeps its automatic slot after a cap downshift", Label("unit"), func() {
	a := &providerPhase{jobID: "first", lane: laneAutomatic, scanJobID: "a", projectIDs: []string{"project-a"}, unsentDone: true, undrained: true, collected: true}
	b := &providerPhase{jobID: "second", lane: laneAutomatic, scanJobID: "b", projectIDs: []string{"project-b"}}
	p := &ProviderCoordinator{active: map[string]*providerPhase{"first": a, "second": b}, order: []string{"first", "second"}}
	tx := sendCapacityDiagnosticTx{
		config: `{"maintenance":{"max_concurrent_ai_jobs":1}}`,
		runs:   map[string]domain.ScanRun{"a": sendCapacityDiagnosticRun("a", "project-a"), "b": sendCapacityDiagnosticRun("b", "project-b")},
	}
	Expect(p.checkAutomaticSendCapacity(tx, b)).To(MatchError(errCapacityDeferred))
	Expect(b.sent).To(BeFalse())
})

var _ = It("T00903 a blocked reservation in one scan leaves a legal spare slot for another scan", Label("unit"), func() {
	a := &providerPhase{jobID: "sent-a", lane: laneAutomatic, scanJobID: "a", projectIDs: []string{"project-a"}, sent: true}
	waiting := &providerPhase{jobID: "waiting-a", lane: laneAutomatic, scanJobID: "a", projectIDs: []string{"project-a"}}
	b := &providerPhase{jobID: "request-b", lane: laneAutomatic, scanJobID: "b", projectIDs: []string{"project-b"}}
	p := &ProviderCoordinator{active: map[string]*providerPhase{"sent-a": a, "waiting-a": waiting, "request-b": b}, order: []string{"sent-a", "waiting-a", "request-b"}}
	tx := sendCapacityDiagnosticTx{
		config: `{"maintenance":{"max_concurrent_ai_jobs":2},"projects":{"project-a":{"maintenance":{"max_concurrent_ai_jobs":1}}}}`,
		runs:   map[string]domain.ScanRun{"a": sendCapacityDiagnosticRun("a", "project-a"), "b": sendCapacityDiagnosticRun("b", "project-b")},
	}
	Expect(p.checkAutomaticSendCapacity(tx, b)).To(Succeed())
	Expect(b.sent).To(BeTrue())
	Expect(waiting.sent).To(BeFalse())
})

var _ = It("T00903 proven unsent local transport closure frees the next beforeSend", Label("unit"), func() {
	closed := &providerPhase{jobID: "finished-but-uncollected", lane: laneAutomatic, scanJobID: "a", projectIDs: []string{"project-a"}, unsentDone: true, unsentLocalClosed: true}
	b := &providerPhase{jobID: "second", lane: laneAutomatic, scanJobID: "b", projectIDs: []string{"project-b"}}
	p := &ProviderCoordinator{active: map[string]*providerPhase{"first": closed, "second": b}, order: []string{"first", "second"}}
	tx := sendCapacityDiagnosticTx{
		config: `{"maintenance":{"max_concurrent_ai_jobs":1}}`,
		runs:   map[string]domain.ScanRun{"a": sendCapacityDiagnosticRun("a", "project-a"), "b": sendCapacityDiagnosticRun("b", "project-b")},
	}
	Expect(p.checkAutomaticSendCapacity(tx, b)).To(Succeed())
	Expect(b.sent).To(BeTrue())
})
