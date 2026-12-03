package aiworkflows_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/generation"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

// This is an offline native-protocol peer, not a model or live provider. The
// production Codex adapter still performs skill discovery, explicit skill input,
// fresh native packaging, positive drain and complete directory ZIP capture.
func oldGuidancePeer(w *world, expectedSHA string) (*codex.Driver, string) {
	root := GinkgoT().TempDir()
	root, e := filepath.EvalSymlinks(root)
	Expect(e).NotTo(HaveOccurred())
	binary := filepath.Join(root, "controlled-old-guidance")
	script := `#!/usr/bin/env python3
import sys,json,os,hashlib
expected=EXPECTED
if '--version' in sys.argv:print('codex-cli 0.164.0');sys.exit(0)
cwd=None
def send(v):sys.stdout.write(json.dumps(v)+'\n');sys.stdout.flush()
def full():return {'id':'old-turn','status':'completed','itemsView':'full','items':[{'type':'agentMessage','phase':'final_answer','text':'Offline historical guidance fixture complete.'}]}
for line in sys.stdin:
 r=json.loads(line);m=r['method'];p=r.get('params',{});v={}
 assert 'AQUARIUM_CONTEXT' not in os.environ
 if m=='initialized':continue
 if m=='initialize':v={'userAgent':'controlled-offline-guidance'}
 if m=='account/read':v={'requiresOpenaiAuth':True,'account':{'type':'chatgpt'}}
 if m=='config/read':v={'config':{}}
 if m=='account/rateLimits/read':v={'ordinaryUsageAllowed':None}
 if m=='model/list':v={'data':[{'model':'controlled-model'}],'nextCursor':None}
 if m=='thread/start':
  cwd=p['cwd']
  assert p['sandbox']=='workspace-write' and p['approvalPolicy']=='never'
  v={'approvalPolicy':'never','cwd':cwd,'model':'controlled-model','modelProvider':'openai','sandbox':{'type':'workspaceWrite','networkAccess':False},'thread':{'id':'old-thread'}}
 if m=='skills/list':
  path=os.path.join(cwd,'.agents','skills','use-haeryong','SKILL.md')
  assert hashlib.sha256(open(path,'rb').read()).hexdigest()==expected
  v={'data':[{'cwd':cwd,'skills':[{'name':'use-haeryong','path':path,'enabled':True}],'errors':[]}]}
 if m=='turn/start':
  assert p['sandboxPolicy']=={'type':'workspaceWrite','writableRoots':[cwd],'networkAccess':False,'excludeTmpdirEnvVar':True,'excludeSlashTmp':True}
  skill=[x for x in p['input'] if x['type']=='skill']
  assert len(skill)==1 and skill[0]['path']==os.path.join(cwd,'.agents','skills','use-haeryong','SKILL.md')
  contexts=[]
  for part in p['input']:
   if part['type']=='text':
    try:value=json.loads(part['text'])
    except (ValueError,TypeError):continue
    if isinstance(value,dict) and value.get('consumer')=='managed-generation':contexts.append(value)
  assert len(contexts)==1 and contexts[0]['skill_version']=='1.0.0' and contexts[0]['skill_sha256']==expected
  assert 'document_purpose' not in contexts[0]
  assert 'aq:gaori:run:skill-upgrade' not in json.dumps(p)
  with open(sys.argv[0]+'.execute-count','a') as f:f.write('execute\n')
  out=os.path.join(cwd,'result');os.makedirs(os.path.join(out,'nested'));os.makedirs(os.path.join(out,'empty'))
  files={'read.html':b'<a href="nested/next.html">next</a><section id="runtime-choice">controlled</section><script src="app.js"></script>','nested/next.html':b'<a href="../read.html">back</a>','app.js':b'globalThis.controlled=true','blob.bin':bytes([0,255,128,10])}
  for path,body in files.items():
   with open(os.path.join(out,path),'wb') as f:f.write(body)
  send({'id':r['id'],'result':{'turn':{'id':'old-turn','status':'inProgress','items':[]}}})
  send({'method':'turn/completed','params':{'threadId':'old-thread','turn':full()}})
  continue
 if m=='thread/turns/list':
  turn=full();turn['itemsView']=p['itemsView']
  if p['itemsView']=='notLoaded':turn.pop('items',None)
  v={'data':[turn],'nextCursor':None}
 send({'id':r['id'],'result':v})
`
	encoded, e := json.Marshal(expectedSHA)
	Expect(e).NotTo(HaveOccurred())
	script = strings.Replace(script, "EXPECTED", string(encoded), 1)
	Expect(os.WriteFile(binary, []byte(script), 0700)).To(Succeed())
	driver := codex.New(w.store, w.store, root)
	driver.Binary = binary
	sum := sha256.Sum256([]byte(script))
	driver.BinarySHA = hex.EncodeToString(sum[:])
	return driver, binary + ".execute-count"
}

