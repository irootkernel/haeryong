"""Exercise the real Make aggregate with harmless substituted leaf commands."""
import os
from pathlib import Path
import subprocess
import sys

import pytest

pytestmark = pytest.mark.unit


def prepared_go_fixture(tmp_path, monkeypatch, *, ambient_version='go1.27.4', cached_version='go1.27.1', cached_arch='arm64', cached=True):
    """Executable fixtures exercise subprocess identity and child PATH selection."""
    import json
    cache = tmp_path / 'module-cache'
    log = tmp_path / 'go-calls.jsonl'

    def install(root, version, arch, name):
        binary = root / 'bin'
        binary.mkdir(parents=True)
        metadata = {'GOVERSION': version, 'GOHOSTOS': 'darwin', 'GOHOSTARCH': arch,
                    'GOROOT': str(root), 'GOMODCACHE': str(cache), 'CC': str(binary / 'fixture-cc')}
        script = f'#!{sys.executable}\n' + '''import json, os, pathlib, sys
metadata = json.loads(METADATA)
with pathlib.Path(LOG).open('a') as out:
    out.write(json.dumps({'tool': NAME, 'argv': sys.argv[1:], 'GOTOOLCHAIN': os.environ.get('GOTOOLCHAIN'), 'GOPROXY': os.environ.get('GOPROXY')})+'\\n')
if sys.argv[1:2] == ['env']:
    if os.environ.get('GOROOT') not in (None, metadata['GOROOT']):
        sys.exit('inherited wrong GOROOT')
    for key in sys.argv[2:]:
        print(metadata[key])
else:
    print(json.dumps({'tool': NAME, 'version': metadata['GOVERSION'], 'GOROOT': os.environ.get('GOROOT'), 'GOTOOLCHAIN': os.environ.get('GOTOOLCHAIN')}))
'''.replace('METADATA', repr(json.dumps(metadata))).replace('LOG', repr(str(log))).replace('NAME', repr(name))
        for filename in ['go', 'gofmt']:
            path = binary / filename
            path.write_text(script)
            path.chmod(0o700)
        compiler = binary / 'fixture-cc'
        compiler.write_text(f'#!{sys.executable}\n')
        compiler.chmod(0o700)
        return root

    ambient = install(tmp_path / 'ambient', ambient_version, 'arm64', 'ambient')
    exact = cache / 'golang.org' / 'toolchain@v0.0.1-go1.27.1.darwin-arm64'
    if cached:
        install(exact, cached_version, cached_arch, 'cached')
    monkeypatch.setenv('PATH', str(ambient / 'bin') + os.pathsep + os.defpath)
    monkeypatch.setenv('GOROOT', str(tmp_path / 'inherited-other-distribution'))
    return ambient, exact, log


@pytest.mark.parametrize('path_exact', [False, True])
def test_exact_go_toolchain_selects_only_prepared_pinned_distribution(tmp_path, monkeypatch, path_exact):
    import json
    from tests import run_checks as r
    ambient, exact, log = prepared_go_fixture(tmp_path, monkeypatch, ambient_version='go1.27.1' if path_exact else 'go1.27.4')
    original = dict(os.environ)
    selected = r.select_go_toolchain('1.27.1')
    root = ambient if path_exact else exact
    assert selected['version'] == 'go1.27.1'
    assert selected['go'] == str(root / 'bin/go')
    assert selected['gofmt'] == str(root / 'bin/gofmt')
    assert selected['goroot'] == str(root)
    assert selected['origin'] == ('PATH' if path_exact else 'module-cache')
    assert dict(os.environ) == original  # Resolver probes do not alter the caller.
    calls = [json.loads(line) for line in log.read_text().splitlines()]
    assert calls and all(x['argv'][0] == 'env' for x in calls)
    assert all(x['GOTOOLCHAIN'] == 'local' and x['GOPROXY'] == 'off' for x in calls)


@pytest.mark.parametrize('fault', ['missing', 'wrong-version', 'wrong-host', 'missing-gofmt'])
def test_exact_go_toolchain_rejects_unavailable_or_mismatched_cache(tmp_path, monkeypatch, fault):
    import json
    from tests import run_checks as r
    _, exact, log = prepared_go_fixture(tmp_path, monkeypatch, cached=fault != 'missing',
        cached_version='go1.27.4' if fault == 'wrong-version' else 'go1.27.1',
        cached_arch='amd64' if fault == 'wrong-host' else 'arm64')
    if fault == 'missing-gofmt':
        (exact / 'bin/gofmt').unlink()
    original = dict(os.environ)
    with pytest.raises(RuntimeError, match='Required Go toolchain: 1.27.1'):
        r.select_go_toolchain('1.27.1')
    assert dict(os.environ) == original
    calls = [json.loads(line) for line in log.read_text().splitlines()]
    assert calls and all(x['argv'][0] == 'env' for x in calls)  # No install/download fallback.
    assert all(x['GOTOOLCHAIN'] == 'local' and x['GOPROXY'] == 'off' for x in calls)


def test_exact_go_toolchain_reports_missing_path_go(tmp_path, monkeypatch):
    from tests import run_checks as r
    monkeypatch.setenv('PATH', str(tmp_path / 'absent'))
    with pytest.raises(RuntimeError, match='go is missing from PATH'):
        r.select_go_toolchain('1.27.1')


@pytest.mark.parametrize('stage', ['prepare', 'unit', 'integration', 'e2e'])
def test_exact_go_toolchain_reaches_every_leaf_and_nested_child(tmp_path, monkeypatch, stage):
    import json
    from tests import run_checks as r
    _, exact, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / 'repo'
    root.mkdir()
    (root / 'go.mod').write_text('module fixture\n\ngo 1.27.1\n')
    work = tmp_path / 'run'
    work.mkdir(mode=0o700)
    monkeypatch.setattr(r, 'ROOT', root)
    monkeypatch.setattr(r, 'run_root', lambda: work)
    monkeypatch.setattr(sys, 'argv', ['run_checks.py', stage])
    monkeypatch.delenv('PYTEST_ADDOPTS', raising=False)
    monkeypatch.setattr(r.platform, 'system', lambda: 'Darwin')
    monkeypatch.setattr(r.platform, 'machine', lambda: 'arm64')
    calls = []

    def observe(name, env):
        calls.append(name)
        assert env['GOROOT'] == str(exact)
        assert env['PATH'].split(os.pathsep)[0] == str(exact / 'bin')
        assert env['GOTOOLCHAIN'] == 'local' and env['GOPROXY'] == 'off'
        for tool in ['go', 'gofmt']:
            value = json.loads(subprocess.check_output([tool, 'probe'], env=env, text=True))
            assert value == {'tool': 'cached', 'version': 'go1.27.1', 'GOROOT': str(exact), 'GOTOOLCHAIN': 'local'}
        child = json.loads(subprocess.check_output([sys.executable, '-c',
            'import shutil,json,os; print(json.dumps({"go":shutil.which("go"),"gofmt":shutil.which("gofmt"),"GOROOT":os.environ["GOROOT"]}))'], env=env, text=True))
        assert child == {'go': str(exact / 'bin/go'), 'gofmt': str(exact / 'bin/gofmt'), 'GOROOT': str(exact)}

    monkeypatch.setattr(r, 'prepare', lambda work, env, keep: observe('prepare', env))
    monkeypatch.setattr(r, 'go_suite', lambda layer, work, env, keep, **kw: observe('go-' + layer, env))
    monkeypatch.setattr(r, 'pytest_suite', lambda layer, paths, work, env, keep, **kw: observe('pytest-' + layer, env))
    monkeypatch.setattr(r, 'build_e2e_binaries', lambda bin_dir, env: (bin_dir.mkdir(parents=True, exist_ok=True), (bin_dir / 'haeryong').write_text(''), (bin_dir / 'f12').write_text(''), bin_dir)[-1])
    assert r.main() == 0
    expected = {'prepare': ['prepare'], 'unit': ['go-unit', 'pytest-unit'],
                'integration': ['go-integration', 'pytest-integration'],
                'e2e': ['pytest-e2e-system', 'pytest-e2e-ui']}
    assert calls == expected[stage]
    env_subdir = 'int' if stage == 'integration' else stage
    env_doc = json.loads((work / env_subdir / 'environment.json').read_text())
    selected = env_doc['go_toolchain']
    assert selected['version'] == 'go1.27.1' and selected['origin'] == 'module-cache'
    assert selected['go'] == str(exact / 'bin/go')
    assert 1 <= env_doc['parallel_workers'] <= 4
    assert env_doc['port_band_offset'] == 0

STAGES = ["prepare", "unit", "int", "e2e"]


