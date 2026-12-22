"""T-005-02 exact anchors/CAS, X19/C07 and B-1 through public production boundaries."""
import hashlib
import uuid
import pytest

pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]


def key():
    return str(uuid.uuid4())


def content(text='note', context=None):
    return dict(body=text, body_ref=None, selected_text='selected fallback', context=context, context_ref=None)


def create(product, owner, version, page, region=None, **kwargs):
    return product.data('POST', f'/api/v1/versions/{version}/annotations', client=owner,
                        headers={'Idempotency-Key': key()}, body=dict(page_path=page, region_id=region,
                        page_query='scenario=+%2F' if page else '', page_fragment='part' if page else '', **content(**kwargs)))


def setup_notes(product, owner, tmp_path):
    source = tmp_path / 'notes-input'
    source.mkdir()
    for page in ['a.html', 'b.html']:
        (source / page).write_text('<h1 id="retry">same page-local region</h1>')
    (source / 'no-regions.html').write_text('<h1>Plain page</h1>')
    _, _, published = product.import_tree(owner, source, extra=('--new-document',))
    return source, published


def context_bytes(product, client, note, revision, expected):
    status, raw, headers = product.request('GET', f"/api/v1/annotations/{note}/context?revision={revision}", client=client, raw=True)
    assert status == 200 and raw == expected
    headers = {k.lower(): v for k, v in headers.items()}
    assert headers['etag'] == '"sha256-' + hashlib.sha256(raw).hexdigest() + '"'
    assert headers['content-length'] == str(len(raw))
    assert headers['content-type'] in {'text/plain', 'application/json'}


def test_exact_notes_restart_new_versions_explicit_reattach_history_and_context_recovery(product, owner, tmp_path):
    source, old = setup_notes(product, owner, tmp_path)
    a = create(product, owner, old['version_id'], 'a.html', 'retry', context='old context 🌊')
    b = create(product, owner, old['version_id'], 'b.html', 'retry')
    plain = create(product, owner, old['version_id'], 'no-regions.html')
    whole = create(product, owner, old['version_id'], None)
    assert a['anchor']['page_path'] == 'a.html' and b['anchor']['page_path'] == 'b.html'
    assert a['resolution']['status'] == 'unresolved'  # best-effort DOM ID is not authored region metadata
    assert plain['anchor']['region_id'] is None and whole['anchor']['page_path'] is None
    (source / 'a.html').write_text('<h1>Changed ambiguous region structure</h1>')
    _, _, new = product.import_tree(owner, source, extra=('--document', old['document_id'], '--base-version', old['version_id']))
    assert product.data('GET', f"/api/v1/versions/{new['version_id']}/annotations", client=owner)['items'] == []
    destination = dict(version_id=new['version_id'], page_path='a.html', region_id='retry', page_query='', page_fragment='')
    route = '/api/v1/annotations/' + a['annotation_id']
    reattach = dict(action='reattach', anchor=destination, selected_text=None, context='new context', context_ref=None)
    status, _, _ = product.request('PATCH', route, client=owner, headers={'Idempotency-Key': key(), 'If-Match': a['etag']}, body=reattach)
    assert status == 400
    destination['region_id'] = None  # explicit owner page-level fallback
    moved = product.data('PATCH', route, client=owner, headers={'Idempotency-Key': key(), 'If-Match': a['etag']}, body=reattach)
    assert moved['original_anchor'] == a['anchor'] and moved['anchor'] == destination and moved['body'] == a['body']
    assert moved['context_ref'] != a['context_ref']
    second = product.owner('context recovery owner')
    context_bytes(product, second, a['annotation_id'], 1, 'old context 🌊'.encode())
    context_bytes(product, second, a['annotation_id'], 2, b'new context')
    product.stop(); product.start()
    product.data('DELETE', '/api/v1/sessions/' + owner['session']['session_id'], client=second)
    context_bytes(product, second, a['annotation_id'], 1, 'old context 🌊'.encode())
    context_bytes(product, second, a['annotation_id'], 2, b'new context')
    status, _, _ = product.request('GET', route + '/context?revision=1', client=owner, raw=True)
    assert status == 401
    history = product.data('GET', route + '/history', client=second)['items']
    assert [row['action'] for row in history] == ['create', 'reattach']
    assert history[0]['anchor'] == a['anchor'] and history[0]['body'] == 'note'
    product.data('DELETE', route, client=second, headers={'Idempotency-Key': key(), 'If-Match': moved['etag']})
    tombstone = product.data('GET', route, client=second)
    assert tombstone['deleted_at'] and tombstone['body'] is None and tombstone['context_ref'] is None
    context_bytes(product, second, a['annotation_id'], 1, 'old context 🌊'.encode())
    assert product.request('GET', route + '/context?revision=3', client=second)[0] == 404
    assert product.request('GET', route + '/context?revision=999', client=second)[0] == 404
    assert product.data('GET', f"/api/v1/versions/{old['version_id']}/review", client=second)['exists'] is False
