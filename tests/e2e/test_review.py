"""T-005-01-01..03, X11: explicit directory Review through production CLI/HTTP."""
import uuid
import pytest

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def imported(product, owner, tmp_path):
    source = tmp_path / 'directory'
    source.mkdir()
    (source / 'first.html').write_text('<h1>First</h1><a href="second.html">Second</a>')
    (source / 'second.html').write_text('<h1>Second</h1>')
    _, _, published = product.import_tree(owner, source, extra=('--new-document',))
    for _ in range(2):
        _, _, published = product.import_tree(owner, source, extra=('--document', published['document_id'], '--base-version', published['version_id']))
    assert product.data('GET', '/api/v1/versions/' + published['version_id'], client=owner)['sequence'] == 3
    return source, published


def test_review_directory_versions_history_CLI_and_stale_concurrent_state(product, owner, tmp_path):
    source, v3 = imported(product, owner, tmp_path)
    route = '/api/v1/versions/' + v3['version_id'] + '/review'
    absent = product.cli(['review', 'show', '--version', v3['version_id']], client=owner)['data']
    assert absent == dict(version_id=v3['version_id'], exists=False, value=dict(state='unreviewed', reviewed_at=None), revision=None, etag=None, page_position_url=None, required_precondition='if_none_match_star')
    for page in ['first.html', 'second.html']:
        product.data('GET', '/api/v1/versions/' + v3['version_id'] + '/render-bootstrap?page_path=' + page, client=owner)
        product.data('PUT', '/api/v1/versions/' + v3['version_id'] + '/page-position?page=' + page, client=owner, body=dict(page_query='', page_fragment='', position=dict(top=900)), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-None-Match': '*'})
    assert product.data('GET', route, client=owner) == absent
    key = str(uuid.uuid4())
    saved = product.cli(['review', 'set', '--version', v3['version_id'], '--action', 'complete', '--if-none-match', '*', '--operation-id', key], client=owner)['data']
    reviewed = saved['result']
    assert reviewed['operation_id'] == key
    assert reviewed['value']['state'] == 'reviewed' and reviewed['value']['reviewed_at']
    assert product.data('PUT', route, client=owner, body=dict(action='complete', state='reviewed'), headers={'Idempotency-Key': key, 'If-None-Match': '*'}) == reviewed
    # A second device's pre-existing observation cannot erase the completion.
    second = product.owner('second Review device')
    status, error, _ = product.request('PUT', route, client=second, body=dict(action='start', state='reviewing'), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-None-Match': '*'})
    assert status == 412 and error['error']['details'] == dict(revision=reviewed['revision'], etag=reviewed['etag'])
    product.cli(['review', 'set', '--version', v3['version_id'], '--action', 'clear', '--if-match', '"stale"'], client=second, code=4)
    history = product.cli(['review', 'history', '--version', v3['version_id']], client=owner)['data']
    assert len(history['items']) == 1 and history['items'][0]['operation_id'] == key
    (source / 'first.html').write_text('<h1>New version</h1>')
    _, _, v4 = product.import_tree(owner, source, extra=('--document', v3['document_id'], '--base-version', v3['version_id']))
    newroute = '/api/v1/versions/' + v4['version_id'] + '/review'
    product.stop(); product.start()
    assert product.data('GET', route, client=owner) == {k: v for k, v in reviewed.items() if k != 'operation_id'}
    assert product.data('GET', newroute, client=owner)['value'] == dict(state='unreviewed', reviewed_at=None)
    summary = product.data('GET', '/api/v1/documents/' + v3['document_id'], client=owner)
    assert summary['review_state'] == 'unreviewed' and summary['last_reviewed_version_id'] == v3['version_id'] and summary['updated_since_review'] is True
    updated = product.data('GET', '/api/v1/documents?review=updated_since_review&limit=1', client=owner)
    assert updated['items'][0]['document_id'] == v3['document_id']
    reopened = product.data('PUT', route, client=owner, body=dict(action='reopen', state='reviewing'), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-Match': reviewed['etag']})
    assert reopened['value']['reviewed_at'] is None
    continuing = product.data('GET', '/api/v1/documents?review=reviewing', client=owner)
    assert continuing['items'][0]['continue_review_version_id'] == v3['version_id']
    assert continuing['items'][0]['latest_version_id'] == v4['version_id']
    latest_done = product.data('PUT', newroute, client=owner, body=dict(action='complete', state='reviewed'), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-None-Match': '*'})
    old_done = product.data('PUT', route, client=owner, body=dict(action='complete', state='reviewed'), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-Match': reopened['etag']})
    summary = product.data('GET', '/api/v1/documents/' + v3['document_id'], client=owner)
    assert summary['last_reviewed_version_id'] == v3['version_id'] and summary['updated_since_review'] is True
    product.data('PUT', route, client=owner, body=dict(action='clear', state='unreviewed'), headers={'Idempotency-Key': str(uuid.uuid4()), 'If-Match': old_done['etag']})
    summary = product.data('GET', '/api/v1/documents/' + v3['document_id'], client=owner)
    assert summary['last_reviewed_version_id'] == v4['version_id'] and summary['updated_since_review'] is False
    assert product.data('GET', newroute, client=owner) == {k: v for k, v in latest_done.items() if k != 'operation_id'}