@pytest.mark.parametrize("failure", [None, *STAGES])
@pytest.mark.parametrize("keep_default", [None, "0"])
def test_parallel_make_is_serial_once_and_stops_at_the_first_failure(tmp_path, failure, keep_default):
    root = Path(__file__).resolve().parents[2]
    (tmp_path / "Makefile").write_bytes((root / "Makefile").read_bytes())
    leaf = tmp_path / "leaf"
    leaf.write_text(f"#!{sys.executable}\n" + '''import os, pathlib, sys, time
stage = sys.argv[-1]
with pathlib.Path(os.environ["ORDER"]).open("a") as stream:
    stream.write("start " + stage + "\\n")
    stream.flush()
    time.sleep(0.01)
    stream.write("end " + stage + "\\n")
sys.exit(7 if stage == os.environ.get("FAIL_STAGE") else 0)
''')
    leaf.chmod(0o700)
    order = tmp_path / "order"
    env = os.environ | {"ORDER": str(order), "FAIL_STAGE": failure or ""}
    for name in ("MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "KEEP_GOING"):env.pop(name, None)
    arguments=["make", "-j8", "test", f"PYTHON={leaf}"]
    if keep_default is not None:arguments.append("KEEP_GOING="+keep_default)
    result = subprocess.run(arguments, cwd=tmp_path,
                            env=env, capture_output=True, timeout=10)
    expected = STAGES if failure is None else STAGES[:STAGES.index(failure)+1]
    assert order.read_text().splitlines() == [f"{event} {stage}" for stage in expected for event in ("start", "end")]
    assert (result.returncode == 0) is (failure is None)


def test_test_run_root_rejects_unverified_shared_and_symlink_directories(tmp_path, monkeypatch):
    from tests import run_checks

    root = tmp_path / "shared"
    root.mkdir(mode=0o700)
    monkeypatch.setenv("HAERYONG_TEST_RUN_ROOT", str(root))
    with pytest.raises(RuntimeError, match="unverified"):
        run_checks.run_root()
    alias = tmp_path / "alias"
    alias.symlink_to(root, target_is_directory=True)
    monkeypatch.setenv("HAERYONG_TEST_RUN_ROOT", str(alias))
    with pytest.raises(RuntimeError, match="non-symlink"):
        run_checks.run_root()


def test_ambient_collection_only_options_cannot_replace_a_required_gate(monkeypatch):
    from tests import run_checks

    monkeypatch.setenv("PYTEST_ADDOPTS", "--collect-only")
    monkeypatch.setattr(sys, "argv", ["run_checks.py", "unit"])
    monkeypatch.setattr(run_checks, "toolchain", lambda: pytest.fail("must refuse before starting the stage"))
    with pytest.raises(RuntimeError, match="PYTEST_ADDOPTS must be unset"):
        run_checks.main()


@pytest.mark.parametrize("override", [False, True])
def test_make_selects_local_test_python_and_preserves_explicit_override(tmp_path, override):
    root = Path(__file__).resolve().parents[2]
    (tmp_path / "Makefile").write_bytes((root / "Makefile").read_bytes())
    selected = tmp_path / ".venv" / "bin" / "python"
    selected.parent.mkdir(parents=True)
    explicit = tmp_path / "explicit-python"
    for path in (selected, explicit):
        path.write_text(f"#!{sys.executable}\n" + "import pathlib, sys\npathlib.Path('selected').write_text(sys.argv[0])\n")
        path.chmod(0o700)
    env = dict(os.environ)
    for name in ("PYTHON", "MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "KEEP_GOING"):env.pop(name, None)
    args = ["make", "test-unit"]
    if override:
        args.append(f"PYTHON={explicit}")
    result = subprocess.run(args, cwd=tmp_path, env=env, capture_output=True, timeout=10)
    assert result.returncode == 0
    assert (tmp_path / (tmp_path / "selected").read_text()).resolve() == (explicit if override else selected)


@pytest.mark.parametrize('target,stages', [('test', STAGES), ('test-e2e', STAGES[-1:])])
@pytest.mark.parametrize('mode', ['pass', 'ordinary', 'raw-code', 'fatal', 'cancel'])
def test_keep_going_serial_once_and_leaf_control_results(tmp_path, target, stages, mode):
    root = Path(__file__).resolve().parents[2]
    (tmp_path / 'Makefile').write_bytes((root / 'Makefile').read_bytes())
    leaf = tmp_path / 'leaf'
    leaf.write_text(f'#!{sys.executable}\n' + '''import os,pathlib,sys
stage=sys.argv[3]
assert sys.argv[4:]==['--keep-going']
with pathlib.Path('order').open('a') as f:f.write(stage+'\\n')
mode=os.environ['MODE']
# Raw child codes belong in leaf artifacts. The Make loop sees only leaf control.
sys.exit((2 if mode=='fatal' else 130 if mode=='cancel' else 1) if mode!='pass' and stage==os.environ['FIRST'] else 0)
''')
    leaf.chmod(0o700)
    result = subprocess.run(['make','-j8',target,'KEEP_GOING=1',f'PYTHON={leaf}'], cwd=tmp_path,
                            env=os.environ | {'MODE':mode,'FIRST':stages[0]}, capture_output=True, timeout=10)
    assert (tmp_path/'order').read_text().splitlines() == (stages[:1] if mode in ('fatal','cancel') else stages)
    assert (result.returncode == 0) == (mode == 'pass')


@pytest.mark.parametrize('keep', [False, True])
def test_leaf_go_failure_does_not_hide_python_in_keep_going(tmp_path, monkeypatch, keep):
    from tests import run_checks as r
    monkeypatch.setattr(sys,'argv',['run_checks.py','unit']+(['--keep-going'] if keep else []))
    monkeypatch.delenv('PYTEST_ADDOPTS',raising=False)
    monkeypatch.setattr(r,'toolchain',lambda:None)
    monkeypatch.setattr(r.platform,'platform',lambda:'test-only-host')
    monkeypatch.setattr(r,'run_root',lambda:tmp_path)
    monkeypatch.setattr(r.subprocess,'check_output',lambda *a,**k:'darwin\narm64\n')
    calls=[]
    def go(*args, **kwargs):
        calls.append('go')
        raise r.CheckFailure('compile failed (raw child 2)')
    monkeypatch.setattr(r,'go_suite',go)
    monkeypatch.setattr(r,'pytest_suite',lambda *a, **kw:calls.append('python'))
    if keep:
        assert r.main()==1
        assert calls==['go','python']
    else:
        with pytest.raises(r.CheckFailure):r.main()
        assert calls==['go']


def test_prepare_keeps_all_independent_syntax_digests_and_builds_without_rewrite(tmp_path,monkeypatch):
    from tests import run_checks as r
    import json
    monkeypatch.setattr(r,'ROOT',tmp_path)
    for folder in ['cmd','internal','tests/contracts','docs/testing']:(tmp_path/folder).mkdir(parents=True,exist_ok=True)
    source=tmp_path/'cmd/main.go';source.write_bytes(b'package main;func main(){}\n')
    (tmp_path/'conftest.py').write_text('def (')
    (tmp_path/'tests/bad.py').write_text('if :')
    (tmp_path/'tests/contracts/manifest.json').write_text(json.dumps({'files':[{'path':p,'bytes':0,'sha256':'wrong'} for p in ['cmd/main.go','conftest.py']]}))
    calls=[]
    def command(args,log,env,**kwargs):
        calls.append(args)
        log.write_text('cmd/main.go\n' if args[0]=='gofmt' else '')
        if args[:2]==['go','build'] and env['GOOS']=='darwin' and env['GOARCH']=='arm64':raise r.CheckFailure('first cross-build failed')
    monkeypatch.setattr(r,'command',command)
    monkeypatch.setattr(r,'validate_layers',lambda:None)
    monkeypatch.setattr(r,'validate_ginkgo_dry_run',lambda work, env: None)
    monkeypatch.setattr(r,'validate_unit_db_isolation',lambda work, env: None)
    monkeypatch.setattr(r,'validate_upper_layer_deps',lambda work, env: None)
    work=tmp_path/'work';work.mkdir()
    before=source.read_bytes()
    with pytest.raises(r.CheckFailure):r.prepare(work,{},True)
    failures=json.loads((work/'failures.json').read_text())
    names={f['check'] for f in failures}
    assert {'format','syntax:conftest.py','syntax:tests/bad.py','digest:cmd/main.go','digest:conftest.py','haeryong-darwin-arm64'}<=names
    assert [a[3] for a in calls if a[:2]==['go','build']]==[str(work/('haeryong-'+os+'-'+arch)) for os in ['darwin','linux'] for arch in ['arm64','amd64']]
    assert calls[0][1]=='-l' and source.read_bytes()==before


@pytest.mark.parametrize('code',[1,2,4,7])
def test_command_preserves_raw_child_exit_separate_from_control(tmp_path,code):
    from tests import run_checks as r
    import json
    log=tmp_path/'child.log'
    with pytest.raises(r.CheckFailure):r.command([sys.executable,'-B','-c',f'raise SystemExit({code})'],log,dict(os.environ))
    result=json.loads(log.with_suffix('.status.json').read_text())
    assert result['exit_code']==code and result['signal'] is None and not result['timed_out']


def test_command_shows_milestones_and_wait_before_quiet_child_finishes(tmp_path, monkeypatch, capsys):
    from tests import run_checks as r
    import json, threading, time

    monkeypatch.setattr(r, "PROGRESS_INTERVAL", .05)  # observation cadence, not the child deadline
    release, metadata, log = (tmp_path / name for name in ("release", "progress.log", "child.log"))
    code = '''import pathlib,sys,time
release,metadata=map(pathlib.Path,sys.argv[1:])
print('PRIVATE PRODUCT OUTPUT',flush=True)
metadata.write_text('PYTEST [1/1] START controlled_test\\n')
deadline=time.monotonic()+15
while not release.exists() and time.monotonic()<deadline:time.sleep(.01)
assert release.exists()
with metadata.open('a') as stream:stream.write('PYTEST [1/1] PASSED controlled_test\\n')
'''
    script = tmp_path / "quiet_child.py"
    script.write_text(code)
    argv = [sys.executable, "-B", str(script), str(release), str(metadata)]
    observed = []
    def watch_console():
        output = ""
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            output += capsys.readouterr().out
            if "WAIT child:" in output and "PYTEST [1/1] START controlled_test" in output:
                observed.append(output)
                break
            time.sleep(.01)
        release.touch()
    watcher = threading.Thread(target=watch_console)
    watcher.start()
    try:
        r.command(argv, log, dict(os.environ), timeout=20, progress=metadata)
    finally:
        release.touch()
        watcher.join(timeout=15)
    assert not watcher.is_alive() and observed, "milestones and wait must be visible before releasing the child"
    output = observed[0] + capsys.readouterr().out
    assert "START child:" in output and "PYTEST [1/1] PASSED controlled_test" in output
    assert "PRIVATE PRODUCT OUTPUT" not in output
    assert log.read_text() == "PRIVATE PRODUCT OUTPUT\n"
    assert json.loads(log.with_suffix('.status.json').read_text()) == {
        'argv': argv,
        'exit_code': 0, 'signal': None, 'timed_out': False,
    }


def test_unavailable_progress_observer_does_not_lose_child_result(tmp_path, monkeypatch):
    from tests import run_checks as r
    import json

    def unavailable(_):
        raise RuntimeError("controlled unavailable thread")
    monkeypatch.setattr(r.threading.Thread, "start", unavailable)
    log = tmp_path / 'child.log'
    with pytest.raises(r.CheckFailure):
        r.command([sys.executable, '-B', '-c', 'raise SystemExit(7)'], log, dict(os.environ))
    result = json.loads(log.with_suffix('.status.json').read_text())
    assert result['exit_code'] == 7 and result['signal'] is None and not result['timed_out']


def test_pytest_milestones_include_teardown_and_omit_parameter_values(tmp_path):
    root = Path(__file__).resolve().parents[2]
    for name in ("conftest.py", "pytest.ini"):
        (tmp_path / name).write_bytes((root / name).read_bytes())
    (tmp_path / 'test_progress.py').write_text('''import pytest
pytestmark=pytest.mark.unit
@pytest.fixture
def bad_teardown():
 yield
 raise RuntimeError('controlled teardown failure')
@pytest.fixture
def bad_setup():
 raise RuntimeError('controlled setup failure')
def test_teardown(bad_teardown):pass
def test_setup(bad_setup):pass
@pytest.mark.parametrize('value',['PRIVATE_PARAMETER_VALUE'])
def test_pass(value):assert value
@pytest.mark.skip(reason='controlled required skip')
def test_skip():pass
''')
    progress = tmp_path / "progress.log"
    env = os.environ | {'PYTEST_DISABLE_PLUGIN_AUTOLOAD': '1', 'HAERYONG_REQUIRED_TEST_STAGE': 'unit'}
    env.pop('PYTEST_ADDOPTS', None)
    result = subprocess.run([sys.executable, '-B', '-m', 'pytest', '--haeryong-progress', str(progress),
                             'test_progress.py'], cwd=tmp_path, env=env, capture_output=True, timeout=30)
    assert result.returncode == 1
    lines = progress.read_text().splitlines()
    assert lines[0] == 'PYTEST collected 4 tests'
    assert len([line for line in lines if '] START ' in line]) == 4
    for index, outcome, name in [(1, 'FAILED', 'test_teardown'), (2, 'FAILED', 'test_setup'),
                                  (3, 'PASSED', 'test_pass'), (4, 'SKIPPED', 'test_skip')]:
        assert any(line.startswith(f'PYTEST [{index}/4] {outcome} test_progress.py::{name}; elapsed=') for line in lines)
    assert not any('PRIVATE_PARAMETER_VALUE' in line for line in lines)
    assert not any('PASSED test_progress.py::test_teardown' in line for line in lines)


def test_timeout_stops_owned_descendant_and_keeps_failure(tmp_path):
    from tests import run_checks as r
    import json,signal,time
    childfile=tmp_path/'child'
    code="import subprocess,sys,time; p=subprocess.Popen([sys.executable,'-c','import time; time.sleep(60)']); open(sys.argv[1],'w').write(str(p.pid)); time.sleep(60)"
    log=tmp_path/'timeout.log'
    with pytest.raises(r.CheckFailure):r.command([sys.executable,'-B','-c',code,str(childfile)],log,dict(os.environ),timeout=1)
    result=json.loads(log.with_suffix('.status.json').read_text())
    assert result['timed_out'] and result['signal'] in (signal.SIGTERM,signal.SIGKILL)
    descendant=int(childfile.read_text())
    # ps distinguishes an OS-owned reaping zombie from a surviving runnable child.
    state=subprocess.run(['ps','-o','stat=','-p',str(descendant)],capture_output=True,text=True,timeout=5).stdout.strip()
    assert not state or state.startswith('Z')
    later=tmp_path/'later.log';r.command([sys.executable,'-B','-c','pass'],later,dict(os.environ))


@pytest.mark.parametrize('keep',[False,True])
def test_native_argv_preserves_defaults_and_opt_in(tmp_path,monkeypatch,keep):
    from tests import run_checks as r
    import json
    calls=[]
    def command(args,log,env,**kwargs):
        calls.append(args)
        if args[:3] == ['go', 'tool', 'ginkgo']:
            directory = Path(next(a.split('=', 1)[1] for a in args if a.startswith('--output-dir=')))
            name = next(a.split('=', 1)[1] for a in args if a.startswith('--json-report='))
            (directory / name).write_text(json.dumps([{'SuitePath':'./fixture','SuiteSucceeded':True,'SpecReports':[{'LeafNodeLabels':['unit'],'State':'passed'}]}]))
    monkeypatch.setattr(r,'command',command);monkeypatch.setattr(r,'go_packages',lambda _:['./fixture'])
    monkeypatch.setattr(r,'dry_run_select_packages',lambda layer, deploy, candidates, work, env, stem: list(candidates))
    r.go_suite('unit',tmp_path,{},keep);r.pytest_suite('unit',['tests/unit'],tmp_path,{},keep)
    r.pytest_suite('integration',['tests/contracts'],tmp_path,{},keep)
    r.pytest_suite('e2e',['tests/e2e'],tmp_path,{},keep)
    assert ('--keep-going' in calls[0])==keep
    assert f'--procs={r.parallel_workers()}' in calls[0]
    assert f'--output-dir={tmp_path}' in calls[0]
    assert '--json-report=go-unit.json' in calls[0]
    assert '--label-filter=unit && !deploy' in calls[0]
    assert ('-x' in calls[1])==(not keep) and 'xdist' not in calls[1]
    assert ('-x' in calls[2])==(not keep) and 'xdist' not in calls[2]
    assert ('-x' in calls[3])==(not keep)
    assert ['-p', 'xdist', '-n', str(r.parallel_workers()), '--dist', 'worksteal'] == calls[3][calls[3].index('-p'):calls[3].index('-p')+6]


@pytest.mark.parametrize('sig',[15,2])
def test_cancellation_cleans_child_group_and_never_starts_later_check(tmp_path,sig):
    import signal,time,json
    root=Path(__file__).resolve().parents[2]
    ready=tmp_path/'ready';later=tmp_path/'later'
    script='''import sys,signal
from pathlib import Path
from tests import run_checks as r
signal.signal(signal.SIGTERM,r.interrupt);signal.signal(signal.SIGINT,r.interrupt)
try:
 r.command([sys.executable,'-B','-c',"import pathlib,sys,time; pathlib.Path(sys.argv[1]).write_text('ready'); time.sleep(60)",sys.argv[1]],Path(sys.argv[3]),dict(__import__('os').environ))
 Path(sys.argv[2]).write_text('incorrect continuation')
except r.RunInterrupted as e:sys.exit(128+e.signum)
'''
    proc=subprocess.Popen([sys.executable,'-B','-c',script,str(ready),str(later),str(tmp_path/'child.log')],cwd=root,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    try:
        deadline=time.monotonic()+10
        while not ready.exists() and time.monotonic()<deadline:
            assert proc.poll() is None
            time.sleep(.01)
        assert ready.exists()
        proc.send_signal(sig)
        assert proc.wait(timeout=10)==128+sig
        assert not later.exists()
        status=json.loads((tmp_path/'child.status.json').read_text())
        assert status['signal'] in (signal.SIGTERM,signal.SIGKILL)
        assert status['timed_out'] is False and status['exit_code'] < 0
    finally:
        if proc.poll() is None:proc.kill();proc.wait(timeout=5)


def test_leaf_global_setup_failure_is_fatal_control(tmp_path):
    root=Path(__file__).resolve().parents[2]
    result=subprocess.run([sys.executable,'-B','tests/run_checks.py','unit','--keep-going'],cwd=root,
                          env=os.environ|{'PYTEST_ADDOPTS':'--collect-only'},capture_output=True,timeout=10)
    assert result.returncode==2 and b'PYTEST_ADDOPTS must be unset' in result.stderr


@pytest.mark.parametrize('report',[None,'{','{}','[{}]','[{"SpecReports":null}]','[{"SpecReports":{}}]','[{"SpecReports":[null]}]','[{"SpecReports":[{}]}]','[{"SpecReports":[{"State":"passed","LeafNodeLabels":7}]}]'])
def test_malformed_go_reports_are_check_failures_and_python_still_runs(tmp_path,monkeypatch,report):
    from tests import run_checks as r
    monkeypatch.setattr(r,'go_packages',lambda _:['./fixture'])
    monkeypatch.setattr(r,'dry_run_select_packages',lambda layer, deploy, candidates, work, env, stem: list(candidates))
    def command(*args,**kwargs):
        if report is not None:(tmp_path/'go-unit.json').write_text(report)
    monkeypatch.setattr(r,'command',command)
    checks=r.Checks(tmp_path,True);calls=[]
    checks.run('go',lambda:r.go_suite('unit',tmp_path,{},True))
    checks.run('python',lambda:calls.append('ran'))
    assert calls==['ran'] and len(checks.failures)==1



def test_ginkgo_relative_report_reaches_exact_work_directory(tmp_path, monkeypatch):
    """Use a real short child with pinned Ginkgo's output-dir join behavior."""
    from tests import run_checks as r
    import json
    root = tmp_path / 'repository'
    suite = root / 'fixture'
    suite.mkdir(parents=True)
    work = tmp_path / 'artifacts'
    work.mkdir()
    binary = tmp_path / 'bin'
    binary.mkdir()
    observed = tmp_path / 'argv.json'
    fake = binary / 'go'
    fake.write_text(f'#!{sys.executable}\n' + '''import json, pathlib, sys
args = sys.argv[1:]
assert args[:2] == ['tool', 'ginkgo']
pathlib.Path(OBSERVED).write_text(json.dumps(args))
name = next(x.split('=', 1)[1] for x in args if x.startswith('--json-report='))
directory = next((x.split('=', 1)[1] for x in args if x.startswith('--output-dir=')), SUITE)
# filepath.Join in pinned Ginkgo retains directory even for a slash-prefixed
# name. The old absolute name therefore lands below SuitePath, not work.
report = pathlib.Path(directory) / name.lstrip('/')
report.parent.mkdir(parents=True, exist_ok=True)
report.write_text(json.dumps([{'SuitePath': SUITE, 'SuiteSucceeded': True,
    'SpecReports': [{'State': 'passed', 'LeafNodeLabels': ['integration']}]}]))
'''.replace('OBSERVED', repr(str(observed))).replace('SUITE', repr(str(suite))))
    fake.chmod(0o700)
    monkeypatch.setattr(r, 'ROOT', root)
    monkeypatch.setattr(r, 'go_packages', lambda _: ['./fixture'])
    monkeypatch.setattr(r, 'dry_run_select_packages', lambda layer, deploy, candidates, work, env, stem: list(candidates))
    env = os.environ | {'PATH': str(binary) + os.pathsep + os.environ['PATH']}
    r.go_suite('integration', work, env)
    args = json.loads(observed.read_text())
    assert f'--output-dir={work}' in args
    assert '--json-report=go-integration.json' in args
    assert (work / 'go-integration.json').is_file()
    assert not any(suite.rglob('go-integration.json'))
    status = json.loads((work / 'go-integration.status.json').read_text())
    assert status['exit_code'] == 0 and not status['timed_out']


@pytest.mark.parametrize('fault', ['missing-primary', 'failed-primary', 'duplicate', 'unexpected', 'process-failed', 'complete'])
def test_ginkgo_report_requires_every_requested_suite_and_keeps_primary_failure(tmp_path, monkeypatch, fault):
    from tests import run_checks as r
    import json
    def passed(path):
        return {'SuitePath': path, 'SuiteSucceeded': True,
                'SpecReports': [{'State': 'passed', 'LeafNodeLabels': ['integration']}]}
    reports = [passed('./prefix'), passed(str(r.ROOT / 'sqlite')), passed('./later')]
    if fault == 'missing-primary':
        reports.pop(1)
    elif fault == 'failed-primary':
        reports[1]['SuiteSucceeded'] = False
        reports[1]['SpecReports'][0]['State'] = 'failed'
    elif fault == 'duplicate':
        reports.append(passed('./sqlite'))
    elif fault == 'unexpected':
        reports.append(passed('./foreign'))
    if fault in ('missing-primary', 'failed-primary'):
        reports[-1] = {'SuitePath': './later', 'SuiteSucceeded': False,
                       'SpecialSuiteFailureReasons': ['Suite did not run because prior suites failed'],
                       'SpecReports': None}
    monkeypatch.setattr(r, 'go_packages', lambda _: ['./prefix', './sqlite', './later'])
    monkeypatch.setattr(r, 'dry_run_select_packages', lambda layer, deploy, candidates, work, env, stem: list(candidates))
    def command(args, output, env, **kwargs):
        directory = Path(next(a.split('=', 1)[1] for a in args if a.startswith('--output-dir=')))
        name = next(a.split('=', 1)[1] for a in args if a.startswith('--json-report='))
        (directory / name).write_text(json.dumps(reports))
        if fault != 'complete':
            raise r.CheckFailure('go exit 1')
    monkeypatch.setattr(r, 'command', command)
    if fault == 'complete':
        r.go_suite('integration', tmp_path, {})
        return
    with pytest.raises(r.CheckFailure) as caught:
        r.go_suite('integration', tmp_path, {})
    message = str(caught.value)
    expected = {'missing-primary': 'Missing suite report: ./sqlite',
                'failed-primary': 'SuiteSucceeded=false', 'duplicate': 'Duplicate suite report:',
                'unexpected': 'Unexpected suite report:', 'process-failed': 'go exit 1'}
    assert expected[fault] in message
    if fault in ('missing-primary', 'failed-primary'):
        assert './later: Suite did not run because prior suites failed' in message
        assert message.index(expected[fault]) < message.index('./later:')
        assert 'go exit 1' in message


def test_ginkgo_timeout_keeps_failed_and_unrun_suite_reasons_and_continues(tmp_path, monkeypatch):
    from tests import run_checks as r
    import json

    reports = [
        {"SuitePath": "./source", "SuiteSucceeded": False,
         "SpecialSuiteFailureReasons": ["Suite Timeout Elapsed"],
         "SpecReports": [{"State": "timedout", "LeafNodeLabels": ["integration"]}]},
        {"SuitePath": "./ai-workflows", "SuiteSucceeded": False,
         "SpecialSuiteFailureReasons": ["Suite did not run because the timeout elapsed"],
         "SpecReports": None},
    ]
    monkeypatch.setattr(r, "go_packages", lambda _: ["./source", "./ai-workflows"])
    monkeypatch.setattr(r, "dry_run_select_packages", lambda layer, deploy, candidates, work, env, stem: list(candidates))
    def command(*args, **kwargs):
        (tmp_path / "go-integration.json").write_text(json.dumps(reports))
        raise r.CheckFailure("Required command failed: go (exit 1, timeout False)")
    monkeypatch.setattr(r, "command", command)
    checks = r.Checks(tmp_path, True)
    later = []
    checks.run("go-integration", lambda: r.go_suite("integration", tmp_path, {}, True))
    checks.run("later", lambda: later.append("ran"))
    assert later == ["ran"] and len(checks.failures) == 1
    message = checks.failures[0]["error"]
    assert "./source: Suite Timeout Elapsed" in message
    assert "./ai-workflows: Suite did not run because the timeout elapsed" in message
    assert "exit 1" in message and "malformed" not in message


@pytest.mark.parametrize('manifest',['{','{}','{"files":{}}','{"files":[{},null]}'])
def test_malformed_manifest_retains_independent_prepare_remainder(tmp_path,monkeypatch,manifest):
    from tests import run_checks as r
    import json
    monkeypatch.setattr(r,'ROOT',tmp_path)
    (tmp_path/'tests/contracts').mkdir(parents=True);(tmp_path/'conftest.py').write_text('pass')
    (tmp_path/'tests/contracts/manifest.json').write_text(manifest)
    calls=[]
    def command(args,log,env,**kwargs):calls.append(args);log.write_text('')
    monkeypatch.setattr(r,'command',command)
    monkeypatch.setattr(r,'validate_layers',lambda:None)
    monkeypatch.setattr(r,'validate_ginkgo_dry_run',lambda work, env: None)
    monkeypatch.setattr(r,'validate_unit_db_isolation',lambda work, env: None)
    monkeypatch.setattr(r,'validate_upper_layer_deps',lambda work, env: None)
    work=tmp_path/'work';work.mkdir()
    with pytest.raises(r.CheckFailure):r.prepare(work,{},True)
    assert len([args for args in calls if args[:2]==['go','build']])==4
    assert any(args[:2]==['go','mod'] for args in calls)
    assert json.loads((work/'failures.json').read_text())


@pytest.mark.parametrize('stop',['cancel','cleanup-failure'])
@pytest.mark.parametrize('status_fails',[False,True])
def test_stop_control_survives_evidence_failure_and_never_continues(tmp_path,monkeypatch,stop,status_fails):
    from tests import run_checks as r
    import signal
    class Child:
        pid=123
        returncode=-15
        def wait(self,**kwargs):
            if stop=='cancel':raise r.RunInterrupted(signal.SIGTERM)
            raise subprocess.TimeoutExpired('fixture',1)
    monkeypatch.setattr(r.subprocess,'Popen',lambda *a,**k:Child())
    def cleanup(_):
        if stop=='cleanup-failure':raise r.FatalSetup('cleanup uncertain')
    monkeypatch.setattr(r,'stop_children',cleanup)
    original=Path.write_text
    def write(path,*args,**kwargs):
        if status_fails and path.name.endswith('.status.json'):raise OSError('status unavailable')
        return original(path,*args,**kwargs)
    monkeypatch.setattr(Path,'write_text',write)
    checks=r.Checks(tmp_path,True);later=[]
    with pytest.raises(r.RunInterrupted if stop=='cancel' else r.FatalSetup):
        checks.run('child',lambda:r.command(['fixture'],tmp_path/'child.log',{},timeout=1))
        checks.run('later',lambda:later.append(True))
    assert not later


@pytest.mark.parametrize("group_state", ["absent", "zombies", "unrelated-opaque-state"])
def test_sigkill_eperm_uses_only_current_reaped_owned_group_evidence(tmp_path, monkeypatch, group_state):
    from tests import run_checks as r
    import errno, json, signal

    group = max(os.getpid(), os.getpgrp()) + 100000  # synthetic; killpg is fault-injected below
    calls, snapshots = [], []
    class Child:
        pid = group
        returncode = None
        def wait(self, *, timeout):
            calls.append(("wait", timeout))
            if timeout == 17:
                raise subprocess.TimeoutExpired("owned-fixture", timeout)
            self.returncode = -signal.SIGTERM
            return self.returncode
    child = Child()
    monkeypatch.setattr(r.subprocess, "Popen", lambda *a, **k: child)
    def killpg(pgid, sig):
        assert pgid == group
        calls.append(("signal", sig))
        if sig == signal.SIGKILL:
            raise PermissionError(errno.EPERM, "injected owned group EPERM")
    monkeypatch.setattr(r.os, "killpg", killpg)
    def snapshot(argv, **kwargs):
        snapshots.append(argv)
        assert argv == ["ps", "-A", "-o", "pid=,pgid=,uid=,stat="]
        assert kwargs["timeout"] == 5 and kwargs["capture_output"] and kwargs["encoding"] == "ascii"
        assert kwargs["env"]["LC_ALL"] == "C"
        assert child.returncode == -signal.SIGTERM and ("wait", 0) in calls
        # An unrelated runnable process with another UID must not be selected.
        text = f"{os.getpid()} {os.getpgrp()} {os.geteuid()} S\n{group+9} {group+9} {os.geteuid()+1} R\n{group+10} {group+10} -2 SS\n"
        if group_state == "unrelated-opaque-state":
            text += f"{group+11} {group+11} -2 synthetic-unknown-state\n"
        if group_state == "zombies":
            text += f"{group+1} {group} {os.geteuid()} Z\n{group+2} {group} {os.geteuid()} Z+\n"
        return subprocess.CompletedProcess(argv, 0, text, "")
    monkeypatch.setattr(r.subprocess, "run", snapshot)
    handlers = {sig: signal.getsignal(sig) for sig in (signal.SIGINT, signal.SIGTERM)}
    checks = r.Checks(tmp_path, True); later = []
    checks.run("timeout", lambda: r.command(["owned-fixture"], tmp_path / "child.log", {}, timeout=17))
    checks.run("later", lambda: later.append("ran"))
    assert later == ["ran"] and len(checks.failures) == 1
    status = json.loads((tmp_path / "child.status.json").read_text())
    assert status == {"argv": ["owned-fixture"], "exit_code": -signal.SIGTERM, "signal": signal.SIGTERM, "timed_out": True}
    assert snapshots == [["ps", "-A", "-o", "pid=,pgid=,uid=,stat="]]
    assert [item for item in calls if item[0] == "signal"] == [("signal", signal.SIGTERM), ("signal", signal.SIGKILL)]
    assert ("wait", 5) in calls and {sig: signal.getsignal(sig) for sig in handlers} == handlers


@pytest.mark.parametrize("fault", [
    "runnable", "stopped", "foreign-zombie", "foreign-signed-uid", "mixed", "unknown-state", "bad-pid", "bad-group", "bad-uid",
    "missing-field", "extra-field", "duplicate-pid", "blank-line", "empty", "truncated", "missing-caller",
    "wrong-caller-uid", "wrong-caller-group", "unknown-caller-state", "unrelated-bad-pid", "unrelated-extra-field", "stderr", "failed", "timeout", "unavailable", "undecodable",
])
def test_sigkill_eperm_unknown_or_live_group_is_fatal_and_stops_later_checks(tmp_path, monkeypatch, fault):
    from tests import run_checks as r
    import errno, json, signal

    group = max(os.getpid(), os.getpgrp()) + 100000  # no real group is signalled
    class Child:
        pid = group
        returncode = None
        def wait(self, *, timeout):
            if timeout == 17:
                raise subprocess.TimeoutExpired("owned-fixture", timeout)
            self.returncode = -signal.SIGTERM
            return self.returncode
    monkeypatch.setattr(r.subprocess, "Popen", lambda *a, **k: Child())
    signals = []
    def killpg(pgid, sig):
        assert pgid == group; signals.append(sig)
        if sig == signal.SIGKILL:
            raise PermissionError(errno.EPERM, "injected EPERM")
    monkeypatch.setattr(r.os, "killpg", killpg)
    def snapshot(argv, **kwargs):
        if fault == "timeout":raise subprocess.TimeoutExpired(argv, 5)
        if fault == "unavailable":raise FileNotFoundError("injected missing ps")
        if fault == "undecodable":raise UnicodeDecodeError("ascii", b"\xff", 0, 1, "injected invalid metadata")
        caller = f"{os.getpid()} {os.getpgrp()} {os.geteuid()} S\n"
        row = f"{group+1} {group} {os.geteuid()} Z\n"
        if fault == "runnable":row = row.replace(" Z", " R")
        if fault == "stopped":row = row.replace(" Z", " T")
        if fault == "foreign-zombie":row = f"{group+1} {group} {os.geteuid()+1} Z\n"
        if fault == "foreign-signed-uid":row = f"{group+1} {group} -2 Z\n"
        if fault == "mixed":row += f"{group+2} {group} {os.geteuid()} S\n"
        if fault == "unknown-state":row = row.replace(" Z", " ?")
        if fault == "bad-pid":row = f"invalid {group} {os.geteuid()} Z\n"
        if fault == "bad-group":row = f"{group+1} -1 {os.geteuid()} Z\n"
        if fault == "bad-uid":row = f"{group+1} {group} owner Z\n"
        if fault == "missing-field":row = f"{group+1} {group} {os.geteuid()}\n"
        if fault == "extra-field":row = row.rstrip() + " argv-not-requested\n"
        if fault == "duplicate-pid":row += row
        if fault == "blank-line":row += "\n"
        if fault == "unknown-caller-state":caller = caller.replace(" S", " synthetic-unknown-state")
        if fault == "unrelated-bad-pid":row += f"invalid {group+9} -2 synthetic-unknown-state\n"
        if fault == "unrelated-extra-field":row += f"{group+9} {group+9} -2 synthetic-unknown-state extra\n"
        if fault == "wrong-caller-uid":caller = f"{os.getpid()} {os.getpgrp()} {os.geteuid()+1} S\n"
        if fault == "wrong-caller-group":caller = f"{os.getpid()} {group+9} {os.geteuid()} S\n"
        text = ("" if fault == "missing-caller" else caller) + row
        if fault == "empty":text = ""
        if fault == "truncated":text = text.rstrip("\n")
        return subprocess.CompletedProcess(argv, 1 if fault == "failed" else 0, text, "injected error" if fault == "stderr" else "")
    monkeypatch.setattr(r.subprocess, "run", snapshot)
    handlers = {sig: signal.getsignal(sig) for sig in (signal.SIGINT, signal.SIGTERM)}
    checks = r.Checks(tmp_path, True); later = []
    with pytest.raises(r.FatalSetup):
        checks.run("timeout", lambda: r.command(["owned-fixture"], tmp_path / "child.log", {}, timeout=17))
        checks.run("later", lambda: later.append(True))
    assert not later and not checks.failures
    assert signals == [signal.SIGTERM, signal.SIGKILL]
    status = json.loads((tmp_path / "child.status.json").read_text())
    assert status["timed_out"] is True  # no fabricated successful command
    assert status["exit_code"] == -signal.SIGTERM and status["signal"] == signal.SIGTERM, "known leader exit survives fatal descendant cleanup"
    assert {sig: signal.getsignal(sig) for sig in handlers} == handlers


@pytest.mark.parametrize("fault", ["term-eperm", "kill-eacces", "leader-not-reaped", "leader-unknown"])
def test_cleanup_does_not_generalize_permission_exception_or_leader_termination(monkeypatch, fault):
    from tests import run_checks as r
    import errno, signal
    group = max(os.getpid(), os.getpgrp()) + 100000
    class Child:
        pid = group
        returncode = None
        def wait(self, *, timeout):
            if fault == "leader-not-reaped":raise subprocess.TimeoutExpired("owned-fixture", timeout)
            if fault != "leader-unknown":self.returncode = -signal.SIGTERM
            return self.returncode
    def killpg(pgid, sig):
        assert pgid == group
        if sig == signal.SIGTERM and fault == "term-eperm":raise PermissionError(errno.EPERM, "injected TERM EPERM")
        if sig == signal.SIGKILL:raise PermissionError(errno.EACCES if fault == "kill-eacces" else errno.EPERM, "injected kill denial")
    monkeypatch.setattr(r.os, "killpg", killpg)
    monkeypatch.setattr(r.subprocess, "run", lambda *a, **k: pytest.fail("unqualified permission errors must not inspect metadata"))
    handlers = {sig: signal.getsignal(sig) for sig in (signal.SIGINT, signal.SIGTERM)}
    with pytest.raises(r.FatalSetup):r.stop_children(Child())
    assert {sig: signal.getsignal(sig) for sig in handlers} == handlers


@pytest.mark.parametrize("ignore_term", [False, True])
def test_actual_ready_descendant_term_and_kill_cleanup_retains_timeout_and_continues(tmp_path, monkeypatch, ignore_term):
    from tests import run_checks as r
    import json, signal, time
    ready = tmp_path / "descendant-ready"
    # The descendant publishes readiness only AFTER its selected TERM behavior
    # is installed. The real command timeout starts after that barrier.
    descendant_code = "import os,pathlib,signal,sys,time; signal.signal(signal.SIGTERM,signal.SIG_IGN if sys.argv[2]=='ignore' else signal.SIG_DFL); pathlib.Path(sys.argv[1]).write_text(str(os.getpid())); time.sleep(60)"
    parent_code = "import subprocess,sys,time; subprocess.Popen([sys.executable,'-B','-c',sys.argv[1],sys.argv[2],sys.argv[3]]); time.sleep(60)"
    argv = [sys.executable, "-B", "-c", parent_code, descendant_code, str(ready), "ignore" if ignore_term else "normal"]
    original_popen, original_killpg = subprocess.Popen, os.killpg
    owned, sent = [], []
    def prepared(args, **kwargs):
        process = original_popen(args, **kwargs)
        if args == argv:
            owned.append(process)
            deadline = time.monotonic() + 15
            while not ready.exists() and time.monotonic() < deadline:
                assert process.poll() is None, "owned leader exited before descendant readiness"
                time.sleep(.01)
            if not ready.exists():
                original_killpg(process.pid, signal.SIGKILL);process.wait(timeout=5)
                pytest.fail("owned descendant did not reach its TERM readiness barrier")
        return process
    def killpg(pgid, sig):
        assert owned and pgid == owned[0].pid, "signals must target only this newly owned group"
        sent.append(sig);return original_killpg(pgid, sig)
    monkeypatch.setattr(r.subprocess, "Popen", prepared)
    monkeypatch.setattr(r.os, "killpg", killpg)
    try:
        checks = r.Checks(tmp_path, True)
        checks.run("actual-timeout", lambda: r.command(argv, tmp_path / "actual.log", dict(os.environ), timeout=1))
        assert len(checks.failures) == 1 and owned[0].returncode == -signal.SIGTERM
        status = json.loads((tmp_path / "actual.status.json").read_text())
        assert status["timed_out"] and status["exit_code"] == -signal.SIGTERM and status["signal"] == signal.SIGTERM
        assert signal.SIGTERM in sent and (not ignore_term or signal.SIGKILL in sent)
        pid = int(ready.read_text()); deadline = time.monotonic() + 5
        while True:
            observation = subprocess.run(["ps", "-p", str(pid), "-o", "pid=,pgid=,uid=,stat="], capture_output=True, text=True, timeout=5)
            fields = observation.stdout.split()
            if not fields:assert observation.returncode == 1;break
            assert observation.returncode == 0 and len(fields) == 4
            assert [int(value) for value in fields[:3]] == [pid, owned[0].pid, os.geteuid()]
            if fields[3].startswith("Z"):break
            assert time.monotonic() < deadline, "newly owned descendant remained runnable after cleanup"
            time.sleep(.01)
        assert r.owned_group_is_drained(owned[0].pid), "actual native ps grammar must establish this fresh group's drained state"
        # Restore only instrumentation before a fresh independent actual command;
        # production cleanup/timeout semantics stay in force throughout.
        monkeypatch.setattr(r.subprocess, "Popen", original_popen)
        monkeypatch.setattr(r.os, "killpg", original_killpg)
        checks.run("later", lambda: r.command([sys.executable, "-B", "-c", "pass"], tmp_path / "later.log", dict(os.environ)))
        assert (tmp_path / "later.status.json").is_file() and len(checks.failures) == 1
    finally:
        # Every failure path still owns only this newly launched fixture. The
        # direct Popen handle, or the ready descendant's exact current PID/group/
        # UID, must establish ownership before emergency cleanup signals it.
        if owned:
            leader = owned[0]
            active_leader = leader.poll() is None
            active_descendant = False
            if ready.exists():
                descendant = int(ready.read_text())
                current = subprocess.run(["ps", "-p", str(descendant), "-o", "pid=,pgid=,uid=,stat="], capture_output=True, text=True, timeout=5)
                fields = current.stdout.split()
                assert not current.stderr, "cleanup metadata errors are not absence"
                if fields:
                    assert current.returncode == 0 and len(fields) == 4
                    assert [int(value) for value in fields[:3]] == [descendant, leader.pid, os.geteuid()]
                    active_descendant = not fields[3].startswith("Z")
                else:
                    assert current.returncode == 1
            if active_leader or active_descendant:
                try:
                    original_killpg(leader.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            leader.wait(timeout=5)


def test_unreaped_fatal_cleanup_keeps_unknown_raw_child_status(tmp_path, monkeypatch):
    from tests import run_checks as r
    import errno, json, signal
    group = max(os.getpid(), os.getpgrp()) + 100000
    class Child:
        pid = group
        returncode = None
        def wait(self, *, timeout):
            raise subprocess.TimeoutExpired("owned-fixture", timeout)
    monkeypatch.setattr(r.subprocess, "Popen", lambda *a, **k: Child())
    def killpg(pgid, sig):
        assert pgid == group
        if sig == signal.SIGKILL:
            raise PermissionError(errno.EPERM, "injected inability to establish terminal leader")
    monkeypatch.setattr(r.os, "killpg", killpg)
    monkeypatch.setattr(r.subprocess, "run", lambda *a, **k: pytest.fail("an unreaped leader cannot use metadata fallback"))
    checks = r.Checks(tmp_path, True); later = []
    with pytest.raises(r.FatalSetup):
        checks.run("owned", lambda: r.command(["owned-fixture"], tmp_path / "unknown.log", {}, timeout=17))
        checks.run("later", lambda: later.append(True))
    status = json.loads((tmp_path / "unknown.status.json").read_text())
    assert status["timed_out"] is True and status["exit_code"] is None and status["signal"] is None
    assert not later and not checks.failures


@pytest.mark.parametrize("case", [
    "approved", "ordinary", "other_path", "missing_tag", "wrong_tag",
    "combined_tag", "wrong_entrypoint", "missing_entrypoint", "extra_entrypoint",
    "unlabelled_scenario", "persistence_label",
])
def test_layer_rule_limits_controlled_ui_entrypoint_exception(tmp_path, monkeypatch, case):
    from tests import run_checks as r

    root = tmp_path / "repository"
    for name in ("cmd", "internal", "tests/integration"):
        (root / name).mkdir(parents=True)
    regular = root / "internal/regular/cases_test.go"
    regular.parent.mkdir()
    regular.write_text("package regular\n" + "".join(
        f'var _ = It("{layer}", Label("{layer}"), func() {{}})\n'
        for layer in ("unit", "integration")))
    relative = "cmd/haeryong/controlled_ui_launcher_test.go"
    tag = "//go:build haeryong_controlled_ui\n\n"
    entrypoints = ["TestTask06ControlledUILauncher", "TestTask09BudgetControlledUILauncher"]
    extra = ""
    if case == "ordinary":
        relative, tag = "cmd/haeryong/ordinary_test.go", ""
    elif case == "other_path":
        relative = "internal/other/controlled_ui_launcher_test.go"
    elif case == "missing_tag":
        tag = ""
    elif case == "wrong_tag":
        tag = "//go:build haeryong_provider_live\n\n"
    elif case == "combined_tag":
        tag = "//go:build haeryong_controlled_ui || darwin\n\n"
    elif case == "wrong_entrypoint":
        entrypoints[1] = "TestOther"
    elif case == "missing_entrypoint":
        entrypoints.pop()
    elif case == "extra_entrypoint":
        entrypoints.append("TestOther")
    elif case == "unlabelled_scenario":
        extra = '\nvar _ = It("missing layer", func() {})\n'
    elif case == "persistence_label":
        regular.write_text('package regular\nvar _ = It("old", Label("persistence"), func() {})\n')
    selected = root / relative
    selected.parent.mkdir(parents=True, exist_ok=True)
    declarations = "".join(f"func {name}(t *testing.T) {{\n}}\n" for name in entrypoints)
    selected.write_text(tag + "package main\n\n" + declarations + extra)
    monkeypatch.setattr(r, "ROOT", root)
    if case == "approved":
        r.validate_layers()
    else:
        with pytest.raises(RuntimeError):
            r.validate_layers()


def test_parallel_workers_cap_and_port_band_offset_validation(monkeypatch):
    from tests import run_checks as r
    from tests.e2e import harness

    for cpus, want in [(None, 1), (1, 1), (2, 2), (4, 4), (8, 4), (32, 4)]:
        monkeypatch.setattr(r.os, "cpu_count", lambda c=cpus: c)
        assert r.parallel_workers() == want

    for raw, want in [("", 0), ("0", 0), ("4000", 4000), ("8000", 8000)]:
        assert r.port_band_offset({"HAERYONG_TEST_PORT_BAND_OFFSET": raw}) == want
        assert harness.port_band_offset(raw) == want
    assert r.port_band_offset({}) == 0

    for bad in ["-4000", "1", "1000", "2000", "12000", "abc", " 0", "4000 "]:
        with pytest.raises(RuntimeError, match="HAERYONG_TEST_PORT_BAND_OFFSET"):
            r.port_band_offset({"HAERYONG_TEST_PORT_BAND_OFFSET": bad})
        with pytest.raises(ValueError, match="HAERYONG_TEST_PORT_BAND_OFFSET"):
            harness.port_band_offset(bad)

    seen = set()
    for off in (0, 4000, 8000):
        for w in range(4):
            start, end = harness.worker_port_band(offset=off, worker=f"gw{w}", worker_count=4)
            assert start == 20000 + off + w * 1000
            assert end == start + 1000 and end < 49152
            band = set(range(start, end))
            assert not (seen & band)
            seen |= band
    assert harness.worker_port_band(offset=0, worker="master") == (20000, 21000)

    for bad_worker, bad_count in [("gw4", "5"), ("gw0", "5"), ("gw0", "0"), ("gw", ""), ("worker0", ""), ("gw-1", "")]:
        with pytest.raises(ValueError):
            harness.worker_index(bad_worker, bad_count)

    monkeypatch.delenv("HAERYONG_TEST_PORT_BAND_OFFSET", raising=False)
    monkeypatch.delenv("PYTEST_XDIST_WORKER", raising=False)
    monkeypatch.delenv("PYTEST_XDIST_WORKER_COUNT", raising=False)
    p1 = harness.port()
    assert 20000 <= p1 < 21000
    base = harness.port_range(8, exclude=(p1,))
    assert 20000 <= base and base + 8 <= 21000 and p1 not in range(base, base + 8)
    with pytest.raises(ValueError):
        harness.port_range(0)
    with pytest.raises(ValueError):
        harness.port_range(1001)


def test_run_checks_wires_sc20_rf07_and_sc16_report_paths(tmp_path, monkeypatch):
    from tests import run_checks as r

    _, _, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / "repo"
    root.mkdir()
    (root / "go.mod").write_text("module fixture\n\ngo 1.27.1\n")
    work = tmp_path / "run"
    work.mkdir(mode=0o700)
    monkeypatch.setattr(r, "ROOT", root)
    monkeypatch.setattr(r, "run_root", lambda: work)
    monkeypatch.setattr(sys, "argv", ["run_checks.py", "e2e"])
    monkeypatch.delenv("PYTEST_ADDOPTS", raising=False)
    monkeypatch.setenv("HAERYONG_TEST_PORT_BAND_OFFSET", "4000")
    monkeypatch.setattr(r.platform, "system", lambda: "Darwin")
    monkeypatch.setattr(r.platform, "machine", lambda: "arm64")
    captured = {}

    def fake_pytest(layer, paths, stage_work, env, keep, **kw):
        captured.setdefault("calls", []).append({
            "layer": layer,
            "env": dict(env),
            "work": stage_work,
            "marker_expr": kw.get("marker_expr"),
        })

    monkeypatch.setattr(r, "build_e2e_binaries", lambda bin_dir, env: (bin_dir.mkdir(parents=True, exist_ok=True), (bin_dir / "haeryong").write_text(""), (bin_dir / "f12").write_text(""), bin_dir)[-1])
    monkeypatch.setattr(r, "pytest_suite", fake_pytest)
    assert r.main() == 0
    assert [c["layer"] for c in captured["calls"]] == ["e2e-system", "e2e-ui"]
    for c in captured["calls"]:
        assert c["env"]["HAERYONG_TEST_PORT_BAND_OFFSET"] == "4000"
        assert c["env"]["HAERYONG_REQUIRED_TEST_STAGE"] == "e2e"
        assert c["env"]["HAERYONG_TASK005_WORKLOAD_REPORT"] == str(c["work"] / "f12.json")
        assert c["env"]["HAERYONG_TASK004_WORKLOAD_REPORT"] == str(c["work"] / "f12-http.json")
        assert c["env"]["HAERYONG_TASK004_CROSSVOLUME_REPORT"] == str(c["work"] / "crossvolume.json")
        assert c["env"]["HAERYONG_SC20_REPORT"] == str(c["work"] / "sc20.json")
        assert c["env"]["HAERYONG_RF07_F12_REPORT"] == str(c["work"] / "rf07-f12.json")
        assert c["env"]["HAERYONG_SC16_REPORT"] == str(c["work"] / "sc16.json")
    assert captured["calls"][0]["env"]["HAERYONG_E2E_BIN_DIR"] == captured["calls"][1]["env"]["HAERYONG_E2E_BIN_DIR"]


def test_xdist_controller_aggregates_progress_rejects_skips_and_passes_standalone(tmp_path):
    root = Path(__file__).resolve().parents[2]
    for name in ("conftest.py", "pytest.ini"):
        (tmp_path / name).write_bytes((root / name).read_bytes())

    # 1. Passing xdist run under PYTEST_DISABLE_PLUGIN_AUTOLOAD=1, -W error, --junitxml, and --haeryong-progress.
    (tmp_path / "test_xdist_ok.py").write_text(
        "import pytest\n"
        "pytestmark = pytest.mark.e2e\n"
        "@pytest.mark.parametrize('secret', ['PRIVATE_XDIST_PARAM'])\n"
        "def test_a(secret): assert secret\n"
        "def test_b(): assert True\n"
        "def test_c(): assert True\n"
    )
    progress_ok = tmp_path / "xdist-ok.progress.log"
    junit_ok = tmp_path / "xdist-ok.xml"
    env = os.environ | {"PYTEST_DISABLE_PLUGIN_AUTOLOAD": "1", "HAERYONG_REQUIRED_TEST_STAGE": "e2e"}
    env.pop("PYTEST_ADDOPTS", None)
    ok = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "-p", "xdist", "-n", "2", "--dist", "worksteal",
         "--strict-config", "--strict-markers", "-W", "error",
         "--haeryong-progress", str(progress_ok), f"--junitxml={junit_ok}", "test_xdist_ok.py"],
        cwd=tmp_path, env=env, capture_output=True, text=True, timeout=60,
    )
    assert ok.returncode == 0, ok.stdout + ok.stderr
    lines = progress_ok.read_text().splitlines()
    assert lines[0] == "PYTEST collected 3 tests"
    assert len([line for line in lines if "] START " in line]) == 3
    assert len([line for line in lines if "] PASSED " in line]) == 3
    assert not any("PRIVATE_XDIST_PARAM" in line for line in lines)
    assert junit_ok.is_file()

    # 2. Standalone non-xdist run with --junitxml and -W error works without worker_id or xunit2 warnings.
    junit_standalone = tmp_path / "standalone.xml"
    standalone = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "--strict-config", "--strict-markers", "-W", "error",
         f"--junitxml={junit_standalone}", "test_xdist_ok.py"],
        cwd=tmp_path, env=env, capture_output=True, text=True, timeout=60,
    )
    assert standalone.returncode == 0, standalone.stdout + standalone.stderr
    assert junit_standalone.is_file()

    # 3. Skipped/xfailed/xpassed tests under xdist fail HAERYONG_REQUIRED_TEST_STAGE on the controller.
    (tmp_path / "test_xdist_bad.py").write_text(
        "import pytest\n"
        "pytestmark = pytest.mark.e2e\n"
        "def test_ok(): assert True\n"
        "@pytest.mark.skip(reason='controlled xdist skip')\n"
        "def test_skipped(): pass\n"
        "@pytest.mark.xfail(reason='controlled xdist xfail')\n"
        "def test_xfailed(): assert False\n"
        "@pytest.mark.xfail(reason='controlled xdist xpass')\n"
        "def test_xpassed(): assert True\n"
    )
    progress_bad = tmp_path / "xdist-bad.progress.log"
    bad = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "-p", "xdist", "-n", "2", "--dist", "worksteal",
         "--strict-config", "--strict-markers", "-W", "error",
         "--haeryong-progress", str(progress_bad), "test_xdist_bad.py"],
        cwd=tmp_path, env=env, capture_output=True, text=True, timeout=60,
    )
    assert bad.returncode == 1, bad.stdout + bad.stderr
    bad_lines = progress_bad.read_text().splitlines()
    assert bad_lines[0] == "PYTEST collected 4 tests"
    assert any("SKIPPED test_xdist_bad.py::test_skipped;" in line for line in bad_lines)
    assert any("XFAILED test_xdist_bad.py::test_xfailed;" in line for line in bad_lines)
    assert any("XPASSED test_xdist_bad.py::test_xpassed;" in line for line in bad_lines)

    # 4. Controller executed != expected fails HAERYONG_REQUIRED_TEST_STAGE even with zero skip/xfail/fail stats.
    (tmp_path / "missing_plugin.py").write_text(
        "import pytest\n"
        "@pytest.hookimpl(tryfirst=True)\n"
        "def pytest_sessionfinish(session, exitstatus):\n"
        "    tracker = getattr(session.config, '_haeryong_tracker', None)\n"
        "    if tracker is not None:\n"
        "        tracker.collected_ids.append('test_xdist_ok.py::test_never_executed')\n",
        encoding="utf-8",
    )
    missing_env = env | {"PYTHONPATH": str(tmp_path)}
    missing = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "-p", "xdist", "-n", "2", "--dist", "worksteal",
         "-p", "missing_plugin", "--strict-config", "--strict-markers", "-W", "error", "test_xdist_ok.py"],
        cwd=tmp_path, env=missing_env, capture_output=True, text=True, timeout=60,
    )
    assert missing.returncode == 1, missing.stdout + missing.stderr
    assert "3 passed" in missing.stdout

    # 5. Xdist teardown failure after a passing call still logs FAILED (never PASSED) and exits non-zero.
    (tmp_path / "test_xdist_teardown.py").write_text(
        "import pytest\n"
        "pytestmark = pytest.mark.e2e\n"
        "@pytest.fixture\n"
        "def broken_teardown():\n"
        "    yield\n"
        "    raise RuntimeError('controlled xdist teardown failure')\n"
        "def test_ok_before_teardown(broken_teardown):\n"
        "    assert True\n",
        encoding="utf-8",
    )
    progress_td = tmp_path / "xdist-teardown.progress.log"
    td = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "-p", "xdist", "-n", "2", "--dist", "worksteal",
         "--strict-config", "--strict-markers", "-W", "error",
         "--haeryong-progress", str(progress_td), "test_xdist_teardown.py"],
        cwd=tmp_path, env=env, capture_output=True, text=True, timeout=60,
    )
    assert td.returncode == 1, td.stdout + td.stderr
    td_lines = progress_td.read_text().splitlines()
    assert any("FAILED test_xdist_teardown.py::test_ok_before_teardown;" in line for line in td_lines)
    assert not any("PASSED test_xdist_teardown.py::test_ok_before_teardown;" in line for line in td_lines)


