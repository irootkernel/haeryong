"""Real lifecycle actions repeat EPIC-004 exclusion and preserve owner records.
Synthetic inputs; no provider/production maintenance/purge qualification.
"""
import json
import uuid
from urllib.parse import urlencode
import pytest
from .test_annotations import create, content
from .test_references import reference_ready
pytestmark = [pytest.mark.e2e, pytest.mark.e2e_system]

def key(): return str(uuid.uuid4())
def plan(product,owner,document,operation):
    if operation=='restore':
        trash=product.data('GET','/api/v1/trash',client=owner)['items']
        row=next((r for r in trash if r['document_id']==document),None)
    else: row=None
    revision=row['revision'] if row else product.data('GET','/api/v1/documents/'+document,client=owner)['revision']
    return product.data('POST',f'/api/v1/documents/{document}/lifecycle-plans',client=owner,body=dict(operation=operation,expected_revision=revision))
def commit(product,owner,p,alias=None):
    return product.data('POST',f"/api/v1/lifecycle-plans/{p['plan_id']}/commit",client=owner,headers={'Idempotency-Key':alias} if alias else {},body=dict(plan_id=p['plan_id'],expected_revision=p['expected_revision'],confirmed=True))
def transition(product,owner,doc,action): return commit(product,owner,plan(product,owner,doc,action))
def test_lifecycle_real_archive_trash_restore_preserves_exact_records_links_assets_and_restart(product,owner,tmp_path):
    target=tmp_path/'target';target.mkdir();raw=b'<h1 id="retry">LifecycleCanary</h1>';(target/'target.html').write_bytes(raw);shared=b'shared lifecycle object';(target/'shared.bin').write_bytes(shared)
    _,_,t=product.import_tree(owner,target);reference_ready(product,owner,t['version_id'])
    source=tmp_path/'source';source.mkdir();(source/'source.html').write_text('<h1 id="origin">Referring document</h1>');(source/'shared.bin').write_bytes(shared)
    metadata=tmp_path/'metadata.json';metadata.write_text(json.dumps({'references':[dict(id=f'ref-{n}',document_id=t['document_id'],version_id=t['version_id'],page_path='target.html',region_id='retry',**{'from':dict(page_path='source.html',region_id='origin')}) for n in range(3)]}))
    _,_,s=product.import_tree(owner,source,extra=('--metadata',str(metadata),'--new-document'));reference_ready(product,owner,s['version_id'])
    note=create(product,owner,t['version_id'],'target.html',context='Saved exact lifecycle context 🌊')
    review_key=key();review=product.data('PUT',f"/api/v1/versions/{t['version_id']}/review",client=owner,headers={'Idempotency-Key':review_key,'If-None-Match':'*'},body=dict(action='complete',state='reviewed'))
    product.data('PUT',f"/api/v1/documents/{t['document_id']}/revisit",client=owner,headers={'Idempotency-Key':key(),'If-None-Match':'*'},body=dict(flag=True))
    # A new immutable version shares bytes but never inherits the old Review/note.
    _,_,new=product.import_tree(owner,target,extra=('--document',t['document_id'],'--base-version',t['version_id']))
    reference_ready(product,owner,new['version_id'])
    assert product.data('GET',f"/api/v1/versions/{new['version_id']}/review",client=owner)['exists'] is False
    assert product.data('GET',f"/api/v1/versions/{new['version_id']}/annotations",client=owner)['items']==[]
    refs=f"/api/v1/versions/{s['version_id']}/references";before=product.data('GET',refs,client=owner);assert before['counts']['edge_count']=='3'
    backlinks=f"/api/v1/versions/{t['version_id']}/backlinks";back_before=product.data('GET',backlinks,client=owner)
    transition(product,owner,t['document_id'],'archive')
    assert product.data('GET',f"/api/v1/versions/{t['version_id']}/review",client=owner)['value']==review['value']
    archived_search=product.data('GET','/api/v1/search?'+urlencode(dict(q='LifecycleCanary',lifecycle='archived',versions='all',limit=1)),client=owner);assert archived_search['items']
    trash=transition(product,owner,t['document_id'],'trash');assert trash['previous_lifecycle']=='archived' and trash['trashed_at']
    for route in [f"/api/v1/versions/{t['version_id']}",f"/api/v1/versions/{t['version_id']}/review",f"/api/v1/versions/{t['version_id']}/review/history",f"/api/v1/documents/{t['document_id']}/revisit",f"/api/v1/annotations/{note['annotation_id']}",f"/api/v1/annotations/{note['annotation_id']}/history",f"/api/v1/annotations/{note['annotation_id']}/context?revision=1",f"/api/v1/operations/{review_key}",backlinks]:
        assert product.request('GET',route,client=owner)[0]==404,route
    for method in ['GET','HEAD']:
        assert product.request(method,f"/api/v1/versions/{t['version_id']}/file?path=target.html",client=owner,raw=True,headers={'Range':'bytes=0-4'})[0]==404
    hidden=product.data('GET',refs+'?limit=1',client=owner);assert hidden['items'][0]['resolution']=='unavailable' and hidden['items'][0]['target'] is None;assert hidden['counts']['edge_count']=='0'
    search=product.data('GET','/api/v1/search?q=LifecycleCanary&lifecycle=all',client=owner)
    assert search['items']==[] and search['total_matches']=='0' and search['next_cursor'] is None and 'LifecycleCanary' not in json.dumps(search['items'])
    cursor=hidden['next_cursor'];rows=hidden['items']
    while cursor:
        batch=product.data('GET',refs+'?'+urlencode(dict(limit=1,cursor=cursor)),client=owner);rows+=batch['items'];cursor=batch['next_cursor']
    assert len(rows)==3 and all(r['resolution']=='unavailable' and r['target'] is None for r in rows)
    if archived_search['next_cursor']:
        status,value,_=product.request('GET','/api/v1/search?'+urlencode(dict(q='LifecycleCanary',lifecycle='archived',versions='all',limit=1,cursor=archived_search['next_cursor'])),client=owner)
        assert status==400 or status==200 and value['data']['items']==[]
    assert product.request('GET',f"/api/v1/versions/{s['version_id']}/file?path=shared.bin",client=owner,raw=True)[1]==shared
    assert (target/'target.html').read_bytes()==raw and (target/'shared.bin').read_bytes()==shared
    # Owner writes preserve the established explicit lifecycle error contract.
    status,error,_=product.request('PUT',f"/api/v1/documents/{t['document_id']}/revisit",client=owner,headers={'Idempotency-Key':key(),'If-None-Match':'*'},body=dict(flag=False));assert status==409 and error['error']['details']['lifecycle']=='trash'
    body=dict(page_path='target.html',region_id=None,page_query='',page_fragment='',**content('must not save'))
    status,error,_=product.request('POST',f"/api/v1/versions/{t['version_id']}/annotations",client=owner,headers={'Idempotency-Key':key()},body=body);assert status==409 and error['error']['code']=='INVALID_TRANSITION'
    second=product.owner('restore session');result=transition(product,second,t['document_id'],'restore');assert result['lifecycle']=='archived' and result['document_id']==t['document_id']
    product.stop();product.start()
    assert product.data('GET',refs,client=second)==before
    assert product.data('GET',backlinks,client=second)==back_before
    assert product.data('GET',f"/api/v1/annotations/{note['annotation_id']}",client=second)['anchor']==note['anchor']
    assert product.data('GET',f"/api/v1/versions/{t['version_id']}/review",client=second)['value']==review['value']
    status,data,_=product.request('GET',f"/api/v1/annotations/{note['annotation_id']}/context?revision=1",client=second,raw=True);assert status==200 and data=='Saved exact lifecycle context 🌊'.encode()
    assert product.data('GET',f"/api/v1/operations/{review_key}",client=second)['state']=='completed'
    assert product.data('GET',f"/api/v1/versions/{new['version_id']}/review",client=second)['exists'] is False
    assert {row['version_id'] for row in product.data('GET',f"/api/v1/documents/{t['document_id']}/versions",client=second)['items']}=={t['version_id'],new['version_id']}
    assert product.request('GET',f"/api/v1/versions/{t['version_id']}/file?path=target.html",client=second,raw=True)[1]==raw
    transition(product,second,t['document_id'],'restore');transition(product,second,t['document_id'],'trash');assert transition(product,second,t['document_id'],'restore')['lifecycle']=='active'
