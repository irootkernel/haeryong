"""Actual shared Chrome purpose discovery and metadata; synthetic public corpus, zero provider calls."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--browser-cli", type=Path, required=True)
parser.add_argument("--receipt", type=Path, required=True)
selection = parser.add_mutually_exclusive_group()
selection.add_argument("--saved-metadata-only", action="store_true", help="Observe current-authority metadata with labelled response/journal controls")
selection.add_argument("--reader-metadata-only", action="store_true", help="Observe mounted Reader names and exact metadata capability boundaries")
selection.add_argument("--corpus-manifest", type=Path, help="Already-ready Task05 saved corpus; no initialization/seed/provider")
parser.add_argument("--owner-credential-file", type=Path, help="Existing protected remembered-owner JSON, read only")
args = parser.parse_args()
if bool(args.corpus_manifest) != bool(args.owner_credential_file):
    parser.error("saved corpus and existing owner credential must be supplied together")
repo = Path(__file__).resolve().parents[5]
receipt = args.receipt.resolve()
assert receipt.parent.is_dir()
os.umask(0o077)
work = Path(tempfile.mkdtemp(prefix="purpose-browser-", dir=receipt.parent)).resolve()
sockets = Path(tempfile.mkdtemp(prefix="purpose-sockets-", dir="/tmp")).resolve()
env = os.environ | {"TMPDIR": str(work), "HAERYONG_TEST_STATE_DIR": str(work / "app-state"), "PYTHONDONTWRITEBYTECODE": "1", "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(sockets), "PLAYWRIGHT_DAEMON_SESSION_DIR": str(work / "registry")}
os.environ["HAERYONG_TEST_STATE_DIR"] = env["HAERYONG_TEST_STATE_DIR"]
def load(name, path):
    spec = importlib.util.spec_from_file_location(name, repo / path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module
h = load("purpose_harness", "tests/e2e/harness.py")
support = load("purpose_support", "tests/manual/purpose_support.py")
proof = {"scope": __doc__, "complete": False, "runtime": str(work), "cases": [], "provider_calls": 0}
product = None
opened = False
session = work.name
browser_cwd = work
def fingerprint():
    paths = [p for folder in ["cmd", "internal", "frontend/src"] for p in (repo / folder).rglob("*") if p.is_file() and (folder == "frontend/src" or p.suffix == ".go" and not p.name.endswith("_test.go") or "internal/webassets/dist/" in str(p) or p == repo / "internal/application/configuration/schema.json")]
    paths += [Path(__file__), repo / "tests/manual/purpose_support.py", Path(__file__).with_name("purpose_metadata_probe.js")]
    return {str(p.relative_to(repo)): hashlib.sha256(p.read_bytes()).hexdigest() for p in paths}
before = fingerprint()
def browser(arguments, result=False):
    run = subprocess.run([str(args.browser_cli.resolve()), "--session=" + session, *arguments], cwd=browser_cwd, env=env, capture_output=True, text=True, timeout=180)
    if run.returncode or "### Error" in run.stdout:
        secret = globals().get("owner", {}).get("token", "")
        proof["browser_error"] = (run.stdout + run.stderr).replace(secret, "[redacted]")[-2000:] if secret else (run.stdout + run.stderr)[-2000:]
        raise AssertionError("browser operation failed; see private receipt")
    if result:
        start = re.search(r"### Result\s*\n", run.stdout)
        assert start
        return json.JSONDecoder().raw_decode(run.stdout[start.end():].lstrip())[0]
def js(source):
    return browser(["run-code", source], True)
if args.corpus_manifest:
    try:
        corpus, token = support.load_authoring_corpus(args.corpus_manifest, args.owner_credential_file)
        owner = {"token": token}
        proof["scope"] = "Already-ready Task05 saved corpus; normal passive GET and actual Chrome, no init/seed/provider"
        proof["manifest_sha256"] = hashlib.sha256(args.corpus_manifest.read_bytes()).hexdigest()
        proof["readback"] = support.observe_authoring_corpus(corpus, token)
        credential_path = args.owner_credential_file.resolve(strict=True)
        # The installed CLI restricts file inputs to its starting cwd. Keep that
        # root at the supplied file\'s exact parent and all outputs in our work.
        browser_cwd = credential_path.parent
        browser_output = work / "browser-output"
        browser_config = work / "browser-config.json"
        browser_config.write_text(json.dumps({"outputDir": str(browser_output)}) + "\n")
        env["PLAYWRIGHT_MCP_CONFIG"] = str(browser_config)
        env["PLAYWRIGHT_MCP_OUTPUT_DIR"] = str(browser_output)
        proof["browser_workspace"] = {"cwd": str(browser_cwd), "config": str(browser_config), "output_dir": str(browser_output)}
        opened = True
        browser(["open", corpus["endpoint"] + "/health/live", "--browser", "chrome", "--profile", str(work / "profile"), "--config", str(browser_config)])
        # run-code's installed VM exposes Page, not Node fs. Use the supported
        # file-input API with only the existing path in argv; no upload occurs.
        activation = """async page=>{
          const expected=EXPECTED,path=CREDENTIAL_PATH;
          await page.evaluate(expected=>{if(window.top!==window.self||location.origin!==new URL(expected.endpoint).origin)throw Error('trusted owner origin required');const input=document.createElement('input');input.type='file';input.id='task05-existing-owner';input.hidden=true;document.body.appendChild(input);},expected);
          let stage='file-select';
          try{
            await page.locator('#task05-existing-owner').setInputFiles(path);
            stage='file-read';
            const failure=await page.evaluate(async expected=>{
              const input=document.querySelector('#task05-existing-owner');
              let stage='file-read';
              try{
                const owner=JSON.parse(await input.files[0].text());
                stage='binding';
                if(owner.endpoint.replace(/\\/$/,'')!==expected.endpoint.replace(/\\/$/,'')||owner.library_id!==expected.library_id||typeof owner.token!=='string'||!owner.token)throw Error('remembered owner binding mismatch');
                stage='session-store';
                localStorage.setItem('haeryong.owner-session.v1',owner.token);
                return null;
              }catch{return stage;}finally{input.remove();}
            },expected);
            if(failure!==null){
              if(['file-read','binding','session-store'].includes(failure))stage=failure;
              throw Error('remembered owner activation failed');
            }
            return true;
          }catch{
            try{await page.evaluate(()=>document.querySelector('#task05-existing-owner')?.remove());}catch{}
            throw Error('remembered owner activation failed:'+stage);
          }
        }"""
        js(activation.replace("EXPECTED", json.dumps({"endpoint": corpus["endpoint"], "library_id": corpus["library_id"]})).replace("CREDENTIAL_PATH", json.dumps(str(credential_path))))
        constants = dict(corpus, work=str(work), selection="authoring-corpus")
        probe = Path(__file__).with_name("purpose_metadata_probe.js")
        proof["probe_sha256"] = hashlib.sha256(probe.read_bytes()).hexdigest()
        proof["cases"].append(js(probe.read_text().replace("CONSTANTS", json.dumps(constants, ensure_ascii=False))))
        proof["after_readback"] = support.observe_authoring_corpus(corpus, token)
        proof["observations_complete"] = True
    except BaseException as error:
        proof["error"] = str(error).replace(globals().get("token", ""), "[redacted]")[:1500] if globals().get("token") else str(error)[:1500]
        raise
    finally:
        original_error = sys.exc_info()[0] is not None
        cleanup = {"token_removed": not opened, "browser_close_returned": not opened}
        if opened:
            try:
                cleanup["token_removed"] = js("async page=>await page.evaluate(()=>{localStorage.removeItem('haeryong.owner-session.v1');return localStorage.getItem('haeryong.owner-session.v1')===null;})") is True
            except BaseException:
                cleanup["token_removed"] = False
            try:
                browser(["close"])
                cleanup["browser_close_returned"] = True
            except BaseException:
                cleanup["browser_close_returned"] = False
        profile = work / "profile"
        if cleanup["browser_close_returned"] and profile.exists():
            try:
                shutil.rmtree(profile)
            except OSError:
                pass
        cleanup["owned_profile_removed"] = not profile.exists()
        try:
            shutil.rmtree(sockets)
        except OSError:
            pass
        cleanup["owned_sockets_removed"] = not sockets.exists()
        cleanup["complete"] = all(cleanup.values())
        proof["cleanup"] = cleanup
        proof["complete"] = proof.get("observations_complete", False) and cleanup["complete"]
        proof["inputs_unchanged"] = before == fingerprint()
        proof["inputs"] = before
        proof["driver_sha256"] = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
        proof["credential_mode"] = "Existing protected owner JSON read only; no credential/token copy file"
        receipt.write_text(json.dumps(proof, ensure_ascii=False, indent=2) + "\n")
        if not cleanup["complete"] and not original_error:
            raise AssertionError("saved browser observations retained; owned cleanup incomplete")
    raise SystemExit(0)
try:
    build_argv = ["go", "build", "-tags", "haeryong_test_state", "-o", str(work / "haeryong"), "./cmd/haeryong"]
    subprocess.run(build_argv, cwd=repo, env=env, check=True, capture_output=True, timeout=180)
    proof["build"] = {"argv": build_argv, "binary_sha256": hashlib.sha256((work / "haeryong").read_bytes()).hexdigest(), "renderer_state": env["HAERYONG_TEST_STATE_DIR"], "scope": "Existing path-only test-state override; real product handlers/auth/render/storage"}
    product = h.Product(work / "haeryong", work)
    product.initialize()
    nonexistent_provider = work / "nonexistent-provider"
    assert not nonexistent_provider.exists()
    product.start(provider_binary=nonexistent_provider)
    owner = product.owner("Purpose Chrome")
    product.enable_ai(owner)
    corpus = support.seed(product, owner, work, draft=True)
    opened = True
    browser(["open", product.endpoint + "/health/live", "--browser", "chrome", "--profile", str(work / "profile")])
    js("async page=>{await page.evaluate(token=>localStorage.setItem('haeryong.owner-session.v1',token)," + json.dumps(owner["token"]) + ");return true;}")
    capabilities = product.data("GET", "/api/v1/capabilities", client=owner)
    constants = dict(corpus, endpoint=product.endpoint, work=str(work), library=capabilities["library_id"], runtime=capabilities["runtime_generation"], principal=owner["session"]["principal_id"], selection="reader-metadata" if args.reader_metadata_only else "saved-metadata")
    script = r"""async page=>{
      const c=CONSTANTS, facts=[];
      const check=(ok,message)=>{if(!ok)throw Error(message);};
      const purpose=()=>page.getByLabel('문서 목적',{exact:true});
      const list=()=>page.getByTestId('library-document');
      const go=async value=>{await purpose().selectOption(value);await page.waitForFunction(()=>!document.querySelector('[data-testid="library-count"]')?.textContent.includes('불러오는 중'));};
      const noOverflow=async()=>page.evaluate(()=>({width:innerWidth,document:document.documentElement.scrollWidth,body:document.body.scrollWidth}));
      await page.setViewportSize({width:1280,height:900});
      await page.goto(c.endpoint+'/library?project_id='+c.project);
      await purpose().waitFor();
      await go('plan');await page.waitForFunction(()=>document.querySelectorAll('[data-testid="library-document"]').length===1);
      const row=list().first();check(await row.getByText('Producing project',{exact:true}).isVisible(),'snapshot missing');
      check((await row.innerText()).includes('Renamed project'),'current project name missing');
      await purpose().focus();await purpose().press('Tab');check(!(await purpose().evaluate(el=>el===document.activeElement)),'purpose keyboard focus could not leave control');await purpose().selectOption('result_report');
      check(await purpose().inputValue()==='result_report','purpose selection not applied');
      await page.waitForFunction(()=>new URL(location.href).searchParams.get('document_purpose')==='result_report');
      await page.waitForFunction(()=>document.querySelectorAll('[data-testid="library-document"]').length===2);
      await page.goBack();check(page.url().includes('document_purpose=plan'),'Back lost purpose');
      await page.goForward();await page.reload();await purpose().waitFor();check(await purpose().inputValue()==='result_report','reload/Forward lost purpose');
      facts.push('desktop selector, keyboard focus traversal, Back/Forward/reload and historical/current project labels');
      await go('plan');
      await page.getByLabel('검색어',{exact:true}).fill('needle');await page.getByLabel('검색 버전',{exact:true}).selectOption('all');await page.getByLabel('검색 종류',{exact:true}).selectOption('page');
      await page.getByLabel('검색어',{exact:true}).press('Enter');
      await page.waitForFunction(()=>document.querySelectorAll('[data-testid="search-hit"]').length===2);
      await page.getByRole('button',{name:'검색 지우기',exact:true}).click();
      check(page.url().includes('document_purpose=plan'),'Clear lost purpose');
      await page.waitForFunction(()=>document.querySelectorAll('[data-testid="library-document"]').length===1);
      const original=await list().first().getByRole('link',{name:'결과 읽기',exact:true}).getAttribute('href');
      check(original.includes(c.records.plan.version_id),'read basis mismatch');
      await list().first().getByRole('link',{name:'결과 읽기',exact:true}).focus();await page.keyboard.press('Enter');
      await page.locator('.version-header .purpose-metadata').waitFor();
      check((await page.locator('.version-header').innerText()).includes('Producing project'),'Reader snapshot missing');
      check((await page.locator('.version-header').innerText()).includes('Renamed project'),'Reader association missing');
      check((await page.locator('.version-header').innerText()).includes('출처 기준'),'source basis missing');
      await page.screenshot({path:c.work+'/reader-desktop.png'});
      facts.push('actual exact Reader metadata/source presentation and keyboard opening');
      await page.goto(c.endpoint+'/library?project_id='+c.project+'&document_purpose=plan');await purpose().waitFor();
      await page.getByRole('button',{name:'설명 생성',exact:true}).click();
      const sheet=page.getByRole('dialog',{name:'설명 생성',exact:true});
      await sheet.waitFor({state:'visible'});await sheet.getByLabel(/^대상 문서/).selectOption(c.records.plan.document_id);
      await page.waitForFunction(()=>document.querySelector('[aria-label="생성할 문서 목적"]')?.value==='plan');
      await sheet.getByLabel('생성할 문서 목적',{exact:true}).focus();await sheet.getByLabel('생성할 문서 목적',{exact:true}).press('Tab');await sheet.getByLabel('생성할 문서 목적',{exact:true}).selectOption('result_report');
      check(await sheet.getByLabel('생성할 문서 목적',{exact:true}).inputValue()==='result_report','generation purpose selection failed');
      check((await sheet.innerText()).includes('실제 워크플로 승인'),'purpose/approval distinction missing');
      await page.screenshot({path:c.work+'/generation-desktop.png'});
      await sheet.getByRole('button',{name:'초안 관리',exact:true}).click();
      await sheet.locator('.draft-choice').filter({hasText:c.records.draft.draft_id}).click();
      await sheet.getByRole('region',{name:'선택한 초안',exact:true}).waitFor();
      check((await sheet.getByRole('region',{name:'선택한 초안',exact:true}).innerText()).includes('결정 요청'),'actual saved draft purpose missing');
      check((await sheet.getByRole('region',{name:'선택한 초안',exact:true}).innerText()).includes('Renamed project'),'draft admission snapshot missing');
      await page.screenshot({path:c.work+'/draft-desktop.png'});
      facts.push('actual generation inherited purpose and focus traversal/edit; local-authoring saved draft metadata; no generation submitted');
      await sheet.getByRole('button',{name:'닫기',exact:true}).click();
      await page.setViewportSize({width:390,height:844});
      await go('plan');const geometry=await noOverflow();check(geometry.document<=geometry.width+1,'narrow Library overflow');
      await page.screenshot({path:c.work+'/library-narrow.png'});
      const target=list().first().getByRole('link',{name:'결과 읽기',exact:true});await target.scrollIntoViewIfNeeded();const box=await target.boundingBox();const touch=await page.context().newCDPSession(page);await touch.send('Emulation.setTouchEmulationEnabled',{enabled:true});await touch.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:box.x+box.width/2,y:box.y+box.height/2}]});await touch.send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});await touch.detach();
      await page.locator('.version-header .purpose-metadata').waitFor();await page.screenshot({path:c.work+'/reader-narrow.png'});
      const readerGeometry=await noOverflow();check(readerGeometry.document<=readerGeometry.width+1,'narrow Reader overflow');
      facts.push('390px Library/Reader emulated Chrome touch and actual geometry');
      const legacy=await page.context().newPage();
      await legacy.route('**/api/v1/capabilities',async route=>{const response=await route.fetch();const reply=await response.json();delete reply.data.features.purpose_discovery;await route.fulfill({response,json:reply});});
      await legacy.goto(c.endpoint+'/library?project_id='+c.project);await legacy.getByTestId('library-document').first().waitFor();
      check(await legacy.getByLabel('문서 목적',{exact:true}).count()===0,'old metadata capability exposed filtering');
      check(await legacy.locator('.purpose-metadata').count()===0,'old list metadata absence misclassified');
      await legacy.getByLabel('검색어',{exact:true}).fill('needle');await legacy.getByLabel('검색어',{exact:true}).press('Enter');await legacy.getByTestId('search-hit').first().waitFor();
      check(await legacy.locator('.purpose-metadata').count()===0,'old search metadata absence misclassified');await legacy.close();
      facts.push('controlled older metadata-only capability hides unavailable list/search projections');
      return {facts,geometry,readerGeometry};
    }"""
    if args.saved_metadata_only or args.reader_metadata_only:
        probe = Path(__file__).with_name("purpose_metadata_probe.js")
        script = probe.read_text()
        proof["probe_sha256"] = hashlib.sha256(probe.read_bytes()).hexdigest()
        proof["controlled_scope"] = "Recovery journal fixture points at a real local-authoring draft. Saved selection uses labelled HTTP/SSE faults; Reader selection separates actual production configuration rename from held/error project reads and compatible-service capability/optional-field controls. No generation admission or provider execution asserted."
    outcome = js(script.replace("CONSTANTS", json.dumps(constants, ensure_ascii=False)))
    proof["cases"].append(outcome)
    if outcome.get("failed"):
        raise AssertionError("narrow Reader observation failed: " + outcome.get("phase", "unknown"))
    product.stop()
    proof["complete"] = True
except BaseException as error:
    proof["error"] = str(error)[:1500]
    if opened:
        try:
            proof["diagnostic"] = js("async page=>({url:page.url(),dialogs:await page.locator('dialog').evaluateAll(nodes=>nodes.map(n=>({label:n.getAttribute('aria-label'),open:n.open,text:n.innerText.slice(0,2500)}))),labels:await page.locator('dialog label').allTextContents()})")
        except BaseException:
            pass
    raise
finally:
    if opened:
        try:
            browser(["close"])
        except BaseException:
            pass
    if product:
        product.close()
    proof["inputs_unchanged"] = before == fingerprint()
    proof["inputs"] = before
    proof["driver_sha256"] = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
    receipt.write_text(json.dumps(proof, ensure_ascii=False, indent=2) + "\n")
    shutil.rmtree(sockets)
    if proof["complete"]:
        shutil.rmtree(work / "profile", ignore_errors=True)