def test_ensure_shared_artifact_builds_once_under_concurrency(tmp_path):
    import threading
    from tests.e2e.harness import ensure_shared_artifact

    calls = 0
    calls_lock = threading.Lock()
    barrier = threading.Barrier(4)

    def builder(staging, _target):
        nonlocal calls
        with calls_lock:
            calls += 1
        staging.write_text("built-once", encoding="utf-8")

    results = []
    errors = []

    def worker():
        try:
            barrier.wait(timeout=5)
            path = ensure_shared_artifact(tmp_path / "shared", "artifact-bin", builder)
            results.append(path.read_text(encoding="utf-8"))
        except BaseException as exc:
            errors.append(exc)

    threads = [threading.Thread(target=worker) for _ in range(4)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join(timeout=15)
    assert not errors
    assert calls == 1
    assert results == ["built-once"] * 4
    assert (tmp_path / "shared" / "artifact-bin.ready").is_file()


def test_ginkgo_procs_null_container_label_entries_are_accepted_while_non_list_rejected(tmp_path, monkeypatch):
    from tests import run_checks as r
    import json

    monkeypatch.setattr(r, "go_packages", lambda _: ["./fixture"])
    monkeypatch.setattr(r, "dry_run_select_packages", lambda layer, deploy, candidates, work, env, stem: list(candidates))
    valid_report = [{
        "SuitePath": "./fixture",
        "SuiteSucceeded": True,
        "SpecReports": [
            {"State": "passed", "LeafNodeLabels": ["unit"], "ContainerHierarchyLabels": [None]},
            {"State": "passed", "LeafNodeLabels": None, "ContainerHierarchyLabels": [None, ["unit"]]},
        ],
    }]
    monkeypatch.setattr(r, "command", lambda args, log, env, **k: (tmp_path / "go-unit.json").write_text(json.dumps(valid_report)))
    r.go_suite("unit", tmp_path, {})

    invalid_report = [{
        "SuitePath": "./fixture",
        "SuiteSucceeded": True,
        "SpecReports": [{"State": "passed", "LeafNodeLabels": ["unit"], "ContainerHierarchyLabels": [7]}],
    }]
    monkeypatch.setattr(r, "command", lambda args, log, env, **k: (tmp_path / "go-unit.json").write_text(json.dumps(invalid_report)))
    with pytest.raises(r.CheckFailure, match="Required Go container labels are malformed"):
        r.go_suite("unit", tmp_path, {})


def _real_go_env():
    import re
    from tests import run_checks as r

    repo_root = Path(__file__).resolve().parents[2]
    required = re.search(r"^go (\S+)$", (repo_root / "go.mod").read_text(), re.M)[1]
    selected = r.select_go_toolchain(required)
    env = os.environ | {
        "GOTOOLCHAIN": "local",
        "GOPROXY": "off",
        "GOSUMDB": "off",
        "GOFLAGS": "-mod=readonly",
        "GOROOT": selected["goroot"],
        "PATH": str(Path(selected["go"]).parent) + os.pathsep + os.environ.get("PATH", ""),
    }
    return repo_root, env


def _copy_go_mod(repo_root, fixture_root):
    for name in ("go.mod", "go.sum"):
        (fixture_root / name).write_bytes((repo_root / name).read_bytes())


@pytest.mark.parametrize("case,expected_error", [
    ("valid", None),
    ("valid_multiline_label", None),
    ("leaf_persistence", "forbidden persistence label"),
    ("container_persistence", "forbidden persistence label"),
    ("unlabeled", "unlabeled spec"),
    ("mixed_unit_integration", "invalid or mixed layer labels"),
    ("mixed_layer_manual", "invalid or mixed layer labels"),
    ("unknown_label", "unknown label"),
    ("const_label_selection_drift", "missed dry-run package"),
])
def test_guard1_ginkgo_dry_run_enforces_strict_label_set(tmp_path, case, expected_error):
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    pkg = fixture / "internal/sample"
    pkg.mkdir(parents=True)
    _copy_go_mod(repo_root, fixture)
    (pkg / "suite_test.go").write_text(
        'package sample\n'
        'import (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
        'func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "sample") }\n'
    )
    bodies = {
        "valid": (
            'var _ = It("u", Label("unit"), func() {})\n'
            'var _ = It("i", Label("integration"), func() {})\n'
            'var _ = Describe("c", Label("integration"), func() { It("nested", func() {}) })\n'
            'var _ = Describe("mr", Label("manual_references"), func() { It("ref", func() {}) })\n'
            'var _ = Describe("ms", Label("manual_sc19"), func() { It("sc", func() {}) })\n'
        ),
        "valid_multiline_label": (
            'var _ = Describe("multi", Label(\n\t"unit",\n), func() { It("child", func() {}) })\n'
        ),
        "leaf_persistence": 'var _ = It("old", Label("persistence"), func() {})\n',
        "container_persistence": 'var _ = Describe("old container", Label("persistence"), func() { It("child", func() {}) })\n',
        "unlabeled": 'var _ = It("missing", func() {})\n',
        "mixed_unit_integration": 'var _ = Describe("u", Label("unit"), func() { It("i", Label("integration"), func() {}) })\n',
        "mixed_layer_manual": 'var _ = Describe("i", Label("integration"), func() { It("m", Label("manual_sc19"), func() {}) })\n',
        "unknown_label": 'var _ = It("x", Label("custom"), func() {})\n',
        "const_label_selection_drift": (
            'const dynLayer = "unit"\n'
            'var _ = It("dyn", Label(dynLayer), func() {})\n'
        ),
    }
    (pkg / "cases_test.go").write_text(
        'package sample\nimport . "github.com/onsi/ginkgo/v2"\n' + bodies[case]
    )
    work = tmp_path / "work"
    work.mkdir()
    if expected_error is None:
        r.validate_ginkgo_dry_run(work, env, root=fixture)
    else:
        with pytest.raises(r.CheckFailure, match=expected_error):
            r.validate_ginkgo_dry_run(work, env, root=fixture)


def _write_guard2_baseline(fixture):
    files = {
        "go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
        "cmd/haeryong/main.go": (
            'package main\n'
            'import _ "haeryong.local/haeryong/internal/adapters/sqlite"\n'
            'func parse() {}\nfunc run() {}\n'
        ),
        "cmd/haeryong/clean_unit_test.go": (
            'package main\n'
            'import (\n\t"net/http/httptest"\n\t"os"\n\t"path/filepath"\n\t"syscall"\n\t"time"\n'
            '\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'type fakeFS struct{}\n'
            'func (fakeFS) WriteFile(string, []byte) {}\n'
            'func (fakeFS) Open(string) {}\n'
            'var _ = It("pure unit", Label("unit"), func() {\n'
            '\tparse(); run(); _ = os.ErrNotExist; _ = syscall.EXDEV; _ = filepath.Join("a", "b")\n'
            '\t_ = httptest.NewRecorder(); _ = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)\n'
            '\tvar fsys fakeFS; fsys.WriteFile("/mem/a", nil); fsys.Open("/mem/a")\n'
            '})\n'
        ),
        "cmd/haeryong/clean_integration_test.go": (
            'package main\n'
            'import . "github.com/onsi/ginkgo/v2"\n'
            'var _ = It("pure integration", Label("integration"), func() { run() })\n'
        ),
        "cmd/haeryong/darwin_clean_test.go": (
            '//go:build darwin\n\npackage main\n'
            'import . "github.com/onsi/ginkgo/v2"\n'
            'var _ = It("darwin pure", Label("unit"), func() { parse() })\n'
        ),
        "internal/adapters/sqlite/mock_integration_test.go": (
            'package sqlite\n'
            'import (\n\t"errors"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("sqlmock integration", Label("integration"), func() { _ = errors.New("ok") })\n'
        ),
        "internal/adapters/foundation/mock_unit_test.go": (
            'package foundation\n'
            'import . "github.com/onsi/ginkgo/v2"\n'
            'type memRoot struct{}\n'
            'func (memRoot) Open(string) {}\n'
            'var _ = It("memfs unit", Label("unit"), func() { var r memRoot; r.Open("/mem") })\n'
        ),
        "internal/application/service/inmem_integration_test.go": (
            'package service\n'
            'import . "github.com/onsi/ginkgo/v2"\n'
            'func OpenWriter() {}\n'
            'var _ = It("same-pkg memfs OpenWriter", Label("integration"), func() { OpenWriter() })\n'
        ),
        "internal/adapters/sqlite/provider_live_test.go": (
            '//go:build haeryong_provider_live\n\npackage sqlite\n'
            'import (\n\t"net"\n\t"net/http/httptest"\n\t"os"\n\t"os/exec"\n\t"syscall"\n\t"time"\n'
            '\t_ "modernc.org/sqlite"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("optin live", Label("manual_provider_live"), func() {\n'
            '\t_ = GinkgoT().TempDir(); _ = os.WriteFile("x", nil, 0); _ = exec.Command("git")\n'
            '\t_, _ = net.Listen("tcp", "127.0.0.1:0"); _ = httptest.NewServer(nil)\n'
            '\t_ = syscall.Kill(0, syscall.SIGTERM); time.Sleep(0)\n'
            '})\n'
        ),
        "internal/adapters/sqlite/reference_manual_test.go": (
            '//go:build manual_references\n\npackage sqlite\n'
            'import (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("optin manual ref", Label("manual_references"), func() { _ = os.MkdirTemp("", "x") })\n'
        ),
        "tests/integration/knowledge/manual_sc19_test.go": (
            '//go:build manual_sc19\n\npackage knowledge\n'
            'import (\n\t"os/exec"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("optin manual sc19", Label("manual_sc19"), func() { _ = exec.Command("git") })\n'
        ),
        "internal/adapters/sqlite/provider_optin_fixture_test.go": (
            '//go:build haeryong_provider_live || haeryong_provider_replay || manual_references\n\npackage sqlite\n'
            'import _ "modernc.org/sqlite"\n'
            'func optinFixture() { Open() }\n'
        ),
        "cmd/haeryong/controlled_ui_launcher_test.go": (
            '//go:build haeryong_controlled_ui\n\npackage main\n'
            'import (\n\t"os"\n\t"testing"\n)\n'
            'func TestTask06ControlledUILauncher(t *testing.T) { _ = os.MkdirTemp("", "ui") }\n'
        ),
        "internal/adapters/http/auth/browser/cmd/fixture/fixture_test.go": (
            'package main\n'
            'import (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("fixture excluded", Label("integration"), func() { _ = os.MkdirTemp("", "fx") })\n'
        ),
        "tests/tools/checklayers/self_test.go": (
            'package main\n'
            'import (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("self excluded", Label("unit"), func() { _ = os.MkdirTemp("", "cl") })\n'
        ),
    }
    for rel, content in files.items():
        path = fixture / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)


