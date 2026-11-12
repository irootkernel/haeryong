"""Opt-in actual Maintenance saved-record observer. No build/init/provider path.

Requires a separately released controller manifest, already-running owned copy,
frozen source/prepared outputs, and a task-owned credential file. This module is
not imported or executed by ordinary Reader/evidence stages.
"""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import traceback
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import urllib.error
import urllib.parse
import urllib.request
import uuid


def digest(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


_receipt_write_lock = threading.RLock()


def write(path, value):
    with _receipt_write_lock:
        Path(path).write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n')
        Path(path).chmod(0o600)


def absent(pid):
    try:
        os.kill(pid, 0)
        return False
    except ProcessLookupError:
        return True


def inventory(spec):
    paths = {Path(path) for path in spec['files']}
    for directory in spec['recursive_roots']:
        paths.update(path for path in Path(directory).rglob('*') if path.is_file())
    for directory in spec['shallow_roots']:
        paths.update(path for path in Path(directory).iterdir() if path.is_file())
    assert all(not path.is_symlink() for path in paths)
    return {str(path) for path in paths}


def wait(predicate, seconds):
    until = time.monotonic() + seconds
    while time.monotonic() < until:
        value = predicate()
        if value is not None:
            return value
        time.sleep(0.1)
    raise AssertionError('bounded observation deadline')



def task05_json(raw):
    def closed(pairs):
        result = {}
        for key, value in pairs:
            assert key not in result, 'duplicate action JSON key'
            result[key] = value
        return result
    return json.loads(raw, object_pairs_hook=closed)


def task05_equal(left, right):
    return json.dumps(left, sort_keys=True, separators=(',', ':')) == json.dumps(right, sort_keys=True, separators=(',', ':'))


def task05_pointer(value, pointer):
    assert pointer == '' or pointer.startswith('/')
    for part in pointer.split('/')[1:]:
        part = part.replace('~1', '/').replace('~0', '~')
        value = value[int(part)] if isinstance(value, list) else value[part]
    return value


def task05_owner_approve(endpoint, token, request, operation_id):
    """One real, nonredirecting owner request; no retry or proxy recursion."""
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args, **kwargs):
            return None
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    call = urllib.request.Request(endpoint + request['path'],
        data=json.dumps(request['body'], separators=(',', ':')).encode(), method='POST',
        headers={'Authorization': 'Bearer ' + token, 'Origin': endpoint, 'Content-Type': 'application/json',
                 'If-Match': request['if_match'], 'Idempotency-Key': operation_id})
    try:
        response = opener.open(call, timeout=30)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