func generationScope(w *world, job string) domain.ProviderScope {
	j, e := w.store.Job(w.ctx, job)
	Expect(e).NotTo(HaveOccurred())
	var scope domain.ProviderScope
	Expect(json.Unmarshal(j.Scope, &scope)).To(Succeed())
	Expect(scope.Invocation).NotTo(BeNil())
	Expect(scope.Invocation.Generation).NotTo(BeNil())
	return scope
}

var _ = It("T011SK01 an actually admitted 1.0.0 job keeps exact native guidance after package upgrade and completes saved bytes without Execute", Label("persistence"), func() {
	// Exact original repository-owned v1.0.0 bytes, retained solely as historical
	// test input. This is not another discoverable/current product skill.
	oldBytes, e := os.ReadFile("testdata/use-haeryong-1.0.0.txt")
	Expect(e).NotTo(HaveOccurred())
	oldSum := sha256.Sum256(oldBytes)
	oldSHA := hex.EncodeToString(oldSum[:])
	Expect(oldSHA).To(Equal("8f2bb2069b74f81815e3795328a47f09fe54530a4d91326d9fe149d154356092"))
	oldRoot := filepath.Join(GinkgoT().TempDir(), oldSHA, "use-haeryong")
	Expect(os.MkdirAll(oldRoot, 0700)).To(Succeed())
	oldPath := filepath.Join(oldRoot, "SKILL.md")
	Expect(os.WriteFile(oldPath, oldBytes, 0600)).To(Succeed())
	old := domain.GenerationInvocation{SkillPath: oldPath, SkillSHA: oldSHA, SkillVersion: "1.0.0"}
	w := &world{ctx: context.Background(), selection: service.Selection{Profile: "guidance-upgrade", DataDir: filepath.Join(GinkgoT().TempDir(), "library")}}
	_, e = service.Initialize(w.selection)
	Expect(e).NotTo(HaveOccurred())
	w.openWithSkill(&old)
	DeferCleanup(w.close)
	w.bootstrap()
	project := w.project("historical guidance")
	request := generation.Request{ContextRefs: contextrefs.Refs{"aq:gaori:run:skill-upgrade"}, ProjectID: project, DocumentPresent: true, Intent: "publish", Prompt: "Retain this ordinary full directory without inventing source evidence.", ProviderID: "codex"}
	key := id()
	accepted, e := w.generation.Start(w.ctx, w.owner, key, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(accepted.Status).To(Equal(202))
	job := field(accepted, "job_id")
	before := generationScope(w, job)
	Expect(*before.Invocation.Generation).To(Equal(domain.GenerationInvocation{SkillPath: oldPath, SkillSHA: oldSHA, SkillVersion: "1.0.0", Intent: "publish"}))

	GinkgoT().Setenv(contextrefs.Env, "provider-child-isolation-marker")
	driver, countPath := oldGuidancePeer(w, oldSHA)
	first := w.coordinator(driver)
	preparationFailure := errors.New("controlled saved-result interruption before importer preparation")
	first.Prepare = func(context.Context, domain.ProviderAttempt) error { return preparationFailure }
	Expect(first.Process(w.ctx, job)).To(MatchError(preparationFailure))
	Expect(errors.Is(first.StopProviders(), preparationFailure)).To(BeTrue())
	saved := attempt(w, job)
	Expect(saved.State).To(Equal("result_saved"))
	Expect(saved.ResultHash).NotTo(BeEmpty())
	Expect(saved.Transport).NotTo(BeNil())
	Expect(saved.Transport.Generation).NotTo(BeNil())
	native := *saved.Transport.Generation
	Expect(native.SkillVersion).To(Equal(old.SkillVersion))
	Expect(native.SkillSHA).To(Equal(old.SkillSHA))
	Expect(native.AdmittedSkillPath).To(Equal(oldPath))
	Expect(native.NativeSkillPath).NotTo(Equal(oldPath))
	Expect(native.SkillDiscovered).To(BeTrue())
	Expect(native.SkillInputAcknowledged).To(BeTrue())
	Expect(saved.Transport.LocalClosed).To(BeTrue())
	Expect(saved.Transport.Disclosure).To(BeEmpty())
	_, inputs := typedAttemptSnapshot(w, job)
	Expect(inputs[saved.ID]).To(BeEmpty())
	nativeBytes, e := os.ReadFile(native.NativeSkillPath)
	Expect(e).NotTo(HaveOccurred())
	Expect(nativeBytes).To(Equal(oldBytes))

	w.close()
	w.open() // Actual current packaging materialization and normal store reopen.
	current, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	Expect(current.Version).To(Equal("1.4.0"))
	Expect(current.SHA256).NotTo(Equal(oldSHA))
	Expect(w.generation.Skill.SkillSHA).To(Equal(current.SHA256))
	Expect(w.generation.Skill.SkillPath).NotTo(Equal(oldPath))
	oldRetained, e := os.ReadFile(oldPath)
	Expect(e).NotTo(HaveOccurred())
	Expect(oldRetained).To(Equal(oldBytes))
	replayed, e := w.generation.Start(w.ctx, w.owner, key, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(replayed).To(Equal(accepted))
	Expect(generationScope(w, job)).To(Equal(before))

	w.resume(job, "continue")
	continuation := w.coordinator(nil) // Any repeated native Execute cannot succeed.
	Expect(continuation.Process(w.ctx, job)).To(Succeed())
	Expect(continuation.StopProviders()).To(Succeed())
	final := attempt(w, job)
	Expect(final.ID).To(Equal(saved.ID))
	Expect(final.ResultHash).To(Equal(saved.ResultHash))
	Expect(*final.Transport.Generation).To(Equal(native))
	version := completedVersion(w, job)
	Expect(version.DocumentPurpose).To(BeEmpty())
	assertDirectory(w, version.ID)
	count, e := os.ReadFile(countPath)
	Expect(e).NotTo(HaveOccurred())
	Expect(string(count)).To(Equal("execute\n"))

	purpose := "plan"
	fresh := request
	fresh.DocumentPurpose = &purpose
	newAccepted, e := w.generation.Start(w.ctx, w.owner, id(), fresh)
	Expect(e).NotTo(HaveOccurred())
	newJob := field(newAccepted, "job_id")
	Expect(newJob).NotTo(Equal(job))
	newScope := generationScope(w, newJob)
	Expect(newScope.Invocation.Generation.SkillSHA).To(Equal(current.SHA256))
	Expect(newScope.Invocation.Generation.SkillVersion).To(Equal(current.Version))
	Expect(newScope.Invocation.Generation.SkillPath).To(Equal(w.generation.Skill.SkillPath))
	Expect(newScope.Invocation.Generation.DocumentPurpose).To(Equal("plan"))
	Expect(attempt(w, job).Transport.Generation.SkillSHA).To(Equal(oldSHA))
	count, e = os.ReadFile(countPath)
	Expect(e).NotTo(HaveOccurred())
	Expect(string(count)).To(Equal("execute\n"))
	AddReportEntry("offline owned-guidance upgrade", map[string]any{"old_skill_version": old.SkillVersion, "old_skill_sha256": oldSHA, "new_skill_version": current.Version, "new_skill_sha256": current.SHA256, "saved_result_sha256": saved.ResultHash, "original_execute_count": 1, "continuation_execute_count": 0, "new_admission_execute_count": 0, "native_peer": "controlled offline protocol, no model"})
})