@pytest.mark.parametrize("layer", ["unit", "integration"])
@pytest.mark.parametrize("ban_case,rel_path,content_tmpl,expected", [
    ("ban1_modernc_import", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t. "github.com/onsi/ginkgo/v2"\n\t_ "modernc.org/sqlite"\n)\nvar _ = It("bad", Label("{layer}"), func() {{}})\n',
     "Ban 1 \\(real-db\\)"),
    ("ban1_sqlite_open_and_new", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t. "github.com/onsi/ginkgo/v2"\n\tsq "haeryong.local/haeryong/internal/adapters/sqlite"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = sq.Open(); _ = sq.New() }})\n',
     "Ban 1 \\(real-db\\)"),
    ("ban1_sqlite_unqualified_open", "internal/adapters/sqlite/bad_test.go",
     'package sqlite\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("{layer}"), func() {{ Open() }})\n',
     "Ban 1 \\(real-db\\)"),
    ("ban1_foundation_new_and_init", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t. "github.com/onsi/ginkgo/v2"\n\tfd "haeryong.local/haeryong/internal/adapters/foundation"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = fd.New(); _ = fd.Initialize() }})\n',
     "Ban 1 \\(real-db\\)"),
    ("ban1_foundation_unqualified_init", "internal/adapters/foundation/bad_test.go",
     'package foundation\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("{layer}"), func() {{ Initialize() }})\n',
     "Ban 1 \\(real-db\\)"),
    ("ban1_service_openwriter", "cmd/haeryong/bad_test.go",
     'package main\nimport (\n\t. "github.com/onsi/ginkgo/v2"\n\tsvc "haeryong.local/haeryong/internal/application/service"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = svc.OpenWriter() }})\n',
     "Ban 3 \\(real-signal-lock\\)"),
    ("ban2_os_exec_command", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"os/exec"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = exec.Command("git", "status") }})\n',
     "Ban 2 \\(real-exec\\)"),
    ("ban2_os_startprocess", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _, _ = os.StartProcess("/bin/true", nil, nil) }})\n',
     "Ban 2 \\(real-exec\\)"),
    ("ban2_subprocess_helpers", "cmd/haeryong/bad_test.go",
     'package main\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("{layer}"), func() {{ _ = testBinary; startDaemon(); initProfile(); cliTimeout() }})\n',
     "Ban 2 \\(real-exec\\)"),
    ("ban3_syscall_signal_flock", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"syscall"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = syscall.Kill(1, syscall.SIGKILL); _ = syscall.SIGTERM; _ = syscall.Flock(0, 0) }})\n',
     "Ban 3 \\(real-signal-lock\\)"),
    ("ban3_os_findprocess", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _, _ = os.FindProcess(1) }})\n',
     "Ban 3 \\(real-signal-lock\\)"),
    ("ban4_tempdir_and_os_fs", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"os"\n\t"path/filepath"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = GinkgoT().TempDir(); _ = os.WriteFile("x", nil, 0600); _ = filepath.WalkDir(".", nil) }})\n',
     "Ban 4 \\(real-fs\\)"),
    ("ban4_os_openroot_dirfs_stat", "internal/adapters/http/demo/bad_test.go",
     'package demo\nimport (\n\tmyos "os"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _, _ = myos.OpenRoot("."); _ = myos.DirFS("."); _, _ = myos.Stat(".") }})\n',
     "Ban 4 \\(real-fs\\)"),
    ("ban5_net_sockets", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"net"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _, _ = net.Listen("tcp", "127.0.0.1:0"); _, _ = net.Dial("tcp", "127.0.0.1:80") }})\n',
     "Ban 5 \\(real-net\\)"),
    ("ban5_httptest_server", "internal/adapters/http/v1/bad_test.go",
     'package v1\nimport (\n\t"net/http/httptest"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ s := httptest.NewServer(nil); s.Close(); _ = httptest.NewTLSServer(nil); _ = httptest.NewUnstartedServer(nil) }})\n',
     "Ban 5 \\(real-net\\)"),
    ("ban6_time_sleep", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"time"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ time.Sleep(time.Millisecond) }})\n',
     "Ban 6 \\(real-clock\\)"),
    ("ban6_retention_real_clock", "internal/domain/bad_test.go",
     'package domain\nimport (\n\t"haeryong.local/haeryong/internal/application/retention"\n\t. "github.com/onsi/ginkgo/v2"\n)\nvar _ = It("bad", Label("{layer}"), func() {{ _ = retention.NewRealClock() }})\n',
     "Ban 6 \\(real-clock\\)"),
    ("ban6_retention_unqualified_real_clock", "internal/application/retention/bad_test.go",
     'package retention\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("{layer}"), func() {{ _ = NewRealClock() }})\n',
     "Ban 6 \\(real-clock\\)"),
])
def test_guard2_six_external_component_bans_fail_unit_and_integration(tmp_path, layer, ban_case, rel_path, content_tmpl, expected):
    from tests import run_checks as r

    _, env = _real_go_env()
    fixture = tmp_path / "fixture"
    _write_guard2_baseline(fixture)
    target = fixture / rel_path
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(content_tmpl.format(layer=layer))
    work = tmp_path / "work"
    work.mkdir()
    if layer == "integration" and ban_case in {"ban1_sqlite_unqualified_open", "ban1_foundation_unqualified_init"}:
        # 1-B local SQLite allowance permits isolated SQLite constructors in integration-only files under sqlite/foundation.
        r.validate_unit_db_isolation(work, env, root=fixture)
    else:
        with pytest.raises(r.CheckFailure, match=expected):
            r.validate_unit_db_isolation(work, env, root=fixture)