class Task05ActionFence:
    """Finite opt-in request fences; never a replacement backend or UI oracle."""

    def __init__(self, spec, grant):
        assert spec['schema'] == 'haeryong.task05-finite-actions/v1'
        assert spec['preparation_only'] is False and spec['controlled_fixture'] is True
        encoded = json.dumps(spec, sort_keys=True, separators=(',', ':')).encode()
        assert hashlib.sha256(encoded).hexdigest() == grant['task05_actions_sha256']
        self.cases = json.loads(encoded)['cases']
        assert self.cases and [c['id'] for c in self.cases] == grant['task05_action_case_ids']
        assert len({c['id'] for c in self.cases}) == len(self.cases)
        self.index, self.current, self.operations, self.records = 0, None, set(), []
        self.side_lock, self.side_records = threading.Lock(), []
        interleaved = [c for c in self.cases if 'interleave' in c]
        if interleaved:
            opt = grant.get('task05_owner_interleave')
            assert isinstance(opt, dict) and set(opt) == {'schema', 'case_specs', 'selected_case_ids',
                'max_deliveries_per_case', 'max_deliveries_this_driver', 'max_deliveries_selected_scope'}
            assert opt['schema'] == 'haeryong.task05-owner-interleave-release/v1'
            assert opt['max_deliveries_per_case'] == opt['max_deliveries_this_driver'] == 1
            assert opt['max_deliveries_selected_scope'] == 2
            selected = opt['selected_case_ids']
            assert 1 <= len(selected) <= 2 and len(selected) == len(set(selected))
            assert len(interleaved) == 1 and set(opt['case_specs']) == {c['id'] for c in interleaved}
            for case in interleaved:
                assert case['id'] in selected
                encoded_side = json.dumps(case['interleave'], sort_keys=True, separators=(',', ':')).encode()
                assert hashlib.sha256(encoded_side).hexdigest() == opt['case_specs'][case['id']]
        else:
            assert 'task05_owner_interleave' not in grant, 'unused side-owner authority'
        for case in self.cases:
            request = case['request']
            operation = request['operation']
            target = request['target']
            assert isinstance(target, str) and target and '/' not in target and '%' not in target
            from urllib.parse import quote
            encoded_target = quote(target, safe='')
            routes = {
                'findingDecision': ('POST', '/api/v1/findings/' + encoded_target + '/decisions'),
                'topicAssignmentSet': ('PUT', '/api/v1/topic-assignments/' + encoded_target),
                'overlayUndo': ('POST', '/api/v1/overlays/' + encoded_target + '/undo'),
                'scanStart': ('POST', '/api/v1/scans'),
            }
            assert operation in routes and (request['method'], request['path']) == routes[operation]
            body = request['body']
            if operation == 'findingDecision':
                assert set(body) == {'decision'} and body['decision'] in ('approve', 'reject')
            elif operation == 'topicAssignmentSet':
                assert set(body) == {'pinned', 'decision'} and type(body['pinned']) is bool
                assert body['decision'] in ('accepted', 'rejected') and not (body['pinned'] and body['decision'] == 'rejected')
            elif operation == 'overlayUndo':
                assert body == {}
            else:
                assert body['finding_id'] == target and type(body['expected_finding_revision']) is int and body['expected_finding_revision'] > 0
                assert body['scope'] == 'selected_projects' and body['document_id'] and body['version_id']
                assert body['depth'] and body['source_mode'] and body['project_ids']
                assert ('region_id' not in body or not body['region_id'] or body.get('page_path'))
            if operation == 'scanStart':
                assert request['if_match'] is None
            else:
                prefix = 'finding-' if operation == 'findingDecision' else 'overlay-'
                assert re.fullmatch(re.escape('"' + prefix + target + '-r') + r'[1-9][0-9]*"', request['if_match'])
            assert case['before'] and case['after'] and case['response_fields'] is not None
            assert type(case['max_deliveries']) is int and case['max_deliveries'] in (1, 2)
            assert type(case['required_deliveries']) is int and 1 <= case['required_deliveries'] <= case['max_deliveries']
            assert type(case['drop_ack_once']) is bool
            assert case['expected_status'] in (200, 202, 409, 412, 428, 503)
            assert 'UNBOUND' not in json.dumps(case), 'actual fixture/hooks must be bound before release'
            if 'interleave' in case:
                side = case['interleave']
                assert set(side) == {'kind', 'request', 'candidate_job_id', 'effect_id', 'linked_findings',
                                     'before', 'after', 'domain_reads'}
                assert side['kind'] == 'one-actual-owner-approve-before-forward'
                assert operation in ('overlayUndo', 'topicAssignmentSet') and target == side['effect_id']
                assert case['expected_status'] == 412 and case['max_deliveries'] == case['required_deliveries'] == 1
                assert not case['drop_ack_once'] and not case.get('require_receipt_get')
                child = side['request']; assert set(child) == {'operation', 'target', 'method', 'path', 'body', 'if_match'}
                assert isinstance(child['target'], str) and child['target'] and not any(c in child['target'] for c in '/%')
                assert child['operation'] == 'findingDecision' and child['method'] == 'POST'
                assert child['path'] == '/api/v1/findings/' + quote(child['target'], safe='') + '/decisions'
                assert child['body'] == {'decision': 'approve'}
                assert re.fullmatch(re.escape('"finding-' + child['target'] + '-r') + r'[1-9][0-9]*"', child['if_match'])
                links = side['linked_findings']
                assert len(links) >= 2 and all(set(x) == {'job_id', 'finding_id'} for x in links)
                assert len({x['finding_id'] for x in links}) == len(links) and child['target'] not in {x['finding_id'] for x in links}
                assert side['candidate_job_id'] and all(x['job_id'] and x['finding_id'] for x in links)
                assert side['before'] and side['after'] and side['domain_reads']
                job_paths = {'/api/v1/jobs/' + quote(job, safe='') + '/findings?limit=30'
                    for job in {side['candidate_job_id'], *(x['job_id'] for x in links)}}
                assert job_paths <= {read['path'] for read in side['domain_reads']}
                assert all(read['json_pointers'] == [''] for read in side['domain_reads']), 'complete controlled domain projection required'
                for read in side['before'] + side['after'] + side['domain_reads']:
                    assert set(read) == ({'path', 'envelope', 'json_pointers'} if read in side['domain_reads'] else {'path', 'envelope', 'json_pointers', 'expected'})
                    u = urllib.parse.urlsplit(read['path'])
                    assert not u.scheme and not u.netloc and not u.fragment
                    assert re.fullmatch(r'/api/v1/jobs/[^/%]+/findings', u.path) or u.path == '/api/v1/topic-assignments'
                    assert read['envelope'] is True and read['json_pointers']

    def arm(self, case_id, snapshot):
        assert self.current is None and self.index < len(self.cases)
        case = self.cases[self.index]
        assert case['id'] == case_id
        for spec in case['before']:
            assert task05_equal(snapshot(spec), spec['expected']), 'Task05 before oracle mismatch'
        self.current = {'case': case, 'operation_id': None, 'job_id': None, 'deliveries': 0, 'responses': [], 'verified': False,
                        'side': None, 'primary_forwarded': False, 'receipt_gate': None}
        if case['id'] == 'B1-all-linked-undo-lostack':
            assert case['drop_ack_once'] and case.get('require_receipt_get')
            assert case['required_deliveries'] == case['max_deliveries'] == 1
            self.current['receipt_gate'] = {'blocked': 0, 'released': False, 'forwarded': 0}

    def permit(self, method, path, headers, raw):
        current = self.current
        assert current is not None
        case, request = current['case'], current['case']['request']
        assert method == request['method'] and path == request['path']
        assert task05_equal(task05_json(raw), request['body'])
        keys = headers.get_all('Idempotency-Key', [])
        tags = headers.get_all('If-Match', [])
        assert len(keys) == 1 and re.fullmatch(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', keys[0])
        assert tags == ([] if request['if_match'] is None else [request['if_match']])
        assert current['deliveries'] < case['max_deliveries']
        if current['operation_id'] is None:
            with self.side_lock:
                assert keys[0] not in self.operations
                current['operation_id'] = keys[0]
                self.operations.add(keys[0])
        assert keys[0] == current['operation_id'], 'operation key rebound'
        current['deliveries'] += 1
        if 'interleave' in case:
            current['original'] = (method, path, bytes(raw), tuple(tags), tuple(keys))
        return current

    def before_forward(self, current, snapshot, findings, approve, operation, active):
        if 'interleave' not in current['case']:
            return
        side = current['case']['interleave']
        with self.side_lock:
            assert current is self.current and current['deliveries'] == 1 and current['side'] is None
            assert not self.side_records, 'one side approval maximum for this driver'
            proof = {'case_id': current['case']['id'], 'phase': 'running', 'deliveries': 0, 'verified': False}
            current['side'] = proof; self.side_records.append(proof)
        try:
            assert active(), 'abandoned primary request'
            for spec in side['before']:
                assert task05_equal(snapshot(spec), spec['expected']), 'side before oracle mismatch'
            def selected(job, identity):
                values = [f for f in findings(job) if f['finding_id'] == identity]
                assert len(values) == 1
                return values[0]
            candidate = selected(side['candidate_job_id'], side['request']['target'])
            assert candidate['status'] == 'proposed' and candidate['etag'] == side['request']['if_match']
            assert candidate['applied_ref'] is None
            old_tag = current['case']['request']['if_match']
            for link in side['linked_findings']:
                old = selected(link['job_id'], link['finding_id'])
                assert old['status'] == 'applied' and old['applied_ref']['overlay_id'] == side['effect_id']
                effect = old['effect']
                assert effect['availability'] == 'available' and effect['overlay_id'] == side['effect_id']
                assert effect['etag'] == old_tag and effect['decision'] == 'accepted' and effect['pinned'] is False
            child_id = str(uuid.uuid4())
            with self.side_lock:
                assert child_id not in self.operations
                self.operations.add(child_id); proof['operation_id'] = child_id
            assert active(), 'abandoned before side delivery'
            proof['deliveries'] = 1
            status, raw = approve(side['request'], child_id)
            proof['upstream'] = {'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest()}
            assert status == 200, 'actual side approval not200'
            value = task05_json(raw)['data']
            assert value['operation_id'] == child_id and value['state'] == 'completed'
            assert value['finding']['finding_id'] == side['request']['target'] and value['finding']['status'] == 'applied'
            receipt = operation(child_id)
            assert receipt['operation_id'] == child_id and receipt['state'] == 'completed' and receipt['original_status'] == 200
            assert receipt['result_metadata'] == value, 'side receipt is not exact original result'
            proof['receipt_get'] = {'operation_id': child_id, 'original_status': receipt['original_status'],
                'data_sha256': hashlib.sha256(json.dumps(receipt, sort_keys=True, separators=(',', ':')).encode()).hexdigest()}
            new_tag = value['effect']['etag']
            assert value['effect']['overlay_id'] == side['effect_id'] and new_tag != old_tag
            for job, identity in [(x['job_id'], x['finding_id']) for x in side['linked_findings']] + [(side['candidate_job_id'], side['request']['target'])]:
                row = selected(job, identity); effect = row['effect']
                assert row['status'] == 'applied' and row['applied_ref']['overlay_id'] == side['effect_id']
                assert effect['overlay_id'] == side['effect_id'] and effect['availability'] == 'available'
                assert effect['etag'] == new_tag and effect['decision'] == 'accepted' and effect['pinned'] is False
            for spec in side['after']:
                assert task05_equal(snapshot(spec), spec['expected']), 'side after oracle mismatch'
            proof['post_side_projection'] = [snapshot(spec) for spec in side['domain_reads']]
            for spec, projected in zip(side['domain_reads'], proof['post_side_projection']):
                if '/findings?' in spec['path']:
                    assert projected['fields']['']['value']['next_cursor'] is None, 'controlled domain needs complete bound page'
            proof['old_effect_etag'], proof['current_effect_etag'] = old_tag, new_tag
            assert active(), 'abandoned after side commit; never forward late primary'
            proof['phase'] = 'ready'
        except BaseException as error:
            proof['phase'], proof['failure_type'] = 'failed', type(error).__name__
            proof['side_outcome_unknown'] = proof['deliveries'] == 1 and 'upstream' not in proof
            raise

    def mark_forwarded(self, current, method, path, headers, raw, active):
        if 'interleave' not in current['case']:
            return
        with self.side_lock:
            assert active() and current is self.current and not current['primary_forwarded']
            assert current['side']['phase'] == 'ready'
            assert (method, path, bytes(raw), tuple(headers.get_all('If-Match', [])), tuple(headers.get_all('Idempotency-Key', []))) == current['original']
            current['side']['primary_request'] = {'method': method, 'path': path, 'operation_id': current['operation_id'],
                'if_match': headers.get_all('If-Match'), 'raw_body_sha256': hashlib.sha256(raw).hexdigest()}
            current['primary_forwarded'] = True

    def observe(self, current, status, raw):
        assert current is self.current
        case = current['case']
        if 'interleave' in case:
            assert current['primary_forwarded'] and current['side']['phase'] == 'ready'
        assert status == case['expected_status'], 'actual upstream Task05 status mismatch'
        value = task05_json(raw)
        if status in (200, 202):
            result = value['data']
            assert result['operation_id'] == current['operation_id']
            if case['request']['operation'] == 'scanStart':
                assert isinstance(result['job_id'], str) and re.fullmatch(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}', result['job_id'])
                current['job_id'] = result['job_id']
            else:
                assert result['state'] in ('completed', 'repair_pending')
                assert (status == 202) == (result['state'] == 'repair_pending')
        for pointer, expected in case['response_fields'].items():
            assert task05_equal(task05_pointer(value, pointer), self.expand(expected)), 'actual Task05 response projection mismatch'
        current['responses'].append({'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest()})
        return case['drop_ack_once'] and len(current['responses']) == 1

    def expand(self, value):
        if isinstance(value, dict):
            return {key: self.expand(item) for key, item in value.items()}
        if isinstance(value, list):
            return [self.expand(item) for item in value]
        if isinstance(value, str):
            for name in ('operation_id', 'job_id'):
                marker = '$' + name
                if marker in value:
                    assert self.current[name] is not None
                    value = value.replace(marker, self.current[name])
        return value

    def state(self):
        if self.current is None:
            return {'active': False}
        current = self.current
        return {'active': True, 'case_id': current['case']['id'], 'responses': len(current['responses']),
                'deliveries': current['deliveries'], 'operation_id': current['operation_id'], 'job_id': current['job_id'],
                'receipt_gate': current['receipt_gate']}

    def verify(self, case_id, snapshot):
        current = self.current
        assert current and current['case']['id'] == case_id and current['responses']
        case = current['case']
        assert current['deliveries'] == case['required_deliveries'] <= case['max_deliveries']
        if 'interleave' in case:
            side = current['side']
            assert side['phase'] == 'ready' and current['primary_forwarded'] and len(current['responses']) == 1
            assert task05_equal([snapshot(spec) for spec in case['interleave']['domain_reads']], side['post_side_projection']), 'stale412 changed post-side domain state'
        for spec in case['after']:
            assert task05_equal(snapshot(self.expand(spec)), self.expand(spec['expected'])), 'Task05 after oracle mismatch'
        if 'interleave' in case:
            side['verified'], side['phase'] = True, 'verified'
        self.records.append({'case_id': case_id, 'operation_id': current['operation_id'], 'job_id': current['job_id'],
                             'deliveries': current['deliveries'], 'upstream': current['responses'], 'verified': True})
        self.index += 1
        self.current = None

    def finish(self):
        assert self.current is None and self.index == len(self.cases), 'finite Task05 cases incomplete'
        assert len(self.side_records) == sum('interleave' in case for case in self.cases)
        assert all(row['verified'] and row['deliveries'] == 1 for row in self.side_records), 'side owner proof incomplete'



class Task06ActionFence(Task05ActionFence):
    """Task06 extension of the existing finite fence; exact CO-bound cases only."""

    def __init__(self, spec, grant, persist):
        assert spec['schema'] == 'haeryong.task06-finite-actions/v1'
        assert spec['preparation_only'] is False
        wire = json.dumps(spec, sort_keys=True, separators=(',', ':')).encode()
        assert hashlib.sha256(wire).hexdigest() == grant['task06_actions_sha256']
        self.cases = json.loads(wire)['cases']
        assert [c['id'] for c in self.cases] == grant['task06_action_case_ids']
        assert self.cases and len({c['id'] for c in self.cases}) == len(self.cases)
        assert spec['evidence_class'] in ('production_live', 'production_saved', 'controlled', 'replay')
        assert spec['evidence_class'] == grant['task06_evidence_class']
        self.index, self.current, self.operations, self.records = 0, None, set(), []
        self.side_lock, self.side_records = threading.Lock(), []
        self.values, self.keys, self.persist = {}, {}, persist
        self.evidence_class = spec['evidence_class']
        admissions = [r for c in self.cases for r in c['requests']
                      if r['operation'] in ('generationStart', 'draftRetry', 'scanStart')]
        if self.evidence_class == 'production_saved':
            assert not admissions, 'saved reads/mutations cannot admit provider work'
        if self.evidence_class == 'production_live':
            assert len(admissions) == 1 and admissions[0]['operation'] == 'generationStart'
            assert admissions[0]['required_deliveries'] == admissions[0]['max_deliveries'] == 1
            assert grant['max_new_execute'] == 1, 'private one-call grant required'
        else:
            assert grant['max_new_execute'] == 0, 'offline/saved cohort opens no native provider'
        for case in self.cases:
            assert case['before'] and case['after'] and case['ui_steps']
            assert 'interleave' not in case, 'Task05 side-owner authority is not inherited'
            assert case['required_receipt_keys'] is not None
            assert isinstance(case['read_captures'],list)
            for read in case['read_captures']:
                assert read['when_fields'] and read['expected_fields'] and read['captures']
            for req in case['requests']:
                assert req['operation'] in ('generationStart', 'draftRetry', 'draftPatch', 'draftPublish',
                    'scanStart', 'uploadCreate', 'uploadEntry', 'uploadComplete', 'draftRenderSessionCreate')
                assert type(req['required_deliveries']) is int and type(req['max_deliveries']) is int
                assert 1 <= req['required_deliveries'] <= req['max_deliveries'] <= 2
                assert type(req['drop_ack_once']) is bool
                assert isinstance(req['response_fields'], dict) and isinstance(req['captures'], dict)
                assert set(req['captures']) <= {'job_id', 'draft_id', 'upload_id', 'checkpoint',
                    'draft_etag', 'draft_revision', 'candidate_channel_id', 'session_id', 'published_version_id', 'document_id'}
                assert req['expected_status'] in (200, 201, 202, 400, 401, 403, 404, 409, 412, 428, 503)
                assert req['key_binding'] is None or re.fullmatch(r'[a-z][a-z0-9_]*', req['key_binding'])
            assert not any('UNBOUND' in str(v) for v in case.values())
        self.generation_operation_binding = None
        bound = [(case, index, req) for case in self.cases for index, req in enumerate(case['requests'])
                 if 'bind_generation_operation_id' in req]
        assert len(bound) <= 1, 'one closed generation UUID binding per segment'
        for case, index, req in bound:
            assert req['bind_generation_operation_id'] is True and req['operation'] == 'uploadCreate'
            assert req['required_deliveries'] == req['max_deliveries'] == 1 and not req['drop_ack_once']
            assert req['body']['purpose'] == 'body' and req['body']['input_mode'] == 'object'
            target = req['body']['target']
            assert set(target) == {'operation_id', 'action', 'project_id', 'document_id'}
            assert target['action'] == 'generation' and target['operation_id'] == '${generation_operation_id}'
            later = [r for r in case['requests'][index + 1:] if r['operation'] in ('generationStart', 'draftRetry')]
            assert later and later[0]['expected_status'] == 202
            assert later[0]['body']['project_id'] == target['project_id'] and later[0]['body']['document_id'] == target['document_id']

    def expand(self, value):
        if isinstance(value, dict):
            return {k: self.expand(v) for k, v in value.items()}
        if isinstance(value, list):
            return [self.expand(v) for v in value]
        if isinstance(value, str):
            exact = re.fullmatch(r'\$\{([a-z][a-z0-9_]*)\}', value)
            if exact:
                assert exact[1] in self.values, 'unresolved response binding'
                return self.values[exact[1]]
            for name in re.findall(r'\$\{([a-z][a-z0-9_]*)\}', value):
                assert isinstance(self.values.get(name), (str, int)), 'unresolved scalar binding'
                value = value.replace('${' + name + '}', str(self.values[name]))
        return value

    def arm(self, case_id, snapshot):
        assert self.current is None and self.index < len(self.cases)
        case = self.cases[self.index]
        assert case['id'] == case_id
        actual = [snapshot(self.expand(s)) for s in case['before']]
        record = {'case_id': case_id, 'before': actual, 'requests': [], 'verified': False}
        self.records.append(record)
        self.persist()  # Evidence survives a failing first assertion.
        for s, observed in zip(case['before'], actual):
            assert task05_equal(observed, self.expand(s['expected'])), 'Task06 before oracle mismatch'
        self.current = {'case': case, 'operation_id': None, 'job_id': None, 'deliveries': 0,
            'responses': [], 'receipt_gate': None, 'step': 0, 'step_deliveries': 0,
            'raw_sha': None, 'record': record, 'receipt_keys': set(), 'read_captures': set()}

    def permit(self, method, path, headers, raw):
        current = self.current
        assert current is not None and current['step'] < len(current['case']['requests'])
        original = current['case']['requests'][current['step']]
        pending_generation_id, bound_body = None, None
        if original.get('bind_generation_operation_id'):
            assert self.generation_operation_binding is None, 'generation UUID already bound'
            supplied = task05_json(raw or b'{}')
            candidate = supplied['target']['operation_id']
            assert isinstance(candidate, str) and re.fullmatch(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}', candidate)
            assert candidate not in self.operations and candidate not in self.keys.values()
            bound_body = {**original['body'], 'target': {**original['body']['target'], 'operation_id': candidate}}
            assert task05_equal(supplied, self.expand(bound_body)), 'closed upload target/body mismatch'
            pending_generation_id = candidate
        req = {k: v if k in ('response_fields','captures') else self.expand(bound_body if k == 'body' and bound_body is not None else v)
               for k,v in original.items()}
        routes = {
            'generationStart': ('POST', r'/api/v1/generations'),
            'draftRetry': ('POST', r'/api/v1/drafts/[^/%]+/retry'),
            'draftPatch': ('PATCH', r'/api/v1/drafts/[^/%]+'),
            'draftPublish': ('POST', r'/api/v1/drafts/[^/%]+/publish'),
            'scanStart': ('POST', r'/api/v1/scans'),
            'uploadCreate': ('POST', r'/api/v1/uploads'),
            'uploadEntry': ('PUT', r'/api/v1/uploads/[^/%]+/entries'),
            'uploadComplete': ('POST', r'/api/v1/uploads/[^/%]+/complete'),
            'draftRenderSessionCreate': ('POST', r'/api/v1/drafts/[^/%]+/render-sessions'),
        }
        verb, pattern = routes[req['operation']]
        assert method == verb and re.fullmatch(pattern, urllib.parse.urlsplit(path).path)
        assert method == req['method'] and path == req['path'], 'exact scoped route required'
        if req['operation'] == 'uploadEntry':
            assert len(raw or b'') == req['body_bytes']
            assert hashlib.sha256(raw or b'').hexdigest() == req['body_sha256']
        else:
            assert task05_equal(task05_json(raw or b'{}'), req['body']), 'exact body required'
        if req['operation'] in ('draftRetry','draftPatch','draftPublish','draftRenderSessionCreate'):
            assert req['if_match'] is not None and req['key_binding'] is not None
        if req['operation'] in ('generationStart','draftRetry') and req['expected_status']==202:
            body=req['body']
            assert set(body) <= {'project_id','document_id','base_version_id','intent','prompt','body_ref',
                'explanation_references','title','provider_id','model','effort','source_selection','finding_id','expected_finding_revision'}
            assert body['intent']=='draft' and body['finding_id'] and type(body['expected_finding_revision']) is int and body['expected_finding_revision']>0
            assert 'document_id' in body and 'base_version_id' in body
            assert body['document_id'] is not None and body['base_version_id'] is not None or body['document_id'] is None and body['base_version_id'] is None
        if req['operation']=='draftPublish':
            assert req['body']=={}
        if req['operation']=='draftRenderSessionCreate':
            assert set(req['body'])=={'page_path'} and isinstance(req['body']['page_path'],str)
        if req['operation']=='draftPatch':
            body=req['body']
            assert body=={'action':'reject'} or body.get('action')=='replace' and body.get('upload_id') and set(body)<={'action','upload_id','metadata_ref'}
        tags, keys = headers.get_all('If-Match', []), headers.get_all('Idempotency-Key', [])
        assert tags == ([] if req['if_match'] is None else [req['if_match']])
        if req['if_match'] is not None:
            assert re.fullmatch(r'"draft-[0-9a-f]{64}"', req['if_match'])
        if req['key_binding'] is None:
            assert not keys
        else:
            assert len(keys) == 1 and re.fullmatch(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}', keys[0])
            if pending_generation_id is not None:
                assert keys[0] != pending_generation_id, 'body upload key and generation key must differ'
            owner = self.generation_operation_binding
            if owner is not None and (current['case']['id'], current['step']) == owner[:2]:
                assert keys[0] == owner[2], 'generation key differs from exact uploaded body owner'
            binding = req['key_binding']
            if binding not in self.keys:
                assert keys[0] not in self.operations
                self.keys[binding] = keys[0]; self.operations.add(keys[0])
                self.values[binding + '_operation_id'] = keys[0]
            assert self.keys[binding] == keys[0], 'original operation key rebound'
            if current['operation_id'] is None:
                current['operation_id'] = keys[0]
        for name, expected in req['headers'].items():
            assert name.lower() not in ('authorization', 'cookie', 'origin', 'host')
            assert headers.get_all(name, []) == expected
        if req['operation']=='uploadEntry':
            supplied={k.lower():headers.get_all(k) for k in headers if k.lower().startswith('haeryong-upload-')}
            expected={k.lower():v for k,v in req['headers'].items() if k.lower().startswith('haeryong-upload-')}
            assert supplied==expected and 'Content-Type' in req['headers']
        raw_sha = hashlib.sha256(raw or b'').hexdigest()
        assert current['raw_sha'] in (None, raw_sha), 'repeat changed raw request bytes'
        assert current['step_deliveries'] < req['max_deliveries']
        current['raw_sha'] = raw_sha
        current['step_deliveries'] += 1; current['deliveries'] += 1
        current['active_request'] = req
        current['record']['requests'].append({'step': current['step'], 'method': method, 'path': path,
            'operation_id': keys[0] if keys else None, 'if_match': tags, 'body_sha256': raw_sha})
        if pending_generation_id is not None:
            final_index = next(i for i in range(current['step'] + 1, len(current['case']['requests']))
                               if current['case']['requests'][i]['operation'] in ('generationStart', 'draftRetry'))
            self.generation_operation_binding = (current['case']['id'], final_index, pending_generation_id)
            current['record']['requests'][-1]['generation_operation_id'] = pending_generation_id
        self.persist()
        return current

    def observe(self, current, status, raw):
        assert current is self.current
        req = current['active_request']
        try:
            wire = task05_json(raw)
        except (ValueError, UnicodeDecodeError):
            wire = None
        # Only predeclared public DTO projections; never raw render handoff/cookies.
        projected = {}
        observed = {'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest(), 'fields': projected}
        current['responses'].append(observed)
        current['record']['requests'][-1]['upstream'] = observed
        self.persist()
        for pointer in req['response_fields']:
            assert pointer and not any(word in pointer.lower() for word in ('token', 'handoff', 'cookie', 'secret', 'url'))
            try:
                projected[pointer] = task05_pointer(wire, pointer)
            except (KeyError, IndexError, TypeError):
                projected[pointer] = {'missing': True}
        self.persist()
        assert status == req['expected_status'], 'Task06 actual upstream status mismatch'
        for name, pointer in req['captures'].items():
            value = task05_pointer(wire, pointer)
            if name in ('draft_revision',):
                assert type(value) is int and value > 0
            elif name == 'checkpoint':
                assert isinstance(value, dict)
            else:
                assert isinstance(value, str) and value
            self.values[name] = value
        current['job_id'] = self.values.get('job_id')
        for pointer, expected in req['response_fields'].items():
            assert task05_equal(projected[pointer], self.expand(expected)), 'Task06 response mismatch'
        drop = req['drop_ack_once'] and current['step_deliveries'] == 1
        if current['step_deliveries'] == req['required_deliveries']:
            current['step'] += 1; current['step_deliveries'] = 0; current['raw_sha'] = None
        return drop

    def state(self):
        if self.current is None:
            return {'active': False, 'bindings': dict(self.values)}
        c = self.current
        return {'active': True, 'case_id': c['case']['id'], 'operation_id': c['operation_id'],
            'job_id': c['job_id'], 'responses': len(c['responses']), 'deliveries': c['deliveries'],
            'requests_complete': c['step'] == len(c['case']['requests']), 'receipt_gate': None,
            'bindings': dict(self.values)}


    def observe_read(self, path, status, raw):
        c = self.current
        if c is None or status != 200:
            return
        for index, spec in enumerate(c['case']['read_captures']):
            if index in c['read_captures']:
                continue  # Selected validator never silently rebases on a late callback.
            names = set(re.findall(r'\$\{([a-z][a-z0-9_]*)\}', spec['path']))
            missing = names - self.values.keys()
            if missing:
                future = {name for req in c['case']['requests'] for name in req['captures']}
                assert missing <= future, 'read capture references unknown response binding'
                continue  # Wait for the exact declared response, never infer an ID from this read.
            if path != self.expand(spec['path']):
                continue
            assert re.fullmatch(r'/api/v1/drafts/[^/%]+', urllib.parse.urlsplit(path).path)
            value = task05_json(raw)
            if not all(task05_equal(task05_pointer(value,p),self.expand(v)) for p,v in spec['when_fields'].items()):
                continue
            c['record'].setdefault('selected_reads',[]).append({'path':path,'status':status,
                'body_sha256':hashlib.sha256(raw).hexdigest(),'public_draft':value['data']})
            self.persist()
            for pointer, expected in spec['expected_fields'].items():
                assert task05_equal(task05_pointer(value,pointer),self.expand(expected)), 'selected draft read mismatch'
            assert set(spec['captures']) <= {'draft_etag','draft_revision','published_version_id','document_id'}
            for name,pointer in spec['captures'].items():
                self.values[name]=task05_pointer(value,pointer)
            c['read_captures'].add(index)

    def receipt(self, operation_id):
        if self.current and operation_id in self.keys.values():
            self.current['receipt_keys'].add(operation_id)

    def verify(self, case_id, snapshot):
        c = self.current
        assert c and c['case']['id'] == case_id
        actual = [snapshot(self.expand(s)) for s in c['case']['after']]
        c['record']['after'] = actual
        self.persist()
        assert c['step'] == len(c['case']['requests']), 'finite requests incomplete'
        assert len(c['read_captures'])==len(c['case']['read_captures']), 'selected current draft read not observed'
        for binding in c['case']['required_receipt_keys']:
            assert self.keys[binding] in c['receipt_keys'], 'actual durable receipt GET required'
        for s, observed in zip(c['case']['after'], actual):
            assert task05_equal(observed, self.expand(s['expected'])), 'Task06 after oracle mismatch'
        c['record']['verified'] = True; self.persist()
        self.index += 1; self.current = None



TASK06_BROWSER_INPUT = r"""async page => {
  const plan = __PLAN__, script = __SCRIPT__;
  await page.setViewportSize(plan.viewport);
  const client = await page.context().newCDPSession(page);
  await client.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});
  await page.evaluate(s => {
    window.__task06Result = null;
    window.__task06Run = eval(s).then(rows => {window.__task06Result = rows;});
  }, script);
  const receipts = [];
  const end = Date.now() + 280000;
  for (;;) {
    if (await page.evaluate(() => window.__task06Result !== null)) break;
    if (Date.now() >= end) throw Error("bounded Task06 input deadline; no retry");
    const queued = await page.evaluate(() => {
      const q=window.__task06InputQueue?.[0]; return q ? {id:q.id,step:q.step} : null;
    });
    if (!queued) {await page.waitForTimeout(50);continue;}
    const s=queued.step, receipt={kind:s.kind,mode:s.mode,selector:s.selector??null};
    try {
      if(s.kind==="viewport") {
        await page.setViewportSize(s.viewport);receipt.viewport=s.viewport;
      } else {
        const scope=s.frame_scope?page.frameLocator(s.frame_scope+" iframe.reader-frame"):page;
        const node=s.selector?scope.locator(s.selector):null;
        if(node && await node.count()!==1)throw Error("exact unique actual control required");
        if(s.kind==="activate") {
          if(s.mode==="keyboard"){
            if(s.tab_from){await page.locator(s.tab_from).focus();await page.keyboard.press("Tab");}
            else await node.focus();
            if(!await node.evaluate(el=>el===document.activeElement&&el.matches(":focus-visible")))throw Error("keyboard focus missing");
            await page.keyboard.press(s.key??"Enter");
          }else{
            if(s.mode!=="touch")throw Error("closed input mode required");
            await node.scrollIntoViewIfNeeded();
            const b=await node.boundingBox();
            if(!b||b.width<44||b.height<44)throw Error("compact44px actual tap target required");
            await client.send("Input.dispatchTouchEvent",{type:"touchStart",touchPoints:[{x:b.x+b.width/2,y:b.y+b.height/2}]});
            await client.send("Input.dispatchTouchEvent",{type:"touchEnd",touchPoints:[]});receipt.bounds=b;
          }
        }else if(s.kind==="fill"){await node.fill(s.value);}
        else if(s.kind==="select"){await node.selectOption(s.value);}
        else if(s.kind==="check"){await node.setChecked(s.value);}
        else if(s.kind==="press"){
          if(!["Tab","Shift+Tab","Escape","Enter"," "].includes(s.key))throw Error("closed keyboard key required");
          await page.keyboard.press(s.key);
          if(!s.expected_focus||!await page.locator(s.expected_focus).evaluate(el=>el===document.activeElement))throw Error("actual expected focus/return missing");
        }else if(s.kind==="file"){
          const files=plan.files[s.fixture_ref];
          if(!files||!files.length)throw Error("frozen fixture file selection required");
          await node.setInputFiles(files);receipt.selection="actual input file delivery; no system chooser UX claim";
        }else if(s.kind==="asset_text"){
          if(!s.frame_scope||await node.textContent()!==s.expected)throw Error("actual isolated asset/page observable mismatch");
        }else throw Error("unknown finite input");
      }
      receipts.push(receipt);
      await page.evaluate(({id,receipt})=>{
        const q=window.__task06InputQueue.shift();if(q?.id!==id)throw Error("input binding changed");
        q.resolve(receipt);
      },{id:queued.id,receipt});
    }catch(error){
      await page.evaluate(({id})=>{const q=window.__task06InputQueue.shift();if(q?.id===id)q.reject(Error("actual input failed"));},{id:queued.id});
      throw error;
    }
  }
  return {rows:await page.evaluate(()=>window.__task06Result),inputs:receipts};
}"""


def task06_browser_command(script, spec):
    return TASK06_BROWSER_INPUT.replace('__PLAN__', json.dumps(spec)).replace('__SCRIPT__', json.dumps(script))


def task06_render_tuple(row):
    if row.get('resource_kind') == 'draft':
        return ('draft', row['draft_id'], row['revision'], row['candidate_channel_id'], row['session_id'])
    return ('version', row['version_id'], row['session_id'])


def task06_reader_required(cfg, grant):
    required = cfg['probe'].get('reader_required', True)
    declared = grant.get('task06_reader_required', True)
    assert type(required) is bool and type(declared) is bool
    assert required is declared, 'renderer selection must match exact CO grant; partial requires explicit false'
    return required


def task06_assert_closes(proof, native_receipts=None, network=None, reader_required=True):
    assert type(reader_required) is bool, 'explicit renderer selection must be boolean'
    if not reader_required:
        assert proof['events'] == [], 'partial selection requires exact empty renderer events, including refusals'
        assert proof.get('render_admissions', []) == [], 'partial selection forbids renderer admission observations'
        assert proof.get('mapped_assets', []) == [], 'partial selection forbids mapped renderer assets'
        if native_receipts is not None:
            windows = [r['rows'] for r in native_receipts if r['event'] == 'windowClose']
            assert len(windows) == 1 and windows[0] == [], 'partial native selection still requires actual empty windowClose'
            assert not any(r['event'] in ('renderSessionOpen', 'renderSessionClose', 'renderSessionRenew',
                'draftRenderSessionCreate', 'draftRenderSessionClose', 'draftRenderSessionRenew') for r in native_receipts), 'partial native selection forbids renderer receipts'
        if network is not None:
            assert not any(re.fullmatch(r'/api/v1/(?:versions|drafts)/[^/]+/render-sessions(?:/.*)?', r.get('path', '')) for r in network), 'partial selection forbids actual renderer HTTP'
        return {'opened': [], 'closed': [], 'windowClose_event_observed': native_receipts is not None,
                'renderer_required': False, 'full_renderer_proof': False}
    opens = {task06_render_tuple(e) for e in proof['events'] if e['operation'] == 'open' and e['status'] == 201}
    closes = {task06_render_tuple(e) for e in proof['events'] if e['operation'] == 'close' and e['status'] == 204}
    for event in [e for e in proof['events'] if e['operation']=='close' and e['status']==204]:
        if event.get('resource_kind')=='draft':
            assert event['method']=='DELETE' and event['path']=='/api/v1/drafts/'+event['draft_id']+'/render-sessions/'+event['session_id']
        else:
            assert event['method']=='POST' and event['path']=='/api/v1/versions/'+event['version_id']+'/render-sessions/'+event['session_id']+'/close'
    assert opens and opens == closes, 'every actual version/candidate open needs an exact real close204'
    assert all(e['status'] == 201 for e in proof['events'] if e['operation'] == 'open')
    if native_receipts is not None:
        windows = [r['rows'] for r in native_receipts if r['event'] == 'windowClose']
        assert len(windows) == 1 and isinstance(windows[0], list), 'actual native windowClose still required'
        explicit = set()
        for row in native_receipts:
            if row['event'] == 'renderSessionClose':
                # Retain legacy dedicated success receipts (no status field),
                # but never upgrade an explicit refusal/unknown status.
                if 'status' in row:
                    assert type(row['status']) is int and row['status'] == 204, 'explicit native version close is not204'
                explicit.add(('version', row['version_id'], row['session_id']))
            if row['event'] == 'draftRenderSessionClose' and row.get('status') == 204:
                explicit.add(task06_render_tuple({**row, 'resource_kind': 'draft'}))
        for row in windows[0]:
            assert row['status'] == 204, 'late404/expiry is not a successful close'
            explicit.add(task06_render_tuple(row))
        for event in [e for e in proof['events'] if e['operation'] == 'open' and e['status'] == 201]:
            key = task06_render_tuple(event)
            if key[0] == 'draft':
                native_open = [r for r in native_receipts if r['event'] == 'draftRenderSessionCreate'
                    and task06_render_tuple({**r, 'resource_kind': 'draft'}) == key]
                method, path = 'DELETE', '/api/v1/drafts/' + event['draft_id'] + '/render-sessions/' + event['session_id']
                assert len(native_open) == 1, 'native draft open identity receipt missing'
            else:
                native_open = [r for r in native_receipts if r['event'] == 'renderSessionOpen'
                    and r['version_id'] == key[1] and r['session_id'] == key[2]]
                method, path = 'POST', '/api/v1/versions/' + key[1] + '/render-sessions/' + key[2] + '/close'
                assert len(native_open) == 1
            assert key in explicit
            assert any(r.get('method') == method and r.get('path') == path and r.get('status') == 204
                       for r in network), 'native receipt requires matching real scoped HTTP close'
    return {'opened': [list(k) for k in sorted(opens)], 'closed': [list(k) for k in sorted(closes)],
            'windowClose_event_observed': native_receipts is not None}


def task06_mapped_lineage(proof, draft_lineages, value, persist):
    public=value['data']
    records=public['items'] if 'items' in public else [public]
    for row in records:
        link=row.get('generation_link')
        if link is None:
            continue  # Historical unbound drafts retain their absent lineage.
        frozen={k:row[k] for k in ('project_id','document_id','base_version_id','job_id')}
        frozen['generation_link']=link
        proof.setdefault('task06_lineage_reads',[]).append({'draft_id':row['draft_id'],'revision':row['revision'],'identity':frozen})
        persist()
        assert set(link)=={'finding_id','finding_revision','scan_job_id','admission_kind','root_draft_id','predecessor_draft_id'}
        assert type(link['finding_revision']) is int and link['finding_revision']>0
        assert link['finding_id'] and link['scan_job_id'] and link['root_draft_id']
        assert link['admission_kind'] in ('scan_policy','owner_selected','owner_retry')
        if link['admission_kind']=='owner_retry':
            assert link['predecessor_draft_id'] and link['predecessor_draft_id']!=row['draft_id'] and link['root_draft_id']!=row['draft_id']
        else:
            assert link['root_draft_id']==row['draft_id'] and link['predecessor_draft_id'] is None
        old=draft_lineages.setdefault(row['draft_id'],frozen)
        assert old==frozen,'draft destination/job/lineage history changed'
        predecessor=draft_lineages.get(link['predecessor_draft_id'])
        if predecessor:
            assert predecessor['job_id']!=row['job_id']
            assert all(predecessor[k]==row[k] for k in ('project_id','document_id','base_version_id'))
            assert all(predecessor['generation_link'][k]==link[k] for k in ('finding_id','scan_job_id','root_draft_id'))


def task06_https_origin(value):
    u = urllib.parse.urlsplit(value)
    assert u.scheme == 'https' and u.hostname and not u.username and not u.password
    assert not u.path and not u.query and not u.fragment
    host = u.hostname.lower()
    assert host.isascii() and '*' not in host
    if ':' in host:
        host = '[' + host + ']'
    canonical = 'https://' + host + (':' + str(u.port) if u.port and u.port != 443 else '')
    assert value == canonical, 'exact canonical HTTPS origin required'
    return value


def task06_mapped_binding(cfg, grant):
    binding = cfg['task06_mapped_https']
    assert set(binding) == {'schema', 'management_origin', 'renderer_origins', 'browser_session',
                            'daemon_sockets_dir', 'daemon_session_dir', 'existing_session', 'owned_tab'}
    assert binding['schema'] == 'haeryong.task06-mapped-browser/v1' and binding['owned_tab'] is True
    wire = json.dumps(binding, sort_keys=True, separators=(',', ':')).encode()
    assert hashlib.sha256(wire).hexdigest() == grant['task06_mapped_https_sha256']
    assert cfg['endpoint'] == task06_https_origin(binding['management_origin'])
    origins = binding['renderer_origins']
    assert isinstance(origins, list) and origins and len(origins) == len(set(origins))
    assert all(task06_https_origin(o) != cfg['endpoint'] for o in origins)
    assert re.fullmatch(r'[A-Za-z0-9_-]+', binding['browser_session'])
    assert set(binding['existing_session']) == {'session_id', 'principal_id', 'library_id'}
    assert all(isinstance(v, str) and re.fullmatch(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}', v)
               for v in binding['existing_session'].values())
    assert grant['client'] == 'browser' and grant['task06_owner_authenticated'] is True
    assert cfg['task06_actions']['evidence_class'] in ('production_live', 'production_saved')
    assert cfg.get('task05_actions') is None and cfg['settings_mutations'] is False
    assert not cfg['probe'].get('cursor_fault'), 'controlled faults stay on the existing local path'
    assert all(not r['drop_ack_once'] for c in cfg['task06_actions']['cases'] for r in c['requests'])
    return binding


def task06_mapped_session(actual, binding):
    assert all(actual[k] == v for k, v in binding['existing_session'].items()), 'existing session identity changed'
    assert actual['scope']['kind'] == 'owner' and actual['state'] == 'active'
    assert actual['origin'] == binding['management_origin'], 'normal remote-origin session required'


def task06_mapped_snapshot(get, spec, invariant=False):
    path = spec['path']
    assert path.startswith('/api/v1/') and not urllib.parse.urlsplit(path).netloc
    try:
        if spec.get('complete_collection'):
            u = urllib.parse.urlsplit(path)
            assert re.fullmatch(r'/api/v1/(?:jobs/[^/%]+/(?:members|items|findings)|drafts(?:/[^/%]+/(?:history|files))?)', u.path)
            rows, cursor, seen = [], None, set()
            while True:
                query = dict(urllib.parse.parse_qsl(u.query))
                if cursor is not None:
                    query['cursor'] = cursor
                page = get(u.path + ('?' + urllib.parse.urlencode(query) if query else ''))
                rows.extend(page['items']); cursor = page['next_cursor']
                if cursor is None:
                    break
                assert cursor not in seen, 'genuine cursor cycle'
                seen.add(cursor)
            value = {'items': rows, 'next_cursor': None}
        else:
            value = get(path, spec['envelope'])
    except urllib.error.HTTPError as error:
        assert error.code == 404
        if invariant:
            assert spec['kind'] == 'authored_metadata'
            return {'status': 404, 'absent': True}
        return {'status': 404}
    fields = {}
    for pointer in spec['json_pointers']:
        try:
            fields[pointer] = {'present': True, 'value': task05_pointer(value, pointer)}
        except (KeyError, IndexError, TypeError):
            fields[pointer] = {'present': False}
    return {'status': 200, 'fields': fields}


class Task06MappedExchange:
    """The existing finite fence at an unchanged browser request/response seam."""
    def __init__(self, cfg, fence, proof, persist):
        self.cfg, self.fence, self.proof, self.persist = cfg, fence, proof, persist
        self.pending, self.drafts, self.deliveries, self.serial = {}, {}, {}, 0
        self.lineages = {}

    def permit(self, value):
        import base64
        from email.message import Message
        assert set(value) == {'method', 'url', 'headers', 'body_b64'}
        origin = self.cfg['task06_mapped_https']['management_origin']
        assert value['url'].startswith(origin + '/api/v1/')
        path = value['url'][len(origin):]
        u = urllib.parse.urlsplit(path)
        assert not u.fragment and not u.netloc
        method = value['method']
        headers = Message()
        for name, val in value['headers']:
            assert name.lower() in ('origin', 'content-type', 'if-match', 'idempotency-key') or name.lower().startswith('haeryong-upload-')
            headers[name] = val
        assert headers.get_all('Origin', []) in ([], [origin])
        if method not in ('GET', 'HEAD'):
            assert headers.get_all('Origin', []) == [origin], 'actual browser Origin required'
        raw = base64.b64decode(value['body_b64'], validate=True)
        render = re.fullmatch(r'/api/v1/versions/([^/%]+)/render-sessions(?:/([^/%]+)/(close|renew))?', u.path)
        draft = re.fullmatch(r'/api/v1/drafts/([^/%]+)/render-sessions(?:/([^/%]+)(/renew)?)?', u.path)
        control = draft is not None and draft[2] is not None and (method == 'DELETE' and draft[3] is None or method == 'POST' and draft[3] == '/renew')
        action = method in ('POST', 'PUT', 'PATCH') and bool(re.fullmatch(r'/api/v1/(?:generations|scans|drafts/[^/%]+(?:/(?:retry|publish|render-sessions))?|uploads(?:/[^/%]+/(?:entries|complete))?)', u.path))
        position = method == 'PUT' and re.fullmatch(r'/api/v1/versions/([^/%]+)/(reading-position|page-position)', u.path)
        assert method in ('GET', 'HEAD') or control or action or method == 'POST' and render or position, 'unknown mutation'
        if render and method == 'POST' or control:
            limits = self.cfg['task06_render_limits']
            if render:
                assert render[1] in limits['published_versions']
                assert render[1] not in {e.get('candidate_channel_id') for e in self.proof['events']}
            if render and render[2]:
                assert any(e['operation'] == 'open' and e['status'] == 201 and e.get('resource_kind') != 'draft' and e['version_id'] == render[1] and e['session_id'] == render[2] for e in self.proof['events']), 'unknown published session'
                assert not any(e['operation'] == 'close' and e['status'] == 204 and e.get('resource_kind') != 'draft' and e['version_id'] == render[1] and e['session_id'] == render[2] for e in self.proof['events']), 'retired published session'
            if control:
                assert (draft[1], draft[2]) in self.drafts
                assert not any(e['operation'] == 'close' and e['status'] == 204 and e.get('draft_id') == draft[1] and e['session_id'] == draft[2] for e in self.proof['events'])
            if control or render and render[2]:
                assert not u.query and not headers.get_all('If-Match', []) and not headers.get_all('Idempotency-Key', [])
            resource = ('draft', draft[1], draft[2]) if control else ('version', render[1], render[2])
            operation = 'renew' if control and draft[3] or render and render[3] == 'renew' else 'close' if control or render and render[3] == 'close' else 'open'
            cap = limits['published_versions'][render[1]]['max_open_deliveries'] if operation == 'open' else limits['max_renew_deliveries_per_session'] if operation == 'renew' else 1
            assert type(cap) is int and cap >= 0 and self.deliveries.get(resource + (operation,), 0) < cap
            self.deliveries[resource + (operation,)] = self.deliveries.get(resource + (operation,), 0) + 1
            assert raw in (b'', b'{}'), 'empty render control only'
        current = self.fence.permit(method, path, headers, raw) if action else None
        self.serial += 1
        self.pending[self.serial] = (method, path, raw, render, draft, current)
        self.proof['mapped_requests'].append({'id': self.serial, 'method': method, 'path': path, 'body_sha256': hashlib.sha256(raw).hexdigest(), 'continued': False})
        self.persist()
        return self.serial

    def continued(self, number):
        assert number in self.pending
        row = next(x for x in self.proof['mapped_requests'] if x['id'] == number)
        assert row['continued'] is False
        row['continued'] = True; self.persist()

    def observe(self, number, status, body_b64):
        import base64
        assert type(status) is int and 100 <= status <= 599
        assert next(x for x in self.proof['mapped_requests'] if x['id'] == number)['continued'], 'response before continuation'
        method, path, body, render, draft, current = self.pending.pop(number)
        if body_b64 is None:
            assert method == 'GET' and urllib.parse.urlsplit(path).path == '/api/v1/events' and status == 200
            self.proof['mapped_responses'].append({'id': number, 'status': status, 'body_sha256': None, 'stream_open': True})
            self.persist()
            return
        raw = base64.b64decode(body_b64, validate=True)
        self.proof['mapped_responses'].append({'id': number, 'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest()})
        self.persist()  # Persist real terminal HTTP facts before assertions.
        if method == 'GET':
            if status == 200 and re.fullmatch(r'/api/v1/drafts(?:/[^/%]+(?:/history)?)?(?:\?.*)?', path):
                task06_mapped_lineage(self.proof, self.lineages, task05_json(raw), self.persist)
            self.fence.observe_read(path, status, raw)
            receipt = re.fullmatch(r'/api/v1/operations/([^/%]+)', urllib.parse.urlsplit(path).path)
            if receipt:
                self.proof['task06_receipt_reads'].append({'operation_id': receipt[1], 'method': 'GET', 'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest()})
                self.persist()
                if status == 200:
                    assert task05_json(raw)['data']['operation_id'] == receipt[1]
                    self.fence.receipt(receipt[1])
            report = re.fullmatch(r'/api/v1/jobs/([^/%]+)/(maintenance-report|members|items)', urllib.parse.urlsplit(path).path)
            if report:
                record = {'path': path, 'status': status, 'body_sha256': hashlib.sha256(raw).hexdigest()}
                self.proof['task06_reads'].append(record); self.persist()
                if status == 200:
                    public = task05_json(raw)['data']; assert isinstance(public['etag'], str)
                    if report[2] == 'maintenance-report':
                        assert public['job_id'] == report[1] and public['current']['basis'] == 'current_authority'
                        assert public['snapshot_basis']['kind'] in ('progress', 'terminal', 'legacy_unmeasured')
                        for counts in (public['run_snapshot'], public['current']):
                            assert all(type(counts[k]) is int and counts[k] >= 0 for k in ('drafts', 'affected_reviewed_versions', 'provider_attempts'))
                    else:
                        ordinals = [x['ordinal'] for x in public['items']]
                        assert (public['next_cursor'] is None or isinstance(public['next_cursor'], str)) and all(type(x) is int for x in ordinals) and ordinals == sorted(set(ordinals))
                        record.update(ordinals=ordinals, next_cursor=public['next_cursor'])
                    self.persist()
        if draft and method not in ('GET', 'HEAD'):
            operation = 'renew' if draft[3] else 'open' if draft[2] is None else 'close'
            event = {'resource_kind': 'draft', 'draft_id': draft[1], 'session_id': draft[2], 'operation': operation, 'status': status, 'method': method, 'path': path}
            self.proof['events'].append(event); self.persist()
            if operation == 'open' and status == 201:
                opened = task05_json(raw)['data']
                assert opened['draft_id'] == draft[1] and type(opened['revision']) is int and opened['revision'] > 0
                assert opened['page_path'] == task05_json(body)['page_path'] and isinstance(opened['version_id'], str) and opened['version_id']
                event.update(revision=opened['revision'], candidate_channel_id=opened['version_id'], session_id=opened['session_id'], page_path=opened['page_path'])
                assert (draft[1], opened['session_id']) not in self.drafts
                self.drafts[(draft[1], opened['session_id'])] = dict(event)
            elif operation == 'open':
                assert current and status == current['active_request']['expected_status']; event['operation'] = 'refused_open'
            else:
                event.update({k: self.drafts[(draft[1], draft[2])][k] for k in ('revision', 'candidate_channel_id', 'page_path')})
            self.persist()
        if render and method == 'POST':
            event = {'version_id': render[1], 'session_id': render[2], 'operation': render[3] or 'open', 'status': status, 'method': method, 'path': path}
            self.proof['events'].append(event); self.persist()
            if event['operation'] == 'open' and status == 201:
                opened = task05_json(raw)['data']; assert opened['version_id'] == render[1]
                event['session_id'] = opened['session_id']; self.persist()
        if current is not None:
            assert self.fence.observe(current, status, raw) is False, 'mapped positive cohort never drops ACK'

    def close_required(self):
        closed = {task06_render_tuple(e) for e in self.proof['events'] if e['operation'] == 'close' and e['status'] == 204}
        out = []
        for event in self.proof['events']:
            if event['operation'] != 'open' or event['status'] != 201 or task06_render_tuple(event) in closed:
                continue
            if event.get('resource_kind') == 'draft':
                out.append({'method': 'DELETE', 'path': '/api/v1/drafts/' + event['draft_id'] + '/render-sessions/' + event['session_id']})
            else:
                out.append({'method': 'POST', 'path': '/api/v1/versions/' + event['version_id'] + '/render-sessions/' + event['session_id'] + '/close'})
        return out


TASK06_MAPPED_SOURCE_ALLOWED = r'''(source, page, origin, value) => source.page === page && source.frame === page.mainFrame() && source.frame.url().startsWith(origin + '/') && value && ['task06-arm','task06-state','task06-verify','task06-render-closed','task06-input'].includes(value.action)'''

TASK06_MAPPED_BROWSER = r'''async existingPage => {
  const B=__BINDING__, controlURL=__CONTROL_URL__, nonce=__NONCE__;
  const session=async page=>page.evaluate(async()=>{
    const r=await fetch('/api/v1/session',{headers:{Authorization:'Bearer '+localStorage.getItem('haeryong.owner-session.v1')},credentials:'omit'});
    if(!r.ok)throw Error('normal session read failed');return (await r.json()).data;
  });
  const checkSession=s=>{for(const [k,v] of Object.entries(B.existing_session))if(s[k]!==v)throw Error('existing session identity changed');
    if(s.origin!==B.management_origin||s.scope.kind!=='owner'||s.state!=='active')throw Error('normal mapped owner session required');};
  if(!existingPage.url().startsWith(B.management_origin+'/'))throw Error('existing mapped origin required');
  checkSession(await session(existingPage));
  const context=existingPage.context(), page=await context.newPage(), ownedTabs=new Set([page]), pending=new Set(), requests=new Map(), errors=[];
  const owned=async request=>{
    let tab=request.frame().page();
    while(tab){if(ownedTabs.has(tab)){ownedTabs.add(request.frame().page());return true;}tab=await tab.opener();}
    return false;
  };
  let active=true, installed=false;
  const allowedSource=__SOURCE_ALLOWED__;
  const ctl=async value=>{
    const r=await page.request.post(controlURL,{headers:{'X-Haeryong-Probe-Control':nonce},data:value});
    if(!r.ok())throw Error('private mapped control failed');return await r.json();
  };
  const flush=async(cleanup=false)=>{while(pending.size)await Promise.all([...pending]);if(!cleanup&&errors.length)throw Error('actual mapped network observation failed');};
  const gate=async route=>{
    const request=route.request(), url=request.url();
    if(!url.startsWith(B.management_origin+'/api/v1/')||!await owned(request))return route.continue();
    try{
      const pairs=await request.headersArray(), headers=pairs.filter(x=>['origin','content-type','if-match','idempotency-key'].includes(x.name.toLowerCase())||x.name.toLowerCase().startsWith('haeryong-upload-')).map(x=>[x.name,x.value]);
      const buffer=request.postDataBuffer();
      const permitted=await ctl({action:'mapped-permit',request:{method:request.method(),url,headers,body_b64:buffer?buffer.toString('base64'):''}});
      requests.set(request,permitted.id);
      await ctl({action:'mapped-continued',id:permitted.id});
      await route.continue(); // No URL, method, headers, body, status or output replacement.
    }catch(error){errors.push('request');await route.abort();}
  };
  const observed=response=>{
    const job=(async()=>{
      const request=response.request(), id=requests.get(request), url=response.url();
      if(!await owned(request))return;
      if(id!==undefined){
        const eventStream=request.method()==='GET'&&url.split('?')[0]===B.management_origin+'/api/v1/events'&&response.status()===200;
        const body=eventStream?null:request.method()==='HEAD'||response.status()===204||response.status()===304?'':(await response.body()).toString('base64');
        await ctl({action:'mapped-observe',id,status:response.status(),body_b64:body});requests.delete(request);
      }else if(B.renderer_origins.some(o=>url.startsWith(o+'/'))){
        const origin=B.renderer_origins.find(o=>url.startsWith(o+'/'));
        await ctl({action:'mapped-asset',origin,path:url.substring(origin.length).split('?')[0].split('#')[0],status:response.status(),resource_type:request.resourceType()});
      }
    })().catch(()=>{errors.push('response');});
    pending.add(job);job.finally(()=>pending.delete(job));
  };
  try{
    await page.exposeBinding('__task06MappedControl',async(source,value)=>{
      if(!active||!allowedSource(source,page,B.management_origin,value))throw Error('main-frame mapped control only');
      await flush();return ctl(value);
    });
    await context.route(B.management_origin+'/api/v1/**',gate);context.on('response',observed);installed=true;
    await page.goto(B.management_origin+'/maintenance');checkSession(await session(page));
    const result=await (__INPUT_COMMAND__)(page);
    await flush();if(requests.size)throw Error('unsettled real requests');
    return result;
  }finally{
    try{
    if(installed){
      try{
        await flush(true);
        const closes=await ctl({action:'mapped-close-required'});
        for(const item of closes){
          await page.evaluate(async item=>{const r=await fetch(item.path,{method:item.method,headers:{Authorization:'Bearer '+localStorage.getItem('haeryong.owner-session.v1'),'Content-Type':'application/json'},body:'{}',credentials:'omit'});if(r.status!==204)throw Error('actual close not204');},item);
        }
        await flush(true);await ctl({action:'task06-render-closed'});
      }finally{
        active=false;await context.unroute(B.management_origin+'/api/v1/**',gate);context.off('response',observed);
      }
    }
    }finally{
      active=false;for(const tab of ownedTabs)if(!tab.isClosed())await tab.close(); // Only owned tab/popups; existing browser/session retained.
    }
  }
}'''


def run_task06_mapped_https(manifest_path, receipt_path, scratch_root, browser_cli):
    import base64
    manifest_path, receipt_path = Path(manifest_path).resolve(strict=True), Path(receipt_path).resolve()
    scratch_root = Path(scratch_root).resolve(strict=True)
    cfg = json.loads(manifest_path.read_text())
    proof = {'schema': 'haeryong.task06-private-ui-observation/v1', 'classification': 'UI contributor, not independent evaluator',
             'manifest_sha256': digest(manifest_path), 'evidence_class': cfg['task06_actions']['evidence_class'],
             'events': [], 'render_admissions': [], 'mapped_requests': [], 'mapped_responses': [], 'mapped_assets': [],
             'task06_reads': [], 'task06_receipt_reads': [], 'task06_inputs': [], 'cleanup_errors': [], 'proxy_errors': [],
             'selected_complete': False, 'complete': False, 'full_campaign_complete': False}
    persist = lambda: write(receipt_path, proof)
    persist()
    draft_lineages = {}
    grant_path = Path(cfg['runtime_grant']).resolve(strict=True)
    assert digest(grant_path) == cfg['runtime_grant_sha256']
    grant = json.loads(grant_path.read_text())
    assert browser_cli and grant['decision'] == 'released' and cfg['component'] in grant['components']
    assert grant['prepared_binding_sha256'] == cfg['prepared_binding_sha256']
    binding = task06_mapped_binding(cfg, grant)
    proof['renderer_required'] = task06_reader_required(cfg, grant)
    assert cfg['frozen_files'] and cfg['driver_hashes']
    def frozen():
        assert all(digest(p) == h for p, h in cfg['frozen_files'].items())
        assert all(digest(p) == h for p, h in cfg['driver_hashes'].items())
        for name in ('source_inventory', 'prepared_inventory'):
            assert inventory(cfg[name]) == set(cfg[name]['expected'])
    frozen()
    cli = Path(browser_cli).resolve(strict=True)
    assert str(cli) in cfg['frozen_files'] and digest(cli) == cfg['frozen_files'][str(cli)]
    token_path = Path(cfg['owner_token_file']).resolve(strict=True)
    assert token_path.is_relative_to(scratch_root) and token_path.stat().st_mode & 0o777 == 0o600
    token = token_path.read_text().strip()
    assert token and '\n' not in token and '\r' not in token
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args, **kwargs):
            return None
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    def get(path, envelope=True):
        assert path.startswith('/api/v1/') and not urllib.parse.urlsplit(path).netloc
        # Exact HTTPS Host/TLS, no forged Origin/Forwarded header or redirects.
        request = urllib.request.Request(binding['management_origin'] + path, headers={'Authorization': 'Bearer ' + token})
        with opener.open(request, timeout=30) as response:
            value = json.load(response)
            if re.fullmatch(r'/api/v1/drafts(?:/[^/%]+(?:/history)?)?(?:\?.*)?', path):
                task06_mapped_lineage(proof, draft_lineages, value, persist)
            if re.fullmatch(r'/api/v1/(?:jobs/[^/%]+/(?:maintenance-report|members|items|findings)|drafts(?:/[^/%]+(?:/(?:history|files))?)?)(?:\?.*)?', path):
                proof.setdefault('task06_public_reads', []).append({'path': path, 'status': response.status, 'public': value})
                persist()
        return value['data'] if envelope else value
    task06_mapped_session(get('/api/v1/session'), binding)
    fence = Task06ActionFence(cfg['task06_actions'], grant, persist)
    proof['task06_actions'] = fence.records
    snapshot = lambda spec: task06_mapped_snapshot(get, spec)
    assert {s['kind'] for s in cfg['invariant_reads']} >= {'default', 'library', 'review', 'authored_metadata', 'authored_references'}
    assert len(cfg['task06_invariant_after']) == len(cfg['invariant_reads'])
    before = [task06_mapped_snapshot(get, s, True) for s in cfg['invariant_reads']]
    configuration_before = get('/api/v1/configuration')
    for job in cfg['probe']['jobs']:
        rows = task06_mapped_snapshot(get, {'path': '/api/v1/jobs/' + job['job_id'] + '/findings?limit=30', 'complete_collection': True, 'json_pointers': ['/items']})['fields']['/items']['value']
        for expected in job['findings']:
            actual = next(r for r in rows if r['finding_id'] == expected['finding_id'])
            assert all(actual.get(k) == v for k, v in expected.items())
    for spec in cfg['task06_owner_before']:
        actual = snapshot(spec); proof.setdefault('task06_owner_before', []).append(actual); persist()
        assert task05_equal(actual, spec['expected'])
    exchange = Task06MappedExchange(cfg, fence, proof, persist)
    guard = threading.RLock()
    nonce = str(uuid.uuid4())
    class Control(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass
        def do_POST(self):
            try:
                assert self.path == '/__maintenance_probe' and self.headers.get_all('X-Haeryong-Probe-Control') == [nonce]
                assert self.headers.get('Origin') is None
                value = task05_json(self.rfile.read(int(self.headers['Content-Length'])))
                with guard:
                    action = value.pop('action'); result = {}
                    if action == 'mapped-permit': result = {'id': exchange.permit(value['request'])}
                    elif action == 'mapped-continued': exchange.continued(value['id'])
                    elif action == 'mapped-observe': exchange.observe(value['id'], value['status'], value['body_b64'])
                    elif action == 'mapped-asset':
                        assert value['origin'] in binding['renderer_origins'] and value['path'].startswith('/') and '?' not in value['path'] and '#' not in value['path']
                        proof['mapped_assets'].append(value); persist()
                    elif action == 'mapped-close-required': result = exchange.close_required()
                    elif action == 'task06-arm': fence.arm(value['case_id'], snapshot)
                    elif action == 'task06-state': result = fence.state()
                    elif action == 'task06-verify': fence.verify(value['case_id'], snapshot)
                    elif action == 'task06-render-closed': task06_assert_closes(proof, reader_required=task06_reader_required(cfg, grant))
                    elif action == 'task06-input': proof['task06_inputs'].append(value['receipt']); persist()
                    else: raise AssertionError('closed mapped control action required')
                raw = json.dumps(result).encode(); self.send_response(200)
                self.send_header('Content-Type', 'application/json'); self.send_header('Content-Length', str(len(raw))); self.end_headers(); self.wfile.write(raw)
            except BaseException as error:
                proof['proxy_errors'].append({'type': type(error).__name__}); persist()
                self.send_response(500); self.send_header('Content-Length', '0'); self.end_headers()
    server = None
    try:
        server = ThreadingHTTPServer(('127.0.0.1', 0), Control)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        script = Path(cfg['probe_source']).read_text()
        assert script.count('/*__CONFIG__*/null') == 1
        old = 'const control = async (action, value = {}) => { const response = await fetch(C.control_origin + "/__maintenance_probe", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, ...value }) }); check(response.ok, "local-probe-control"); return response.json(); };'
        assert script.count(old) == 1
        script = script.replace(old, 'const control = (action, value = {}) => window.__task06MappedControl({action, ...value});')
        anchor = 'const matching = current && expected.page_path !== null'
        assert script.count(anchor) == 1
        script = script.replace(anchor, 'const matching = current && C.task06_mapped_renderer_origins.includes(new URL(frame.src, location.href).origin) && expected.page_path !== null')
        script = script.replace('/*__CONFIG__*/null', json.dumps({**cfg['probe'], 'task06_actions': cfg['task06_actions'], 'task06_mapped_renderer_origins': binding['renderer_origins']}))
        spec = cfg['task06_browser_input']
        assert spec['viewport'] in ({'width':390,'height':844},{'width':844,'height':390},{'width':820,'height':1180},{'width':1440,'height':900})
        if cfg['task06_actions']['evidence_class'] == 'production_live': assert spec['viewport'] == {'width':390,'height':844}
        for files in spec['files'].values():
            assert all(p in cfg['frozen_files'] and digest(p) == cfg['frozen_files'][p] for p in files)
        command = TASK06_MAPPED_BROWSER.replace('__BINDING__', json.dumps(binding)).replace('__CONTROL_URL__', json.dumps('http://127.0.0.1:' + str(server.server_port) + '/__maintenance_probe')).replace('__NONCE__', json.dumps(nonce)).replace('__SOURCE_ALLOWED__', TASK06_MAPPED_SOURCE_ALLOWED).replace('__INPUT_COMMAND__', task06_browser_command(script, spec).replace('new Promise(resolve=>setTimeout(resolve,50))', 'page.waitForTimeout(50)'))
        env = os.environ | {'PYTHONDONTWRITEBYTECODE': '1'}
        for key, field in (('PLAYWRIGHT_DAEMON_SOCKETS_DIR', 'daemon_sockets_dir'), ('PLAYWRIGHT_DAEMON_SESSION_DIR', 'daemon_session_dir')):
            path = Path(binding[field]).resolve(strict=True); assert path.is_dir() and not Path(binding[field]).is_symlink(); env[key] = str(path)
        reply = subprocess.run([str(cli), '--session=' + binding['browser_session'], 'run-code', command], cwd=scratch_root, env=env, text=True, capture_output=True, timeout=300)
        proof['browser_command'] = {'returncode': reply.returncode, 'stdout_sha256': hashlib.sha256(reply.stdout.encode()).hexdigest(), 'stderr_sha256': hashlib.sha256(reply.stderr.encode()).hexdigest()}; persist()
        assert reply.returncode == 0 and '### Error' not in reply.stdout and '### Result' in reply.stdout
        observed = json.JSONDecoder().raw_decode(reply.stdout.split('### Result', 1)[1].lstrip())[0]
        proof['cases'], proof['task06_inputs'] = observed['rows'], observed['inputs']; persist()
        assert proof['cases'] and all(r['status'] == 'pass' for r in proof['cases'])
        assert not exchange.pending and all(r['continued'] for r in proof['mapped_requests'])
        fence.finish(); proof['task06_close_facts'] = task06_assert_closes(proof, reader_required=task06_reader_required(cfg, grant))
        if cfg['probe'].get('reader_required') is not False:
            assert proof['mapped_assets'], 'actual mapped renderer responses required'
        after = [task06_mapped_snapshot(get, s, True) for s in cfg['invariant_reads']]
        proof['invariants_before'], proof['invariants_after'] = before, after; persist()
        assert after == [fence.expand(s['expected']) for s in cfg['task06_invariant_after']]
        assert get('/api/v1/configuration') == configuration_before
        task06_mapped_session(get('/api/v1/session'), binding)
        frozen(); assert not proof['proxy_errors']
        proof['browser_cleanup'] = 'owned tab closed; existing browser/session retained; daemon physical absence UNKNOWN'
        proof['selected_complete'] = True
    except BaseException as error:
        proof['failure_type'] = type(error).__name__
    finally:
        if server is not None:
            server.shutdown(); server.server_close()
        proof['selected_complete'] = proof['selected_complete'] and not proof['proxy_errors']
        persist()
    return 0 if proof['selected_complete'] else 1


def run(manifest_path, receipt_path, scratch_root, browser_cli=None):
    if json.loads(Path(manifest_path).read_text()).get('task06_mapped_https') is not None:
        try:
            return run_task06_mapped_https(manifest_path, receipt_path, scratch_root, browser_cli)
        except BaseException as error:
            target = Path(receipt_path)
            proof = json.loads(target.read_text()) if target.exists() else {}
            proof.update(failure_type=type(error).__name__, selected_complete=False, complete=False, full_campaign_complete=False)
            write(target, proof)
            return 1
    manifest_path, receipt_path = Path(manifest_path).resolve(strict=True), Path(receipt_path).resolve()
    scratch_root = Path(scratch_root).resolve(strict=True)
    os.umask(0o077)
    work = Path(tempfile.mkdtemp(prefix='u4p-', dir=scratch_root)).resolve()
    state = work / 'state'
    state.mkdir(mode=0o700)
    proof = {'schema': 'haeryong.task04-new-panel-observation/v1', 'selected_complete': False,
             'complete': False, 'full_campaign_complete': False, 'runtime': str(work),
             'classification': 'UI contributor, not independent evaluator', 'cleanup_errors': [],
             'events': [], 'faults': [], 'proxy_errors': [], 'credential_cleanup': [], 'render_admissions': []}
    write(receipt_path, proof)
    process = server = native_log = None
    streams = set()
    lock, release, held, delivered, stopping = threading.Lock(), threading.Event(), threading.Event(), threading.Event(), threading.Event()
    browser_open = False
    browser_env = os.environ | {'PYTHONDONTWRITEBYTECODE': '1', 'TMPDIR': str(work),
                                'PLAYWRIGHT_DAEMON_SOCKETS_DIR': str(work / 's'),
                                'PLAYWRIGHT_DAEMON_SESSION_DIR': str(work / 'registry')}
    (work / 's').mkdir(mode=0o700)
    control = {'held_job': None, 'disconnected': False, 'denied': False, 'failed_cursor': None, 'cursor_attempts': 0}
    browser = None
    try:
        cfg = json.loads(manifest_path.read_text())
        task06 = cfg.get('task06_actions') is not None
        draft_opens, render_deliveries, draft_lineages = {}, {}, {}
        if task06:
            assert cfg.get('task05_actions') is None and cfg['settings_mutations'] is False
            assert cfg['native_reader_port'] == 9271 and cfg['native_reader_origin'] == 'http://127.0.0.1:9271'
            proof['schema']='haeryong.task06-private-ui-observation/v1'
            proof['evidence_class']=cfg['task06_actions']['evidence_class']
            proof['renderer_required'] = cfg['probe'].get('reader_required', True)
            assert type(proof['renderer_required']) is bool
            proof['task06_reads'], proof['task06_receipt_reads'], proof['task06_inputs'] = [], [], []
        grant_path = Path(cfg['runtime_grant']).resolve(strict=True)
        assert digest(grant_path) == cfg['runtime_grant_sha256']
        grant = json.loads(grant_path.read_text())
        assert grant['decision'] == 'released' and cfg['component'] in grant['components']
        if task06:
            assert proof['renderer_required'] is task06_reader_required(cfg, grant)
            assert grant['client']==('browser' if browser_cli else 'native')
            if cfg['task06_actions']['evidence_class']=='production_live':
                assert browser_cli and cfg['task06_browser_input']['viewport']=={'width':390,'height':844}
        assert grant['prepared_binding_sha256'] == cfg['prepared_binding_sha256']
        if cfg['settings_mutations']:
            assert cfg['component'] in grant['settings_restriction_components'] and cfg['controlled_v2'] is True
        assert cfg['frozen_files'] and cfg['driver_hashes']
        proof['manifest_sha256'] = digest(manifest_path)
        proof['actual_bindings_before'] = {path: digest(path) for path in cfg['frozen_files']}
        write(receipt_path, proof)
        assert proof['actual_bindings_before'] == cfg['frozen_files'], 'actual source/prepared closure mismatch'
        assert all(digest(path) == sha for path, sha in cfg['driver_hashes'].items()), 'exact adopted driver required'
        assert inventory(cfg['source_inventory']) == set(cfg['source_inventory']['expected'])
        assert inventory(cfg['prepared_inventory']) == set(cfg['prepared_inventory']['expected'])
        endpoint = cfg['endpoint'].rstrip('/')
        parsed = urllib.parse.urlsplit(endpoint)
        assert parsed.scheme == 'http' and parsed.hostname == '127.0.0.1' and parsed.port and not parsed.path and not parsed.query and not parsed.fragment and parsed.username is None
        credential = Path(cfg['owner_token_file']).resolve(strict=True)
        assert credential.is_relative_to(scratch_root) and credential.stat().st_mode & 0o777 == 0o600
        token = credential.read_text().strip()
        assert token and '\n' not in token and '\r' not in token
        jobs = {job['job_id'] for job in cfg['probe']['jobs']}
        assert jobs or cfg['probe'].get('settings_read') is True

        def get(path, envelope=True):
            request = urllib.request.Request(endpoint + path, headers={'Authorization': 'Bearer ' + token, 'Origin': endpoint})
            try:
                response = urllib.request.urlopen(request, timeout=30)
            except urllib.error.HTTPError as error:
                if task06:
                    proof.setdefault('task06_read_failures', []).append({'path':path,'status':error.code})
                    write(receipt_path, proof)
                raise
            with response:
                value = json.load(response)
                if task06 and re.fullmatch(r'/api/v1/(?:jobs/[^/%]+/(?:maintenance-report|members|items|findings)|drafts(?:/[^/%]+(?:/(?:history|files))?)?)(?:\?.*)?', path):
                    proof.setdefault('task06_public_reads', []).append({'path':path, 'status':response.status, 'public':value})
                    write(receipt_path, proof)
                if task06 and re.fullmatch(r'/api/v1/drafts(?:/[^/%]+(?:/history)?)?(?:\?.*)?', path):
                    public=value['data']
                    records=public['items'] if 'items' in public else [public]
                    for row in records:
                        link=row.get('generation_link')
                        if link is None:
                            continue  # Historical unbound drafts retain their absent lineage.
                        frozen={k:row[k] for k in ('project_id','document_id','base_version_id','job_id')}
                        frozen['generation_link']=link
                        proof.setdefault('task06_lineage_reads',[]).append({'draft_id':row['draft_id'],'revision':row['revision'],'identity':frozen})
                        write(receipt_path,proof)
                        assert set(link)=={'finding_id','finding_revision','scan_job_id','admission_kind','root_draft_id','predecessor_draft_id'}
                        assert type(link['finding_revision']) is int and link['finding_revision']>0
                        assert link['finding_id'] and link['scan_job_id'] and link['root_draft_id']
                        assert link['admission_kind'] in ('scan_policy','owner_selected','owner_retry')
                        if link['admission_kind']=='owner_retry':
                            assert link['predecessor_draft_id'] and link['predecessor_draft_id']!=row['draft_id'] and link['root_draft_id']!=row['draft_id']
                        else:
                            assert link['root_draft_id']==row['draft_id'] and link['predecessor_draft_id'] is None
                        old=draft_lineages.setdefault(row['draft_id'],frozen)
                        assert old==frozen,'draft destination/job/lineage history changed'
                        predecessor=draft_lineages.get(link['predecessor_draft_id'])
                        if predecessor:
                            assert predecessor['job_id']!=row['job_id']
                            assert all(predecessor[k]==row[k] for k in ('project_id','document_id','base_version_id'))
                            assert all(predecessor['generation_link'][k]==link[k] for k in ('finding_id','scan_job_id','root_draft_id'))
                return value['data'] if envelope else value

        def rows(path):
            result, seen, cursor = [], set(), None
            while True:
                u = urllib.parse.urlsplit(path)
                q = dict(urllib.parse.parse_qsl(u.query))
                if cursor is not None:
                    q['cursor'] = cursor
                page = get(u.path + ('?' + urllib.parse.urlencode(q) if q else ''))
                result.extend(page['items'])
                cursor = page['next_cursor']
                if cursor is None:
                    return result
                assert cursor not in seen, 'genuine cursor cycle'
                seen.add(cursor)

        # Expected records are supplied from approved retained metadata by the
        # controller. Do not silently replace an original oracle with live state.
        for job in cfg['probe']['jobs']:
            current = rows('/api/v1/jobs/' + job['job_id'] + '/findings?limit=30')
            for expected in job['findings']:
                actual = next(row for row in current if row['finding_id'] == expected['finding_id'])
                assert all(actual.get(key) == value for key, value in expected.items()), 'retained finding projection changed'
        def snapshot(spec):
            path = spec['path']
            assert path.startswith('/api/v1/') and not urllib.parse.urlsplit(path).netloc
            try:
                value = get(path, spec['envelope'])
            except urllib.error.HTTPError as error:
                assert spec['kind'] == 'authored_metadata' and error.code == 404
                return {'status': 404, 'absent': True}
            projected = {}
            for pointer in spec['json_pointers']:
                node, present = value, True
                for key in pointer.lstrip('/').split('/') if pointer else []:
                    key = key.replace('~1', '/').replace('~0', '~')
                    if not isinstance(node, dict) or key not in node:
                        present = False; break
                    node = node[key]
                projected[pointer] = {'present': present, **({'value': node} if present else {})}
            return {'status': 200, 'fields': projected}
        assert {spec['kind'] for spec in cfg['invariant_reads']} >= {'default', 'library', 'review', 'authored_metadata', 'authored_references'}
        snapshots = [snapshot(spec) for spec in cfg['invariant_reads']]
        proof['invariant_projection_sha256_before'] = hashlib.sha256(json.dumps(snapshots, sort_keys=True).encode()).hexdigest()
        configuration_before = get('/api/v1/configuration')
        allowed_plans = set()
        auto = configuration_before['configuration'].get('maintenance', {}).get('auto_apply', {})
        initial_content = configuration_before['configuration'].get('maintenance', {}).get('content_generation')
        settings_committed = False
        def action_snapshot(spec):
            # Selected public-read projection only; never canonical mutation input.
            path = spec['path']
            assert path.startswith('/api/v1/') and not urllib.parse.urlsplit(path).netloc
            try:
                if task06 and spec.get('complete_collection'):
                    u = urllib.parse.urlsplit(path)
                    assert re.fullmatch(r'/api/v1/(?:jobs/[^/%]+/(?:members|items|findings)|drafts(?:/[^/%]+/(?:history|files))?)',u.path)
                    value = {'items': rows(path), 'next_cursor': None}
                else:
                    value = get(path, spec['envelope'])
            except urllib.error.HTTPError as error:
                assert error.code == 404
                return {'status': 404}
            fields = {}
            for pointer in spec['json_pointers']:
                try:
                    fields[pointer] = {'present': True, 'value': task05_pointer(value, pointer)}
                except (KeyError, IndexError):
                    fields[pointer] = {'present': False}
            return {'status': 200, 'fields': fields}

        action_fence = None
        if task06:
            action_fence = Task06ActionFence(cfg['task06_actions'], grant, lambda: write(receipt_path, proof))
            proof['task06_actions'] = action_fence.records
            assert grant['task06_owner_authenticated'] is True
            for before_spec in cfg['task06_owner_before']:
                actual_owner = action_snapshot(before_spec)
                proof.setdefault('task06_owner_before', []).append(actual_owner)
                write(receipt_path, proof)
                assert task05_equal(actual_owner, before_spec['expected']), 'exact current owner/principal required'
            expected_after = cfg['task06_invariant_after']
            assert len(expected_after) == len(cfg['invariant_reads'])
            assert all({k: s[k] for k in ('kind', 'path', 'envelope', 'json_pointers')} ==
                       {k: old[k] for k in ('kind', 'path', 'envelope', 'json_pointers')}
                       for s, old in zip(expected_after, cfg['invariant_reads'])), 'no invariant field/path omission'
        if cfg.get('task05_actions') is not None:
            assert cfg['settings_mutations'] is False and cfg['controlled_v2'] is True
            action_fence = Task05ActionFence(cfg['task05_actions'], grant)
            proof['task05_actions'] = action_fence.records
            proof['task05_receipt_reads'] = []
            proof['task05_side_owner'] = action_fence.side_records

        class Proxy(BaseHTTPRequestHandler):
            def log_message(self, *_args):
                pass

            def send(self, status, body, headers=()):
                self.send_response(status)
                for key, value in headers:
                    if key.lower() not in ('content-length', 'transfer-encoding', 'connection', 'access-control-allow-origin'):
                        self.send_header(key, value)
                origin_header = self.headers.get('Origin')
                if origin_header in (cfg['native_reader_origin'], origin):
                    self.send_header('Access-Control-Allow-Origin', origin_header)
                    self.send_header('Access-Control-Allow-Headers', 'Content-Type')
                    self.send_header('Access-Control-Allow-Methods', 'POST, OPTIONS')
                self.send_header('Content-Length', str(len(body)))
                self.end_headers()
                if self.command != 'HEAD':
                    self.wfile.write(body)
                    self.wfile.flush()

            def forward(self):
                nonlocal settings_committed
                u = urllib.parse.urlsplit(self.path)
                if u.path == '/__maintenance_probe':
                    if self.command == 'OPTIONS':
                        self.send(204, b'')
                        return
                    assert self.command == 'POST'
                    value = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
                    action = value['action']
                    with lock:
                        if action == 'hold':
                            assert value['job_id'] in jobs
                            control['held_job'] = value['job_id']
                            release.clear(); held.clear(); delivered.clear()
                        elif action == 'release':
                            release.set()
                        elif action == 'task06-arm':
                            assert task06
                            action_fence.arm(value['case_id'], action_snapshot)
                        elif action == 'task06-state':
                            assert task06
                            self.send(200, json.dumps(action_fence.state()).encode(), [('Content-Type', 'application/json')])
                            return
                        elif action == 'task06-verify':
                            assert task06
                            action_fence.verify(value['case_id'], action_snapshot)
                        elif action == 'task06-render-closed':
                            assert task06
                            task06_assert_closes(proof, reader_required=task06_reader_required(cfg, grant))
                        elif action == 'task06-input':
                            assert task06
                            proof['task06_inputs'].append(value['receipt'])
                            write(receipt_path, proof)
                        elif action == 'task05-arm':
                            assert action_fence is not None
                            action_fence.arm(value['case_id'], action_snapshot)
                        elif action == 'task05-state':
                            assert action_fence is not None
                            self.send(200, json.dumps(action_fence.state()).encode(), [('Content-Type', 'application/json')])
                            return
                        elif action == 'task05-receipt-recover':
                            assert action_fence is not None
                            current = action_fence.current
                            assert current is not None and current['case']['id'] == value['case_id'] == 'B1-all-linked-undo-lostack'
                            assert current['operation_id'] == value['operation_id']
                            gate = current['receipt_gate']
                            assert gate == {'blocked': 1, 'released': False, 'forwarded': 0}
                            assert current['deliveries'] == len(current['responses']) == 1
                            gate['released'] = True
                            proof['faults'].append({'kind': 'task05-B1-explicit-receipt-recovery-enabled',
                                'case_id': current['case']['id'], 'operation_id': current['operation_id']})
                        elif action == 'task05-verify':
                            assert action_fence is not None
                            current = action_fence.current
                            assert current is not None
                            if current['case'].get('require_receipt_get'):
                                assert current['case']['required_deliveries'] == current['case']['max_deliveries'] == 1
                                assert any(e['case_id'] == value['case_id'] and e['operation_id'] == current['operation_id']
                                           and e['method'] == 'GET' and e['status'] == 200 for e in proof['task05_receipt_reads'])
                            if current['receipt_gate'] is not None:
                                assert current['receipt_gate'] == {'blocked': 1, 'released': True, 'forwarded': 1}
                            action_fence.verify(value['case_id'], action_snapshot)
                        elif action == 'task05-render-closed':
                            assert action_fence is not None
                            opens = {(e['version_id'], e['session_id']) for e in proof['events'] if e['operation'] == 'open'}
                            closes = {(e['version_id'], e['session_id']) for e in proof['events'] if e['operation'] == 'close' and e['status'] == 204}
                            assert opens and opens == closes
                            assert all(e['status'] == 201 for e in proof['events'] if e['operation'] == 'open')
                        elif action in ('disconnected', 'denied'):
                            control[action] = value['enabled'] is True
                        elif action == 'settings-conflict-once':
                            assert cfg['settings_mutations'] and auto.get('related_explanation') == 'auto'
                            control['settings_conflict'] = True
                        else:
                            assert action == 'state'
                    self.send(200, json.dumps({'held': held.is_set(), 'released': delivered.is_set(), 'settings_committed': settings_committed}).encode(), [('Content-Type', 'application/json')])
                    return
                render = re.fullmatch(r'/api/v1/versions/([^/]+)/render-sessions(?:/([^/]+)/(close|renew))?', u.path)
                draft_render = re.fullmatch(r'/api/v1/drafts/([^/%]+)/render-sessions(?:/([^/%]+)(/renew)?)?', u.path) if task06 else None
                position = re.fullmatch(r'/api/v1/versions/([^/]+)/(reading-position|page-position)', u.path)
                policy_commit = re.fullmatch(r'/api/v1/configuration/plans/([^/]+)/commit', u.path)
                policy = cfg['settings_mutations'] and self.command == 'POST' and (u.path == '/api/v1/configuration/plans' or policy_commit)
                action_request = action_fence is not None and self.command in ('POST', 'PUT') and bool(re.fullmatch(
                    r'/api/v1/(?:findings/[^/]+/decisions|topic-assignments/[^/]+|overlays/[^/]+/undo|scans)', u.path))
                if task06 and self.command in ('POST', 'PUT', 'PATCH'):
                    action_request = bool(re.fullmatch(r'/api/v1/(?:generations|scans|drafts/[^/%]+(?:/(?:retry|publish|render-sessions))?|uploads(?:/[^/%]+/(?:entries|complete))?)', u.path))
                draft_control = draft_render is not None and draft_render[2] is not None and (
                    self.command == 'DELETE' and draft_render[3] is None or
                    self.command == 'POST' and draft_render[3] == '/renew')
                if draft_control:
                    assert (draft_render[1], draft_render[2]) in draft_opens, 'unknown candidate session control'
                    assert not any(e['operation']=='close' and e['status']==204 and e.get('draft_id')==draft_render[1] and e['session_id']==draft_render[2] for e in proof['events']), 'retired candidate control'
                    assert not u.query and not self.headers.get_all('If-Match', []) and not self.headers.get_all('Idempotency-Key', [])
                allowed = draft_control or self.command in ('GET', 'HEAD') or self.command == 'POST' and render is not None or self.command == 'PUT' and position is not None or policy or action_request
                if not allowed:
                    proof['proxy_errors'].append('forbidden-mutation:' + u.path)
                    self.send(403, b'')
                    return
                match = re.fullmatch(r'/api/v1/jobs/([^/]+)/findings', u.path)
                selected = match is not None and match[1] in jobs
                with lock:
                    deny, disconnected = control['denied'], control['disconnected']
                protected_action = action_fence is not None and (action_request or u.path.startswith((
                    '/api/v1/drafts/', '/api/v1/generations', '/api/v1/uploads/', '/api/v1/jobs/',
                    '/api/v1/findings/', '/api/v1/operations/', '/api/v1/related-explanations', '/api/v1/topic-assignments')))
                if (selected or protected_action or u.path in ('/api/v1/session', '/api/v1/capabilities')) and (deny or disconnected):
                    self.send(401 if deny else 503, b'{"error":{"code":"CONTROLLED_UI_TRANSPORT_FAULT","retryable":false}}', [('Content-Type', 'application/json')])
                    return
                # Only B1's bound operation GET is faulted; never hold an old
                # successful response across remount or fabricate a receipt.
                if action_fence is not None and self.command == 'GET':
                    with lock:
                        current = action_fence.current
                        if current and current['receipt_gate'] is not None and self.path == '/api/v1/operations/' + str(current['operation_id']):
                            gate = current['receipt_gate']
                            if not gate['released']:
                                assert current['operation_id'] is not None and current['deliveries'] == len(current['responses']) == 1
                                assert gate['blocked'] == 0 and gate['forwarded'] == 0, 'unexpected extra automatic B1 receipt read'
                                gate['blocked'] = 1
                                proof['faults'].append({'kind': 'task05-B1-automatic-receipt-503-before-upstream',
                                    'case_id': current['case']['id'], 'operation_id': current['operation_id'],
                                    'method': 'GET', 'status': 503, 'upstream_forwarded': False})
                                self.send(503, b'{"error":{"code":"CONTROLLED_UI_TRANSPORT_FAULT","retryable":false}}', [('Content-Type', 'application/json')])
                                return
                            assert gate['blocked'] == 1 and gate['forwarded'] == 0, 'one explicit B1 receipt GET maximum'
                            gate['forwarded'] += 1
                body = self.rfile.read(int(self.headers.get('Content-Length') or 0)) or None
                if task06 and (render or draft_control):
                    limits = cfg['task06_render_limits']
                    if render:
                        assert render[1] in limits['published_versions'], 'undeclared published renderer'
                        assert render[1] not in {e.get('candidate_channel_id') for e in proof['events']}, 'candidate channel is never a published locator'
                    resource = ('draft',draft_render[1],draft_render[2]) if draft_control else ('version',render[1],render[2])
                    operation = 'renew' if draft_control and draft_render[3] or render and render[3]=='renew' else 'close' if draft_control or render and render[3]=='close' else 'open'
                    key = resource+(operation,)
                    limit = limits['published_versions'][render[1]]['max_open_deliveries'] if operation=='open' else limits['max_renew_deliveries_per_session'] if operation=='renew' else 1
                    assert type(limit) is int and limit>=0
                    assert render_deliveries.get(key,0)<limit, 'finite renderer delivery bound exceeded'
                    render_deliveries[key]=render_deliveries.get(key,0)+1
                if draft_control:
                    assert body in (None, b'', b'{}'), 'empty scoped render control only'
                with lock:
                    action_case = action_fence.permit(self.command, self.path, self.headers, body) if action_request else None
                if policy:
                    submitted = json.loads(body)
                    assert auto.get('related_explanation') == 'auto', 'no widening or substitute starting mode'
                    if policy_commit:
                        assert policy_commit[1] in allowed_plans and submitted == {'expected_config_revision': configuration_before['config_revision'], 'confirmed': True}
                    else:
                        expected_auto = {**auto, 'related_explanation': 'propose'}
                        assert submitted == {'scope': {'kind': 'library'}, 'expected_config_revision': configuration_before['config_revision'], 'changes': {'maintenance': {'auto_apply': expected_auto, 'content_generation': initial_content}}}, 'only the exact existing related_explanation restriction is allowed'
                        if control.pop('settings_conflict', False):
                            proof['faults'].append({'kind': 'controlled-preview-409-before-upstream'})
                            self.send(409, b'{"error":{"code":"CONTROLLED_CONFIG_CONFLICT","retryable":false}}', [('Content-Type', 'application/json')])
                            return
                headers = {key: value for key, value in self.headers.items() if key.lower() not in ('host', 'origin', 'authorization', 'content-length', 'connection', 'accept-encoding')}
                headers.update(Origin=endpoint, Authorization='Bearer ' + token, Connection='close')
                if u.path == '/health/live':
                    headers.pop('Origin', None)
                request = urllib.request.Request(endpoint + self.path, data=body, headers=headers, method=self.command)
                if action_case is not None:
                    live = lambda: not stopping.is_set()
                    action_fence.before_forward(action_case, action_snapshot,
                        lambda job: rows('/api/v1/jobs/' + urllib.parse.quote(job, safe='') + '/findings?limit=30'),
                        lambda spec, key: task05_owner_approve(endpoint, token, spec, key),
                        lambda key: get('/api/v1/operations/' + key), live)
                    action_fence.mark_forwarded(action_case, self.command, self.path, self.headers, body, live)
                try:
                    response = urllib.request.urlopen(request, timeout=30)
                except urllib.error.HTTPError as error:
                    response = error
                if u.path == '/api/v1/events' and response.status == 200:
                    with lock:
                        streams.add(response)
                    try:
                        self.send_response(200); self.send_header('Content-Type', 'text/event-stream'); self.end_headers()
                        while not stopping.is_set():
                            chunk = response.read(1)
                            if not chunk:
                                break
                            self.wfile.write(chunk); self.wfile.flush()
                    finally:
                        response.close()
                        with lock:
                            streams.discard(response)
                    return
                with response:
                    data, status, fields = response.read(), response.status, response.getheaders()
                if task06 and self.command == 'GET':
                    with lock:
                        action_fence.observe_read(self.path,status,data)
                        receipt_match = re.fullmatch(r'/api/v1/operations/([^/%]+)', u.path)
                        if receipt_match:
                            proof['task06_receipt_reads'].append({'operation_id': receipt_match[1], 'method': 'GET',
                                'status': status, 'body_sha256': hashlib.sha256(data).hexdigest()})
                            write(receipt_path, proof)
                            if status == 200:
                                operation_data = task05_json(data)['data']
                                assert operation_data['operation_id'] == receipt_match[1]
                                action_fence.receipt(receipt_match[1])
                        report_match = re.fullmatch(r'/api/v1/jobs/([^/%]+)/(maintenance-report|members|items)', u.path)
                        if report_match:
                            record = {'path': self.path, 'status': status, 'body_sha256': hashlib.sha256(data).hexdigest()}
                            proof['task06_reads'].append(record); write(receipt_path, proof)
                            if status == 200:
                                public = task05_json(data)['data']
                                assert isinstance(public['etag'], str)
                                if report_match[2] == 'maintenance-report':
                                    assert public['job_id'] == report_match[1]
                                    for counts in (public['run_snapshot'], public['current']):
                                        for field in ('drafts', 'affected_reviewed_versions', 'provider_attempts'):
                                            assert type(counts[field]) is int and counts[field] >= 0
                                    assert public['current']['basis'] == 'current_authority'
                                    assert public['snapshot_basis']['kind'] in ('progress', 'terminal', 'legacy_unmeasured')
                                else:
                                    assert isinstance(public['items'], list) and (public['next_cursor'] is None or isinstance(public['next_cursor'], str))
                                    ordinals = [item['ordinal'] for item in public['items']]
                                    assert all(type(v) is int for v in ordinals) and ordinals == sorted(set(ordinals))
                                    record.update(ordinals=ordinals, next_cursor=public['next_cursor'])
                                write(receipt_path, proof)
                if not task06 and action_fence is not None and self.command == 'GET':
                    with lock:
                        current = action_fence.current
                        if current and current['operation_id'] and self.path == '/api/v1/operations/' + current['operation_id']:
                            proof['task05_receipt_reads'].append({'case_id': current['case']['id'], 'method': 'GET',
                                'operation_id': current['operation_id'], 'status': status, 'body_sha256': hashlib.sha256(data).hexdigest()})
                if draft_render is not None:
                    operation = 'renew' if draft_render[3] else 'open' if draft_render[2] is None else 'close'
                    event = {'resource_kind': 'draft', 'draft_id': draft_render[1], 'session_id': draft_render[2],
                             'operation': operation, 'status': status, 'method': self.command, 'path': u.path}
                    if operation == 'open':
                        proof['render_admissions'].append({**event, 'response_sha256': hashlib.sha256(data).hexdigest()})
                        write(receipt_path, proof)
                        if status != 201:
                            assert action_case is not None and status == action_case['active_request']['expected_status']
                            event['operation'] = 'refused_open'
                        if status == 201:
                            opened = task05_json(data)['data']
                            assert opened['draft_id'] == draft_render[1]
                            assert type(opened['revision']) is int and opened['revision'] > 0
                            assert isinstance(opened['version_id'], str) and opened['version_id']
                            assert opened['page_path'] == task05_json(body)['page_path']
                            event.update(revision=opened['revision'], candidate_channel_id=opened['version_id'],
                                         session_id=opened['session_id'], page_path=opened['page_path'])
                            key = (event['draft_id'], event['session_id'])
                            assert key not in draft_opens
                            draft_opens[key] = dict(event)
                    else:
                        opened = draft_opens[(draft_render[1], draft_render[2])]
                        event.update({k: opened[k] for k in ('revision', 'candidate_channel_id', 'page_path')})
                    proof['events'].append(event); write(receipt_path, proof)
                if action_case is not None:
                    with lock:
                        drop_ack = action_fence.observe(action_case, status, data)
                    if task06 and action_case['job_id']:
                        jobs.add(action_case['job_id'])
                    if drop_ack:
                        proof['faults'].append({'kind': 'task05-lost-ack-after-real-upstream', 'case_id': action_case['case']['id'], 'upstream_status': status})
                        self.connection.shutdown(socket.SHUT_RDWR)
                        self.connection.close()
                        return
                if not task06 and action_fence is not None and render and self.command == 'POST' and render[3] is None:
                    # Preserve real upstream facts BEFORE the strict success gate.
                    # Never retain bearer/raw headers, handoff secrets or raw bodies.
                    admission = {'path': u.path, 'method': self.command, 'requested_version_id': render[1],
                        'request_body_sha256': hashlib.sha256(body or b'').hexdigest(),
                        'upstream_status': status, 'upstream_body_sha256': hashlib.sha256(data).hexdigest(),
                        'declared_readers': [{'document_id': row['document_id'], 'version_id': row['version_id'],
                            'page_paths': urllib.parse.parse_qs(urllib.parse.urlsplit(row['route']).query).get('page', [])}
                            for row in cfg['probe']['task05_readers'] if row['version_id'] == render[1]]}
                    try:
                        wire = json.loads(data)
                    except (ValueError, UnicodeDecodeError):
                        wire = {}
                    if isinstance(wire, dict):
                        error = wire.get('error')
                        if isinstance(error, dict) and isinstance(error.get('code'), str):
                            admission['public_error_code'] = error['code']
                        result = wire.get('data')
                        if isinstance(result, dict):
                            admission['response_version_id'] = result.get('version_id')
                            admission['response_session_id'] = result.get('session_id')
                    with lock:
                        proof['render_admissions'].append(admission)
                    assert status == 201, 'all Task05 actual render opens require 201'
                if policy and status in (200, 201):
                    if policy_commit:
                        settings_committed = True
                    else:
                        allowed_plans.add(json.loads(data)['data']['plan_id'])
                if render and self.command == 'POST':
                    event = {'version_id': render[1], 'session_id': render[2], 'operation': render[3] or 'open', 'status': status, 'method': self.command, 'path': u.path}
                    if event['operation'] == 'open' and status in (200, 201):
                        actual = json.loads(data)['data']
                        assert actual['version_id'] == render[1]
                        event['session_id'] = actual['session_id']
                    with lock:
                        proof['events'].append(event)
                if render and self.command == 'POST':
                    write(receipt_path, proof)
                if task06 and re.fullmatch(r'/api/v1/jobs/[^/%]+/(members|items)', u.path):
                    selected = True
                    match = re.fullmatch(r'/api/v1/jobs/([^/%]+)/(?:members|items)', u.path)
                if selected and status == 200:
                    q = dict(urllib.parse.parse_qsl(u.query))
                    should_hold = control['held_job'] == match[1] and not q.get('cursor') and not held.is_set()
                    if should_hold:
                        held.set()
                        assert release.wait(45), 'old job release was never observed'
                        try:
                            self.send(status, data, fields)
                        finally:
                            delivered.set()
                        return
                    if cfg['probe'].get('cursor_fault') and q.get('cursor'):
                        with lock:
                            if control['failed_cursor'] is None:
                                control['failed_cursor'] = self.path
                            fault = control['failed_cursor'] == self.path
                            if fault:
                                control['cursor_attempts'] += 1
                            first = fault and control['cursor_attempts'] == 1
                        if first:
                            proof['faults'].append({'kind': 'one-real-later-cursor-500', 'path': self.path, 'upstream_body_sha256': hashlib.sha256(data).hexdigest()})
                            self.send(500, b'{"error":{"code":"CONTROLLED_UI_CURSOR_FAULT","retryable":true}}', [('Content-Type', 'application/json')])
                            return
                self.send(status, data, fields)

            def handle_request(self):
                try:
                    self.forward()
                except (BrokenPipeError, ConnectionResetError):
                    pass
                except BaseException as error:
                    if not stopping.is_set():
                        frame = traceback.extract_tb(error.__traceback__)[-1]
                        proof['proxy_errors'].append({'type': type(error).__name__, 'path': urllib.parse.urlsplit(self.path).path,
                            'site': {'file': Path(frame.filename).name, 'line': frame.lineno, 'function': frame.name}})
                    try:
                        self.send(502, b'')
                    except (BrokenPipeError, ConnectionResetError):
                        pass

            do_GET = do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = do_OPTIONS = handle_request

        class Server(ThreadingHTTPServer):
            request_queue_size = socket.SOMAXCONN
            daemon_threads = True
        server = Server(('127.0.0.1', 0), Proxy)
        origin = 'http://127.0.0.1:' + str(server.server_port)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        config = {**cfg['probe'], 'control_origin': origin}
        if task06:
            config['task06_actions'] = cfg['task06_actions']
        elif action_fence is not None:
            config['task05_actions'] = cfg['task05_actions']
        script_path = Path(cfg['probe_source'])
        script = script_path.read_text()
        assert script.count('/*__CONFIG__*/null') == 1
        script = script.replace('/*__CONFIG__*/null', json.dumps(config, ensure_ascii=False), 1)
        injected = work / 'maintenance-probe.js'
        injected.write_text(script)
        if browser_cli:
            def browser(command, result=False):
                reply = subprocess.run([str(browser_cli), '--session=' + work.name, *command], cwd=work, env=browser_env, text=True, capture_output=True, timeout=300)
                if reply.returncode != 0 or '### Error' in reply.stdout:
                    # Retain diagnostic facts without command bodies, raw browser
                    # output, credential values, or an automatic retry.
                    combined = (reply.stdout + '\n' + reply.stderr).lower()
                    proof['browser_command_failure'] = {
                        'verb': command[0], 'returncode': reply.returncode,
                        'stdout_bytes': len(reply.stdout.encode()),
                        'stderr_bytes': len(reply.stderr.encode()),
                        'stdout_sha256': hashlib.sha256(reply.stdout.encode()).hexdigest(),
                        'stderr_sha256': hashlib.sha256(reply.stderr.encode()).hexdigest(),
                        'markers': {name: any(marker in combined for marker in markers)
                                    for name, markers in {
                                        'offline_cache_miss': ('enotcached', 'eoffline', 'cache mode is only-if-cached'),
                                        'permission_denied': ('eperm', 'eacces', 'operation not permitted', 'permission denied'),
                                        'socket_path_too_long': ('enametoolong', 'socket path too long'),
                                        'browser_executable_missing': ('executable doesn', 'browser is not installed'),
                                        'daemon_start_failed': ('daemon failed to start', 'failed to start daemon'),
                                        'CLI_error_section': ('### error',),
                                    }.items()}}
                    write(receipt_path, proof)
                assert reply.returncode == 0 and '### Error' not in reply.stdout, 'browser command failed; retain diagnostic class without body/secret print'
                if result:
                    assert '### Result' in reply.stdout
                    return json.JSONDecoder().raw_decode(reply.stdout.split('### Result', 1)[1].lstrip())[0]
            browser(['open', origin + '/health/live', '--browser', 'chrome', '--profile', str(work / 'browser-profile')])
            browser_open = True
            browser(['run-code', "async page=>{await page.evaluate(()=>localStorage.setItem('haeryong.owner-session.v1','saved-maintenance-probe'));return true;}"])
            if task06:
                browser(['run-code','async page=>{await page.setViewportSize('+json.dumps(cfg['task06_browser_input']['viewport'])+');await page.goto('+json.dumps(origin+'/maintenance')+');await page.waitForSelector(".service-state[data-state=verified]");return true;}'],True)
                proof['browser_keyboard']='Only explicit actual Task06 keyboard/touch steps; no automatic baseline cohort'
            else:
                browser(['run-code', 'async page=>{await page.setViewportSize({width:1280,height:900});await page.goto(' + json.dumps(origin + '/maintenance') + ');await page.waitForSelector(".service-state[data-state=verified]");await page.getByRole("button",{name:"목록/작업 새로고침",exact:true}).focus();await page.keyboard.press("Tab");const desktop=await page.evaluate(()=>({tag:document.activeElement.tagName,focus:document.activeElement.matches(":focus-visible")}));await page.setViewportSize({width:390,height:844});const cdp=await page.context().newCDPSession(page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});const b=await page.getByRole("button",{name:"목록/작업 새로고침",exact:true}).boundingBox();await cdp.send("Input.dispatchTouchEvent",{type:"touchStart",touchPoints:[{x:b.x+b.width/2,y:b.y+b.height/2}]});await cdp.send("Input.dispatchTouchEvent",{type:"touchEnd",touchPoints:[]});await page.getByRole("button",{name:"목록/작업 새로고침",exact:true}).focus();await page.keyboard.press("Tab");const compact=await page.evaluate(()=>({tag:document.activeElement.tagName,focus:document.activeElement.matches(":focus-visible")}));if(!desktop.focus||!compact.focus)throw Error("actual focus missing");return {desktop,compact};}',], True)
                proof['browser_keyboard'] = 'actual Playwright focus and Tab; native probe focus is programmatic, no physical-keyboard claim'
            if task06:
                input_spec = cfg['task06_browser_input']
                assert input_spec['viewport'] in ({'width':390,'height':844},{'width':844,'height':390},{'width':820,'height':1180},{'width':1440,'height':900})
                for files in input_spec['files'].values():
                    for filename in files:
                        assert filename in cfg['frozen_files'] and digest(filename) == cfg['frozen_files'][filename]
                observed_input = browser(['run-code', task06_browser_command(script, input_spec)], True)
                proof['cases'], proof['task06_inputs'] = observed_input['rows'], observed_input['inputs']
                write(receipt_path, proof)
            else:
                proof['cases'] = browser(['run-code', 'async page=>await page.evaluate(' + json.dumps(script) + ')'], True)
        else:
            native = Path(cfg['native_binary']).resolve(strict=True)
            dist = Path(cfg['native_dist']).resolve(strict=True)
            (state / 'native-session').write_text(token + '\n'); (state / 'native-session').chmod(0o600)
            native_log = (work / 'native.log').open('wb')
            process = subprocess.Popen([str(native), '--reader', '--reader-port', str(cfg['native_reader_port']), '--base', origin,
                                        '--state', str(state), '--reader-dist', str(dist), '--reader-path', '/maintenance',
                                        '--reader-probe', str(injected), '--reader-close-on-done', '--reader-width', '390', '--reader-height', '844', '--close-after', '300s'], stdout=native_log, stderr=native_log)
            proof['native_pid'] = process.pid
            report_path = state / ('native-reader-selfcheck-' + str(process.pid) + '.json')
            def final_report():
                if report_path.exists():
                    value = json.loads(report_path.read_text())
                    if any(row['name'] == 'page.done' and row['status'] == 'pass' for row in value['rows']):
                        return value['rows']
                return None
            proof['cases'] = wait(final_report, 280)
            proof['native_exit'] = process.wait(timeout=30)
            assert proof['native_exit'] == 0
            observed = json.loads((state / ('native-reader-receipts-' + str(process.pid) + '.json')).read_text())
            if task06:
                receipt_file=state / ('native-reader-receipts-' + str(process.pid) + '.json')
                network_file=state / ('native-network-observations-' + str(process.pid) + '.json')
                proof['native_receipt_files']=[{'path':str(p),'sha256':digest(p)} for p in (receipt_file,network_file)]
                write(receipt_path,proof)
                proof['native_close_facts'] = task06_assert_closes(proof, observed, json.loads((state / ('native-network-observations-' + str(process.pid) + '.json')).read_text()), reader_required=task06_reader_required(cfg, grant))
                native_picker = [r for r in observed if r['event'] in ('chooseImportSource', 'sourceEntry', 'sourceRead', 'releaseSource')]
                proof['task06_native_picker'] = native_picker
                write(receipt_path, proof)
                if any(step['kind']=='native_picker' for case in cfg['task06_actions']['cases'] for step in case['ui_steps']):
                    assert cfg['task06_native_receipt_expectations'], 'real picker callback receipt contract required'
                for expected in cfg['task06_native_receipt_expectations']:
                    assert isinstance(expected.get('event'),str) and expected['event']
                    assert any(all(row.get(k) == v for k,v in expected.items()) for row in observed), 'actual native picker/transfer callback missing'
            if not task06:
                window = next((row['rows'] for row in observed if row['event'] == 'windowClose'), None)
                explicit = {(row['version_id'], row['session_id']) for row in observed if row['event'] == 'renderSessionClose'}
                opens = {(row['version_id'], row['session_id']) for row in observed if row['event'] == 'renderSessionOpen'}
                http = json.loads((state / ('native-network-observations-' + str(process.pid) + '.json')).read_text())
                closed = set()
                for version, session in opens:
                    close_path = '/api/v1/versions/' + version + '/render-sessions/' + session + '/close'
                    network204 = any(row.get('method') == 'POST' and row.get('path') == close_path and row.get('status') == 204 for row in http)
                    receipt204 = (version, session) in explicit or any(row.get('version_id') == version and row.get('session_id') == session and row.get('status') == 204 for row in (window or []))
                    if network204 and receipt204:
                        closed.add((version, session))
                proof['native_close_facts'] = {'opened': sorted(opens), 'closed': sorted(closed), 'windowClose': window,
                    'windowClose_event_observed': any(row['event'] == 'windowClose' for row in observed)}
                assert opens and isinstance(window, list) and all(row.get('status') == 204 for row in window) and opens == closed
        assert proof['cases'] and all(row['status'] == 'pass' or row['name'] == 'settings.restriction.current-not-auto' and row['status'] == 'not_run' for row in proof['cases'])
        proof['not_run'] = [row for row in proof['cases'] if row['status'] == 'not_run']
        if task06:
            proof['task06_close_facts'] = task06_assert_closes(proof, reader_required=task06_reader_required(cfg, grant))
            write(receipt_path, proof)
        if browser_cli:
            def closed_sessions():
                with lock:
                    events = list(proof['events'])
                if task06:
                    try:
                        return task06_assert_closes(proof, reader_required=task06_reader_required(cfg, grant))
                    except AssertionError:
                        return None
                opens = {(row['version_id'], row['session_id']) for row in events if row['operation'] == 'open' and row['status'] in (200, 201)}
                closes = {(row['version_id'], row['session_id']) for row in events if row['operation'] == 'close' and row['status'] == 204}
                return {'opened': sorted(opens), 'closed': sorted(closes)} if opens == closes and (opens or cfg['probe'].get('reader_required') is False) else None
            proof['browser_close_facts'] = wait(closed_sessions, 10)
        if cfg['probe'].get('cursor_fault'):
            assert control['cursor_attempts'] >= 2, 'real same-cursor explicit retry required'
        actual_invariants_after = [snapshot(spec) for spec in cfg['invariant_reads']]
        proof['invariants_before'], proof['invariants_after'] = snapshots, actual_invariants_after
        write(receipt_path, proof)
        if task06:
            assert actual_invariants_after == [action_fence.expand(s['expected']) for s in cfg['task06_invariant_after']], 'exact current protected DTO oracle mismatch'
        else:
            assert actual_invariants_after == snapshots, 'default/Library/Review/metadata/reference invariant changed'
        configuration_after = get('/api/v1/configuration')
        proof['configuration_revision_before'] = configuration_before['config_revision']
        proof['configuration_revision_after'] = configuration_after['config_revision']
        proof['settings_committed'] = settings_committed
        if settings_committed:
            expected_configuration = json.loads(json.dumps(configuration_before['configuration']))
            expected_configuration['maintenance']['auto_apply']['related_explanation'] = 'propose'
            assert configuration_after['configuration'] == expected_configuration
            assert configuration_after['config_revision'] > configuration_before['config_revision']
        else:
            assert configuration_after == configuration_before
        assert all(digest(path) == sha for path, sha in cfg['frozen_files'].items()), 'source/prepared bytes changed'
        assert inventory(cfg['source_inventory']) == set(cfg['source_inventory']['expected']), 'complete source file set changed'
        assert inventory(cfg['prepared_inventory']) == set(cfg['prepared_inventory']['expected']), 'complete prepared file set changed'
        assert not proof['proxy_errors']
        if action_fence is not None:
            action_fence.finish()
        proof['selected_complete'] = True
    except BaseException as error:
        proof['failure_type'] = type(error).__name__
        frames = traceback.extract_tb(error.__traceback__)
        if frames:
            frame = frames[-1]
            proof['failure_site'] = {'file': frame.filename, 'line': frame.lineno, 'function': frame.name}
    finally:
        release.set(); stopping.set()
        if browser_open:
            try:
                browser(['close'])
                proof['browser_cleanup'] = 'owned CLI close returned; browser daemon PID unknown, no absence claim'
            except BaseException as error:
                proof['cleanup_errors'].append(type(error).__name__)
        if process is not None:
            if process.poll() is None:
                proof['natural_exit_failed'] = True
                process.terminate()
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill(); process.wait(timeout=10)
                proof['selected_complete'] = False
            proof['native_pid_absent'] = absent(process.pid)
        if native_log is not None:
            native_log.close()
        with lock:
            active = list(streams)
        for stream in active:
            try:
                stream.close()
            except BaseException as error:
                proof['cleanup_errors'].append(type(error).__name__)
        if server is not None:
            try:
                server.shutdown(); server.server_close()
            except BaseException as error:
                proof['cleanup_errors'].append(type(error).__name__)
        credential_copy = state / 'native-session'
        if credential_copy.exists():
            credential_copy.unlink(); proof['credential_cleanup'].append('owned native-session removed')
        proof['cursor_retry_attempts'] = control['cursor_attempts']
        proof['complete'] = False
        proof['full_campaign_complete'] = False
        proof['selected_complete'] = proof['selected_complete'] and not proof['cleanup_errors'] and not proof['proxy_errors'] and not proof.get('natural_exit_failed', False)
        write(receipt_path, proof)
    return 0 if proof['selected_complete'] else 1
