"""Actual current shared Reader in Chrome with a real isolated test daemon and authenticated owner; native proof remains separate."""
import importlib.util,json,os,pathlib,re,subprocess,tempfile,urllib.parse,hashlib
import argparse,shutil,time
parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--browser-cli',type=pathlib.Path,required=True)
parser.add_argument('--scratch-root',type=pathlib.Path,help='Explicit existing private physical parent for this driver')
parser.add_argument('--receipt',type=pathlib.Path,required=True)
parser.add_argument('--provider-only',action='store_true',help='Bounded TASK-006-03 provider status and local-reader usability; no inference')
parser.add_argument('--ai-disconnected-only',action='store_true',help='Controlled AI control-state/reconnect regression; no provider submission')
parser.add_argument('--provider-binary',type=pathlib.Path,help='Explicit already installed pinned native binary; provider-only')
parser.add_argument('--backup-only',action='store_true',help='Bounded TASK-005-05 Settings keyboard and hasTouch tap status proof')
parser.add_argument('--lifecycle-only',action='store_true',help='Bounded TASK-005-03/04 lifecycle/purge proof; no external CDN')
parser.add_argument('--notes-only',action='store_true',help='Bounded TASK-005-02 Notes/Revisit proof; no external CDN')
parser.add_argument('--offline-notes-only',action='store_true',help='Bounded TASK-009-06 real offline-daemon disconnected/unsaved Notes proof; zero model calls')
parser.add_argument('--review-only',action='store_true',help='Bounded TASK-005-01 Review/Home/Versions proof; no external CDN')
parser.add_argument('--maintenance-budget-controlled',action='store_true',help='Bounded TASK-009-03 controlled maintenance budget, unknown quota, and Reader/Review usability proof')
parser.add_argument('--cockpit-compatibility-only', action='store_true', help='Offline TASK-014-03 legacy Haeryong Reader lifecycle')
parser.add_argument('--companion-diagram-only',action='store_true',help='Bounded TASK-013-03 companion stack-diagram isolated Reader, blocked-egress, G-VIEW, and throwaway-HOME non-mutation proof; outside make test')
parser.add_argument('--diagram-html',type=pathlib.Path,help='Self-contained diagram HTML file for --companion-diagram-only (required for real-stack-diagram and fallback-inline-svg; forbidden for synthetic)')
parser.add_argument('--fixture-label',choices=['synthetic','real-stack-diagram','fallback-inline-svg'],help='Explicit provenance label for --companion-diagram-only receipts')
parser.add_argument('--document-purpose',choices=['plan','result_report'],default=None,help='Document purpose for --companion-diagram-only submission (default: plan when omitted in companion mode)')
parser.add_argument('--screenshot',type=pathlib.Path,help='Optional private rendered Reader screenshot')
args=parser.parse_args()
if not args.companion_diagram_only and (args.diagram_html is not None or args.fixture_label is not None or args.document_purpose is not None):
 parser.error('--diagram-html, --fixture-label, and --document-purpose require --companion-diagram-only')
if args.cockpit_compatibility_only and any((args.provider_only,args.ai_disconnected_only,args.backup_only,args.lifecycle_only,args.notes_only,args.offline_notes_only,args.review_only,args.maintenance_budget_controlled,args.companion_diagram_only)):
 parser.error('--cockpit-compatibility-only is a standalone selection')
if args.companion_diagram_only:
 conflicting_modes=[flag for flag,enabled in (('--provider-only',args.provider_only),('--ai-disconnected-only',args.ai_disconnected_only),('--backup-only',args.backup_only),('--lifecycle-only',args.lifecycle_only),('--notes-only',args.notes_only),('--offline-notes-only',args.offline_notes_only),('--review-only',args.review_only),('--maintenance-budget-controlled',args.maintenance_budget_controlled)) if enabled]
 if conflicting_modes:
  parser.error(f'--companion-diagram-only cannot be combined with {", ".join(conflicting_modes)}')
 effective_label=args.fixture_label or ('synthetic' if args.diagram_html is None else None)
 if effective_label is None:
  parser.error('--diagram-html requires an explicit --fixture-label (real-stack-diagram or fallback-inline-svg)')
 if effective_label=='synthetic' and args.diagram_html is not None:
  parser.error('--fixture-label synthetic forbids --diagram-html')
 if effective_label=='synthetic' and args.document_purpose=='result_report':
  parser.error('--fixture-label synthetic uses a proposed plan fixture and forbids --document-purpose result_report')
 if effective_label in ('real-stack-diagram','fallback-inline-svg') and args.diagram_html is None:
  parser.error(f'--fixture-label {effective_label} requires --diagram-html')
REPO=pathlib.Path(__file__).resolve().parents[5]
RECEIPT=args.receipt.resolve()
assert RECEIPT.parent.is_dir(), 'receipt parent must exist'
volume=pathlib.Path('/Volumes/RootKernel')
base=args.scratch_root.resolve(strict=True) if args.scratch_root else (volume/'tmp' if os.path.ismount(volume) and os.access(volume,os.W_OK) else pathlib.Path(tempfile.gettempdir()))
os.umask(0o077);work=pathlib.Path(tempfile.mkdtemp(prefix='h3r-',dir=base)).resolve()
env=os.environ|{'TMPDIR':str(work),'HAERYONG_TEST_STATE_DIR':str(work/'app-state'),'PYTHONDONTWRITEBYTECODE':'1'}
os.environ['HAERYONG_TEST_STATE_DIR']=env['HAERYONG_TEST_STATE_DIR']
if args.ai_disconnected_only or args.provider_only or args.review_only or args.notes_only or args.offline_notes_only or args.lifecycle_only or args.backup_only or args.maintenance_budget_controlled or args.companion_diagram_only or args.cockpit_compatibility_only:env['PLAYWRIGHT_DAEMON_SOCKETS_DIR']=str(work/'sockets')
spec=importlib.util.spec_from_file_location('h',REPO/'tests/e2e/harness.py');h=importlib.util.module_from_spec(spec);spec.loader.exec_module(h)
cli=str(args.browser_cli.resolve(strict=True))
session=work.name;product=None;controlled_runner=None;opened=False
if args.ai_disconnected_only or args.provider_only or args.review_only or args.notes_only or args.offline_notes_only or args.lifecycle_only or args.backup_only or args.maintenance_budget_controlled or args.companion_diagram_only or args.cockpit_compatibility_only:pathlib.Path(env['PLAYWRIGHT_DAEMON_SOCKETS_DIR']).mkdir(mode=0o700)
proof={'scope':__doc__,'runtime':str(work),'complete':False,'cases':[],'driver_sha256':hashlib.sha256(pathlib.Path(__file__).read_bytes()).hexdigest()}
def fingerprints():
 paths=sorted([p for folder in ['cmd','internal'] for p in (REPO/folder).rglob('*.go') if not p.name.endswith('_test.go')]+[REPO/'go.mod',REPO/'go.sum']+[p for p in (REPO/'internal/webassets/dist').rglob('*') if p.is_file()])
 return {str(p.relative_to(REPO)):hashlib.sha256(p.read_bytes()).hexdigest() for p in paths}
def call(args,result=False):
 p=subprocess.run([cli,'--session='+session,*args],cwd=work,env=env,capture_output=True,text=True,timeout=90)
 if p.returncode!=0 or '### Error' in p.stdout:
  diagnostic=p.stdout.split('### Error',1)[1] if '### Error' in p.stdout else p.stderr or p.stdout
  proof['browser_error']=diagnostic.replace(globals().get('owner',{}).get('token','<no-token>'),'[redacted]')[:1800]
  raise AssertionError('Browser operation failed; see bounded private fixture receipt')
 if result:
  m=re.search(r'### Result\s*\n',p.stdout)
  if not m:
   proof['browser_result_error']=(p.stdout+'\n'+p.stderr).replace(globals().get('owner',{}).get('token','<no-token>'),'[redacted]')[-2400:]
   raise AssertionError('Browser result missing; see bounded private fixture receipt')
  return json.JSONDecoder().raw_decode(p.stdout[m.end():].lstrip())[0]