@pytest.mark.parametrize("case,rel_path,content,expected", [
    ("baseline_clean", None, None, None),
    ("sqlite_parenthesized_New", "internal/adapters/sqlite/bad_unit_test.go",
     'package sqlite\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("unit"), func() { (New)() })\n',
     "Ban 1 \\(real-db\\)"),
    ("sqlite_func_value_New", "internal/adapters/sqlite/bad_unit_test.go",
     'package sqlite\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("bad", Label("unit"), func() { fn := New; fn() })\n',
     "Ban 1 \\(real-db\\)"),
    ("build_tag_darwin_or_optin_not_exempt", "internal/domain/bypass_test.go",
     '//go:build haeryong_provider_live || darwin\n\npackage domain\n'
     'import (\n\t"time"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bypass", Label("integration"), func() { time.Sleep(time.Millisecond) })\n',
     "Ban 6 \\(real-clock\\)"),
    ("build_tag_race_or_optin_not_exempt", "internal/domain/bypass_race_test.go",
     '//go:build haeryong_provider_live || race\n\npackage domain\n'
     'import (\n\t"time"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bypass", Label("integration"), func() { time.Sleep(time.Millisecond) })\n',
     "Ban 6 \\(real-clock\\)"),
    ("build_tag_go121_or_optin_not_exempt", "internal/domain/bypass_go121_test.go",
     '//go:build haeryong_provider_live || go1.21\n\npackage domain\n'
     'import (\n\t"time"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bypass", Label("unit"), func() { time.Sleep(time.Millisecond) })\n',
     "Ban 6 \\(real-clock\\)"),
    ("portband_helper_import_banned", "internal/domain/portband_use_test.go",
     'package domain\nimport (\n\t"haeryong.local/haeryong/internal/testutil/portband"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("unit"), func() { _ = portband.MustPort(GinkgoT()) })\n',
     "Ban 5 \\(real-net\\)"),
    ("helper_pkg_non_test_file_checked", "internal/testutil/fakeexec/bad_helper.go",
     'package fakeexec\nimport "os"\nfunc Bad() { _ = os.WriteFile("/tmp/x", nil, 0600) }\n',
     "Ban 4 \\(real-fs\\)"),
    ("ban1_sql_open", "internal/domain/sql_open_test.go",
     'package domain\nimport (\n\t"database/sql"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("unit"), func() { _, _ = sql.Open("sqlite", ":memory:") })\n',
     "Ban 1 \\(real-db\\)"),
    ("ban2_syscall_forkexec", "internal/domain/forkexec_test.go",
     'package domain\nimport (\n\t"syscall"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("integration"), func() { _, _ = syscall.ForkExec("/bin/true", nil, nil) })\n',
     "Ban 2 \\(real-exec\\)"),
    ("ban4_os_truncate", "internal/domain/truncate_test.go",
     'package domain\nimport (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("unit"), func() { _ = os.Truncate("/tmp/x", 0) })\n',
     "Ban 4 \\(real-fs\\)"),
    ("ban5_http_listen_and_serve", "internal/domain/listen_serve_test.go",
     'package domain\nimport (\n\t"net/http"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("integration"), func() { _ = http.ListenAndServe(":0", nil) })\n',
     "Ban 5 \\(real-net\\)"),
    ("ban5_net_dialer", "internal/domain/dialer_test.go",
     'package domain\nimport (\n\t"net"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bad", Label("unit"), func() { _ = net.Dialer{} })\n',
     "Ban 5 \\(real-net\\)"),
    ("build_tag_unapproved_tag_not_exempt", "internal/domain/custom_tag_test.go",
     '//go:build custom_bypass\n\npackage domain\n'
     'import (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
     'var _ = It("bypass", Label("unit"), func() { _ = os.MkdirTemp("", "x") })\n',
     "Ban 4 \\(real-fs\\)"),
    ("non_literal_label_var", "internal/domain/bad_test.go",
     'package domain\nimport . "github.com/onsi/ginkgo/v2"\nconst layer = "unit"\nvar _ = It("bad", Label(layer), func() {})\n',
     "must be a string literal"),
    ("build_tagged_container_persistence", "internal/adapters/sqlite/provider_replay_bad_test.go",
     '//go:build haeryong_provider_replay\n\npackage sqlite\nimport . "github.com/onsi/ginkgo/v2"\n'
     'var _ = Describe("replay", Label("persistence"), func() { It("case", func() {}) })\n',
     "forbidden retired Label"),
])
def test_guard2_ast_unit_db_isolation(tmp_path, case, rel_path, content, expected):
    from tests import run_checks as r

    _, env = _real_go_env()
    fixture = tmp_path / "fixture"
    _write_guard2_baseline(fixture)
    if rel_path is not None:
        target = fixture / rel_path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(content)
    work = tmp_path / "work"
    work.mkdir()
    if expected is None:
        r.validate_unit_db_isolation(work, env, root=fixture)
    else:
        with pytest.raises(r.CheckFailure, match=expected):
            r.validate_unit_db_isolation(work, env, root=fixture)


