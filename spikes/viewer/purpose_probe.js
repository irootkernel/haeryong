(async()=>{
 const c=PURPOSE_CORPUS,rows=[];let done=false;
 const check=(name,ok,detail={})=>{rows.push({name,status:ok?"pass":"fail",detail});if(!ok)throw Error(name);};
 const wait=async fn=>{const until=Date.now()+60000;while(Date.now()<until){const value=fn();if(value)return value;await new Promise(r=>setTimeout(r,100));}throw Error("purpose native wait timeout");};
 const report=()=>window.haeryongNativeCall(701101,[{Rows:[...rows,{name:"page.done",status:done?"pass":"pending",detail:{}}]}]);
 const timer=setInterval(()=>void report(),2000);
 const button=name=>[...document.querySelectorAll("button")].find(n=>n.textContent===name);
 const select=(label,value)=>{const el=document.querySelector('select[aria-label="'+label+'"]')??[...document.querySelectorAll("label")].find(n=>n.textContent.startsWith(label))?.querySelector("select");if(!el)throw Error("missing select "+label);Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype,"value").set.call(el,value);el.dispatchEvent(new Event("change",{bubbles:true}));};
 if(c.schema==='haeryong.purpose-authoring-reader/v1'){
  let loaded=null,navigation=null;
  const originalPost=MessagePort.prototype.postMessage;
  MessagePort.prototype.postMessage=function(value,...args){if(value?.type==='reference.navigation')navigation=value;return originalPost.call(this,value,...args);};
  const receive=e=>{if(e.source===document.querySelector('iframe[title="결과 뷰어"]')?.contentWindow&&e.data?.type==='viewer.loaded')loaded=e.data;};
  addEventListener('message',receive);
  const labels={plan:'계획',result_report:'결과 보고',decision_request:'결정 요청',investigation:'조사',explanation:'설명',unclassified:'미분류'};
  const go=async item=>{
   loaded=null;navigation=null;
   history.pushState({haeryongReaderContext:crypto.randomUUID()},'','/documents/'+item.document_id+'/versions/'+item.version_id+'?'+new URLSearchParams({page:item.page_path}));
   dispatchEvent(new PopStateEvent('popstate'));
   await wait(()=>document.querySelector('.version-header .purpose-metadata')?.textContent.includes(labels[item.purpose]));
   const close=button('문맥 닫기');if(close?.checkVisibility())close.click();
   await wait(()=>loaded?.document_id===item.document_id&&loaded.version_id===item.version_id&&loaded.page_path===item.page_path&&navigation?.render_instance_id===loaded.render_instance_id&&navigation.version_id===item.version_id&&navigation.page_path===item.page_path);
   check('authoring.native.exact-frame.'+item.id,true,{document_id:item.document_id,version_id:item.version_id,page_path:item.page_path,render_instance_id:loaded.render_instance_id,scope:'actual FrameReady/channel identity; child content interaction belongs to Chrome'});
  };
  try{
   await wait(()=>document.querySelector('.service-state[data-state="verified"]'));
   check('authoring.native.transport',window.__haeryongNativeTransport==='HAEYONG_NATIVE_TRANSPORT_BOUND');
   const session=await window.haeryongNativeCall(701100,[{Operation:'currentSession',Payload:{}}]);
   check('authoring.native.current-owner',session.ok&&session.value.library_id===c.library_id&&session.value.principal_id===c.principal_id&&session.value.scope.kind==='owner');
   for(const item of c.cases){
    if(item.current){
     history.pushState({},'','/library?'+new URLSearchParams({project_id:c.project_id,document_purpose:item.purpose}));dispatchEvent(new PopStateEvent('popstate'));
     const link=await wait(()=>[...document.querySelectorAll('[data-testid="library-read"]')].find(a=>new URL(a.href).pathname.endsWith('/'+item.version_id)));
     check('authoring.native.current-basis.'+item.id,true,{version_id:item.version_id,purpose:item.purpose});
     link.click();
    }
    await go(item);
    if(item.expect_unreviewed){await wait(()=>document.querySelector('#review-state')?.textContent.includes('미검토'));check('authoring.native.independent-review.'+item.id,true);}
   }
   for(const record of c.personal_records){
    const item=c.cases.find(item=>item.version_id===record.version_id);if(!item)throw Error('old personal case missing');
    await go(item);
    const toggle=document.querySelector('#reader-context-toggle');if(toggle.getAttribute('aria-expanded')!=='true')toggle.click();
    document.querySelector('#reader-notes-tab').click();
    const entry=await wait(()=>[...document.querySelectorAll('#reader-notes-content .note-entry')].find(n=>n.textContent.includes(record.note_body)));
    [...entry.querySelectorAll('button')].find(n=>n.textContent==='저장된 context 읽기').click();
    const context=await wait(()=>document.querySelector('[aria-label="저장된 문맥 전체 텍스트"]'));
    const hash=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',new TextEncoder().encode(context.textContent)))).map(b=>b.toString(16).padStart(2,'0')).join('');
    check('authoring.native.old-context',hash===record.context_sha256,{annotation_id:record.annotation_id,version_id:record.version_id,context_sha256:hash});
    button('context 닫기').click();
    [...entry.querySelectorAll('button')].find(n=>n.textContent==='이력').click();
    await wait(()=>document.querySelector('[aria-label="노트 이력"] .note-entry'));
    check('authoring.native.old-note-history',document.querySelectorAll('[aria-label="노트 이력"] .note-entry').length===record.note_history_count,{annotation_id:record.annotation_id});
   }
   for(const unavailable of c.unavailable){
    const item=c.cases.find(item=>item.version_id===unavailable.source_version_id);if(!item)throw Error('unavailable source case missing');
    await go(item);const toggle=document.querySelector('#reader-context-toggle');if(toggle.getAttribute('aria-expanded')!=='true')toggle.click();
    document.querySelector('#reader-links-tab').click();await wait(()=>document.querySelector('[aria-label="Authored references"]')?.textContent.includes('대상을 사용할 수 없습니다.'));
    check('authoring.native.unavailable-honest',true,{source_version_id:item.version_id,scope:'controlled missing-version supplement, not natural source absence'});
   }
   check('authoring.native.viewport',document.documentElement.scrollWidth<=innerWidth+1,{width:innerWidth,scroll:document.documentElement.scrollWidth});
   check('authoring.native.no-js-owner-token',!Object.keys(localStorage).some(k=>k.includes('owner-session')));
  }catch(error){rows.push({name:'authoring.native.exception',status:'fail',detail:String(error)});}
  done=true;clearInterval(timer);MessagePort.prototype.postMessage=originalPost;removeEventListener('message',receive);await report();return;
 }
 try{
  await wait(()=>document.querySelector('.service-state[data-state="verified"]'));
  check("purpose.native-transport",window.__haeryongNativeTransport==="HAEYONG_NATIVE_TRANSPORT_BOUND");
  await wait(()=>document.querySelector('select[aria-label="문서 목적"]'));
  select("문서 목적","plan");
  await wait(()=>document.querySelectorAll('[data-testid="library-document"]').length===1);
  const row=document.querySelector('[data-testid="library-document"]');
  check("purpose.library-exact",row.dataset.document===c.records.plan.document_id,{document:row.dataset.document});
  check("purpose.historical-current-project",row.textContent.includes("Producing project")&&row.textContent.includes("Renamed project"));
  check("purpose.viewport-library",document.documentElement.scrollWidth<=innerWidth+1,{width:innerWidth,scroll:document.documentElement.scrollWidth});
  button("설명 생성").click();await wait(()=>document.querySelector('dialog[open][aria-label="설명 생성"]'));
  await wait(()=>[...document.querySelectorAll("dialog label")].find(n=>n.textContent.startsWith("대상 문서"))?.querySelector('option[value="'+c.records.plan.document_id+'"]'));
  select("대상 문서",c.records.plan.document_id);
  await wait(()=>document.querySelector('select[aria-label="생성할 문서 목적"]')?.value==="plan");
  select("생성할 문서 목적","result_report");
  check("purpose.generation-inherited-and-edited",document.querySelector('select[aria-label="생성할 문서 목적"]').value==="result_report"&&document.body.textContent.includes("실제 워크플로 승인"));
  check("purpose.viewport-generation",document.documentElement.scrollWidth<=innerWidth+1,{width:innerWidth,scroll:document.documentElement.scrollWidth});
  button("초안 관리").click();
  const choice=await wait(()=>[...document.querySelectorAll(".draft-choice")].find(n=>n.textContent.includes(c.records.draft.draft_id)));
  choice.click();
  const draft=await wait(()=>document.querySelector('[aria-label="선택한 초안"]'));
  await wait(()=>draft.textContent.includes("결정 요청"));
  check("purpose.saved-draft-metadata",draft.textContent.includes("Renamed project")&&draft.textContent.includes("개인 Review"));
  check("purpose.viewport-draft",document.documentElement.scrollWidth<=innerWidth+1,{width:innerWidth,scroll:document.documentElement.scrollWidth});
  button("닫기").click();
  const link=await wait(()=>document.querySelector('[data-testid="library-read"]'));
  check("purpose.visible-read-basis",new URL(link.href).pathname.endsWith("/"+c.records.plan.version_id));
  link.click();
  const header=await wait(()=>document.querySelector(".version-header .purpose-metadata"));
  await wait(()=>header.textContent.includes("Producing project")&&header.textContent.includes("Renamed project"));
  check("purpose.reader-metadata-source",header.textContent.includes("계획")&&header.textContent.includes("Producing project")&&header.textContent.includes("Renamed project")&&document.querySelector(".version-header").textContent.includes("출처 기준"));
  check("purpose.viewport-reader",document.documentElement.scrollWidth<=innerWidth+1,{width:innerWidth,scroll:document.documentElement.scrollWidth,header:header.getBoundingClientRect().toJSON()});
  await wait(()=>{const frame=document.querySelector('iframe[title="결과 뷰어"]');if(!frame?.contentWindow)return false;try{return frame.contentWindow.location.href!=="about:blank";}catch{return true;}});
  check("purpose.no-js-owner-token",!Object.keys(localStorage).some(k=>k.includes("owner-session")));
 }catch(error){rows.push({name:"purpose.probe-exception",status:"fail",detail:String(error)});}
 done=true;clearInterval(timer);await report();
})();
