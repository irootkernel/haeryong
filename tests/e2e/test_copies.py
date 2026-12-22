"""Host-local production backup, protected restore and exact portable export.

Synthetic disposable owner libraries; no provider or source-repository mutation.
"""
import json
import subprocess
import uuid

import pytest

from .test_annotations import create

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def copy_cli(product, owner, args, code=0):
    result = subprocess.run([product.binary, *args, '--data-dir', str(product.data_dir), *owner['flags']], text=True, capture_output=True, timeout=90)
    wire = json.loads(result.stdout) if result.stdout.strip() else {}
    assert result.returncode == code, dict(command=args[:2], expected=code, actual=result.returncode, error=wire.get('error'))
    return wire


def test_local_backup_status_replay_corruption_and_protected_restore(product, owner, tmp_path):
    tree = tmp_path / 'original'
    tree.mkdir()
    (tree / 'first.html').write_text('<h1>Original snapshot</h1>')
    (tree / 'unknown.bin').write_bytes(b'\x00\xffbackup bytes')
    (tree / 'empty').mkdir()
    (tree / 'alias').symlink_to('first.html')
    _, _, imported = product.import_tree(owner, tree)
    version = imported['version_id']
    product.cli(['review', 'set', '--version', version, '--action', 'complete', '--if-none-match', '*'], client=owner)
    note = create(product, owner, version, 'first.html', None, text='saved original note')
    path = '/api/v1/annotations/' + note['annotation_id']
    moved = product.data('PATCH', path, client=owner, headers={'Idempotency-Key':str(uuid.uuid4()),'If-Match':note['etag']}, body=dict(action='reattach',anchor=dict(version_id=version,page_path='first.html',region_id=None,page_query='original=1',page_fragment='exact'),selected_text=None,context=None,context_ref=None))
    product.data('DELETE', path, client=owner, headers={'Idempotency-Key':str(uuid.uuid4()),'If-Match':moved['etag']})
    note_history = product.data('GET', path + '/history', client=owner)
    review_history = product.data('GET', '/api/v1/versions/' + version + '/review/history', client=owner)
    product.cli(['revisit','set','--document',imported['document_id'],'--flag','true','--if-none-match','*'],client=owner)
    ext_host = f'node.private.ts.net:{product.address}'
    ext_origin = 'https://' + ext_host
    # Verify local exit-code-2 guard for bare/invalid `auth sessions` before auth/network.
    bad_sessions = product.cli(['auth', 'sessions'], code=2)
    assert bad_sessions['data'] is None
    assert bad_sessions['error']['code'] == 'INVALID_INPUT'
    assert 'FEATURE_NOT_READY' not in bad_sessions['error']['message']
    # Verify field-level `config plan` error details for permanently reserved legacy port 9272.
    reserved_policy = tmp_path / 'reserved-port.json'
    reserved_policy.write_text(json.dumps(dict(network=dict(listener=dict(port=9272)))))
    reserved_err = product.cli(['config', 'plan', str(reserved_policy)], client=owner, code=2)
    assert reserved_err['error']['code'] == 'INVALID_INPUT'
    assert reserved_err['error']['details']['field'] == '/network/listener/port'
    assert reserved_err['error']['details']['reason']
    # Omit allowed_origins to verify automatic single-port allowed_origins reconciliation.
    private_policy = tmp_path / 'private-network.json'
    private_policy.write_text(json.dumps(dict(
        network=dict(
            listener=dict(bind='127.0.0.1', port=product.address),
            remote_enabled=True,
            external_base_url=ext_origin,
        ),
        retention=dict(auto_purge_enabled=True),
    )))
    cfg_plan = product.cli(['config', 'plan', str(private_policy)], client=owner)['data']['result']
    product.cli(['config', 'apply', cfg_plan['plan_id'], '--expected-config-revision', str(cfg_plan['base_config_revision']), '--confirmed'], client=owner)
    product.stop(kill=True)
    product.start(configured=True)
    pre_doctor = product.cli(['doctor'], client=owner)['data']['endpoint_checks']
    assert pre_doctor['configured_local_endpoint'] == product.endpoint
    assert pre_doctor['runtime_local_endpoint'] == product.endpoint
    assert pre_doctor['ephemeral_override'] is False
    assert pre_doctor['remote_enabled'] is True
    assert pre_doctor['external_base_url'] == ext_origin
    assert pre_doctor['renderer_mappings'] == []
    assert pre_doctor['states']['configured']['status'] == 'pass'
    assert pre_doctor['states']['bound']['status'] == 'pass'
    assert pre_doctor['states']['local_delivery']['status'] == 'pass'
    assert pre_doctor['states']['remote_verified']['status'] in ('not_tested', 'fail')
    assert pre_doctor['tailscale_guidance']['persistent_command'] == f'tailscale serve --bg --https={product.address} {product.endpoint}'
    assert pre_doctor['tailscale_guidance']['foreground_warning']
    remembered = product.owner('remembered device')
    assert product.data('GET', '/api/v1/session', client=remembered)['session_id'] == remembered['session']['session_id']
    before = product.data('GET', '/api/v1/capabilities', client=owner)
    operation = str(uuid.uuid4())
    destination = tmp_path / 'backups'
    args = ['backup', 'create', '--destination', str(destination), '--operation-id', operation]
    accepted = copy_cli(product, owner, args)['data']['result']
    product.job(owner, accepted['job_id'], timeout=90)
    assert copy_cli(product, owner, args)['data']['result'] == accepted
    status = product.data('GET', '/api/v1/status', client=owner)['backup']
    assert status['mode'] == 'manual' and status['last_complete_verified']['set_id'] == accepted['set_id']
    assert status['last_trial_restore'] == dict(state='not_run', completed_at=None)
    backup = destination / accepted['set_id']
    verified = product.cli(['backup', 'verify', '--input', str(backup)])['data']
    assert verified['valid']
    one_object = next((backup / 'objects').iterdir())
    original = one_object.read_bytes()
    one_object.write_bytes(b'corrupted backup object')
    product.cli(['backup', 'verify', '--input', str(backup)], code=2)
    one_object.write_bytes(original)
    export_dir = tmp_path / 'export-dir'
    exp_accepted = copy_cli(product, owner, ['export', 'create', '--version', version, '--format', 'directory', '--destination', str(export_dir), '--records', 'review,notes,references'])['data']['result']
    product.job(owner, exp_accepted['job_id'], timeout=90)
    assert product.cli(['export', 'verify', '--input', str(export_dir)])['data']['valid'] is True
    exp_index = json.loads((export_dir / 'export-index.json').read_text(encoding='utf-8'))
    exp_payload = export_dir / exp_index['versions'][0]['payload_root'] / 'first.html'
    exp_original = exp_payload.read_bytes()
    exp_payload.write_bytes(b'tampered export payload')
    product.cli(['export', 'verify', '--input', str(export_dir)], code=2)
    exp_payload.write_bytes(exp_original)
    assert product.cli(['export', 'verify', '--input', str(export_dir)])['data']['valid'] is True
    copy_cli(product, owner, ['backup', 'create', '--destination', str(tmp_path / 'changed'), '--operation-id', operation], code=4)
    product.cli(['auth', 'sessions', 'revoke', remembered['session']['session_id']], client=owner)
    assert product.request('GET', '/api/v1/session', client=remembered)[0] == 401
    current_policy = tmp_path / 'current-before-restore.json'
    current_policy.write_text(json.dumps(dict(security=dict(pairing_expiry_seconds=180))))
    cur_plan = product.cli(['config', 'plan', str(current_policy)], client=owner)['data']['result']
    product.cli(['config', 'apply', cur_plan['plan_id'], '--expected-config-revision', str(cur_plan['base_config_revision']), '--confirmed'], client=owner)

    product.stop()
    plan = product.cli(['restore', 'plan', '--input', str(backup)])['data']
    result = product.cli(['restore', 'apply', plan['plan_id'], '--confirm'])['data']
    assert product.cli(['restore', 'apply', plan['plan_id'], '--confirm'])['data'] == result
    assert result['library_id'] == before['library_id']
    product.start(configured=True)
    assert product.request('GET', '/api/v1/capabilities', client=owner)[0] == 401
    assert product.request('GET', '/api/v1/capabilities', client=remembered)[0] == 401
    fresh = product.owner('fresh restored owner')
    assert product.data('GET', path + '/history', client=fresh) == note_history
    assert product.data('GET', '/api/v1/versions/' + version + '/review/history', client=fresh) == review_history
    assert product.cli(['revisit','show','--document',imported['document_id']],client=fresh)['data']['value']['flag'] is True
    after = product.data('GET', '/api/v1/capabilities', client=fresh)
    assert after['runtime_generation'] != before['runtime_generation']
    assert after['stream_epoch'] != before['stream_epoch']
    assert product.data('GET', '/api/v1/versions/' + version + '/review', client=fresh)['value']['state'] == 'reviewed'
    restored = product.data('GET', '/api/v1/annotations/' + note['annotation_id'], client=fresh)
    assert restored['deleted_at'] and restored['body'] is None
    assert product.request('GET', '/api/v1/versions/' + version + '/file?path=unknown.bin', client=fresh, raw=True)[1] == b'\x00\xffbackup bytes'
    product.stop(); product.start(configured=True)
    assert product.data('GET', '/api/v1/capabilities', client=fresh)['runtime_generation'] == after['runtime_generation']
    configuration = product.data('GET', '/api/v1/configuration', client=fresh)
    net_cfg = configuration['configuration']['network']
    assert net_cfg['remote_enabled'] is False
    assert net_cfg['external_base_url'] is None
    assert net_cfg['listener'] == dict(bind='127.0.0.1', port=product.address)
    assert net_cfg['allowed_origins'] == [product.endpoint]
    assert net_cfg.get('renderer_mappings', []) == []
    assert configuration['configuration']['retention']['auto_purge_enabled'] is False
    post_doctor = product.cli(['doctor'], client=fresh)['data']['endpoint_checks']
    assert post_doctor['configured_local_endpoint'] == product.endpoint
    assert post_doctor['runtime_local_endpoint'] == product.endpoint
    assert post_doctor['ephemeral_override'] is False
    assert post_doctor['remote_enabled'] is False
    assert post_doctor['external_base_url'] is None
    assert post_doctor['renderer_mappings'] == []
    assert post_doctor['states']['configured']['status'] == 'pass'
    assert post_doctor['states']['bound']['status'] == 'pass'
    assert post_doctor['states']['local_delivery']['status'] == 'pass'
    assert post_doctor['states']['remote_verified']['status'] == 'not_tested'
    probe_cookie = 'haeryong_session=e2e-cookie-secret-999111'
    rej_status, rej_body, rej_headers = product.request(
        'GET', '/api/v1/session?secret_e2e_probe=should_never_log',
        client=fresh,
        headers={'Host': ext_host, 'Origin': ext_origin, 'Cookie': probe_cookie},
    )
    assert rej_status == 403
    rej_req_id = rej_headers.get('Haeryong-Request-Id')
    assert rej_req_id
    assert rej_body['request_id'] == rej_req_id
    # F11: Inspect real daemon stderr logs for exact 1 scrubbed RejectionLog matching Haeryong-Request-Id.
    stderr_text = product._stderr_path.read_text(encoding='utf-8', errors='replace')
    matched_logs = []
    for line in stderr_text.splitlines():
        line = line.strip()
        if not line.startswith('{'):
            continue
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if row.get('request_id') == rej_req_id:
            matched_logs.append((line, row))
    assert len(matched_logs) == 1, f'expected exactly 1 RejectionLog for {rej_req_id}, got {len(matched_logs)}'
    raw_line, log_row = matched_logs[0]
    assert log_row['status'] == 403
    assert log_row['error_code'] == 'ORIGIN_REJECTED'
    assert log_row['route_pattern'] == '/api/v1/session'
    assert log_row['ingress'] == 'remote'
    for forbidden in (fresh['token'], 'e2e-cookie-secret-999111', 'should_never_log', ext_host):
        assert forbidden not in raw_line, f'sensitive value leaked in daemon RejectionLog: {forbidden}'
    assert product.request('POST', f'/api/v1/versions/{version}/render-sessions', client=fresh, headers={'Host': ext_host, 'Origin': ext_origin, 'Idempotency-Key': str(uuid.uuid4())}, body={})[0] == 403
    choices = tmp_path / 'review.json'
    choices.write_text(json.dumps(dict(configuration=configuration['configuration'], expected_config_revision=configuration['config_revision'], resume_cleanup_job_ids=[])))
    product.stop()
    preview = copy_cli(product, fresh, ['restore', 'review'])['data']
    assert preview['state'] == 'pending_review'
    assert preview['original_configuration']['network']['remote_enabled'] is True
    assert preview['original_configuration']['network']['external_base_url'] == ext_origin
    assert preview['original_configuration']['network']['allowed_origins'] == [product.endpoint, ext_origin]
    assert preview['original_configuration']['network'].get('renderer_mappings', []) == []
    assert preview['current_configuration']['security']['pairing_expiry_seconds'] == 180
    assert copy_cli(product, fresh, ['restore', 'review', '--choices', str(choices), '--confirm'])['data']['state'] == 'reviewed'
    product.start(configured=True)
    assert product.data('GET', '/api/v1/capabilities', client=fresh)['runtime_generation'] == after['runtime_generation']