def test_guard2_cross_file_tainted_helper_propagation(tmp_path):
    from tests import run_checks as r

    _, env = _real_go_env()
    fixture = tmp_path / "fixture"
    _write_guard2_baseline(fixture)
    helper_file = fixture / "cmd/haeryong/sneaky_helper_test.go"
    helper_file.parent.mkdir(parents=True, exist_ok=True)
    helper_file.write_text(
        'package main\nimport "os"\n'
        'func sneakyHelper() { _ = os.RemoveAll("/tmp/x") }\n'
        'var invokeSneaky = sneakyHelper\n'
    )
    caller_file = fixture / "cmd/haeryong/clean_caller_test.go"
    caller_file.write_text(
        'package main\nimport . "github.com/onsi/ginkgo/v2"\n'
        'var _ = It("uses tainted helper", Label("integration"), func() { invokeSneaky() })\n'
    )
    work = tmp_path / "work"
    work.mkdir()
    with pytest.raises(r.CheckFailure) as exc:
        r.validate_unit_db_isolation(work, env, root=fixture)
    msg = str(exc.value)
    assert "cmd/haeryong/clean_caller_test.go" in msg
    assert "tainted-helper" in msg
    assert "invokeSneaky" in msg


@pytest.mark.parametrize("case,expected", [
    ("clean_with_fixture_exception", None),
    ("app_sqlite", "internal/adapters/sqlite"),
    ("app_foundation", "internal/adapters/foundation"),
    ("http_sqlite", "internal/adapters/sqlite"),
    ("http_modernc", "modernc.org/sqlite"),
    ("http_fixture_sibling_dot_suffix", "modernc.org/sqlite"),
    ("app_test_os_exec", "os/exec"),
    ("http_test_os_exec", "os/exec"),
    ("prod_app_imports_testutil", "internal/testutil/memfs"),
    ("prod_cmd_imports_testutil", "internal/testutil/memfs"),
])
def test_guard3_upper_layer_test_db_ban(tmp_path, case, expected):
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    fixture.mkdir()
    _copy_go_mod(repo_root, fixture)
    files = {
        "cmd/haeryong/main.go": "package main\nfunc main() {}\n",
        "internal/testutil/memfs/memfs.go": "package memfs\nfunc Stub() {}\n",
        "internal/testutil/sub/sub.go": (
            'package sub\nimport "haeryong.local/haeryong/internal/testutil/memfs"\n'
            'func Use() { memfs.Stub() }\n'
        ),
        "internal/adapters/sqlite/sqlite.go": "package sqlite\nfunc Stub() {}\n",
        "internal/adapters/foundation/foundation.go": "package foundation\nfunc Stub() {}\n",
        "internal/adapters/http/auth/browser/cmd/fixture/main.go": (
            'package main\n'
            'import (\n\t"haeryong.local/haeryong/internal/adapters/foundation"\n\t"haeryong.local/haeryong/internal/adapters/sqlite"\n)\n'
            'func main() { sqlite.Stub(); foundation.Stub() }\n'
        ),
        "internal/application/demo/demo.go": "package demo\nfunc Value() int { return 1 }\n",
        "internal/application/demo/demo_test.go": (
            'package demo\nimport (\n\t"testing"\n\t"haeryong.local/haeryong/internal/testutil/memfs"\n)\n'
            'func TestOk(t *testing.T) { memfs.Stub(); _ = Value() }\n'
        ),
        "internal/adapters/http/demo/demo.go": "package demo\nfunc Value() int { return 1 }\n",
        "internal/adapters/http/demo/demo_test.go": "package demo\nimport \"testing\"\nfunc TestOk(t *testing.T) { _ = Value() }\n",
    }
    if case == "app_sqlite":
        files["internal/application/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"testing"\n\t"haeryong.local/haeryong/internal/adapters/sqlite"\n)\n'
            'func TestBad(t *testing.T) { sqlite.Stub() }\n'
        )
    elif case == "app_foundation":
        files["internal/application/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"testing"\n\t"haeryong.local/haeryong/internal/adapters/foundation"\n)\n'
            'func TestBad(t *testing.T) { foundation.Stub() }\n'
        )
    elif case == "http_sqlite":
        files["internal/adapters/http/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"testing"\n\t"haeryong.local/haeryong/internal/adapters/sqlite"\n)\n'
            'func TestBad(t *testing.T) { sqlite.Stub() }\n'
        )
    elif case == "http_modernc":
        files["internal/adapters/http/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"testing"\n\t_ "modernc.org/sqlite"\n)\n'
            'func TestBad(t *testing.T) {}\n'
        )
    elif case == "http_fixture_sibling_dot_suffix":
        files["internal/adapters/http/auth/browser/cmd/fixture.extra/main.go"] = (
            'package main\nimport _ "modernc.org/sqlite"\nfunc main() {}\n'
        )
    elif case == "app_test_os_exec":
        files["internal/application/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"os/exec"\n\t"testing"\n)\n'
            'func TestBad(t *testing.T) { _ = exec.Command("true") }\n'
        )
    elif case == "http_test_os_exec":
        files["internal/adapters/http/demo/demo_test.go"] = (
            'package demo\nimport (\n\t"os/exec"\n\t"testing"\n)\n'
            'func TestBad(t *testing.T) { _ = exec.Command("true") }\n'
        )
    elif case == "prod_app_imports_testutil":
        files["internal/application/demo/demo.go"] = (
            'package demo\nimport "haeryong.local/haeryong/internal/testutil/memfs"\n'
            'func Value() int { memfs.Stub(); return 1 }\n'
        )
    elif case == "prod_cmd_imports_testutil":
        files["cmd/haeryong/main.go"] = (
            'package main\nimport "haeryong.local/haeryong/internal/testutil/memfs"\n'
            'func main() { memfs.Stub() }\n'
        )
    for rel, text in files.items():
        path = fixture / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
    work = tmp_path / "work"
    work.mkdir()
    if expected is None:
        r.validate_upper_layer_deps(work, env, root=fixture)
    else:
        with pytest.raises(r.CheckFailure, match=expected):
            r.validate_upper_layer_deps(work, env, root=fixture)


def test_guard1_rejects_build_tag_only_unit_package_selection_mismatch(tmp_path):
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    fixture.mkdir()
    _copy_go_mod(repo_root, fixture)
    active = fixture / "internal/active"
    active.mkdir(parents=True)
    (active / "suite_test.go").write_text(
        'package active\nimport (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
        'func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "active") }\n'
    )
    (active / "cases_test.go").write_text(
        'package active\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("ok", Label("unit"), func() {})\n'
    )
    tagged_only = fixture / "internal/taggedonly"
    tagged_only.mkdir(parents=True)
    (tagged_only / "ignored_test.go").write_text(
        '//go:build ignore\n\npackage taggedonly\nimport . "github.com/onsi/ginkgo/v2"\n'
        'var _ = It("other os", Label("unit"), func() {})\n'
    )
    work = tmp_path / "work"
    work.mkdir()
    with pytest.raises(r.CheckFailure, match="selected package\\(s\\) with zero dry-run unit specs"):
        r.validate_ginkgo_dry_run(work, env, root=fixture)


def test_guard2_dryrun_catches_cross_file_shared_unit_label(tmp_path):
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    pkg = fixture / "cmd/haeryong"
    pkg.mkdir(parents=True)
    _copy_go_mod(repo_root, fixture)
    (pkg / "suite_test.go").write_text(
        'package main\nimport (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
        'func initProfile() {}\n'
        'func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "cmd") }\n'
    )
    (pkg / "shared_label_test.go").write_text(
        'package main\nimport . "github.com/onsi/ginkgo/v2"\nvar unitLayer = Label("unit")\n'
    )
    (pkg / "sneaky_test.go").write_text(
        'package main\nimport . "github.com/onsi/ginkgo/v2"\n'
        'var _ = Describe("shared", unitLayer, func() { It("opens db", func() { initProfile() }) })\n'
    )
    work = tmp_path / "work"
    work.mkdir()
    r.validate_ginkgo_dry_run(work, env, root=fixture)
    with pytest.raises(r.CheckFailure, match="Ban 2 \\(real-exec\\)"):
        r.validate_unit_db_isolation(work, env, root=fixture)


def test_guard2_zero_allowlist_rejects_formerly_allowlisted_cmd_specs(tmp_path):
    from tests import run_checks as r

    _, env = _real_go_env()
    fixture = tmp_path / "fixture"
    _write_guard2_baseline(fixture)
    (fixture / "cmd/haeryong/context_refs_test.go").write_text(
        'package main\nimport (\n\t"os"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
        'var _ = It("T-014-05-03 bounds ambient values and emits one diagnostic per invocation", Label("unit"), func() { _, _ = os.MkdirTemp("", "ctx") })\n'
    )
    work = tmp_path / "work"
    work.mkdir()
    with pytest.raises(r.CheckFailure, match="Ban 4 \\(real-fs\\)"):
        r.validate_unit_db_isolation(work, env, root=fixture)


def test_command_preserves_child_failure_when_status_json_write_fails(tmp_path, monkeypatch, capsys):
    from tests import run_checks as r

    log = tmp_path / "failing-child.log"
    original_write = Path.write_text

    def fail_status_write(self, *args, **kwargs):
        if self.name.endswith(".status.json"):
            raise OSError("disk full writing status")
        return original_write(self, *args, **kwargs)

    monkeypatch.setattr(Path, "write_text", fail_status_write)
    script = (
        "import sys; "
        "print('child stdout marker', flush=True); "
        "print('child stderr marker', file=sys.stderr, flush=True); "
        "raise SystemExit(19)"
    )
    with pytest.raises(r.CheckFailure) as caught:
        r.command([sys.executable, "-B", "-c", script], log, dict(os.environ))
    message = str(caught.value)
    assert "exit 19" in message
    assert "timeout False" in message
    assert "signal None" in message
    assert "disk full writing status" in message
    assert "child stdout marker" in message
    assert "child stderr marker" in message
    err = capsys.readouterr().err
    assert "disk full writing status" in err
    assert "exit=19" in err

    # Exit 0 without status evidence remains fatal setup.
    ok_log = tmp_path / "ok-child.log"
    with pytest.raises(r.FatalSetup, match="Cannot retain required child evidence"):
        r.command([sys.executable, "-B", "-c", "pass"], ok_log, dict(os.environ))


def test_command_preserves_child_timeout_when_status_json_write_fails(tmp_path, monkeypatch, capsys):
    from tests import run_checks as r

    log = tmp_path / "timeout-child.log"
    original_write = Path.write_text

    def fail_status_write(self, *args, **kwargs):
        if self.name.endswith(".status.json"):
            raise OSError("readonly status dir")
        return original_write(self, *args, **kwargs)

    monkeypatch.setattr(Path, "write_text", fail_status_write)
    script = "import sys, time; print('before timeout marker', flush=True); time.sleep(30)"
    with pytest.raises(r.CheckFailure) as caught:
        r.command([sys.executable, "-B", "-c", script], log, dict(os.environ), timeout=1)
    message = str(caught.value)
    assert "timeout True" in message
    assert "readonly status dir" in message
    assert "before timeout marker" in message
    assert "readonly status dir" in capsys.readouterr().err


def test_bounded_log_sink_caps_size_with_0600_mode(tmp_path):
    import stat
    from tests.e2e.harness import _BoundedLogSink

    log_path = tmp_path / "daemon-stdout-1.log"
    sink = _BoundedLogSink(log_path, max_bytes=64)
    sink.write_text("A" * 40)
    sink.write_text("B" * 100)
    sink.write_text("C" * 100)
    sink.close()
    assert stat.S_IMODE(log_path.stat().st_mode) == 0o600
    data = log_path.read_text(encoding="utf-8")
    assert data.startswith("A" * 40 + "B" * 24)
    assert "truncated" in data
    assert "C" not in data


def test_product_probe_identity_verifies_hmac_without_subprocess(tmp_path, monkeypatch):
    import hashlib
    import hmac
    import json
    import threading
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    from tests.e2e.harness import Product

    control_key = "ab" * 32
    library_id = "00000000-0000-4000-8000-000000000011"
    profile_id = "00000000-0000-4000-8000-000000000022"
    instance_id = "00000000-0000-4000-8000-000000000033"
    tamper = {"enabled": False}

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            assert self.path == "/local/v1/identity"
            nonce = self.headers["X-Haeryong-Nonce"]
            key_bytes = bytes.fromhex(control_key)
            expected_req = hmac.new(
                key_bytes,
                b"request\x00" + nonce.encode("ascii") + b"\x00" + f"GET\n/local/v1/identity\n{instance_id}".encode("utf-8"),
                hashlib.sha256,
            ).hexdigest()
            assert hmac.compare_digest(self.headers["X-Haeryong-Proof"], expected_req)
            body = json.dumps(identity).encode("utf-8")
            resp_proof = hmac.new(
                key_bytes,
                b"response\x00" + nonce.encode("ascii") + b"\x00" + body,
                hashlib.sha256,
            ).hexdigest()
            if tamper["enabled"]:
                resp_proof = "00" * 32
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("X-Haeryong-Proof", resp_proof)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    endpoint = f"http://127.0.0.1:{server.server_port}"
    identity = {
        "library_id": library_id,
        "profile_id": profile_id,
        "instance_id": instance_id,
        "endpoint": endpoint,
        "control_ready": True,
        "storage": {"ready": True},
    }
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        data_dir = tmp_path / "profile"
        (data_dir / "runtime").mkdir(parents=True)
        (data_dir / "profile.json").write_text(json.dumps({
            "library_id": library_id,
            "profile_id": profile_id,
            "control_key": control_key,
        }), encoding="utf-8")
        (data_dir / "runtime" / "endpoint.json").write_text(json.dumps(identity), encoding="utf-8")
        prod = Product("/nonexistent/haeryong", tmp_path, data_dir=data_dir)
        monkeypatch.setattr(subprocess, "run", lambda *a, **k: pytest.fail("probe_identity must not spawn subprocess"))
        assert prod.probe_identity(timeout=2.0) == identity
        tamper["enabled"] = True
        assert prod.probe_identity(timeout=2.0) is None
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