def js(code):return call(['run-code',code],True)
before=fingerprints()
orig_home=os.environ.get('HOME')
try:
 subprocess.run(['go','build','-tags','haeryong_test_state','-o',str(work/'haeryong'),'./cmd/haeryong'],cwd=REPO,env=env,capture_output=True,check=True,timeout=90)
 assert fingerprints()==before,'Go/embed inputs changed during isolated build; no stable-candidate proof'
 if args.companion_diagram_only:
  fixture_label=args.fixture_label or 'synthetic'
  doc_purpose=args.document_purpose or 'plan'
  evidence_label='observed' if doc_purpose=='result_report' else 'proposed'
  def skill_snapshot(base_dir):
   if not base_dir.exists() and not base_dir.is_symlink():
    return None
   entries={}
   def record(p):
    st=os.lstat(p)
    rel='.' if p==base_dir else str(p.relative_to(base_dir))
    mode=oct(st.st_mode&0o7777)
    if os.path.islink(p):
     entries[rel]={'type':'symlink','mode':mode,'target':os.readlink(p)}
    elif p.is_dir():
     entries[rel]={'type':'dir','mode':mode}
    else:
     entries[rel]={'type':'file','mode':mode,'sha256':hashlib.sha256(p.read_bytes()).hexdigest()}
   record(base_dir)
   if base_dir.is_dir() and not base_dir.is_symlink():
    for p in sorted(base_dir.rglob('*')):
     record(p)
   return entries
  real_home_path=pathlib.Path(orig_home) if orig_home else None
  real_skills_before={'agents':skill_snapshot(real_home_path/'.agents/skills') if real_home_path else None,'claude':skill_snapshot(real_home_path/'.claude/skills') if real_home_path else None}
  throwaway_home=work/'throwaway-home';throwaway_home.mkdir(mode=0o700)
  for rel,body in (('.agents/skills/sentinel/SKILL.md','---\nname: sentinel\ndescription: throwaway sentinel\n---\n# Sentinel\n'),('.claude/skills/sentinel/SKILL.md','---\nname: sentinel\ndescription: throwaway claude sentinel\n---\n# Claude Sentinel\n')):
   target=throwaway_home/rel;target.parent.mkdir(parents=True,exist_ok=True);target.write_text(body,encoding='utf-8')
  skills_before={'agents':skill_snapshot(throwaway_home/'.agents/skills'),'claude':skill_snapshot(throwaway_home/'.claude/skills')}
  os.environ['HOME']=str(throwaway_home)
  product=h.Product(work/'haeryong',work);product.initialize();product.start();owner=product.owner('Companion diagram browser regression')
  caps=product.data('GET','/api/v1/capabilities',client=owner)
  assert caps['features'].get('ai') is False,'expected default AI OFF (features.ai == false)'
  assert caps['features'].get('drafts') is True,'expected local non-AI drafts enabled'
  project_id=product.data('GET','/api/v1/projects',client=owner)['items'][0]['project_id']
  def local_authoring_cli(cli_args):
   proc=subprocess.run([product.binary,*cli_args,'--data-dir',str(product.data_dir),*owner['flags']],text=True,capture_output=True,timeout=60)
   wire=json.loads(proc.stdout) if proc.stdout.strip() else {}
   assert proc.returncode==0,{'command':cli_args[:2],'rc':proc.returncode,'error':wire.get('error')}
   return wire['data']
  opened_work=local_authoring_cli(['authoring','open','--project',project_id,'--operation-id',h.operation()])
  work_root=pathlib.Path(opened_work['absolute_path'])
  (work_root/'diagrams').mkdir(exist_ok=True)
  if args.diagram_html is not None:
   diagram_bytes=args.diagram_html.resolve(strict=True).read_bytes()
   (work_root/'diagrams/architecture.html').write_bytes(diagram_bytes)
   diagram_sha256=hashlib.sha256(diagram_bytes).hexdigest()
   diagram_source='external-file'
  else:
   # Explicitly labelled synthetic self-contained diagram HTML with placeholder @font-face WOFF2 data URI, inline SVG brand-style tiles, light/dark tokens, and proposed honesty label.
   diagram_html="""<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Synthetic Stack Diagram (proposed)</title><style>@font-face{font-family:"SyntheticMono";src:url("data:font/woff2;base64,d09GMgABAAAAAA==") format("woff2");font-weight:400;font-style:normal}:root{--bg:#f4f7fb;--grid:#dbe4f0;--fg:#0f172a;--tile:#ffffff;--border:#cbd5e1;--accent:#2563eb}@media(prefers-color-scheme:dark){:root{--bg:#0b1220;--grid:#1e293b;--fg:#e2e8f0;--tile:#ffffff;--border:#334155;--accent:#60a5fa}}body{margin:0;padding:20px;background-color:var(--bg);background-image:radial-gradient(var(--grid) 1px,transparent 1px);background-size:16px 16px;color:var(--fg);font-family:"SyntheticMono",ui-monospace,SFMono-Regular,monospace}.badge{display:inline-block;padding:2px 8px;border:1px solid var(--accent);border-radius:4px;font-size:12px}</style></head><body><main id="diagram-root" data-fixture-label="synthetic" data-evidence-label="proposed"><h1>Haeryong Companion Skill Architecture</h1><p><span class="badge">proposed</span> Synthetic multi-page plan fixture verifying self-contained HTML rendering inside Haeryong isolated Reader.</p><svg id="synthetic-stack-svg" viewBox="0 0 640 200" width="640" height="200" role="img" aria-label="Proposed architecture topology"><rect x="12" y="16" width="240" height="168" rx="10" fill="none" stroke="#64748b" stroke-dasharray="6 4"/><text x="24" y="36" fill="currentColor" font-size="12">Authoring Host (proposed)</text><rect x="32" y="56" width="200" height="52" rx="8" fill="#ffffff" stroke="#cbd5e1"/><circle cx="56" cy="82" r="12" fill="#2563eb"/><text x="78" y="86" fill="#0f172a" font-size="12">use-haeryong v1.3.0</text><rect x="32" y="120" width="200" height="48" rx="8" fill="#ffffff" stroke="#cbd5e1"/><rect x="44" y="132" width="24" height="24" rx="4" fill="#10b981"/><text x="78" y="148" fill="#0f172a" font-size="12">stack-diagram (optional)</text><path d="M 232 82 L 380 82" stroke="#2563eb" stroke-width="2" fill="none"/><text x="260" y="74" fill="currentColor" font-size="11">authoring submit</text><rect x="380" y="16" width="244" height="168" rx="10" fill="none" stroke="#64748b"/><text x="392" y="36" fill="currentColor" font-size="12">Haeryong Local Service</text><rect x="400" y="56" width="204" height="52" rx="8" fill="#ffffff" stroke="#cbd5e1"/><polygon points="416,70 428,94 404,94" fill="#f59e0b"/><text x="442" y="86" fill="#0f172a" font-size="12">Isolated Reader Origin</text></svg></main></body></html>"""
   (work_root/'diagrams/architecture.html').write_text(diagram_html,encoding='utf-8')
   diagram_sha256=hashlib.sha256(diagram_html.encode('utf-8')).hexdigest()
   diagram_source='synthetic-inline'
  index_html=f"""<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Companion Diagram ({fixture_label})</title></head><body><main><h1 id="plan-heading">Companion Diagram ({fixture_label})</h1><p data-evidence-label="{evidence_label}">Evidence label: <strong>{evidence_label}</strong> ({fixture_label} multi-page {doc_purpose} fixture).</p><p><a id="diagram-link" href="diagrams/architecture.html">Open standalone architecture diagram</a></p><section aria-label="Embedded diagram"><iframe id="diagram-embed" title="Architecture diagram" src="diagrams/architecture.html" style="width:100%;height:560px;border:1px solid #cbd5e1"></iframe></section></main></body></html>"""
  (work_root/'index.html').write_text(index_html,encoding='utf-8')
  open_file=work/'author-open.json';open_file.write_text(json.dumps(opened_work),encoding='utf-8')
  submitted=local_authoring_cli(['authoring','submit','--input',str(open_file),'--name','Companion Diagram Document','--document-purpose',doc_purpose,'--operation-id',h.operation()])
  assert submitted['candidate_origin']=='local_authoring' and submitted['draft']['document_purpose']==doc_purpose
  draft_id=submitted['draft']['draft_id']
  submit_work_file=work/'author-submit-work.json';submit_work_file.write_text(json.dumps(submitted['work']),encoding='utf-8')
  local_authoring_cli(['authoring','release','--input',str(submit_work_file),'--operation-id',h.operation()])
  published_draft=product.cli(['drafts','publish',draft_id,'--operation-id',h.operation()],client=owner)['data']['result']
  version=published_draft['published_version_id']
  ver_meta=product.data('GET',f'/api/v1/versions/{version}',client=owner)
  document=ver_meta['document_id']
  assert ver_meta['document_purpose']==doc_purpose,f'published version must keep document_purpose={doc_purpose}'
  call(['open',product.endpoint+'/health/live','--browser','chrome','--profile',str(work/'profile')]);opened=True
  js("async page=>{await page.evaluate(token=>localStorage.setItem('haeryong.owner-session.v1',token),"+json.dumps(owner['token'])+");return true;}")
  route=product.endpoint+f'/documents/{document}/versions/{version}?'+urllib.parse.urlencode({'page':'index.html'})
  actual=js("""async page=>{
    const input=INPUT;
    const canaryUrl='https://egress-canary.invalid/probe';
    const isLoopback=url=>/^(?:data:|blob:|about:|https?:\\/\\/(?:127\\.0\\.0\\.1|localhost|\\[::1\\])(?::\\d+)?(?:\\/|$|\\?|#))/i.test(String(url||''));
    const blockedExternal=[];
    const observedNonLoopback=[];
    const blockedWebSockets=[];
    let canaryBlockedCount=0;
    const pageErrors=[];
    const ctx=page.context();
    page.on('pageerror',e=>pageErrors.push(e.message));
    ctx.on('request',req=>{
      const u=req.url();
      if(u===canaryUrl)return;
      if(!isLoopback(u))observedNonLoopback.push({url:u,type:req.resourceType()});
    });
    await ctx.route('**/*',async route=>{
      const req=route.request();
      const u=req.url();
      if(u===canaryUrl){
        canaryBlockedCount+=1;
        await route.abort('blockedbyclient');
        return;
      }
      if(!isLoopback(u)){
        blockedExternal.push({url:u,type:req.resourceType()});
        await route.abort('blockedbyclient');
        return;
      }
      await route.continue();
    });
    const routeWebSocketInstalled=typeof ctx.routeWebSocket==='function';
    if(routeWebSocketInstalled){
      await ctx.routeWebSocket('**/*',ws=>{
        const u=ws.url();
        if(!/^wss?:\\/\\/(?:127\\.0\\.0\\.1|localhost|\\[::1\\])(?::\\d+)?(?:\\/|$|\\?|#)/i.test(String(u||''))){
          blockedWebSockets.push(u);
          ws.close();
          return;
        }
        ws.connectToServer();
      });
    }
    await page.goto(input.route);
    const outerFrameLoc=page.frameLocator('iframe[title="결과 뷰어"]');
    await outerFrameLoc.locator('#plan-heading').waitFor({timeout:20000});
    await page.waitForFunction(()=>!document.body.textContent.includes('페이지를 여는 중…'),undefined,{timeout:20000});
    const hostOrigin=await page.evaluate(()=>location.origin);
    const outerFrame=page.frames().find(f=>f!==page.mainFrame()&&f.url().includes('index.html'));
    if(!outerFrame)throw Error('outer Reader frame for index.html not found');
    const readerOrigin=await outerFrame.evaluate(()=>location.origin);
    if(readerOrigin===hostOrigin)throw Error('Reader frame must not share host origin');
    const nestedWaitDeadline=Date.now()+20000;
    let nestedFrame=null;
    while(Date.now()<nestedWaitDeadline){
      nestedFrame=page.frames().find(f=>f!==page.mainFrame()&&f!==outerFrame&&f.url().includes('diagrams/architecture.html'));
      if(nestedFrame){
        const ready=await nestedFrame.evaluate(()=>document.readyState==='complete'&&document.querySelectorAll('svg').length>0&&document.body.innerText.trim().length>0).catch(()=>false);
        if(ready)break;
      }
      await page.waitForTimeout(100);
    }
    if(!nestedFrame)throw Error('nested relative diagram iframe did not load');
    const nestedParentMatchesOuter=nestedFrame.parentFrame()===outerFrame;
    if(!nestedParentMatchesOuter)throw Error('nested diagram frame parent is not outer Reader frame');
    const nestedOrigin=await nestedFrame.evaluate(()=>location.origin);
    if(nestedOrigin!==readerOrigin||nestedOrigin===hostOrigin)throw Error('nested diagram iframe origin mismatch: '+nestedOrigin);
    // Positive-control egress canary from inside isolated nested iframe
    const canaryResult=await nestedFrame.evaluate(async url=>{
      try{await fetch(url);return 'unexpected-success';}catch{return 'blocked';}
    },canaryUrl);
    if(canaryResult!=='blocked'||canaryBlockedCount!==1)throw Error('positive-control egress canary failed: '+JSON.stringify({canaryResult,canaryBlockedCount}));
    const probeIsolation=async frame=>await frame.evaluate(async versionId=>{
      let topDom=false,topStorage=false;
      try{top.document.body;topDom=true;}catch{}
      try{top.localStorage;topStorage=true;}catch{}
      top.postMessage({type:'management.delete',version_id:versionId,payload:{delete:true}},'*');
      let swCount=0;
      if(navigator.serviceWorker&&typeof navigator.serviceWorker.getRegistrations==='function'){
        try{swCount=(await navigator.serviceWorker.getRegistrations()).length;}catch{swCount=0;}
      }
      return {hostDOMDenied:!topDom,hostStorageDenied:!topStorage,nativeAbsent:!(window.wails||window.runtime||window.fixtureNativeCall||window.haeryongNative),serviceWorkerRegistrations:swCount};
    },input.versionId);
    const probeDiagramDom=async frame=>await frame.evaluate(()=>{
      const styles=Array.from(document.querySelectorAll('style')).map(s=>s.textContent||'').join('\\n');
      const externalRefs=Array.from(document.querySelectorAll('[src],[href]')).map(el=>el.getAttribute('src')||el.getAttribute('href')||'').filter(v=>/^https?:\\/\\//i.test(v));
      return {
        title:document.title,
        svgCount:document.querySelectorAll('svg').length,
        textLength:document.body.innerText.trim().length,
        hasFontFaceDataUri:styles.includes('@font-face')&&styles.includes('data:'),
        hasDarkMedia:styles.includes('prefers-color-scheme: dark')||styles.includes('prefers-color-scheme:dark')||styles.includes('[data-theme="dark"]'),
        externalRefsCount:externalRefs.length,
        textSample:document.body.innerText.trim().slice(0,160)
      };
    });
    const outerBoundary=await probeIsolation(outerFrame);
    const nestedBoundary=await probeIsolation(nestedFrame);
    if(!outerBoundary.hostDOMDenied||!outerBoundary.hostStorageDenied||!outerBoundary.nativeAbsent||outerBoundary.serviceWorkerRegistrations!==0)throw Error('outer G-VIEW boundary failed');
    if(!nestedBoundary.hostDOMDenied||!nestedBoundary.hostStorageDenied||!nestedBoundary.nativeAbsent||nestedBoundary.serviceWorkerRegistrations!==0)throw Error('nested diagram G-VIEW boundary failed');
    const nestedDom=await probeDiagramDom(nestedFrame);
    if(nestedDom.svgCount<1||nestedDom.textLength<10||nestedDom.externalRefsCount!==0)throw Error('nested diagram DOM probe failed: '+JSON.stringify(nestedDom));
    if(input.fixtureLabel==='synthetic'&&(!nestedDom.hasFontFaceDataUri||!nestedDom.hasDarkMedia))throw Error('synthetic diagram missing inlined @font-face or dark-theme tokens');
    if(input.screenshot)await page.screenshot({path:input.screenshot,fullPage:true});
    // Navigate via relative <a id="diagram-link" href="diagrams/architecture.html">
    await outerFrameLoc.locator('#diagram-link').click();
    await page.waitForFunction(()=>new URL(location.href).searchParams.get('page')==='diagrams/architecture.html',undefined,{timeout:20000});
    const directWaitDeadline=Date.now()+20000;
    let directFrame=null;
    while(Date.now()<directWaitDeadline){
      directFrame=page.frames().find(f=>f!==page.mainFrame()&&f.url().includes('diagrams/architecture.html'));
      if(directFrame){
        const ready=await directFrame.evaluate(()=>document.readyState==='complete'&&document.querySelectorAll('svg').length>0&&document.body.innerText.trim().length>0).catch(()=>false);
        if(ready)break;
      }
      await page.waitForTimeout(100);
    }
    if(!directFrame)throw Error('direct relative link diagram frame did not load');
    const directOrigin=await directFrame.evaluate(()=>location.origin);
    if(directOrigin!==readerOrigin||directOrigin===hostOrigin)throw Error('direct diagram frame origin mismatch: '+directOrigin);
    const directBoundary=await probeIsolation(directFrame);
    if(!directBoundary.hostDOMDenied||!directBoundary.hostStorageDenied||!directBoundary.nativeAbsent||directBoundary.serviceWorkerRegistrations!==0)throw Error('direct diagram G-VIEW boundary failed');
    const directDom=await probeDiagramDom(directFrame);
    if(directDom.svgCount<1||directDom.textLength<10||directDom.externalRefsCount!==0)throw Error('direct diagram DOM probe failed: '+JSON.stringify(directDom));
    if(input.fixtureLabel==='synthetic'&&(!directDom.hasFontFaceDataUri||!directDom.hasDarkMedia))throw Error('direct synthetic diagram missing inlined @font-face or dark-theme tokens');
    const hostNative=await page.evaluate(()=>!!(window.wails||window.haeryongNative));
    if(hostNative)throw Error('unexpected native bridge on browser host');
    if(pageErrors.length)throw Error('pageerror observed: '+pageErrors.join('; '));
    if(blockedExternal.length||observedNonLoopback.length||blockedWebSockets.length)throw Error('non-loopback network requests attempted: '+JSON.stringify({blockedExternal,observedNonLoopback,blockedWebSockets}));
    return {
      fixtureLabel:input.fixtureLabel,
      documentPurpose:input.documentPurpose,
      readerOrigin,
      nestedOrigin,
      directOrigin,
      hostOriginDistinctFromReader:hostOrigin!==readerOrigin,
      nestedParentMatchesOuter,
      canaryBlockedCount,
      outerBoundary,
      nestedBoundary,
      directBoundary,
      nestedDom,
      directDom,
      blockedExternalRequests:blockedExternal.length,
      observedNonLoopbackRequests:observedNonLoopback.length,
      blockedWebSocketRequests:blockedWebSockets.length,
      routeWebSocketInstalled,
      pageErrors:pageErrors.length,
      directLinkPageParam:await page.evaluate(()=>new URL(location.href).searchParams.get('page'))
    };
  }""".replace('INPUT',json.dumps({'route':route,'versionId':version,'fixtureLabel':fixture_label,'documentPurpose':doc_purpose,'screenshot':str(args.screenshot.resolve()) if args.screenshot else None})))
  # Verify forged management.delete postMessage targeting actual version_id did not delete, trash, or alter the version/document (regression guard; trusted shell defines no management.delete handler).
  ver_after=product.data('GET',f'/api/v1/versions/{version}',client=owner)
  doc_after=product.data('GET',f'/api/v1/documents/{document}',client=owner)
  doc_lifecycle=doc_after.get('lifecycle') or doc_after.get('document',{}).get('lifecycle')
  assert ver_after['version_id']==version and ver_after['document_purpose']==doc_purpose,'forged postMessage unexpectedly mutated version'
  assert doc_lifecycle=='active',f'forged postMessage unexpectedly altered document lifecycle: {doc_after}'
  actual['forgedDeleteTargetedVersionId']=version
  actual['forgedDeleteDocumentLifecycle']=doc_lifecycle
  actual['forgedDeletePreservedVersion']=True
  if opened:proof['browser']=js('async page=>await page.evaluate(()=>navigator.userAgent)')
  # Close browser and stop daemon while HOME is still throwaway_home, then snapshot both throwaway and real HOME.
  call(['close']);opened=False;proof['browser_closed']=True
  product.stop();proof['daemon_closed']=product.process is None
  skills_after={'agents':skill_snapshot(throwaway_home/'.agents/skills'),'claude':skill_snapshot(throwaway_home/'.claude/skills')}
  real_skills_after={'agents':skill_snapshot(real_home_path/'.agents/skills') if real_home_path else None,'claude':skill_snapshot(real_home_path/'.claude/skills') if real_home_path else None}
  assert skills_after==skills_before,'throwaway HOME skill directories were mutated'
  assert real_skills_after==real_skills_before,'real HOME skill directories were mutated'
  stack_diagram_in_agents=(throwaway_home/'.agents/skills/stack-diagram/SKILL.md').exists()
  stack_diagram_in_claude=(throwaway_home/'.claude/skills/stack-diagram/SKILL.md').exists()
  assert not stack_diagram_in_agents and not stack_diagram_in_claude,'throwaway HOME unexpectedly contains stack-diagram'
  proof['companion_diagram']={
   'fixture_label':fixture_label,
   'diagram_source':diagram_source,
   'diagram_sha256':diagram_sha256,
   'document_purpose':doc_purpose,
   'ai_enabled_default':False,
   'browser_home_scope':'host HOME (Haeryong CLI and daemon ran under throwaway HOME through shutdown)',
   'throwaway_home_stack_diagram_present_in_agents':stack_diagram_in_agents,
   'throwaway_home_stack_diagram_present_in_claude':stack_diagram_in_claude,
   'skills_before':skills_before,
   'skills_after':skills_after,
   'agents_skills_unchanged':skills_after['agents']==skills_before['agents'],
   'claude_skills_unchanged':skills_after['claude']==skills_before['claude'],
   'real_home_skills_unchanged':real_skills_after==real_skills_before,
  }
  proof['cases'].append({'kind':f'TASK-013-03 isolated Reader companion-diagram ({fixture_label}; context-scoped blocked non-loopback egress + canary, linked + relative iframe, G-VIEW isolation, post-teardown throwaway/real HOME non-mutation)','actual':actual})
 elif args.maintenance_budget_controlled:
  controlled_runner=h.Task09ControlledRunner(work/'haeryong',work/'task09-controlled',repo_root=REPO)
  controlled_runner.set_control(default_phase='fail_before_send_auth')
  info=controlled_runner.start(mode='fresh')
  product=controlled_runner.product;owner=controlled_runner.owner
  document=info['document_id'];version=info['version_id'];project=info['project_id']
  second_project=info['second_project_id'];second_doc=info['second_document_id'];second_ver=info['second_version_id']
  def wait_state(jid,states,timeout=25):
   deadline=time.monotonic()+timeout
   while time.monotonic()<deadline:
    j=product.data('GET','/api/v1/jobs/'+jid,client=owner)
    if j['state'] in states:return j
    time.sleep(0.05)
   raise AssertionError(f'job {jid} did not reach {states}')
  def set_maint(changes):
   rev=product.data('GET','/api/v1/configuration',client=owner)['config_revision']
   plan=product.data('POST','/api/v1/configuration/plans',client=owner,body={'scope':{'kind':'library'},'expected_config_revision':rev,'changes':{'maintenance':changes}},headers={'Idempotency-Key':h.operation()})
   product.data('POST','/api/v1/configuration/plans/'+plan['plan_id']+'/commit',client=owner,body={'expected_config_revision':rev,'confirmed':True},headers={'Idempotency-Key':plan['plan_id']})
  auth_job_id=product.data('POST','/api/v1/scans',client=owner,body={'project_id':project,'document_id':document,'version_id':version,'depth':'deep_semantic'},headers={'Idempotency-Key':h.operation()})['job_id']
  wait_state(auth_job_id,{'paused'})
  controlled_runner.set_control(default_phase='fail_after_send_quota')
  quota_job_id=product.data('POST','/api/v1/scans',client=owner,body={'project_id':second_project,'document_id':second_doc,'version_id':second_ver,'depth':'deep_semantic'},headers={'Idempotency-Key':h.operation()})['job_id']
  wait_state(quota_job_id,{'completed'})
  set_maint({'max_provider_attempts_per_run':1,'max_run_seconds':1800})
  controlled_runner.set_control(default_phase='release')
  attempt_cap_job_id=product.data('POST','/api/v1/scans',client=owner,body={'project_id':second_project,'document_id':second_doc,'version_id':second_ver,'depth':'deep_semantic'},headers={'Idempotency-Key':h.operation()})['job_id']
  wait_state(attempt_cap_job_id,{'completed'})
  set_maint({'max_provider_attempts_per_run':10,'max_run_seconds':1800,'content_generation':'draft','auto_apply':{'backlink_index_repair':'auto','related_explanation':'propose','topic_assignment':'auto','freshness_assessment':'propose'}})
  entered_before_narrow=sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')
  controlled_runner.set_control(default_phase='hold',output='topic_and_gap')
  policy_narrow_job_id=product.data('POST','/api/v1/scans',client=owner,body={'project_id':second_project,'document_id':second_doc,'version_id':second_ver,'depth':'deep_semantic'},headers={'Idempotency-Key':h.operation()})['job_id']
  narrow_deadline=time.monotonic()+15
  narrow_entered=False
  while time.monotonic()<narrow_deadline:
   if sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')>entered_before_narrow:
    narrow_entered=True;break
   time.sleep(0.05)
  assert narrow_entered,'timed out waiting for in-flight child attempt before policy narrowing'
  set_maint({'content_generation':'propose','auto_apply':{'backlink_index_repair':'auto','related_explanation':'propose','topic_assignment':'propose','freshness_assessment':'propose'}})
  controlled_runner.set_control(default_phase='release',output='topic_and_gap')
  wait_state(policy_narrow_job_id,{'completed'})
  set_maint({'max_provider_attempts_per_run':10,'max_run_seconds':1800})
  entered_before_unk=sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')
  controlled_runner.set_control(default_phase='hold_unknown',reconcile_state='cancelled')
  unk_job_id=product.data('POST','/api/v1/scans',client=owner,body={'project_id':second_project,'document_id':second_doc,'version_id':second_ver,'depth':'deep_semantic'},headers={'Idempotency-Key':h.operation()})['job_id']
  unk_enter_deadline=time.monotonic()+15
  unk_entered=False
  while time.monotonic()<unk_enter_deadline:
   if sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')>entered_before_unk:
    unk_entered=True;break
   time.sleep(0.05)
  assert unk_entered,'timed out waiting for in-flight child attempt before tightening max_run_seconds'
  set_maint({'max_provider_attempts_per_run':10,'max_run_seconds':1})
  wait_state(unk_job_id,{'paused'})
  unk_deadline=time.monotonic()+10
  durable_unknown=False
  while time.monotonic()<unk_deadline:
   if (product.data('GET','/api/v1/jobs/'+unk_job_id,client=owner).get('provider_attempts') or {}).get('latest_state')=='outcome_unknown' and any(e.get('phase')=='outcome_unknown' for e in controlled_runner.peer_events()):
    durable_unknown=True;break
   time.sleep(0.05)
  assert durable_unknown,'paused parent preceded durable outcome_unknown; no control file transition until witnessed'
  proof['durable_unknown_before_phase_switch']=True
  exec_entries_before_ui=sum(1 for e in controlled_runner.peer_events() if e['phase']=='execute_entry')
  entered_before_ui=sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')
  call(['open',product.endpoint+'/health/live','--browser','chrome','--profile',str(work/'profile')]);opened=True
  pair=js("async page=>await page.evaluate(async()=>{const r=await fetch('/api/v1/auth/pairings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({device_label:'Chrome Task09 Budget'})});if(!r.ok)throw Error('pairing '+r.status);const d=(await r.json()).data;window.__task09Pairing={id:d.pairing_id,secret:d.polling_secret};return {pairing_id:d.pairing_id,code:d.code,origin:d.origin,etag:d.etag};})")
  subprocess.run([product.binary,'auth','approve',pair['pairing_id'],'--profile',product.profile,'--data-dir',str(product.data_dir),'--json'],input=json.dumps({'code':pair['code'],'origin':pair['origin'],'etag':pair['etag'],'operation_id':h.operation()}),text=True,capture_output=True,check=True,timeout=30)
  assert js("async page=>await page.evaluate(async()=>{const p=window.__task09Pairing;delete window.__task09Pairing;const r=await fetch('/api/v1/auth/pairings/'+p.id+'/poll',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({polling_secret:p.secret})});if(!r.ok)throw Error('poll '+r.status);const d=(await r.json()).data;localStorage.setItem('haeryong.owner-session.v1',d.token);return Boolean(d.token&&d.session?.session_id);})") is True
  code=pathlib.Path(__file__).with_name('check_provider.js').read_text()
  proof['provider_driver_sha256']=hashlib.sha256(code.encode()).hexdigest()
  actual=js(code.replace('INPUT',json.dumps({'mode':'maintenance-budget-controlled','origin':product.endpoint,'document':document,'version':version,'auth_job_id':auth_job_id,'quota_job_id':quota_job_id,'attempt_cap_job_id':attempt_cap_job_id,'unk_job_id':unk_job_id,'policy_narrow_job_id':policy_narrow_job_id})))
  exec_entries_after_ui=sum(1 for e in controlled_runner.peer_events() if e['phase']=='execute_entry')
  entered_after_ui=sum(1 for e in controlled_runner.peer_events() if e['phase']=='entered')
  assert exec_entries_after_ui==exec_entries_before_ui and entered_after_ui==entered_before_ui,'UI reconcile_only and Reader/Review must not trigger new Execute calls'
  rec_events=[e for e in controlled_runner.peer_events() if e['phase']=='reconcile']
  assert rec_events and all(e.get('output_allowed') is False for e in rec_events),'expected output_allowed=False on exhausted scan reconcile'
  proof['cases'].append({'kind':'TASK-009-03/04 Chrome controlled maintenance budget, unknown quota, pause/incomplete-coverage labels, reconcile_only settlement, in-flight policy-narrowing audit/pending proposals, and positive Reader/Review usability','actual':actual,'peer_execute_entries_before_ui':exec_entries_before_ui,'peer_execute_entries_after_ui':exec_entries_after_ui,'peer_entered_before_ui':entered_before_ui,'peer_entered_after_ui':entered_after_ui,'reconcile_events':rec_events})
 else:
  product=h.Product(work/'haeryong',work);product.initialize();product.start(provider_binary=(args.provider_binary or work/'nonexistent-provider') if args.provider_only else (work/'nonexistent-provider' if args.ai_disconnected_only else None));owner=product.owner('Reader browser regression')
  if args.provider_only or args.ai_disconnected_only:product.enable_ai(owner)
 if not args.maintenance_budget_controlled and not args.companion_diagram_only:
  source=work/'source';(source/'nested').mkdir(parents=True)
  first="""<!doctype html><meta charset=utf-8><title>Reader first</title><h1 id=heading>첫 페이지</h1><div id=framework></div><button id=increment onclick="this.textContent=String(Number(this.textContent)+1)">0</button><a id=next href="nested/둘째.html?scenario=2#part">next</a><a id=popup target=_blank href="nested/둘째.html?popup=1#part">popup</a><div style="height:2600px"></div><h2 id=part>끝</h2><script type=module>import {value} from './module.js';window.moduleValue=value;import('https://esm.sh/preact@10.27.2').then(({h,render})=>{render(h('strong',{},'External Preact rendered'),document.querySelector('#framework'));window.cdnFramework='pass';}).catch(()=>window.cdnFramework='unavailable');new Worker('./worker.js').onmessage=e=>window.workerValue=e.data;</script>"""
  second="""<!doctype html><meta charset=utf-8><title>Reader second</title><h1>둘째 페이지</h1><a href='../first.html'>first</a><div style='height:2600px'></div><h2 id=part>둘째 끝</h2>"""
  if args.ai_disconnected_only or args.provider_only or args.review_only or args.notes_only or args.offline_notes_only or args.lifecycle_only or args.backup_only:
   first="<h1 id='review-fixture'>Review fixture</h1><h2 id='retry'>Page-local note anchor</h2><p>Labelled synthetic AI minor-change assessment, no Review authority.</p><a id='next' href='nested/둘째.html'>next</a><div style='height:2600px'></div>"
   second="<h1 id='second-review-page'>Second Review page</h1>"
  if args.cockpit_compatibility_only:
   first = """<!doctype html><meta charset=utf-8><h1 id=heading>Offline compatibility fixture</h1>
   <a id=popup target=_blank href="nested/둘째.html?popup=offline#part">Open second page</a>"""
  (source/'first.html').write_text(first);(source/'nested/둘째.html').write_text(second)
  (source/'module.js').write_text('export const value="module-running";');(source/'worker.js').write_text('postMessage("worker-running")');(source/'attachment.bin').write_bytes(bytes(range(256))*100)
  _,_,published=product.import_tree(owner,source)
  if args.review_only:
   for _ in range(2):_,_,published=product.import_tree(owner,source,extra=('--document',published['document_id'],'--base-version',published['version_id']))
  version=published['version_id'];document=published['document_id']
  if args.lifecycle_only:
   ref_spec=importlib.util.spec_from_file_location('lifecycle_reference_support',REPO/'tests/manual/reference_support.py')
   ref_support=importlib.util.module_from_spec(ref_spec);ref_spec.loader.exec_module(ref_support)
   ref_support.ready(product,owner,version)
   current=product.data('GET','/api/v1/configuration',client=owner)
   retention=product.data('POST','/api/v1/configuration/plans',client=owner,body={'scope':{'kind':'library'},'expected_config_revision':current['config_revision'],'changes':{'retention':{'trash':'1d'}}})
   product.data('POST','/api/v1/configuration/plans/'+retention['plan_id']+'/commit',client=owner,body={'expected_config_revision':retention['base_config_revision'],'confirmed':True})
   referrer=work/'lifecycle-referrer';referrer.mkdir();(referrer/'source.html').write_text('<h1>Incoming lifecycle reference</h1>')
   metadata=work/'lifecycle-referrer.json';metadata.write_text(json.dumps({'references':[{'id':'lifecycle-incoming','document_id':document,'version_id':version,'page_path':'first.html','region_id':None,'from':{'page_path':'source.html','region_id':None}},{'id':'lifecycle-unresolved','document_id':document,'version_id':h.operation(),'page_path':'first.html','region_id':None,'from':{'page_path':'source.html','region_id':None}}]}))
   _,_,referring=product.import_tree(owner,referrer,extra=('--metadata',str(metadata),'--new-document'))
   ref_support.ready(product,owner,referring['version_id'])
   proof['lifecycle_presentation_fixture']={'referring_version_id':referring['version_id'],'trash_retention':'1d','source':'public import and configuration plan/commit'}
  call(['open',product.endpoint+'/health/live','--browser','chrome','--profile',str(work/'profile')]);opened=True
  js("async page=>{await page.evaluate(token=>localStorage.setItem('haeryong.owner-session.v1',token),"+json.dumps(owner['token'])+");return true;}")
  route=product.endpoint+f'/documents/{document}/versions/{version}?'+urllib.parse.urlencode({'page':'first.html','page_query':'scenario=1','page_fragment':''})
 if args.maintenance_budget_controlled or args.companion_diagram_only:
  pass
 elif args.cockpit_compatibility_only:
  prefix=product.endpoint+f'/api/v1/versions/{version}/render-sessions'
  expected_href=route.split('?',1)[0]+'?'+urllib.parse.urlencode({
   'page':'nested/둘째.html','page_query':'popup=offline','page_fragment':'part',
  })
  actual=js("""async page => {
    const {route,prefix,expectedHref} = INPUT;
    const requestURL = r => r.url().split('?')[0];
    const matches = (r, url) => r.request().method() === 'POST' && requestURL(r) === url;
    const opened = page.waitForResponse(r => matches(r, prefix));
    const renewed = page.waitForResponse(r => r.request().method() === 'POST' && requestURL(r).startsWith(prefix + '/') && requestURL(r).endsWith('/renew'));
    await page.goto(route);
    const open = await opened;
    const session = (await open.json()).data;
    const renew = await renewed;
    if (!matches(renew, prefix + '/' + session.session_id + '/renew')) throw Error('wrong renewed session');
    await page.frameLocator('iframe').locator('#heading').waitFor();
    const popped = page.waitForEvent('popup');
    await page.frameLocator('iframe').locator('#popup').click();
    const popup = await popped;
    await popup.waitForURL(expectedHref);
    await popup.close();
    const closed = page.waitForResponse(r => matches(r, prefix + '/' + session.session_id + '/close'));
    await page.locator('a[href="/library"]').first().click();
    const close = await closed;
    return {open:open.status(),renew:renew.status(),close:close.status(),redirect:expectedHref};
  }""".replace('INPUT',json.dumps({'route':route,'prefix':prefix,'expectedHref':expected_href})))
  assert [actual[name] for name in ('open','renew','close')]==[201,200,204]
  proof['cases'].append({'kind':'TASK-014-03 offline Haeryong-owned browser lifecycle','actual':actual})
 elif args.offline_notes_only:
  draft_text='Offline daemon unsaved draft 🌊'
  prep=js("""async page=>{
   const input=INPUT;
   const errors=[]; page.on('pageerror',e=>errors.push(e.message));
   await page.goto(input.route);
   await page.frameLocator('iframe').locator('#review-fixture').waitFor();
   await page.waitForFunction(()=>document.querySelector('.service-state[data-state="verified"]'),undefined,{timeout:15000});
   await page.locator('#reader-context-toggle').click();
   await page.locator('#reader-notes-tab').click();
   await page.locator('#note-new').waitFor();
   await page.locator('#note-new').click();
   await page.locator('#note-body').fill(input.draft);
   const saveBtn=page.locator('#note-save');
   if(await saveBtn.isDisabled())throw Error('note-save disabled while connected');
   const stored=await page.evaluate(()=>{const k=Object.keys(localStorage).find(k=>k.startsWith('haeryong.notes.v1:'));return k?JSON.parse(localStorage.getItem(k)):null;});
   if(!stored||stored.draft?.text!==input.draft)throw Error('local draft missing before daemon stop');
   if(errors.length)throw Error('pageerror before stop: '+errors.join(';'));
   return {connected_verified:true,save_enabled_connected:true,local_draft_saved:true};
  }""".replace('INPUT',json.dumps({'route':route,'draft':draft_text})))
  product.stop()
  degraded=js("""async page=>{
   const input=INPUT;
   const posts=[];
   page.on('request',req=>{if(req.method()==='POST'&&req.url().includes('/annotations'))posts.push(req.url());});
   await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
   await page.waitForFunction(()=>document.querySelector('.service-state[data-state="degraded"]'),undefined,{timeout:15000});
   const stateText=(await page.locator('.service-state[data-state="degraded"]').innerText()).trim();
   const bodyVal=await page.locator('#note-body').inputValue();
   const saveDisabled=await page.locator('#note-save').isDisabled();
   const editorStatus=(await page.locator('.annotation-editor [role="status"]').innerText()).trim();
   const stored=await page.evaluate(()=>{const k=Object.keys(localStorage).find(k=>k.startsWith('haeryong.notes.v1:'));return k?JSON.parse(localStorage.getItem(k)):null;});
   const noteEntryCount=await page.locator('.note-entry').count();
   if(bodyVal!==input.draft)throw Error('draft text lost while offline: '+bodyVal);
   if(!saveDisabled)throw Error('note-save remained enabled while daemon offline');
   if(!editorStatus.includes('저장하지 않은 초안'))throw Error('missing unsaved status while offline: '+editorStatus);
   if(!stored||stored.draft?.text!==input.draft||stored.pending!==null)throw Error('local storage draft/pending corrupted while offline');
   if(noteEntryCount!==0||posts.length!==0)throw Error('unexpected saved entry or POST while offline');
   return {degraded_state_text:stateText,draft_preserved_offline:true,save_disabled_offline:true,unsaved_status:editorStatus,pending_is_null:true,note_entries_offline:noteEntryCount,annotation_posts_offline:posts.length};
  }""".replace('INPUT',json.dumps({'draft':draft_text})))
  product.start()
  reconnected=js("""async page=>{
   const input=INPUT;
   const posts=[];
   page.on('request',req=>{if(req.method()==='POST'&&req.url().includes('/annotations'))posts.push(req.url());});
   await page.evaluate(()=>document.dispatchEvent(new Event('visibilitychange')));
   await page.waitForFunction(()=>document.querySelector('.service-state[data-state="verified"]'),undefined,{timeout:15000});
   let reopenedSheet=false;
   if(await page.locator('#note-body').count()===0){
    const toggle=page.locator('#reader-context-toggle');
    if(await toggle.getAttribute('aria-expanded')!=='true')await toggle.click();
    await page.locator('#reader-notes-tab').click();
    await page.locator('#note-body').waitFor({timeout:10000});
    reopenedSheet=true;
   }
   const bodyVal=await page.locator('#note-body').inputValue();
   const saveEnabled=!(await page.locator('#note-save').isDisabled());
   const serverNotes=await page.evaluate(async ver=>{const r=await fetch('/api/v1/versions/'+ver+'/annotations',{headers:{Authorization:'Bearer '+localStorage.getItem('haeryong.owner-session.v1')}});if(!r.ok)throw Error('notes read failed '+r.status);return (await r.json()).data.items;},input.version);
   if(bodyVal!==input.draft)throw Error('draft text lost after reconnect');
   if(!saveEnabled)throw Error('note-save did not re-enable after reconnect');
   if(serverNotes.length!==0||posts.length!==0)throw Error('server notes not empty or spurious POST after reconnect');
   return {reconnected_verified:true,reopened_sheet_after_remount:reopenedSheet,draft_preserved_reconnected:true,save_reenabled:true,server_notes_count:serverNotes.length,annotation_posts_reconnected:posts.length};
  }""".replace('INPUT',json.dumps({'draft':draft_text,'version':version})))
  proof['cases'].append({'kind':'TASK-009-06 real offline-daemon Chrome Notes disconnected/unsaved proof (zero model calls, real daemon stop/restart)','prep':prep,'degraded':degraded,'reconnected':reconnected})
 elif args.ai_disconnected_only:
  code=pathlib.Path(__file__).with_name('check_ai_disconnected.js').read_text()
  proof['ai_disconnected_driver_sha256']=hashlib.sha256(code.encode()).hexdigest()
  archive=work/'controlled-result.zip';archive.write_bytes(b'PK\x05\x06'+bytes(18))
  actual=js(code.replace('INPUT',json.dumps({'origin':product.endpoint,'route':route,'version':version,'document':document,'zip':str(archive),'screenshot':str(args.screenshot.resolve()) if args.screenshot else None})))
  proof['cases'].append({'kind':'EPIC-006 controlled rendered AI action eligibility/reconnect; actual shell/controller/HTTP and read-only ready-Draft fixture; zero provider submissions','actual':actual})
  assert actual['all_passed'], 'AI disconnected-control requirements failed; see structured case observations'
 elif args.provider_only:
  code=pathlib.Path(__file__).with_name('check_provider.js').read_text()
  proof['provider_driver_sha256']=hashlib.sha256(code.encode()).hexdigest()
  actual=js(code.replace('INPUT',json.dumps({'origin':product.endpoint,'route':route,'version':version,'screenshot':str(args.screenshot.resolve()) if args.screenshot else None})))
  proof['cases'].append({'kind':'TASK-006-03 actual production daemon/HTTP status and rendered keyboard/touch; explicitly controlled auth/quota UI states; no inference','actual':actual})
 elif args.backup_only:
  code=pathlib.Path(__file__).with_name('check_backup.js').read_text()
  proof['backup_driver_sha256']=hashlib.sha256(code.encode()).hexdigest()
  def backup_ui(phase):
   actual=js(code.replace('INPUT',json.dumps({'origin':product.endpoint,'token':owner['token'],'phase':phase})))
   proof['cases'].append({'kind':'TASK-005-05 actual Settings '+phase+'; disposable library','actual':actual})
  def local(args,code=0):
   r=subprocess.run([product.binary,*args,'--data-dir',str(product.data_dir),*owner['flags']],capture_output=True,text=True,env=env,timeout=90)
   assert r.returncode==code,'local copy command failed'
   return json.loads(r.stdout)['data']
  backup_ui('absent')
  accepted=local(['backup','create','--destination',str(work/'backups')])['result']
  product.job(owner,accepted['job_id'],timeout=90)
  complete=work/'backups'/accepted['set_id']
  backup_ui('complete')
  bad=work/'not-a-directory';bad.write_text('test-owned destination failure')
  failed=local(['backup','create','--destination',str(bad)])['result']
  deadline=time.monotonic()+90
  while time.monotonic()<deadline:
   state=product.data('GET','/api/v1/jobs/'+failed['job_id'],client=owner)['state']
   if state=='failed':break
   time.sleep(.05)
  assert state=='failed','failed destination did not settle'
  backup_ui('failed')
  moved=complete.with_name(complete.name+'.unavailable');complete.rename(moved)
  backup_ui('unavailable');moved.rename(complete)
  product.stop()
  trial_root=work/'trial-passed';trial_root.mkdir()
  product=h.Product(work/'haeryong',trial_root);product.initialize()
  plan=product.cli(['restore','plan','--input',str(complete)])['data']
  product.cli(['restore','apply',plan['plan_id'],'--confirm']);product.start();owner=product.owner('actual successful isolated trial')
  backup_ui('trial-passed');product.stop()
  trial_root=work/'trial-failed';trial_root.mkdir()
  product=h.Product(work/'haeryong',trial_root);product.initialize()
  subprocess.run(['go','build','-o',str(work/'trial-fixture'),'./internal/adapters/http/auth/browser/cmd/fixture'],cwd=REPO,env=env,capture_output=True,check=True,timeout=90)
  fault=subprocess.run([str(work/'trial-fixture'),'--directory',str(product.data_dir),'--trial-profile',product.profile,'--failed-trial-input',str(complete)],cwd=REPO,env=env,capture_output=True,text=True,timeout=90)
  assert fault.returncode==0,'test-owned isolated failed trial did not roll back'
  proof['trial_failure_fixture']=json.loads(fault.stdout)
  product.start();owner=product.owner('actual failed isolated trial')
  backup_ui('trial-failed')
 elif args.lifecycle_only:
  code=pathlib.Path(__file__).with_name('check_lifecycle.js').read_text()
  proof['lifecycle_driver_sha256']=hashlib.sha256(code.encode()).hexdigest()
  actual=js(code.replace('INPUT',json.dumps({'route':route,'version':version,'origin':product.endpoint,'document':document,'peer_token':product.owner('Lifecycle peer owner')['token'],'screenshot':str(args.screenshot.resolve()) if args.screenshot else None})))
  proof['cases'].append({'kind':'TASK-005-03/04 real lifecycle and guarded purge / synthetic data / viewport mouse keyboard; explicit hasTouch tap case', 'actual':actual})
  if args.screenshot:js('async page=>{await page.screenshot({path:'+json.dumps(str(args.screenshot.resolve()))+',fullPage:true});return true;}')
 elif args.notes_only:
  proof['notes_driver_sha256']=hashlib.sha256(pathlib.Path(__file__).with_name('check_notes.js').read_bytes()).hexdigest()
  code=pathlib.Path(__file__).with_name('check_notes.js').read_text()
  identity={'route':route,'version':version,'origin':product.endpoint,'document':document,'project':published.get('project_id','')}
  prepared=js(code.replace('INPUT',json.dumps(identity|{'phase':'prepare'})))
  # Explicit trusted-host HTML consent; preserve the original CAS/history assertions.
  call(['run-code',"async page=>{await page.locator('#note-new').click();await page.locator('#note-body').fill('cancelled unsaved draft');await page.getByRole('button',{name:'취소',exact:true}).click();}"])
  js("async page=>{await page.locator('#note-confirmation:modal [data-note-confirm]').click();return true;}")
  js("async page=>{await page.waitForFunction(()=>!document.querySelector('#note-body'));const notes=await page.evaluate(async()=>{const path='/api/v1/versions/'+location.pathname.split('/')[4]+'/annotations';return (await (await fetch(path,{headers:{Authorization:'Bearer '+localStorage.getItem('haeryong.owner-session.v1')}})).json()).data;});if(notes.items.length!==1||notes.items[0].body!=='deliberately merged'||notes.items[0].revision!==3)throw Error('Cancel changed saved note');return true;}")
  prepared['cancelPreservesSavedNote']=True
  call(['run-code',"async page=>{await page.locator('.note-entry').first().getByRole('button',{name:'현재 읽는 위치로 재연결',exact:true}).click();}"])
  js("async page=>{await page.locator('#note-confirmation:modal [data-note-confirm]').click();return true;}")
  js("async page=>{await page.getByRole('alert').filter({hasText:'재연결 위치'}).waitFor();return true;}")
  call(['run-code',"async page=>{await page.getByLabel('새 노트·재연결 범위').selectOption('page');await page.locator('.note-entry').first().getByRole('button',{name:'현재 읽는 위치로 재연결',exact:true}).click();}"])
  js("async page=>{await page.locator('#note-confirmation:modal [data-note-confirm]').click();return true;}")
  actual=prepared|js(code.replace('INPUT',json.dumps(identity|{'phase':'finish'})))
  actual|=js(code.replace('INPUT',json.dumps(identity|{'phase':'reattach-conflict'})))
  proof['cases'].append({'kind':'T-005-02-01..03 X19 C07 B-1 contribution; Notes/Revisit keyboard/touch; synthetic','actual':actual})
  if args.screenshot:js('async page=>{await page.screenshot({path:'+json.dumps(str(args.screenshot.resolve()))+',fullPage:true});return true;}')
 elif args.review_only:
  proof['review_driver_sha256']={name:hashlib.sha256(pathlib.Path(__file__).with_name(name).read_bytes()).hexdigest() for name in ['check_review.js','check_review_versions.js']}
  review_code=pathlib.Path(__file__).with_name('check_review.js').read_text()
  actual=js(review_code.replace('INPUT',json.dumps({'route':route,'version':version})))
  proof['cases'].append({'kind':'T-005-01-01 explicit whole-directory Review; synthetic assessment/frame guard; keyboard and touch','actual':actual})
  (source/'first.html').write_text(first+'<p>Second immutable version</p>')
  _,_,new=product.import_tree(owner,source,extra=('--document',document,'--base-version',version))
  versions_code=pathlib.Path(__file__).with_name('check_review_versions.js').read_text()
  actual=js(versions_code.replace('INPUT',json.dumps({'origin':product.endpoint,'document':document,'before':version,'after':new['version_id']})))
  proof['cases'].append({'kind':'T-005-01-02 and N4 exact Review state, Home links and last-Reviewed default','actual':actual})
  if args.screenshot:js('async page=>{await page.screenshot({path:'+json.dumps(str(args.screenshot.resolve()))+',fullPage:true});return true;}')
 else:
  smoke=js("""async page=>{
    const opens=[];
    page.on('request',r=>{if(r.method()==='POST'&&r.url().split('?')[0].endsWith('/render-sessions'))opens.push(r.url());});
    await page.goto(ROUTE);
    const frame=page.frameLocator('iframe[title="결과 뷰어"]');
    await frame.locator('#heading').waitFor({timeout:20000});
    await frame.locator('#increment').click();
    if(await frame.locator('#increment').textContent()!=='1')throw Error('author interaction failed');
    const f=page.frames().find(f=>f!==page.mainFrame()&&f.url().includes('first.html'));
    await f.waitForFunction(()=>window.moduleValue==='module-running'&&window.workerValue==='worker-running');
    await page.waitForFunction(()=>!document.body.textContent.includes('페이지를 여는 중…'));
    await f.evaluate(async()=>{await window.__haeryong.state({selection:'real Reader',text:'한글🌊'.repeat(1_800_000)});});
    await page.getByText('페이지 context를 확인했습니다.',{exact:true}).waitFor();
    await f.waitForFunction(()=>window.cdnFramework==='pass'||window.cdnFramework==='unavailable');
    const cdn=await f.evaluate(()=>window.cdnFramework);
    if(cdn!=='pass')throw Error('external Preact dependency unavailable; no CDN qualification');
    if(SCREENSHOT)await page.screenshot({path:SCREENSHOT,fullPage:true});
    const boundary=await f.evaluate(()=>{
      let dom=false,storage=false;try{parent.document.body;dom=true;}catch{}try{parent.localStorage;storage=true;}catch{}
      parent.postMessage({type:'management.delete',version_id:'forged',payload:{delete:true}},'*');
      return {hostDOMDenied:!dom,hostStorageDenied:!storage,nativeAbsent:!(window.wails||window.runtime||window.fixtureNativeCall||window.haeryongNative)};
    });
    if(!boundary.hostDOMDenied||!boundary.hostStorageDenied||!boundary.nativeAbsent)throw Error('Reader host/native boundary failed');
    const integrity=await page.evaluate(async()=>{
      const json=JSON.stringify({selection:'real Reader',text:'한글🌊'.repeat(1_800_000)}),bytes=new TextEncoder().encode(json);
      const digest=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes)),v=>v.toString(16).padStart(2,'0')).join('');
      const records=Object.keys(localStorage).filter(k=>k.startsWith('haeryong.context-transfer.v1:')).map(k=>JSON.parse(localStorage.getItem(k)));
      const record=records.find(r=>r.digest===digest);
      if(!record||record.offset!==bytes.length||record.receipt.bytes_sha256!==digest)throw Error('large context exact byte/digest mismatch');
      return {bytes:bytes.length,digest,canonicalPage:record.binding.page_path};
    });
    const personal=async(kind,pagePath)=>page.evaluate(async({kind,pagePath})=>{
      const u=new URL(location.href),parts=u.pathname.split('/'),v=parts[4];
      const response=await fetch('/api/v1/versions/'+v+'/'+kind+(pagePath?'?page='+encodeURIComponent(pagePath):''),{headers:{Authorization:'Bearer '+localStorage.getItem('haeryong.owner-session.v1')},credentials:'omit',redirect:'error'});
      if(!response.ok)throw Error('personal read '+response.status);return (await response.json()).data;
    },{kind,pagePath});
    const waitPersonal=async(kind,pagePath,test)=>{for(let i=0;i<80;i++){const value=await personal(kind,pagePath);if(test(value))return value;await page.waitForTimeout(100);}throw Error('personal state did not settle: '+kind);};
    const initialOpens=opens.length;
    const initialHistory=await page.evaluate(()=>history.length);
    await frame.locator('#next').click();
    await page.frameLocator('iframe').getByRole('heading',{name:'둘째 페이지',exact:true}).waitFor();
    await page.waitForFunction(()=>new URL(location.href).searchParams.get('page')==='nested/둘째.html');
    const secondURL=page.url();
    const secondHistory=await page.evaluate(()=>history.length);
    if(opens.length!==initialOpens)throw Error('child link reopened render delivery');
    const secondParams=await page.evaluate(value=>{const p=new URL(value).searchParams;return {query:p.get('page_query'),fragment:p.get('page_fragment')};},secondURL);
    if(secondParams.query!=='scenario=2'||secondParams.fragment!=='part')throw Error('child exact query/fragment lost');
    await page.goBack();
    await page.frameLocator('iframe').locator('#heading').waitFor();
    await page.waitForFunction(()=>new URL(location.href).searchParams.get('page')==='first.html');
    if(opens.length!==initialOpens)throw Error('child Back reopened render delivery');
    await page.goForward();
    await page.frameLocator('iframe').getByRole('heading',{name:'둘째 페이지',exact:true}).waitFor();
    await page.waitForFunction(()=>new URL(location.href).searchParams.get('page')==='nested/둘째.html');
    if(opens.length!==initialOpens)throw Error('child Forward reopened render delivery');
    const pointerBeforeDefault=await waitPersonal('reading-position',null,v=>v.value.page_path==='nested/둘째.html');
    const secondFrame=page.frames().find(f=>f!==page.mainFrame());
    await secondFrame.evaluate(()=>scrollTo(0,700));
    await waitPersonal('page-position','nested/둘째.html',v=>v.exists&&Math.abs(v.value.position.scroll_y-700)<5);
    await page.getByRole('button',{name:'기본 페이지로 지정',exact:true}).click();
    await page.getByText('기본 페이지를 저장했습니다.',{exact:true}).waitFor();
    const pointerAfterDefault=await personal('reading-position');
    if(pointerAfterDefault.etag!==pointerBeforeDefault.etag)throw Error('default changed last-opened pointer');
    await page.locator('dialog[aria-label="페이지 및 파일 목록"]').getByRole('link',{name:'first.html',exact:true}).click();
    await page.frameLocator('iframe').locator('#heading').waitFor();
    if(opens.length!==initialOpens+1)throw Error('host selection should open exactly one delivery');
    await waitPersonal('reading-position',null,v=>v.value.page_path==='first.html');
    const firstFrame=page.frames().find(f=>f!==page.mainFrame());
    await firstFrame.evaluate(()=>scrollTo(0,500));
    await waitPersonal('page-position','first.html',v=>v.exists&&Math.abs(v.value.position.scroll_y-500)<5);
    await page.getByRole('button',{name:'이어서 읽기',exact:true}).click();
    await page.waitForFunction(()=>!document.body.textContent.includes('페이지를 여는 중…'));
    await page.waitForTimeout(1000);
    const resumedScroll=await page.frames().find(f=>f!==page.mainFrame()).evaluate(()=>scrollY);
    if(Math.abs(resumedScroll-500)>5)throw Error('Continue did not restore saved page position: '+resumedScroll);
    const popupPromise=page.waitForEvent('popup');
    await page.frameLocator('iframe').locator('#popup').click();
    const popup=await popupPromise;
    await popup.waitForURL(u=>u.pathname.startsWith('/documents/'));
    if(popup.url().startsWith((await page.evaluate(value=>new URL(value).origin,f.url()))+'/'))throw Error('popup stayed on raw renderer');
    await popup.frameLocator('iframe').getByRole('heading',{name:'둘째 페이지',exact:true}).waitFor();
    const popupURL=popup.url(); await popup.close();
    await page.getByRole('button',{name:'새 버전 가져오기',exact:true}).click();
    const control=page.getByTestId('import-control'); await control.waitFor();
    const identity=await page.evaluate(()=>({document:location.pathname.split('/')[2],version:location.pathname.split('/')[4]}));
    await page.getByTestId('base-preview').filter({hasText:identity.version}).waitFor();
    const preselected=await control.evaluate(el=>({preselected:el.dataset.preselected,values:Array.from(el.querySelectorAll('select')).map(s=>({value:s.value,disabled:s.disabled}))}));
    if(preselected.preselected!=='true'||!preselected.values.some(s=>s.value===identity.document&&s.disabled))throw Error('Reader Import exact document not preselected');
    await page.getByRole('button',{name:'가져오기 패널 닫기',exact:true}).click();
    const baseRoute=page.url().split('?')[0];
    await page.goto(baseRoute);
    await page.frameLocator('iframe').getByRole('heading',{name:'둘째 페이지',exact:true}).waitFor();
    await page.getByRole('button',{name:'기본 페이지 설정 해제',exact:true}).click();
    await page.getByText('기본 페이지 설정을 해제했습니다.',{exact:true}).waitFor();
    await page.goto(baseRoute);
    await page.getByText('페이지를 선택하거나 원본 파일을 내려받으세요.',{exact:true}).waitFor();
    if(await page.locator('iframe').count()!==0)throw Error('multiple pages without default should show Files/Pages');
    return {url:page.url(),frame:null,cdn,boundary,integrity,resumedScroll,preselected,defaultPrecedence:true,clearDefaultFilesPages:true,interactive:true,module:true,worker:true,context:true,largeContext:true,childHistoryDelta:secondHistory-initialHistory,childNavigationNoNewDelivery:true,hostNewDelivery:true,defaultSaved:true,popupURL,iframeCount:await page.locator('iframe').count(),hostNative:await page.evaluate(()=>!!(window.wails||window.haeryongNative))};
  }""".replace('ROUTE',json.dumps(route)).replace('SCREENSHOT',json.dumps(str(args.screenshot.resolve()) if args.screenshot else None)))
  proof['cases'].append({'kind':'actual Reader first page / ordinary JS / module / worker / context', 'actual':smoke})
  assert smoke['childHistoryDelta']==1 and smoke['largeContext'] and smoke['interactive'] and smoke['context'] and smoke['iframeCount']==0 and not smoke['hostNative']
 if opened:proof['browser']=js('async page=>await page.evaluate(()=>navigator.userAgent)')
 assert fingerprints()==before,'Go/embed inputs changed during observations; do not attribute to stable candidate'
 proof['input_sha256']=hashlib.sha256(json.dumps(before,sort_keys=True).encode()).hexdigest()
 proof['complete']=True
finally:
 if opened:
  try:call(['close']);proof['browser_closed']=True
  except Exception:proof['browser_closed']=False
 if controlled_runner is not None:
  controlled_runner.close()
  proof['daemon_closed']=controlled_runner.process is None
 elif product is not None:
  if product.process is not None:product.stop()
  proof['daemon_closed']=product.process is None
 if orig_home is None:os.environ.pop('HOME',None)
 else:os.environ['HOME']=orig_home
 RECEIPT.write_text(json.dumps(proof,ensure_ascii=False,indent=2)+'\n')
assert proof['complete'] and proof['browser_closed'] and proof['daemon_closed']
shutil.rmtree(work)
print(json.dumps({'complete':True,'cases':len(proof['cases']),'scope':proof['scope'],'browser_closed':True,'daemon_closed':True}))
