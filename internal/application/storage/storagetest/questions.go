package storagetest

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"sort"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// QuestionMemory holds durable saved questions and answers in MemoryStore.
type QuestionMemory struct {
	Questions map[string]domain.Question
	ByJob     map[string]string
	Answers   map[string]domain.QuestionAnswer
}

func newQuestionMemory() QuestionMemory {
	return QuestionMemory{
		Questions: map[string]domain.Question{},
		ByJob:     map[string]string{},
		Answers:   map[string]domain.QuestionAnswer{},
	}
}

func (m *QuestionMemory) clone() QuestionMemory {
	return QuestionMemory{
		Questions: maps.Clone(m.Questions),
		ByJob:     maps.Clone(m.ByJob),
		Answers:   maps.Clone(m.Answers),
	}
}

func (t *memoryTx) Question(id string) (domain.Question, error) {
	q, ok := t.s.Questions.Questions[id]
	if !ok {
		return domain.Question{}, domain.ErrNotFound
	}
	return q, nil
}

func (t *memoryTx) QuestionByJob(id string) (domain.Question, error) {
	qid, ok := t.s.Questions.ByJob[id]
	if !ok {
		return domain.Question{}, domain.ErrNotFound
	}
	return t.Question(qid)
}

func (t *memoryTx) CreateQuestion(q domain.Question) error {
	j, e := t.Job(q.JobID)
	if e != nil {
		return e
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil || scope.Invocation == nil || scope.Invocation.Question == nil || scope.Invocation.Generation != nil || scope.Invocation.Question.QuestionID != q.ID || scope.PrincipalID != q.OwnerID || j.Kind != "question" || j.State != "queued" || j.CancelRequested || q.PreparedAnswer != nil || len(q.RequestHash) != 64 || len(q.Text.Hash) != 64 {
		return domain.ErrInvalidTarget
	}
	v, e := t.PublishedVersion(q.VersionID)
	if e != nil {
		return e
	}
	d, e := t.Document(v.DocumentID)
	if e != nil {
		return e
	}
	if d.ID != q.DocumentID || d.ProjectID != q.ProjectID {
		return domain.ErrInvalidTarget
	}
	if _, exists := t.s.Questions.Questions[q.ID]; exists {
		return domain.ErrConflict
	}
	t.s.Questions.Questions[q.ID] = q
	t.s.Questions.ByJob[q.JobID] = q.ID
	objects, e := app.ProviderInputObjects(t, scope)
	if e != nil {
		return e
	}
	for _, object := range objects {
		if e = t.Adopt(domain.Reference{Kind: "question", ID: q.ID, Hash: object.Hash}, ""); e != nil {
			return e
		}
		if e = t.AcquirePin(domain.Pin{ID: "question:" + q.ID + ":" + object.Hash, Kind: "question", OwnerID: q.ID, Hash: object.Hash}); e != nil {
			return e
		}
	}
	payload, _ := json.Marshal(map[string]string{"question_id": q.ID, "version_id": q.VersionID})
	return t.AppendEvent("question", q.ID, "question.created", 1, payload)
}

func (t *memoryTx) Questions(owner, version, afterCreated, afterID string, limit int) ([]domain.Question, error) {
	all := make([]domain.Question, 0)
	for _, q := range t.s.Questions.Questions {
		if q.OwnerID != owner || q.VersionID != version {
			continue
		}
		if q.CreatedAt > afterCreated || (q.CreatedAt == afterCreated && q.ID > afterID) {
			all = append(all, q)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt != all[j].CreatedAt {
			return all[i].CreatedAt < all[j].CreatedAt
		}
		return all[i].ID < all[j].ID
	})
	max := clampBatch(limit)
	if len(all) > max {
		all = all[:max]
	}
	return all, nil
}

func (t *memoryTx) AdmitQuestion(next domain.Job) error {
	old, e := t.Job(next.ID)
	if e != nil {
		return e
	}
	q, e := t.QuestionByJob(next.ID)
	if e != nil {
		return e
	}
	if old.Kind != "question" || old.State != "paused" || old.Error != "source_capture_pending" || old.CancelRequested || q.AdmissionReady || old.AttemptGeneration != next.AttemptGeneration {
		return domain.ErrStaleWorker
	}
	before, after := old, next
	before.Scope, after.Scope = nil, nil
	before.Permissions, after.Permissions = nil, nil
	if !reflect.DeepEqual(before, after) {
		return domain.ErrInvalidTarget
	}
	attempts, e := t.ProviderAttempts(next.ID)
	if e != nil {
		return e
	}
	if len(attempts) != 0 {
		return domain.ErrReconciliation
	}
	var scope domain.ProviderScope
	if json.Unmarshal(next.Scope, &scope) != nil || scope.Invocation == nil || scope.Invocation.Question == nil || scope.Invocation.Question.QuestionID != q.ID || len(scope.RequestSHA) != 64 {
		return domain.ErrInvalidTarget
	}
	if e = app.AuthorizeQuestion(t, scope); e != nil {
		return e
	}
	q.AdmissionReady = true
	t.s.Questions.Questions[q.ID] = q
	cur := t.s.Ops.Jobs[next.ID]
	cur.Scope = append([]byte(nil), next.Scope...)
	cur.Permissions = maps.Clone(next.Permissions)
	cur.State = "queued"
	cur.Error = ""
	cur.Revision++
	t.s.Ops.Jobs[next.ID] = cur
	return t.jobUpdated(next.ID)
}

func (t *memoryTx) QuestionCaptureUnavailable(id string, limitations []domain.QuestionLimitation) error {
	j, e := t.Job(id)
	if e != nil {
		return e
	}
	q, e := t.QuestionByJob(id)
	if e != nil {
		return e
	}
	if j.Kind != "question" || j.State != "paused" || j.Error != "source_capture_pending" || j.CancelRequested || q.AdmissionReady {
		return domain.ErrStaleWorker
	}
	q.Limitations = append([]domain.QuestionLimitation(nil), limitations...)
	t.s.Questions.Questions[q.ID] = q
	return t.PauseProviderJob(id, "source_capture_unavailable")
}

func (t *memoryTx) PrepareQuestionAnswer(id string, answer domain.QuestionAnswer) error {
	q, e := t.Question(id)
	if e != nil {
		return e
	}
	if answer.QuestionID != id || (answer.State != "final" && answer.State != "partial") {
		return domain.ErrInvalidTarget
	}
	a, e := t.ProviderAttempt(answer.AttemptID)
	if e != nil {
		return e
	}
	if a.JobID != q.JobID || a.State != "result_saved" {
		return domain.ErrStaleWorker
	}
	if q.PreparedAnswer != nil {
		if reflect.DeepEqual(*q.PreparedAnswer, answer) {
			return nil
		}
		return domain.ErrConflict
	}
	object, e := t.Object(answer.Body.Hash)
	if e != nil {
		return e
	}
	if object.State != "ready" || object.Size != answer.Body.Size {
		return domain.ErrContentIntegrity
	}
	if e = t.AcquirePin(domain.Pin{ID: "question-answer-prepare:" + q.ID, Kind: "question_answer_prepare", OwnerID: q.ID, Hash: object.Hash}); e != nil {
		return e
	}
	copyAns := answer
	q.PreparedAnswer = &copyAns
	t.s.Questions.Questions[q.ID] = q
	return nil
}

func (t *memoryTx) QuestionAnswer(id string) (domain.QuestionAnswer, error) {
	a, ok := t.s.Questions.Answers[id]
	if !ok {
		return domain.QuestionAnswer{}, domain.ErrNotFound
	}
	return a, nil
}

func (t *memoryTx) QuestionAnswerForAttempt(attempt, state string) (domain.QuestionAnswer, error) {
	for _, a := range t.s.Questions.Answers {
		if a.AttemptID == attempt && a.State == state {
			return a, nil
		}
	}
	return domain.QuestionAnswer{}, domain.ErrNotFound
}

func (t *memoryTx) PutQuestionAnswer(answer domain.QuestionAnswer) error {
	old, e := t.QuestionAnswerForAttempt(answer.AttemptID, answer.State)
	if e == nil {
		if reflect.DeepEqual(old, answer) {
			return nil
		}
		return domain.ErrConflict
	}
	if !errors.Is(e, domain.ErrNotFound) {
		return e
	}
	q, e := t.Question(answer.QuestionID)
	if e != nil {
		return e
	}
	a, e := t.ProviderAttempt(answer.AttemptID)
	if e != nil {
		return e
	}
	if a.JobID != q.JobID || a.State != "result_saved" || answer.ID == "" || answer.CreatedAt == "" || (answer.State != "final" && answer.State != "partial" && answer.State != "error") {
		return domain.ErrInvalidTarget
	}
	object, e := t.Object(answer.Body.Hash)
	if e != nil {
		return e
	}
	if object.State != "ready" || object.Size != answer.Body.Size {
		return domain.ErrContentIntegrity
	}
	t.s.Questions.Answers[answer.ID] = answer
	if e = t.Adopt(domain.Reference{Kind: "answer", ID: answer.ID, Hash: object.Hash}, ""); e != nil {
		return e
	}
	if e = t.AcquirePin(domain.Pin{ID: "answer:" + answer.ID, Kind: "answer", OwnerID: answer.ID, Hash: object.Hash}); e != nil {
		return e
	}
	payload, _ := json.Marshal(map[string]string{"question_id": q.ID, "answer_id": answer.ID, "state": answer.State})
	return t.AppendEvent("question", q.ID, "answer.saved", 1, payload)
}

func (t *memoryTx) QuestionAnswers(question, afterCreated, afterID string, limit int) ([]domain.QuestionAnswer, error) {
	all := make([]domain.QuestionAnswer, 0)
	for _, a := range t.s.Questions.Answers {
		if a.QuestionID != question {
			continue
		}
		if a.CreatedAt > afterCreated || (a.CreatedAt == afterCreated && a.ID > afterID) {
			all = append(all, a)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CreatedAt != all[j].CreatedAt {
			return all[i].CreatedAt < all[j].CreatedAt
		}
		return all[i].ID < all[j].ID
	})
	max := clampBatch(limit)
	if len(all) > max {
		all = all[:max]
	}
	return all, nil
}

func (t *memoryTx) LatestCompletedAnswer(question string) (*domain.QuestionAnswer, error) {
	var best *domain.QuestionAnswer
	for _, a := range t.s.Questions.Answers {
		if a.QuestionID != question || a.State != "final" {
			continue
		}
		if best == nil || a.CreatedAt > best.CreatedAt || (a.CreatedAt == best.CreatedAt && a.ID > best.ID) {
			c := a
			best = &c
		}
	}
	return best, nil
}