def test_e2e_failure_retention_0700_and_pass_cleanup(tmp_path):
    import shutil
    import stat

    repo_root = Path(__file__).resolve().parents[2]
    proj = tmp_path / "proj"
    e2e_dir = proj / "tests" / "e2e"
    e2e_dir.mkdir(parents=True)
    (proj / "tests" / "__init__.py").write_text("")
    (e2e_dir / "__init__.py").write_text("")
    for name in ("conftest.py", "pytest.ini"):
        shutil.copy2(repo_root / name, proj / name)
    for name in ("conftest.py", "harness.py"):
        shutil.copy2(repo_root / "tests" / "e2e" / name, e2e_dir / name)

    scratch_record = tmp_path / "scratches.txt"
    basetemp = tmp_path / "basetemp"
    stage_dir = tmp_path / "stage"
    stage_dir.mkdir(mode=0o700)

    (e2e_dir / "test_retention_probe.py").write_text(f'''import json, os, pathlib, socket, tempfile, pytest
from . import harness

pytestmark = pytest.mark.e2e

SECRET_MARKER = "SUPER_SECRET_BEARER_TOKEN_12345"

def _make_scratch(tmp_path, monkeypatch, tag, *, with_socket=False):
    scratch = pathlib.Path(tempfile.mkdtemp(prefix="hy-profile-", dir="/tmp")).resolve()
    lib = scratch / "library"
    lib.mkdir()
    (lib / "library.sqlite").write_bytes(b"sqlite-" + tag.encode())
    (lib / "secret.json").write_text(json.dumps({{"token": SECRET_MARKER}}))
    if with_socket:
        sock_dir = lib / "cockpit"
        sock_dir.mkdir(mode=0o700)
        sock = socket.socket(socket.AF_UNIX)
        try:
            sock.bind(str(sock_dir / "api.sock"))
        finally:
            sock.close()
    with pathlib.Path({str(scratch_record)!r}).open("a") as f:
        f.write(f"{{tag}}:{{scratch}}\\n")
    monkeypatch.setattr(harness, "socket_safe_root", lambda root, name: (scratch, scratch))
    prod = harness.Product("/nonexistent/haeryong", tmp_path)
    (tmp_path / "daemon-stdout-1.log").write_text("stdout-" + tag + " " + SECRET_MARKER)
    (tmp_path / "daemon-stderr.log").write_text("stderr-" + tag + " " + SECRET_MARKER)
    return prod

def test_passing_case(tmp_path, monkeypatch):
    prod = _make_scratch(tmp_path, monkeypatch, "pass")
    prod.close()

def test_failing_case(tmp_path, monkeypatch):
    prod = _make_scratch(tmp_path, monkeypatch, "fail", with_socket=True)
    try:
        raise AssertionError("deliberate failure")
    finally:
        prod.close()

@pytest.fixture
def bad_setup_fixture(tmp_path, monkeypatch):
    prod = _make_scratch(tmp_path, monkeypatch, "setup")
    prod.close()
    raise RuntimeError("deliberate setup error")

def test_setup_failure_case(bad_setup_fixture):
    pass

@pytest.fixture
def bad_teardown_fixture(tmp_path, monkeypatch):
    prod = _make_scratch(tmp_path, monkeypatch, "teardown", with_socket=True)
    yield prod
    prod.close()
    raise RuntimeError("deliberate teardown error")

def test_teardown_failure_case(bad_teardown_fixture):
    assert bad_teardown_fixture is not None

def test_copy_error_preserves_original(tmp_path, monkeypatch):
    prod = _make_scratch(tmp_path, monkeypatch, "copyerr")
    os.chmod(prod.data_dir.parent, 0o000)
    try:
        raise AssertionError("deliberate copy-error failure")
    finally:
        prod.close()
''', encoding="utf-8")

    env = os.environ | {
        "PYTEST_DISABLE_PLUGIN_AUTOLOAD": "1",
        "HAERYONG_TEST_STAGE_DIR": str(stage_dir),
    }
    env.pop("PYTEST_ADDOPTS", None)
    result = subprocess.run(
        [sys.executable, "-B", "-m", "pytest", "--basetemp", str(basetemp), "tests/e2e/test_retention_probe.py"],
        cwd=proj, env=env, capture_output=True, text=True, timeout=30,
    )
    assert result.returncode == 1
    assert "SUPER_SECRET_BEARER_TOKEN_12345" not in result.stderr
    assert "SUPER_SECRET_BEARER_TOKEN_12345" not in result.stdout
    assert "Retained E2E failure artifacts:" in result.stderr
    assert "Incomplete failure artifact copy; originals preserved (0700):" in result.stderr

    recorded = dict(line.split(":", 1) for line in scratch_record.read_text().splitlines())
    try:
        # Pass, call-fail, setup-fail, and teardown-fail scratch originals were deleted from /tmp.
        for tag in ("pass", "fail", "setup", "teardown"):
            assert not Path(recorded[tag]).exists(), f"{tag} scratch should have been deleted"
        # Simulated copy OSError MUST preserve the original scratch directory at 0700.
        copyerr_scratch = Path(recorded["copyerr"])
        assert copyerr_scratch.is_dir(), "original scratch must survive copy OSError"
        assert stat.S_IMODE(copyerr_scratch.stat().st_mode) == 0o700
        assert str(copyerr_scratch) in result.stderr

        failures_root = stage_dir / "failures"
        assert failures_root.is_dir()
        assert stat.S_IMODE(failures_root.stat().st_mode) == 0o700
        retained_dirs = sorted(failures_root.iterdir(), key=lambda p: p.name)
        assert len(retained_dirs) == 4
        by_key = {}
        for d in retained_dirs:
            assert stat.S_IMODE(d.stat().st_mode) == 0o700
            assert str(d) in result.stderr
            for key in ("test_failing_case", "test_setup_failure_case", "test_teardown_failure_case", "test_copy_error_preserves_original"):
                if key in d.name:
                    by_key[key] = d
        assert set(by_key) == {
            "test_failing_case",
            "test_setup_failure_case",
            "test_teardown_failure_case",
            "test_copy_error_preserves_original",
        }

        for key, tag in (
            ("test_failing_case", "fail"),
            ("test_setup_failure_case", "setup"),
            ("test_teardown_failure_case", "teardown"),
        ):
            retained = by_key[key]
            assert (retained / "case" / "daemon-stdout-1.log").is_file()
            assert (retained / "case" / "daemon-stderr.log").is_file()
            assert f"stdout-{tag}" in (retained / "case" / "daemon-stdout-1.log").read_text()
            assert f"stderr-{tag}" in (retained / "case" / "daemon-stderr.log").read_text()
            profiles = list((retained / "profiles").iterdir())
            assert len(profiles) == 1
            assert (profiles[0] / "library" / "library.sqlite").read_bytes() == f"sqlite-{tag}".encode()
            if tag in ("fail", "teardown"):
                assert not (profiles[0] / "library" / "cockpit" / "api.sock").exists()

        assert not (basetemp / "test_passing_case0").exists()
        assert not (basetemp / "test_failing_case0").exists()
        assert not (basetemp / "test_setup_failure_case0").exists()
        assert not (basetemp / "test_teardown_failure_case0").exists()
        assert not list(basetemp.glob("test_copy_error*"))
    finally:
        # Clean up the preserved copy-error scratch dir created by this test.
        copyerr_scratch = Path(recorded["copyerr"])
        if copyerr_scratch.exists():
            os.chmod(copyerr_scratch, 0o700)
            shutil.rmtree(copyerr_scratch, ignore_errors=True)


def test_run_checks_exports_stage_dir(tmp_path, monkeypatch):
    import json
    from tests import run_checks as r

    _, exact, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / "repo"
    root.mkdir()
    (root / "go.mod").write_text("module fixture\n\ngo 1.27.1\n")
    work = tmp_path / "run"
    work.mkdir(mode=0o700)
    monkeypatch.setattr(r, "ROOT", root)
    monkeypatch.setattr(r, "run_root", lambda: work)
    monkeypatch.setattr(sys, "argv", ["run_checks.py", "e2e"])
    monkeypatch.delenv("PYTEST_ADDOPTS", raising=False)
    monkeypatch.setattr(r.platform, "system", lambda: "Darwin")
    monkeypatch.setattr(r.platform, "machine", lambda: "arm64")
    seen = []
    monkeypatch.setattr(r, "build_e2e_binaries", lambda bin_dir, env: (bin_dir.mkdir(parents=True, exist_ok=True), (bin_dir / "haeryong").write_text(""), (bin_dir / "f12").write_text(""), bin_dir)[-1])
    monkeypatch.setattr(r, "pytest_suite", lambda layer, paths, w, env, keep, **kw: seen.append((layer, w, env["HAERYONG_TEST_STAGE_DIR"], env["HAERYONG_REQUIRED_TEST_STAGE"], env["HAERYONG_TEST_SUBSTAGE"])))
    assert r.main() == 0
    assert seen == [
        ("e2e-system", work / "e2e-system", str(work / "e2e-system"), "e2e", "e2e-system"),
        ("e2e-ui", work / "e2e-ui", str(work / "e2e-ui"), "e2e", "e2e-ui"),
    ]


# --- TASK-019-05 two-pipeline orchestration & multi-label checks ---


def test_zero_test_offline_target_anywhere():
    repo_root = Path(__file__).resolve().parents[2]
    for rel in ("Makefile", "tests/run_checks.py", ".gaori/tester.yaml", ".github/workflows/headless.yml"):
        text = (repo_root / rel).read_text(encoding="utf-8")
        assert "test-offline" not in text, f"forbidden test-offline target found in {rel}"


