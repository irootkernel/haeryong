async page=>{
 const c=CONSTANTS,facts=[],check=(v,m)=>{if(!v)throw Error(m);};
 if(c.selection==='reader-metadata')return await readerCorrection(page,c);
 if(c.selection==='authoring-corpus')return await authoringCorpus(page,c);
 async function authoringCorpus(page,c){
  const observed=[],rendered=[],network=[],blocked=[];
  const labels={plan:'계획',result_report:'결과 보고',decision_request:'결정 요청',investigation:'조사',explanation:'설명',unclassified:'미분류'};
  page.on('response',response=>{const path=response.url().split('?')[0].slice(c.endpoint.length);if(response.url().startsWith(c.endpoint+'/api/v1/'))network.push({path,status:response.status(),method:response.request().method()});});
  for(const pattern of ['**/api/v1/generations','**/api/v1/versions/*/questions','**/api/v1/jobs/*/resume']){
   await page.route(pattern,route=>{if(route.request().method()!=='GET'){blocked.push(route.request().url().split('?')[0].slice(c.endpoint.length));return route.abort();}return route.continue();});
  }
  const route=(item,path=item.page_path)=>c.endpoint+'/documents/'+item.document_id+'/versions/'+item.version_id+'?page='+encodeURIComponent(path);
  const closeContext=async()=>{const close=page.getByRole('button',{name:'문맥 닫기',exact:true});if(await close.isVisible())await close.click();};
  const openCase=async item=>{
   await page.goto(route(item));await page.locator('.version-header .purpose-metadata').waitFor();
   await page.waitForFunction(version=>location.pathname.endsWith('/'+version),item.version_id);
   const header=await page.locator('.version-header').innerText();
   check(header.includes(labels[item.purpose]),'exact Reader purpose '+item.id);
   await closeContext();
   const frame=page.frameLocator('iframe[title="결과 뷰어"]');
   await frame.locator('body').waitFor();
   for(const expected of item.required_texts)await frame.getByText(expected,{exact:false}).first().waitFor();
   const images=await frame.locator('img').evaluateAll(async nodes=>{await Promise.all(nodes.map(image=>image.decode().catch(()=>{})));return nodes.map(image=>({source:image.getAttribute('src'),complete:image.complete,natural_width:image.naturalWidth}));});
   check(images.every(image=>image.complete&&image.natural_width>0),'authored nested image delivery '+item.id);
   rendered.push({case_id:item.id,document_id:item.document_id,version_id:item.version_id,page_path:item.page_path,images,rendered_text:await frame.locator('body').innerText()});
   return frame;
  };
  await page.setViewportSize({width:1280,height:900});
  for(const item of c.cases.filter(item=>item.current)){
   await page.goto(c.endpoint+'/library?project_id='+encodeURIComponent(c.project_id)+'&document_purpose='+encodeURIComponent(item.purpose));
   const purpose=page.getByLabel('문서 목적',{exact:true});await purpose.waitFor();check(await purpose.inputValue()===item.purpose,'URL purpose '+item.id);
   const row=page.getByTestId('library-document').filter({has:page.locator('[data-testid="library-read"][href*="/'+item.version_id+'"]')});
   await row.waitFor();const link=row.getByTestId('library-read');
   await link.focus();await page.keyboard.press('Enter');
   await page.locator('.version-header .purpose-metadata').waitFor();
   check(page.url().split('?')[0].endsWith('/'+item.version_id),'keyboard current basis '+item.id);
   const frame=await openCase(item);
   observed.push({case_id:item.id,kind:'current',version_id:item.version_id,page_path:item.page_path,required_texts_observed:item.required_texts.length,header:await page.locator('.version-header .purpose-metadata').innerText()});
   if(item.expect_unreviewed){await page.waitForFunction(()=>document.querySelector('#review-state')?.textContent.includes('미검토'));check(!(await frame.locator('body').innerText()).includes('haeryong.owner-session.v1'),'ordinary content scope');}
  }
  for(const item of c.cases.filter(item=>!item.current)){
   await openCase(item);observed.push({case_id:item.id,kind:'historical',version_id:item.version_id,page_path:item.page_path,required_texts_observed:item.required_texts.length});
  }
  for(const record of c.personal_records){
   const item=c.cases.find(item=>item.version_id===record.version_id);check(item,'old personal version absent from manifest');
   await openCase(item);
   const toggle=page.locator('#reader-context-toggle');if(await toggle.getAttribute('aria-expanded')!=='true')await toggle.click();
   await page.locator('#reader-notes-tab').click();
   const notes=page.getByRole('region',{name:'Notes',exact:true});
   const entry=notes.locator('.note-entry').filter({hasText:record.note_body}).first();await entry.waitFor();
   await entry.getByRole('button',{name:'저장된 context 읽기',exact:true}).click();
   const context=page.getByLabel('저장된 문맥 전체 텍스트',{exact:true});await context.waitFor();
   const digest=await context.evaluate(async node=>Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',new TextEncoder().encode(node.textContent)))).map(b=>b.toString(16).padStart(2,'0')).join(''));
   check(digest===record.context_sha256,'actual full old note context '+record.annotation_id);
   await notes.getByRole('button',{name:'context 닫기',exact:true}).click();
   await entry.getByRole('button',{name:'이력',exact:true}).click();
   const history=notes.getByLabel('노트 이력',{exact:true});await history.waitFor();
   const historyRows=history.locator('.note-entry');await historyRows.first().waitFor();
   while(await historyRows.count()<record.note_history_count){
    const previousCount=await historyRows.count();
    await history.getByRole('button',{name:'이력 더 보기',exact:true}).click();
    await historyRows.nth(previousCount).waitFor();
   }
   check(await historyRows.count()===record.note_history_count,'actual old note history');
   check((await page.locator('#review-state').innerText()).includes(record.review_state==='reviewed'?'검토 완료':record.review_state==='reviewing'?'검토 중':'미검토'),'actual old Review state');
   observed.push({old_version:record.version_id,annotation_id:record.annotation_id,context_sha256:digest,note_history_count:record.note_history_count,review_state:record.review_state});
  }
  for(const unavailable of c.unavailable){
   const item=c.cases.find(item=>item.version_id===unavailable.source_version_id);check(item,'unavailable source case missing');
   await openCase(item);const toggle=page.locator('#reader-context-toggle');if(await toggle.getAttribute('aria-expanded')!=='true')await toggle.click();
   await page.locator('#reader-links-tab').click();
   await page.getByRole('region',{name:'Authored references',exact:true}).getByText('대상을 사용할 수 없습니다.',{exact:true}).waitFor();
   observed.push({unavailable_source:item.version_id,scope:'controlled missing-version supplement; no natural source-absence/model abstention claim'});
  }
  for(const reference of c.references.filter(row=>row.click===true)){
   const item=c.cases.find(item=>item.version_id===reference.source_version_id);check(item,'reference source case missing');
   await openCase({...item,page_path:reference.source_page_path});
   const link=page.frameLocator('iframe[title="결과 뷰어"]').locator('[data-haeryong-reference='+JSON.stringify(reference.reference_id)+']');await link.waitFor();
   await link.focus();await link.press('Enter');
   await page.waitForFunction(expected=>location.pathname.endsWith('/'+expected.target_version_id)&&new URL(location.href).searchParams.get('page')===expected.target_page_path,reference);
   observed.push({reference_id:reference.reference_id,actual_click_target:page.url().slice(c.endpoint.length)});
  }
  check(c.references.some(row=>row.click===true),'at least one declared actual reference click required');
  for(const branch of [c.plan_branch,c.branch]){
   const item=c.cases.find(item=>item.id===branch.case_id);
   await openCase({...item,page_path:branch.page_path});
   const frame=page.frameLocator('iframe[title="결과 뷰어"]');
   await frame.locator(branch.select_selector).selectOption(branch.value);
   await frame.locator(branch.result_selector).getByText(branch.expected_text,{exact:false}).waitFor();
   rendered.push({case_id:branch.case_id,version_id:item.version_id,page_path:branch.page_path,branch_value:branch.value,rendered_text:await frame.locator('body').innerText()});
   observed.push({branch:{case_id:branch.case_id,page_path:branch.page_path,value:branch.value,expected_text:branch.expected_text},scope:'actual illustrative script behavior; no daemon action or semantic certification'});
  }
  for(const navigation of c.page_links){
   const item=c.cases.find(item=>item.id===navigation.case_id);check(item,'ordinary page source missing');
   await openCase({...item,page_path:navigation.page_path});
   await page.frameLocator('iframe[title="결과 뷰어"]').locator(navigation.link_selector).click();
   await page.waitForFunction(path=>new URL(location.href).searchParams.get('page')===path,navigation.target_page_path);
   await page.frameLocator('iframe[title="결과 뷰어"]').getByText(navigation.expected_text,{exact:false}).first().waitFor();
   rendered.push({case_id:item.id,version_id:item.version_id,page_path:navigation.target_page_path,ordinary_navigation:true,rendered_text:await page.frameLocator('iframe[title="결과 뷰어"]').locator('body').innerText()});
   observed.push({ordinary_page_navigation:{case_id:item.id,from:navigation.page_path,to:navigation.target_page_path}});
  }
  await page.screenshot({path:c.work+'/authoring-reader-desktop.png'});
  await page.setViewportSize({width:390,height:844});
  const narrow=c.cases.find(item=>item.current&&item.purpose==='plan');
  await page.goto(c.endpoint+'/library?project_id='+encodeURIComponent(c.project_id)+'&document_purpose=plan');
  const target=page.locator('[data-testid="library-read"][href*="/'+narrow.version_id+'"]');await target.waitFor();await target.scrollIntoViewIfNeeded();const box=await target.boundingBox();check(box,'narrow exact Read bounds');
  const touch=await page.context().newCDPSession(page);await touch.send('Emulation.setTouchEmulationEnabled',{enabled:true});
  await touch.send('Input.dispatchTouchEvent',{type:'touchStart',touchPoints:[{x:box.x+box.width/2,y:box.y+box.height/2}]});await touch.send('Input.dispatchTouchEvent',{type:'touchEnd',touchPoints:[]});await touch.detach();
  await page.locator('.version-header .purpose-metadata').waitFor();check(page.url().split('?')[0].endsWith('/'+narrow.version_id),'narrow touch exact target');
  const geometry=await page.evaluate(()=>({width:innerWidth,client:document.documentElement.clientWidth,scroll:document.documentElement.scrollWidth}));
  check(geometry.scroll<=geometry.width+1,'narrow trusted-host overflow');
  await page.screenshot({path:c.work+'/authoring-reader-narrow.png'});
  check(blocked.length===0,'unexpected generation/question/resume attempt');
  return {selection:'actual-authoring-corpus',runtime:{user_agent:await page.evaluate(()=>navigator.userAgent),browser_version:page.context().browser()?.version()??null},observed,rendered,geometry,network,blocked,providerCalls:0,scope:'actual Chrome content, keyboard and emulated touch; independent semantic worksheet and native observations remain separate'};
 }
 const probe=await page.context().newPage();
 await probe.addInitScript(c=>{
  window.__purposeStreams=[];window.__purposeSettled=0;
  const original=window.fetch;
  window.fetch=async(input,init)=>{
   if(String(input)==='/api/v1/events')return new Response(new ReadableStream({start(s){window.__purposeStreams.push(s);}}),{headers:{'Content-Type':'text/event-stream'}});
   const response=await original(input,init);
   if(String(input).includes('/drafts/'+c.records.draft.draft_id)){
    const json=response.json.bind(response);response.json=async()=>{try{return await json();}finally{window.__purposeSettled++;}};
   }
   return response;
  };
  const operationId=crypto.randomUUID();
  const record={operationId,request:{project_id:c.project,document_id:c.records.plan.document_id,base_version_id:c.records.plan.version_id,intent:'draft',document_purpose:'decision_request',provider_id:'codex',source_selection:{selections:[]}},promptSHA:'0'.repeat(64),promptSize:1,dispatchReady:false,runtimeGeneration:c.runtime,accepted:{operation_id:operationId,job_id:c.records.draft.job_id,draft_id:c.records.draft.draft_id,intent:'draft'}};
  window.__purposeJournalKey='haeryong.generation.v1:'+c.library+':'+c.principal+':'+operationId;
  localStorage.setItem(window.__purposeJournalKey,JSON.stringify(record));window.__purposeJournalOriginal=JSON.stringify(record);
 },c);
 let mode='real',release,held=0,unavailable=0,generationPosts=0;
 await probe.route('**/api/v1/generations',route=>{generationPosts++;return route.abort();});
 await probe.route('**/api/v1/drafts/'+c.records.draft.draft_id,async route=>{
  if(mode==='hidden'){unavailable++;await probe.evaluate(()=>window.__purposeUnavailable=true);return route.fulfill({status:404,json:{error:{code:'NOT_FOUND',message:'controlled current read unavailable'}}});}
  const response=await route.fetch();
  if(mode==='hold'){held++;await new Promise(resolve=>{release=resolve;void probe.evaluate(()=>window.__purposeHeld=true);});}
  return route.fulfill({response});
 });
 const emit=()=>probe.evaluate(()=>{if(!window.__purposeStreams.length)throw Error('SSE not mounted');for(const s of window.__purposeStreams)s.enqueue(new TextEncoder().encode('event: library.invalidated\ndata: {}\n\n'));});
 const snapshot=()=>probe.locator('[data-operation-id] [aria-label="저장된 생성 대상"] dt').filter({hasText:'접수 당시 프로젝트 이름'}).evaluate(n=>n.nextElementSibling.textContent);
 try{
  await probe.goto(c.endpoint+'/library?project_id='+c.project);await probe.getByRole('button',{name:'설명 생성',exact:true}).click();
  const sheet=probe.getByRole('dialog',{name:'설명 생성',exact:true});await sheet.waitFor({state:'visible'});
  await probe.waitForFunction(()=>[...document.querySelectorAll('[data-operation-id] dt')].some(n=>n.textContent==='접수 당시 프로젝트 이름'&&n.nextElementSibling.textContent==='Renamed project'));
  const authorityBefore=await probe.evaluate(()=>{
   const node=document.querySelector('[data-operation-id]'),key=Object.keys(node).find(k=>k.startsWith('__reactFiber$'));let fiber=node[key];
   while(fiber&&!fiber.memoizedProps?.controller)fiber=fiber.return;
   if(!fiber)throw Error('controller unavailable');window.__purposeController=fiber.memoizedProps.controller;
   return {dispatch:JSON.stringify(window.__purposeController.captureDispatchAuthority()),read:window.__purposeController.readGeneration};
  });
  mode='hold';await emit();
  await probe.waitForFunction(()=>[...document.querySelectorAll('[data-operation-id] dt')].some(n=>n.textContent==='접수 당시 프로젝트 이름'&&n.nextElementSibling.textContent.includes('확인 불가')));
  check(await snapshot()!=='Renamed project','saved snapshot retained during refresh');
  await probe.waitForFunction(()=>window.__purposeStreams.length>0);
  await probe.waitForFunction(()=>window.__purposeHeld===true);
  check(held===1&&release,'successor draft GET missing');
  mode='hidden';await probe.evaluate(()=>window.__purposeController.bumpReadGeneration());await emit();
  await probe.waitForFunction(()=>window.__purposeUnavailable===true);
  check(unavailable>0,'unavailable successor missing');
  const settled=await probe.evaluate(()=>window.__purposeSettled);release();release=null;
  await probe.waitForFunction(n=>window.__purposeSettled>n,settled);
  check(await snapshot()!=='Renamed project','late old draft restored protected metadata');
  check(await probe.evaluate(()=>localStorage.getItem(window.__purposeJournalKey)===window.__purposeJournalOriginal),'durable request changed');
  const authorityAfter=await probe.evaluate(()=>({dispatch:JSON.stringify(window.__purposeController.captureDispatchAuthority()),read:window.__purposeController.readGeneration}));
  check(authorityBefore.dispatch===authorityAfter.dispatch&&authorityAfter.read>authorityBefore.read,'same dispatch/read generation scenario missing');
  facts.push('saved metadata loaded, immediately cleared on same-nonce notice, unavailable successor retained, delayed old response rejected; durable original request unchanged');
  mode='real';await emit();
  await probe.waitForFunction(()=>[...document.querySelectorAll('[data-operation-id] dt')].some(n=>n.textContent==='접수 당시 프로젝트 이름'&&n.nextElementSibling.textContent==='Renamed project'));
  await sheet.getByLabel(/^대상 문서/).selectOption(c.records.plan.document_id);
  const purpose=sheet.getByLabel('생성할 문서 목적',{exact:true});
  await probe.waitForFunction(()=>document.querySelector('[aria-label="생성할 문서 목적"]')?.value==='plan');
  await purpose.selectOption('investigation');
  let documentHidden=true,documentReads=0,versionReads=[];
  await probe.route('**/api/v1/documents/'+c.records.plan.document_id,async route=>{
   documentReads++;if(documentHidden)return route.fulfill({status:404,json:{error:{code:'NOT_FOUND',message:'controlled document read unavailable'}}});
   const response=await route.fetch();const reply=await response.json();reply.data.latest_version_id=c.records.revised_report.version_id;
   return route.fulfill({response,json:reply});
  });
  await probe.route('**/api/v1/versions/*',async route=>{versionReads.push(route.request().url());return route.continue();});
  await emit();await probe.waitForFunction(()=>document.querySelector('[aria-label="생성할 문서 목적"]')?.disabled);
  check(await purpose.inputValue()==='investigation','invalidation overwrote explicit purpose');
  check(!(await sheet.innerText()).includes('생성 당시 프로젝트 Producing project'),'prior snapshot retained');
  documentHidden=false;await emit();await probe.waitForFunction(()=>!document.querySelector('[aria-label="생성할 문서 목적"]')?.disabled);
  check(await purpose.inputValue()==='investigation','refresh overwrote explicit purpose');
  check((await sheet.innerText()).includes('선택한 발행 기준: '+c.records.plan.version_id),'refresh retargeted captured base');
  check(versionReads.some(url=>url.endsWith(c.records.plan.version_id))&&!versionReads.some(url=>url.endsWith(c.records.revised_report.version_id)),'wrong exact version read');
  facts.push('prior metadata clears on unavailable read; explicit purpose survives; changed latest cannot retarget captured base');
  const geometry=[];
  for(const width of [1280,390]){await probe.setViewportSize({width,height:900});await probe.screenshot({path:c.work+'/saved-metadata-'+width+'.png'});geometry.push(await probe.evaluate(()=>({width:innerWidth,document:document.documentElement.scrollWidth})));check(geometry.at(-1).document<=width+1,'metadata narrow overflow');}
  check(generationPosts===0,'unexpected generation submission');
  return {facts,geometry,held,unavailable,documentReads,sameDispatchNonce:true,readGenerationAdvanced:true,lateResponseActuallySettled:true,generationPosts,journalFixture:true};
 }finally{if(release)release();await probe.close();}
 async function readerCorrection(page,c){
  const facts=[],screenshots=[],check=(v,m)=>{if(!v)throw Error(m);};
  const field=(root,label)=>root.locator('dt').filter({hasText:new RegExp('^'+label+'$')});
  const value=(root,label)=>field(root,label).evaluate(n=>n.nextElementSibling.textContent);
  const waitValue=(p,scope,label,expected)=>p.waitForFunction(({scope,label,expected})=>[...document.querySelectorAll(scope+' dt')].some(n=>n.textContent===label&&n.nextElementSibling.textContent.startsWith(expected)),{scope,label,expected},{timeout:30000});
  const captureController=p=>p.evaluate(()=>{
   const node=document.querySelector('dialog[open]')??document.querySelector('.reader');
   const key=Object.keys(node).find(k=>k.startsWith('__reactFiber$'));let fiber=node[key];
   while(fiber&&!fiber.memoizedProps?.controller)fiber=fiber.return;
   if(!fiber)throw Error('controller unavailable');
   window.__metadataController=fiber.memoizedProps.controller;return true;
  });
  const rename=(p,name)=>p.evaluate(async({project,name})=>{
   const client=window.__metadataController.client;
   const view=await client.configurationView();
   const plan=await client.configurationPlan({scope:{kind:'project',project_id:project},expected_config_revision:view.config_revision,changes:{name}},crypto.randomUUID());
   await client.configurationPlanCommit(plan.plan_id,{expected_config_revision:plan.base_config_revision,confirmed:true},crypto.randomUUID());
   return true;
  },{project:c.project,name});
  const init=async(p,journal=false)=>p.addInitScript(({c,journal})=>{
   window.__projectSettled=0;window.__draftSettled=0;
   const original=window.fetch;
   window.fetch=async(input,init)=>{
    const response=await original(input,init),path=String(input).split('?')[0];
    const isProject=path.endsWith('/api/v1/projects'),isDraft=path.endsWith('/api/v1/drafts/'+c.records.draft.draft_id);
    if(isProject||isDraft){const json=response.json.bind(response);response.json=async()=>{try{return await json();}finally{if(isProject)window.__projectSettled++;if(isDraft)window.__draftSettled++;}};}
    return response;
   };
   if(journal&&window===window.top){
    const prefix='haeryong.generation.v1:'+c.library+':'+c.principal+':';
    for(const key of Object.keys(localStorage))if(key.startsWith(prefix))localStorage.removeItem(key);
    const operationId=crypto.randomUUID(),record={operationId,request:{project_id:c.project,document_id:c.records.plan.document_id,base_version_id:c.records.plan.version_id,intent:'draft',document_purpose:'decision_request',provider_id:'codex',source_selection:{selections:[]}},promptSHA:'0'.repeat(64),promptSize:1,dispatchReady:false,runtimeGeneration:c.runtime,accepted:{operation_id:operationId,job_id:c.records.draft.job_id,draft_id:c.records.draft.draft_id,intent:'draft'}};
    window.__metadataJournalKey=prefix+operationId;window.__metadataJournalOriginal=JSON.stringify(record);localStorage.setItem(window.__metadataJournalKey,window.__metadataJournalOriginal);
   }
  },{c,journal});
  const screenshot=async(p,label)=>{
   const geometry=[];
   for(const width of [1280,390]){
    await p.setViewportSize({width,height:900});
    const path=c.work+'/'+label+'-'+width+'.png';await p.screenshot({path});screenshots.push(path);
    const size=await p.evaluate(()=>({width:innerWidth,scroll:document.documentElement.scrollWidth}));
    check(size.scroll<=size.width+1,label+' overflow');geometry.push(size);
   }
   return geometry;
  };
  const readerURL=record=>c.endpoint+'/documents/'+record.document_id+'/versions/'+record.version_id+'?page=overview.html';
  let generationPosts=0;
  const mounted=await page.context().newPage();await init(mounted);
  const failedRequests=[];mounted.on('response',response=>{if(response.status()>=400&&response.url().includes('/api/v1/'))failedRequests.push({path:response.url().split('?')[0],status:response.status(),method:response.request().method()});});
  await mounted.route('**/api/v1/generations',route=>{generationPosts++;return route.abort();});
  let projectMode='real',releaseProject,heldProjects=0,failedProjects=0,phase='initial current project';
  try{
   await mounted.goto(readerURL(c.records.plan));
   await waitValue(mounted,'.version-header .purpose-metadata','현재 프로젝트','Renamed project');
   phase='initial Review';await mounted.locator('#review-start').waitFor();
   phase='initial renderer';await mounted.waitForFunction(()=>{const f=document.querySelector('iframe[title="결과 뷰어"]');if(!f?.contentWindow)return false;try{return f.contentWindow.location.href!=='about:blank';}catch{return true;}});
   await captureController(mounted);
   await mounted.evaluate(()=>{
    window.__readerNode=document.querySelector('.reader');window.__readerFrame=document.querySelector('iframe[title="결과 뷰어"]');
    window.__readerURL=location.href;window.__readerNonce=JSON.stringify(window.__metadataController.captureDispatchAuthority());
    window.__readerReview=document.querySelector('#review-state').textContent;
   });
   // No route, focus, navigation, read-generation trigger or synthetic event
   // rescues this FIRST assertion: the real committed rename must propagate.
   phase='production mounted rename';await rename(mounted,'Mounted rename');
   await waitValue(mounted,'.version-header .purpose-metadata','현재 프로젝트','Mounted rename');
   check(await value(mounted.locator('.version-header .purpose-metadata'),'생성 당시 프로젝트 이름')==='Producing project','rename rewrote immutable snapshot');
   facts.push({name:'production same-ID rename updates already-mounted Reader',trigger:'actual configuration plan/commit and production invalidation',manualInvalidation:false});
   await mounted.route('**/api/v1/projects**',async route=>{
    if(!route.request().url().split('?')[0].endsWith('/api/v1/projects'))return route.continue();
    if(projectMode==='unavailable'){failedProjects++;return route.fulfill({status:500,json:{error:{code:'INTERNAL_ERROR',message:'controlled current project lookup unavailable'}}});}
    const response=await route.fetch();
    if(projectMode==='hold'){projectMode='real';heldProjects++;await new Promise(resolve=>{releaseProject=resolve;void mounted.evaluate(()=>window.__projectHeld=true);});}
    return route.fulfill({response});
   });
   phase='held project lookup';projectMode='hold';await mounted.evaluate(()=>window.__metadataController.bumpReadGeneration());
   await mounted.waitForFunction(()=>window.__projectHeld===true);
   phase='successor production rename';await rename(mounted,'Successor rename');
   await waitValue(mounted,'.version-header .purpose-metadata','현재 프로젝트','Successor rename');
   const settled=await mounted.evaluate(()=>window.__projectSettled);releaseProject();releaseProject=null;
   await mounted.waitForFunction(n=>window.__projectSettled>n,settled);
   check((await value(mounted.locator('.version-header .purpose-metadata'),'현재 프로젝트')).startsWith('Successor rename'),'held old name restored');
   phase='lookup unavailable';projectMode='unavailable';await mounted.evaluate(()=>window.__metadataController.bumpReadGeneration());
   await mounted.getByRole('alert').filter({hasText:'문서 정보를 불러오지 못했습니다'}).waitFor();
   await waitValue(mounted,'.version-header .purpose-metadata','현재 프로젝트','이름 확인 불가');
   check(await value(mounted.locator('.version-header .purpose-metadata'),'생성 당시 프로젝트 이름')==='Producing project','failed lookup changed snapshot');
   const unavailableGeometry=await screenshot(mounted,'reader-project-unavailable');
   projectMode='real';await mounted.evaluate(()=>window.__metadataController.bumpReadGeneration());
   await waitValue(mounted,'.version-header .purpose-metadata','현재 프로젝트','Successor rename');
   const identities=await mounted.evaluate(()=>({reader:window.__readerNode===document.querySelector('.reader'),iframe:window.__readerFrame===document.querySelector('iframe[title="결과 뷰어"]'),url:window.__readerURL===location.href,dispatch:window.__readerNonce===JSON.stringify(window.__metadataController.captureDispatchAuthority()),review:window.__readerReview===document.querySelector('#review-state').textContent}));
   check(Object.values(identities).every(Boolean),'rename/fault remounted or retargeted Reader');
   check((await mounted.locator('.version-header').innerText()).includes('출처 기준'),'source basis lost');
   const geometry=await screenshot(mounted,'reader-mounted-rename');
   facts.push({name:'controlled held old project response and lookup500',heldProjects,failedProjects,oldJSONActuallySettled:true,identities,geometry,unavailableGeometry,trigger:'labelled controller.bumpReadGeneration; successor rename is actual configuration commit'});
  }catch(error){
   await mounted.screenshot({path:c.work+'/reader-correction-failure.png'});
   const diagnostic=await mounted.evaluate(()=>({url:location.href,header:document.querySelector('.version-header')?.innerText,alerts:[...document.querySelectorAll('[role="alert"]')].map(n=>n.textContent),frames:[...document.querySelectorAll('iframe')].map(f=>{let location;try{location=f.contentWindow.location.href;}catch{location='cross-origin';}return {title:f.title,src:f.getAttribute('src'),location};})}));
   return {failed:true,phase,error:String(error),diagnostic,facts,failedRequests:failedRequests.slice(-10),screenshots};
  }finally{if(releaseProject)releaseProject();await mounted.close();}
  const matrix=[];
  for(const kind of ['absent','false','metadata-only','legacy']){
   const p=await page.context().newPage();await init(p,true);
   let enabled=kind!=='absent'&&kind!=='false',draftReads=0,releaseDraft,holdDraft=false,stage='Reader';
   const legacy=kind==='legacy';
   await p.route('**/api/v1/generations',route=>{generationPosts++;return route.abort();});
   await p.route('**/api/v1/capabilities',async route=>{
    const response=await route.fetch(),reply=await response.json();
    if(kind==='absent')delete reply.data.features.document_purpose;else reply.data.features.document_purpose=enabled;
    reply.data.features.purpose_discovery=false;
    return route.fulfill({response,json:reply});
   });
   const omit=value=>{if(!value||typeof value!=='object')return;if(Array.isArray(value)){value.forEach(omit);return;}delete value.document_purpose;delete value.project_name_snapshot;for(const key of ['data','items'])if(value[key])omit(value[key]);};
   await p.route('**/api/v1/versions/'+c.records.plan.version_id,async route=>{
    const response=await route.fetch();if(!legacy&&kind!=='absent')return route.fulfill({response});
    const reply=await response.json();omit(reply);return route.fulfill({response,json:reply});
   });
   await p.route('**/api/v1/drafts**',async route=>{
    if(route.request().method()!=='GET')return route.continue();
    const path=route.request().url().split('?')[0],base='/api/v1/drafts',exact=path.endsWith(base+'/'+c.records.draft.draft_id);
    if(!exact&&!path.endsWith(base)&&!path.endsWith(base+'/'+c.records.draft.draft_id+'/history'))return route.continue();
    if(exact)draftReads++;
    const response=await route.fetch();let reply;
    if(legacy||kind==='absent'){reply=await response.json();omit(reply);}
    if(exact&&holdDraft){holdDraft=false;await new Promise(resolve=>{releaseDraft=resolve;void p.evaluate(()=>window.__draftHeld=true);});}
    return route.fulfill(reply?{response,json:reply}:{response});
   });
   try{
    await p.goto(readerURL(c.records.plan));
    await p.locator('.version-header').waitFor();await p.locator('#review-start').waitFor();
    if(enabled){await p.locator('.version-header .purpose-metadata').waitFor();await waitValue(p,'.version-header .purpose-metadata','문서 목적',legacy?'미분류':'계획');}
    else{await p.waitForFunction(()=>document.querySelector('.version-header')?.textContent.includes('버전 #'));check(await p.locator('.version-header .purpose-metadata').count()===0,kind+' Reader asserted unsupported metadata');}
    check((await p.locator('.version-header').innerText()).includes('출처 기준'),'ordinary Reader/source lost');
    const readerGeometry=await screenshot(p,'metadata-'+kind+'-reader');
    if(kind==='metadata-only'){
     await p.goto(readerURL(c.records.unclassified));await waitValue(p,'.version-header .purpose-metadata','문서 목적','미분류');
     check(await value(p.locator('.version-header .purpose-metadata'),'생성 당시 프로젝트 이름')==='Producing project','real unclassified snapshot lost');
    }
    stage='saved request';await p.goto(c.endpoint+'/library?project_id='+c.project);
    await p.getByRole('button',{name:'설명 생성',exact:true}).waitFor();
    check(await p.getByLabel('문서 목적',{exact:true}).count()===0,'discovery false exposed selector');
    await p.getByRole('button',{name:'설명 생성',exact:true}).click();
    const sheet=p.getByRole('dialog',{name:'설명 생성',exact:true});await sheet.waitFor({state:'visible'});
    const saved=sheet.locator('[data-operation-id]');await saved.waitFor();
    const serverFields=()=>saved.locator('dt').filter({hasText:/^(접수 당시 프로젝트 이름|접수된 초안 목적)$/});
    if(enabled){await waitValue(p,'[data-operation-id]','접수된 초안 목적',legacy?'미분류':'결정 요청');await waitValue(p,'[data-operation-id]','접수 당시 프로젝트 이름',legacy?'기록 없음':'Renamed project');}
    else{check(await serverFields().count()===0,kind+' saved server metadata exposed');check(draftReads===0,'unsupported saved metadata triggered draft read');}
    check(await value(saved,'요청한 문서 목적')==='결정 요청','client requested purpose changed');
    check(await p.evaluate(()=>localStorage.getItem(window.__metadataJournalKey)===window.__metadataJournalOriginal),'durable request changed');
    let retiredLateRead=false;
    if(kind==='metadata-only'){
     await captureController(p);holdDraft=true;
     await p.evaluate(()=>window.__metadataController.bumpReadGeneration());await p.waitForFunction(()=>window.__draftHeld===true);
     enabled=false;await p.evaluate(()=>window.__metadataController.recheck(true));
     await p.waitForFunction(()=>![...document.querySelectorAll('[data-operation-id] dt')].some(n=>n.textContent==='접수된 초안 목적'));
     const settled=await p.evaluate(()=>window.__draftSettled);releaseDraft();releaseDraft=null;
     await p.waitForFunction(n=>window.__draftSettled>n,settled);
     check(await serverFields().count()===0,'retired metadata request restored disabled fields');
     enabled=true;await p.evaluate(()=>window.__metadataController.recheck(true));
     await waitValue(p,'[data-operation-id]','접수된 초안 목적','결정 요청');retiredLateRead=true;
    }
    const savedGeometry=await screenshot(p,'metadata-'+kind+'-saved');
    stage='draft list/detail/history';await sheet.getByRole('button',{name:'초안 관리',exact:true}).click();
    const choice=sheet.locator('.draft-choice').filter({hasText:c.records.draft.draft_id});await choice.waitFor();
    const choiceText=await choice.innerText();
    check(enabled?choiceText.includes(legacy?'미분류':'결정 요청'):!choiceText.includes('결정 요청')&&!choiceText.includes('미분류'),'draft list metadata condition mismatch');
    await choice.click();
    const selected=sheet.getByRole('region',{name:'선택한 초안',exact:true});await selected.waitFor();
    if(enabled){await selected.locator('.purpose-metadata').waitFor();check(await value(selected.locator('.purpose-metadata'),'문서 목적')===(legacy?'미분류':'결정 요청'),'selected draft classification mismatch');}
    else check(await selected.locator('.purpose-metadata').count()===0,'unsupported selected draft metadata exposed');
    await selected.getByRole('button',{name:'초안 이력',exact:true}).click();
    await selected.getByText('#1',{exact:false}).waitFor();
    const historyText=await selected.locator('ul').last().innerText();
    check(enabled?historyText.includes(legacy?'미분류':'결정 요청')&&historyText.includes(legacy?'기록 없음':'Renamed project'):!historyText.includes('생성 당시 프로젝트')&&!historyText.includes('결정 요청')&&!historyText.includes('미분류'),'draft history metadata condition mismatch');
    stage='ordinary draft files/Preview/actions';await selected.getByRole('button',{name:'후보 파일 확인',exact:true}).click();
    const preview=selected.getByRole('button',{name:'격리된 페이지 미리보기',exact:true});await preview.waitFor();await preview.click();
    await selected.locator('iframe[title="미게시 초안"]').waitFor();
    await selected.getByRole('button',{name:'미리보기 닫기',exact:true}).click();await selected.locator('iframe[title="미게시 초안"]').waitFor({state:'detached'});
    check(await selected.getByRole('button',{name:'저장된 기준으로 발행',exact:true}).isEnabled(),'ordinary publish disabled');
    check(await selected.getByRole('button',{name:'초안 거부',exact:true}).isEnabled(),'ordinary reject disabled');
    const draftGeometry=await screenshot(p,'metadata-'+kind+'-draft');
    check(await p.evaluate(()=>localStorage.getItem(window.__metadataJournalKey)===window.__metadataJournalOriginal),'draft reads changed durable original');
    matrix.push({kind,readerGeometry,savedGeometry,draftGeometry,retiredLateRead,ordinaryReader:true,actualDraftFilesAndPreview:true,publishRejectEnabled:true,clientRequestUnchanged:true,source:legacy?'labelled optional-field omission':kind==='absent'?'labelled compatible capability/metadata omission':kind==='false'?'labelled false capability with actual returned fields':'actual metadata with labelled discovery false'});
   }catch(error){
    await p.screenshot({path:c.work+'/metadata-'+kind+'-failure.png'});
    const diagnostic=await p.evaluate(()=>({url:location.href,header:document.querySelector('.version-header')?.innerText,dialogs:[...document.querySelectorAll('dialog[open]')].map(n=>n.innerText.slice(0,1800)),alerts:[...document.querySelectorAll('[role="alert"]')].map(n=>n.textContent)}));
    return {failed:true,phase:kind+' '+stage,error:String(error),diagnostic,facts,matrix,screenshots,generationPosts};
   }finally{if(releaseDraft)releaseDraft();await p.close();}
  }
  check(generationPosts===0,'unexpected generation POST');
  return {facts,matrix,screenshots,generationPosts,providerCalls:0,realUnclassified:matrix.some(x=>x.kind==='metadata-only'),controlledScope:'Project hold/500, metadata capabilities/omission and seeded client journal are labelled controls; first mounted rename uses actual configuration and production invalidation.'};
 }

}
