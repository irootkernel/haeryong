package scan

import (
	"context"
	"errors"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/domain"
)

type fakeGitVerifier struct {
	commits map[string]bool
	refs    map[string]string
	calls   []string
}

func (f *fakeGitVerifier) CommitExists(_ context.Context, rootPath, rev string) bool {
	f.calls = append(f.calls, "exists:"+rootPath+":"+rev)
	return f.commits[rootPath+":"+rev]
}

func (f *fakeGitVerifier) ResolveRef(_ context.Context, rootPath, ref string) (string, error) {
	f.calls = append(f.calls, "resolve:"+rootPath+":"+ref)
	if sha, ok := f.refs[rootPath+":"+ref]; ok {
		return sha, nil
	}
	return "", errors.New("ref not found")
}

var _ = Describe("GitVerifier DI seam", Label("unit"), func() {
	It("verifies pinned bound targets through fake GitVerifier with zero os/exec calls", func() {
		revOK := strings.Repeat("a", 40)
		revMissing := strings.Repeat("b", 40)
		git := &fakeGitVerifier{
			commits: map[string]bool{"/mem/repo:" + revOK: true},
		}
		prep := preparedVersionSources{
			ProjectID:      "proj-1",
			VersionID:      "ver-1",
			SelectedMode:   "pinned",
			BoundTargetSet: &domain.TargetSet{ID: "ts-1"},
			BoundSelection: &domain.ScanSourceSelector{},
			Mappings:       []source.Mapping{{SourceID: "src-1", Kind: "git", RootPath: "/mem/repo"}},
			BoundTargets: []domain.ScanSourceTarget{
				{SourceID: "src-1", Kind: "git", Availability: "available", BytesOrigin: "approved_source", ResolvedRevision: revOK},
				{SourceID: "src-1", Kind: "git", Availability: "available", BytesOrigin: "approved_source", ResolvedRevision: revMissing},
			},
			Git: git,
		}

		dec, _, err := resolvePreparedVersionSources(context.Background(), prep, "2026-12-22T00:00:00Z")
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Targets[0].Availability).To(Equal("available"))
		Expect(dec.Targets[1].Availability).To(Equal("unavailable"))
		Expect(dec.Targets[1].Reason).To(Equal("revision_unavailable"))
		Expect(git.calls).To(Equal([]string{
			"exists:/mem/repo:" + revOK,
			"exists:/mem/repo:" + revMissing,
		}))
	})

	It("resolves current Git refs and flags reassessment via fake GitVerifier", func() {
		oldSHA := strings.Repeat("1", 40)
		newSHA := strings.Repeat("2", 40)
		git := &fakeGitVerifier{
			refs: map[string]string{"/mem/repo:main": newSHA},
		}
		prep := preparedVersionSources{
			ProjectID: "proj-1",
			VersionID: "ver-1",
			Mappings:  []source.Mapping{{SourceID: "src-1", Kind: "git", RepoID: "repo-1", RootPath: "/mem/repo"}},
			Git:       git,
		}

		var target domain.ScanSourceTarget
		resolveCurrentTarget(context.Background(), prep, "src-1", "git", "repo-1", oldSHA, "", "", "", "main", "", &target)
		Expect(target.Availability).To(Equal("available"))
		Expect(target.ResolvedRevision).To(Equal(newSHA))
		Expect(target.ReassessmentNeeded).To(BeTrue())

		var missing domain.ScanSourceTarget
		resolveCurrentTarget(context.Background(), prep, "src-1", "git", "repo-1", oldSHA, "", "", "", "absent", "", &missing)
		Expect(missing.Availability).To(Equal("unavailable"))
		Expect(missing.Reason).To(Equal("revision_unavailable"))
	})

	It("propagates scan.Service.Git through resolveVersionSources instead of osGitVerifier", func() {
		rev := strings.Repeat("c", 40)
		git := &fakeGitVerifier{
			commits: map[string]bool{"/mem/svc-repo:" + rev: true},
		}
		svc := &Service{Git: git}
		prep := preparedVersionSources{
			ProjectID:      "proj-1",
			VersionID:      "ver-1",
			SelectedMode:   "pinned",
			BoundTargetSet: &domain.TargetSet{ID: "ts-svc"},
			BoundSelection: &domain.ScanSourceSelector{},
			Mappings:       []source.Mapping{{SourceID: "src-1", Kind: "git", RootPath: "/mem/svc-repo"}},
			BoundTargets: []domain.ScanSourceTarget{
				{SourceID: "src-1", Kind: "git", Availability: "available", BytesOrigin: "approved_source", ResolvedRevision: rev},
			},
		}

		dec, _, err := svc.resolveVersionSources(context.Background(), prep, "2026-12-22T00:00:00Z")
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Targets[0].Availability).To(Equal("available"))
		Expect(git.calls).To(Equal([]string{"exists:/mem/svc-repo:" + rev}))
	})
})