def test_makefile_int_alias_and_deploy_targets(tmp_path):
    repo_root = Path(__file__).resolve().parents[2]
    (tmp_path / "Makefile").write_bytes((repo_root / "Makefile").read_bytes())
    leaf = tmp_path / "leaf"
    leaf.write_text(f"#!{sys.executable}\n" + "import pathlib, sys\nwith pathlib.Path('calls').open('a') as f: f.write(' '.join(sys.argv[2:]) + '\\n')\n")
    leaf.chmod(0o700)
    env = dict(os.environ)
    for name in ("MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "KEEP_GOING"):
        env.pop(name, None)
    for target in ("test-int", "test-integration", "test-e2e-system", "test-e2e-ui", "test-deploy"):
        result = subprocess.run(["make", target, f"PYTHON={leaf}"], cwd=tmp_path, env=env, capture_output=True, text=True, timeout=10)
        assert result.returncode == 0, result.stderr
    assert (tmp_path / "calls").read_text().splitlines() == [
        "tests/run_checks.py int",
        "tests/run_checks.py int",
        "tests/run_checks.py e2e-system",
        "tests/run_checks.py e2e-ui",
        "tests/run_checks.py deploy",
    ]


@pytest.mark.parametrize("case,expected_error", [
    ("valid_two_label", None),
    ("valid_nested_deploy", None),
    ("manual_with_deploy", "forbidden deploy modifier on manual label"),
    ("deploy_only_top_level", "invalid or mixed layer labels"),
    ("mixed_unit_integration_deploy", "invalid or mixed layer labels"),
])
def test_multi_label_deploy_across_validate_layers_guard1_and_guard2(tmp_path, case, expected_error):
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    pkg = fixture / "internal/sample"
    pkg.mkdir(parents=True)
    _copy_go_mod(repo_root, fixture)
    (pkg / "suite_test.go").write_text(
        'package sample\n'
        'import (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
        'func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "sample") }\n'
    )
    bodies = {
        "valid_two_label": (
            'var _ = It("u", Label("unit"), func() {})\n'
            'var _ = It("ud", Label("unit", "deploy"), func() {})\n'
            'var _ = It("id", Label("integration", "deploy"), func() {})\n'
        ),
        "valid_nested_deploy": (
            'var _ = Describe("suite", Label("integration"), func() {\n'
            '\tIt("fast", func() {})\n'
            '\tIt("soak", Label("deploy"), func() {})\n'
            '})\n'
        ),
        "manual_with_deploy": 'var _ = It("bad", Label("manual_sc19", "deploy"), func() {})\n',
        "deploy_only_top_level": 'var _ = It("bad", Label("deploy"), func() {})\n',
        "mixed_unit_integration_deploy": 'var _ = It("bad", Label("unit", "integration", "deploy"), func() {})\n',
    }
    (pkg / "cases_test.go").write_text(
        'package sample\nimport . "github.com/onsi/ginkgo/v2"\n' + bodies[case]
    )
    work = tmp_path / "work"
    work.mkdir()
    if expected_error is None:
        r.validate_layers(root=fixture)
        r.validate_ginkgo_dry_run(work, env, root=fixture)
        r.validate_unit_db_isolation(work, env, root=fixture)
        assert r._discover_go_packages("unit", root=fixture) == (["./internal/sample"] if case == "valid_two_label" else [])
        assert r._discover_go_packages("integration", root=fixture) == ["./internal/sample"]
    else:
        with pytest.raises(RuntimeError, match=expected_error):
            r.validate_layers(root=fixture)
        with pytest.raises(r.CheckFailure, match=expected_error):
            r.validate_ginkgo_dry_run(work, env, root=fixture)
        if case == "manual_with_deploy":
            with pytest.raises(r.CheckFailure, match="deploy"):
                r.validate_unit_db_isolation(work, env, root=fixture)


def test_partial_package_deploy_selection_and_zero_enrolled(tmp_path, monkeypatch):
    import json
    from tests import run_checks as r

    repo_root, env = _real_go_env()
    fixture = tmp_path / "fixture"
    fixture.mkdir()
    _copy_go_mod(repo_root, fixture)
    for name, body in (
        ("withdeploy", 'var _ = It("fast", Label("integration"), func() {})\nvar _ = It("soak", Label("integration", "deploy"), func() {})\n'),
        ("withoutdeploy", 'var _ = It("fast only", Label("integration"), func() {})\n'),
    ):
        pkg = fixture / "internal" / name
        pkg.mkdir(parents=True)
        (pkg / "suite_test.go").write_text(
            f'package {name}\nimport (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
            f'func TestSuite(t *testing.T) {{ RegisterFailHandler(Fail); RunSpecs(t, "{name}") }}\n'
        )
        (pkg / "cases_test.go").write_text(f'package {name}\nimport . "github.com/onsi/ginkgo/v2"\n' + body)

    work = tmp_path / "work"
    work.mkdir()
    r.validate_ginkgo_dry_run(work, env, root=fixture)
    dryrun = work / "layers-dryrun.json"
    assert dryrun.is_file()

    # Only ./internal/withdeploy is passed to deploy-int; ./internal/withoutdeploy is NOT invoked (avoiding --fail-on-empty).
    captured = []
    def fake_command(args, log, cmd_env, **kwargs):
        captured.append(args)
        directory = Path(next(a.split("=", 1)[1] for a in args if a.startswith("--output-dir=")))
        name = next(a.split("=", 1)[1] for a in args if a.startswith("--json-report="))
        (directory / name).write_text(json.dumps([{
            "SuitePath": "./internal/withdeploy",
            "SuiteSucceeded": True,
            "SpecReports": [{"State": "passed", "LeafNodeLabels": ["integration", "deploy"]}],
        }]))
    with monkeypatch.context() as m:
        m.setattr(r, "ROOT", fixture)
        m.setattr(r, "command", fake_command)
        r.go_suite("integration", work, env, deploy=True, report_name="deploy-int", dryrun_report=dryrun)
    assert len(captured) == 1
    assert "--label-filter=integration && deploy" in captured[0]
    assert "./internal/withdeploy" in captured[0]
    assert "./internal/withoutdeploy" not in captured[0]

    # When 0 packages match deploy (unit has none), go_suite records 0 enrolled cleanly without invoking ginkgo.
    (fixture / "internal/unitonly").mkdir(parents=True)
    (fixture / "internal/unitonly/suite_test.go").write_text(
        'package unitonly\nimport (\n\t"testing"\n\t. "github.com/onsi/ginkgo/v2"\n\t. "github.com/onsi/gomega"\n)\n'
        'func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "unitonly") }\n'
    )
    (fixture / "internal/unitonly/cases_test.go").write_text(
        'package unitonly\nimport . "github.com/onsi/ginkgo/v2"\nvar _ = It("u", Label("unit"), func() {})\n'
    )
    dryrun2 = tmp_path / "work2"
    dryrun2.mkdir()
    r.validate_ginkgo_dry_run(dryrun2, env, root=fixture)
    captured.clear()
    with monkeypatch.context() as m:
        m.setattr(r, "ROOT", fixture)
        m.setattr(r, "command", fake_command)
        r.go_suite("unit", dryrun2, env, deploy=True, report_name="deploy-unit", dryrun_report=dryrun2 / "layers-dryrun.json")
    assert captured == []
    enrolled = json.loads((dryrun2 / "go-deploy-unit.json").read_text())
    assert enrolled == {"layer": "unit", "deploy": True, "enrolled": 0, "packages": []}


def test_pytest_deploy_zero_enrolled_succeeds_cleanly(tmp_path):
    import json
    from tests import run_checks as r

    env = dict(os.environ) | {
        "PYTEST_DISABLE_PLUGIN_AUTOLOAD": "1",
        "HAERYONG_REQUIRED_TEST_STAGE": "e2e",
        "HAERYONG_CONTRACT_REPORT": str(tmp_path / "should-not-exist-contracts.json"),
    }
    env.pop("PYTEST_ADDOPTS", None)
    for label, paths, marker in (
        ("deploy-e2e-ui", ["tests/e2e"], "e2e_ui and deploy"),
        ("deploy-int", ["tests/contracts"], "deploy"),
        ("deploy-unit", ["tests/unit", "docs/testing/test_validate_docs.py"], "deploy"),
    ):
        work = tmp_path / label
        work.mkdir()
        r.pytest_suite(label, paths, work, env, marker_expr=marker, is_e2e=(label == "deploy-e2e-ui"), allow_empty=True)
        enrolled = json.loads((work / f"pytest-{label}.enrolled.json").read_text())
        assert enrolled["enrolled"] == 0
        assert enrolled["marker"] == marker
    assert not (tmp_path / "should-not-exist-contracts.json").exists()


def test_consecutive_test_and_deploy_share_run_root_without_collision(tmp_path, monkeypatch):
    from tests import run_checks as r

    _, _, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / "repo"
    root.mkdir()
    (root / "go.mod").write_text("module fixture\n\ngo 1.27.1\n")
    shared_root = tmp_path / "shared-run"
    shared_root.mkdir(mode=0o700)
    monkeypatch.setattr(r, "ROOT", root)
    monkeypatch.setattr(r, "run_root", lambda: shared_root)
    monkeypatch.delenv("PYTEST_ADDOPTS", raising=False)
    monkeypatch.setattr(r.platform, "system", lambda: "Darwin")
    monkeypatch.setattr(r.platform, "machine", lambda: "arm64")
    monkeypatch.setattr(r, "prepare", lambda w, env, keep: (w / "layers-dryrun.json").write_text("[]"))
    monkeypatch.setattr(r, "go_suite", lambda layer, w, env, keep, **kw: None)
    monkeypatch.setattr(r, "pytest_suite", lambda layer, paths, w, env, keep, **kw: None)
    monkeypatch.setattr(r, "build_e2e_binaries", lambda bin_dir, env: (bin_dir.mkdir(parents=True, exist_ok=True), (bin_dir / "haeryong").write_text(""), (bin_dir / "f12").write_text(""), bin_dir)[-1])
    monkeypatch.setattr(r, "verify_deploy_system_reports", lambda w: None)
    monkeypatch.setattr(r, "_run_cockpit_renderer_check", lambda w, env: None)
    monkeypatch.setattr(r, "resolve_browser_cli", lambda env: "/usr/bin/playwright-cli")
    monkeypatch.setattr(r, "command", lambda args, log, env, **kw: None)

    for stage in ("prepare", "unit", "int", "e2e", "deploy"):
        monkeypatch.setattr(sys, "argv", ["run_checks.py", stage])
        assert r.main() == 0

    subdirs = {p.name for p in shared_root.iterdir() if p.is_dir()}
    assert {
        "prepare", "unit", "int", "e2e", "e2e-system", "e2e-ui",
        "deploy", "deploy-prepare", "deploy-unit", "deploy-int",
        "deploy-e2e", "deploy-e2e-system", "deploy-e2e-ui",
    }.issubset(subdirs)


@pytest.mark.parametrize("fault", ["missing", "empty", "invalid_json", "empty_object"])
def test_deploy_system_reports_rejects_missing_empty_or_invalid_json(tmp_path, fault):
    import json
    from tests import run_checks as r

    for name in r.DEPLOY_SYSTEM_REQUIRED_REPORTS:
        (tmp_path / name).write_text(json.dumps({"ok": True}))
    r.verify_deploy_system_reports(tmp_path)

    target = tmp_path / "sc16.json"
    if fault == "missing":
        target.unlink()
    elif fault == "empty":
        target.write_text("")
    elif fault == "invalid_json":
        target.write_text("{broken")
    elif fault == "empty_object":
        target.write_text("{}")
    with pytest.raises(r.CheckFailure, match="sc16.json"):
        r.verify_deploy_system_reports(tmp_path)


def test_resolve_browser_cli_fails_fast_when_missing(tmp_path, monkeypatch):
    from tests import run_checks as r

    with pytest.raises(r.CheckFailure, match="playwright-cli not found"):
        r.resolve_browser_cli({"PATH": str(tmp_path)})
    with pytest.raises(r.CheckFailure, match="not executable"):
        r.resolve_browser_cli({"HAERYONG_BROWSER_CLI": str(tmp_path / "absent")})


def test_e2e_markers_partition_all_tests_disjointly_and_validate_docs_in_unit():
    repo_root = Path(__file__).resolve().parents[2]
    env = dict(os.environ) | {"PYTEST_DISABLE_PLUGIN_AUTOLOAD": "1"}
    env.pop("PYTEST_ADDOPTS", None)
    env.pop("HAERYONG_REQUIRED_TEST_STAGE", None)

    def collect(expr, paths):
        proc = subprocess.run(
            [sys.executable, "-B", "-m", "pytest", "--collect-only", "-q",
             "--strict-config", "--strict-markers", "-m", expr, *paths],
            cwd=repo_root, env=env, capture_output=True, text=True, timeout=60,
        )
        assert proc.returncode in (0, 5), proc.stdout + proc.stderr
        if proc.returncode == 5:
            return set()
        return {line.strip() for line in proc.stdout.splitlines() if "::" in line}

    all_e2e = collect("e2e", ["tests/e2e"])
    sys_fast = collect("e2e_system and not deploy", ["tests/e2e"])
    ui_fast = collect("e2e_ui and not deploy", ["tests/e2e"])
    sys_deploy = collect("e2e_system and deploy", ["tests/e2e"])
    ui_deploy = collect("e2e_ui and deploy", ["tests/e2e"])

    buckets = [sys_fast, ui_fast, sys_deploy, ui_deploy]
    for i, a in enumerate(buckets):
        for b in buckets[i + 1:]:
            assert not (a & b), f"overlapping E2E buckets: {a & b}"
    assert set().union(*buckets) == all_e2e
    assert len(all_e2e) == 36
    assert len(sys_deploy) == 3
    assert len(ui_deploy) == 0
    assert len(ui_fast) == 4
    assert len(sys_fast) == 29

    # Confirm docs/testing/test_validate_docs.py is enrolled in test-unit (!deploy) and excluded from test-int.
    unit_docs = collect("unit and not deploy", ["docs/testing/test_validate_docs.py"])
    int_docs = collect("integration and not deploy", ["docs/testing/test_validate_docs.py"])
    assert len(unit_docs) == 14
    assert len(int_docs) == 0


def test_main_rejects_ambient_e2e_bin_dir_and_fails_on_missing_binaries(tmp_path, monkeypatch):
    from tests import run_checks as r

    _, _, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / "repo"
    root.mkdir()
    (root / "go.mod").write_text("module fixture\n\ngo 1.27.1\n")
    work_root = tmp_path / "run"
    work_root.mkdir(mode=0o700)
    monkeypatch.setattr(r, "ROOT", root)
    monkeypatch.setattr(r, "run_root", lambda: work_root)
    monkeypatch.delenv("PYTEST_ADDOPTS", raising=False)
    monkeypatch.setattr(r.platform, "system", lambda: "Darwin")
    monkeypatch.setattr(r.platform, "machine", lambda: "arm64")
    monkeypatch.setattr(r, "resolve_browser_cli", lambda env: "/usr/bin/playwright-cli")

    # 1. Ambient HAERYONG_E2E_BIN_DIR is rejected outright.
    monkeypatch.setenv("HAERYONG_E2E_BIN_DIR", str(tmp_path / "stale-bin"))
    monkeypatch.setattr(sys, "argv", ["run_checks.py", "e2e"])
    with pytest.raises(RuntimeError, match="HAERYONG_E2E_BIN_DIR"):
        r.main()
    monkeypatch.delenv("HAERYONG_E2E_BIN_DIR", raising=False)

    # 2. Missing binaries after build never exit 0 in e2e, deploy, or deploy-e2e-system.
    monkeypatch.setattr(r, "prepare", lambda w, env, keep: (w / "layers-dryrun.json").write_text("[]"))
    monkeypatch.setattr(r, "go_suite", lambda layer, w, env, keep, **kw: None)
    monkeypatch.setattr(r, "pytest_suite", lambda layer, paths, w, env, keep, **kw: None)
    monkeypatch.setattr(r, "build_e2e_binaries", lambda bin_dir, env: bin_dir.mkdir(parents=True, exist_ok=True))
    for stage in ("e2e", "deploy", "deploy-e2e-system"):
        stage_root = tmp_path / f"run-missing-{stage}"
        stage_root.mkdir(mode=0o700)
        monkeypatch.setattr(r, "run_root", lambda sr=stage_root: sr)
        monkeypatch.setattr(sys, "argv", ["run_checks.py", stage])
        with pytest.raises(r.CheckFailure, match="Required E2E binaries missing"):
            r.main()


def test_main_deploy_fails_when_reports_missing_and_runs_system_serially(tmp_path, monkeypatch):
    from tests import run_checks as r

    _, _, _ = prepared_go_fixture(tmp_path, monkeypatch)
    root = tmp_path / "repo"
    root.mkdir()
    (root / "go.mod").write_text("module fixture\n\ngo 1.27.1\n")
    work_root = tmp_path / "run-deploy-reports"
    work_root.mkdir(mode=0o700)
    monkeypatch.setattr(r, "ROOT", root)
    monkeypatch.setattr(r, "run_root", lambda: work_root)
    monkeypatch.delenv("PYTEST_ADDOPTS", raising=False)
    monkeypatch.delenv("HAERYONG_E2E_BIN_DIR", raising=False)
    monkeypatch.setattr(r.platform, "system", lambda: "Darwin")
    monkeypatch.setattr(r.platform, "machine", lambda: "arm64")
    monkeypatch.setattr(r, "resolve_browser_cli", lambda env: "/usr/bin/playwright-cli")
    monkeypatch.setattr(r, "prepare", lambda w, env, keep: (w / "layers-dryrun.json").write_text("[]"))
    monkeypatch.setattr(r, "go_suite", lambda layer, w, env, keep, **kw: None)
    monkeypatch.setattr(r, "build_e2e_binaries", lambda bin_dir, env: (bin_dir.mkdir(parents=True, exist_ok=True), (bin_dir / "haeryong").write_text(""), (bin_dir / "f12").write_text("")))
    seen_xdist = {}
    seen_paths = {}
    def fake_pytest(layer, paths, w, env, keep, **kw):
        seen_xdist[layer] = kw.get("use_xdist")
        seen_paths[layer] = list(paths)
    monkeypatch.setattr(r, "pytest_suite", fake_pytest)
    monkeypatch.setattr(sys, "argv", ["run_checks.py", "deploy"])
    with pytest.raises(r.CheckFailure, match="required workload reports missing or invalid"):
        r.main()
    assert seen_xdist.get("deploy-e2e-system") is False
    assert seen_paths.get("deploy-unit") == ["tests/unit", "docs/testing/test_validate_docs.py"]
    assert seen_paths.get("deploy-int") == ["tests/contracts"]


def test_head_503_empty_body_retry_after_retries_to_200():
    from tests.e2e.test_references import _request_with_recovering_retry

    calls = []
    class FakeProduct:
        def request(self, method, path, client=None, raw=False):
            calls.append((method, path, raw))
            if len(calls) == 1:
                return 503, b"", {"Retry-After": "0.05"}
            return 200, b"", {"Content-Length": "12"}

    status, body, headers = _request_with_recovering_retry(FakeProduct(), "HEAD", "/api/v1/versions/v1/references?limit=1", raw=True)
    assert status == 200 and body == b"" and headers["Content-Length"] == "12"
    assert len(calls) == 2


def test_guard2_one_b_local_sqlite_and_tempdir_boundary(tmp_path):
    from tests import run_checks as r

    _, env = _real_go_env()
    fixture = tmp_path / "fixture"
    _write_guard2_baseline(fixture)
    allowed_files = {
        "internal/adapters/sqlite/real_integration_test.go": (
            'package sqlite\n'
            'import (\n\t"database/sql"\n\t_ "modernc.org/sqlite"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
            'var _ = It("real sqlite", Label("integration"), func() { _ = GinkgoT().TempDir(); _, _ = sql.Open("sqlite", ":memory:") })\n'
        ),
        "internal/adapters/content/staging/real_integration_test.go": (
            'package staging\nimport . "github.com/onsi/ginkgo/v2"\n'
            'var _ = It("real staging", Label("integration"), func() { _ = GinkgoT().TempDir() })\n'
        ),
    }
    for rel, text in allowed_files.items():
        path = fixture / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)
    work_clean = tmp_path / "work-clean"
    work_clean.mkdir()
    r.validate_unit_db_isolation(work_clean, env, root=fixture)

    # Adding Ban 5 inside a 1-B integration file MUST fail.
    bad_net = fixture / "internal/adapters/sqlite/bad_net_integration_test.go"
    bad_net.write_text(
        'package sqlite\nimport (\n\t"net"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
        'var _ = It("bad net", Label("integration"), func() { _, _ = net.Listen("tcp", "127.0.0.1:0") })\n'
    )
    work_net = tmp_path / "work-net"
    work_net.mkdir()
    with pytest.raises(r.CheckFailure, match="Ban 5 \\(real-net\\)"):
        r.validate_unit_db_isolation(work_net, env, root=fixture)
    bad_net.unlink()

    # Adding Ban 1 inside a 1-B unit file MUST fail.
    bad_unit = fixture / "internal/adapters/sqlite/bad_db_unit_test.go"
    bad_unit.write_text(
        'package sqlite\nimport (\n\t"database/sql"\n\t. "github.com/onsi/ginkgo/v2"\n)\n'
        'var _ = It("bad unit", Label("unit"), func() { _, _ = sql.Open("sqlite", ":memory:") })\n'
    )
    work_unit = tmp_path / "work-unit"
    work_unit.mkdir()
    with pytest.raises(r.CheckFailure, match="Ban 1 \\(real-db\\)"):
        r.validate_unit_db_isolation(work_unit, env, root=fixture)


@pytest.mark.parametrize("tag,label,should_pass", [
    ("haeryong_provider_live", "manual_provider_live", True),
    ("haeryong_provider_replay", "manual_provider_replay", True),
    ("!haeryong_provider_live", "integration", True),
    ("haeryong_provider_live", "integration", False),
    ("haeryong_provider_live", "unit", False),
    ("haeryong_provider_replay", "integration", False),
    ("haeryong_provider_replay", "unit", False),
    ("haeryong_provider_live", "manual_provider_live\", \"deploy", False),
])
def test_validate_layers_provider_build_tag_labels(tmp_path, tag, label, should_pass):
    from tests import run_checks as r

    fixture = tmp_path / "fixture"
    pkg = fixture / "internal/adapters/sqlite"
    pkg.mkdir(parents=True)
    (pkg / "provider_case_test.go").write_text(
        f'//go:build {tag}\n\npackage sqlite\nimport . "github.com/onsi/ginkgo/v2"\n'
        f'var _ = It("case", Label("{label}"), func() {{}})\n'
    )
    if should_pass:
        r.validate_layers(root=fixture)
    else:
        with pytest.raises(RuntimeError):
            r.validate_layers(root=fixture)


def test_validate_layers_rejects_unlabeled_describe_in_provider_file(tmp_path):
    from tests import run_checks as r

    fixture = tmp_path / "fixture"
    pkg = fixture / "internal/adapters/sqlite"
    pkg.mkdir(parents=True)
    (pkg / "provider_unlabeled_test.go").write_text(
        '//go:build haeryong_provider_live\n\npackage sqlite\nimport . "github.com/onsi/ginkgo/v2"\n'
        'var _ = Describe("unlabeled", func() { It("case", func() {}) })\n'
    )
    with pytest.raises(RuntimeError, match="unlabeled top-level Ginkgo"):
        r.validate_layers(root=fixture)


def test_repo_provider_build_tag_files_use_manual_labels():
    from tests import run_checks as r

    assert "manual_provider_live" in r.ALLOWED_GINKGO_LABELS
    assert "manual_provider_replay" in r.ALLOWED_GINKGO_LABELS
    expected = {
        "internal/adapters/ai/codex/native_live_test.go": "manual_provider_live",
        "internal/adapters/sqlite/provider_live_test.go": "manual_provider_live",
        "tests/integration/ai-workflows/codex_live_test.go": "manual_provider_live",
        "internal/adapters/sqlite/provider_replay_test.go": "manual_provider_replay",
    }
    for rel, required in expected.items():
        text = (r.ROOT / rel).read_text()
        assert f'Label("{required}")' in text
        assert 'Label("integration")' not in text
        assert 'Label("unit")' not in text
    r.validate_layers()

