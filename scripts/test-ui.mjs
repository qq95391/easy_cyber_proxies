// Pure local DOM/timer/API fixtures: no browser dependency or network access.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const html=readFileSync('internal/monitor/assets/index.html','utf8');
const scripts=[...html.matchAll(/<script(?:\s[^>]*)?>([\s\S]*?)<\/script>/g)].map(m=>m[1]);
for (const script of scripts) new vm.Script(script);

async function fixture() {
  const elements=new Map(),listeners=new Map(),timers=new Map(),intervals=new Map(),storage=new Map(); let nextID=0;
  const document={hidden:false,activeElement:null,contains:()=>true,addEventListener:(type,fn)=>listeners.set(type,fn),querySelectorAll:()=>[],querySelector:()=>element('fake-nav'),body:{classList:{contains:()=>false,toggle:()=>{}}},createElement:tag=>({tag,textContent:'',innerHTML:'',value:'',checked:false,disabled:false,style:{},dataset:{},classList:{add(){},remove(){},contains:()=>false,toggle(){}},appendChild(child){if(child&&child.textContent)this.innerHTML+=child.textContent;},setAttribute(){},addEventListener(){},focus(){},remove(){}})};
  function element(id) {
    if(!elements.has(id)) {
      const classes=new Set(id==='dashboardTab'?['active']:[]);
      const el={id,value:'',textContent:'',innerHTML:'',hidden:false,style:{},dataset:{},checked:false,disabled:false,scrollTop:0,scrollHeight:10,options:[],classList:{contains:c=>classes.has(c),add:c=>classes.add(c),remove:c=>classes.delete(c),toggle(c,on){on?classes.add(c):classes.delete(c);}},addEventListener(){},setAttribute(){},removeAttribute(){},getClientRects:()=>[1],focus:()=>document.activeElement=el,querySelector:()=>element('fake-input'),querySelectorAll:()=>[],remove(){},appendChild(child){if(child&&child.textContent)this.innerHTML+=child.textContent;},replaceChildren(){this.innerHTML='';},add(opt){this.options.push(opt);}};
      elements.set(id,el);
    }
    return elements.get(id);
  }
  document.getElementById=element; document.documentElement=element('root');
  element('nodeStatusFilter').value='all'; element('nodeSort').value='default';
  const context={document,Response,AbortController,ReadableStream,TextDecoder,URL,Uint32Array,crypto:globalThis.crypto,console,navigator:{},Option:class{constructor(text,value){this.textContent=text;this.value=value;this.dataset={};}remove(){}},localStorage:{getItem:k=>storage.get(k)??null,setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)},setTimeout:(fn,ms)=>{const id=++nextID;timers.set(id,{fn,ms});return id;},clearTimeout:id=>timers.delete(id),setInterval:(fn,ms)=>{const id=++nextID;intervals.set(id,{fn,ms});return id;},clearInterval:id=>intervals.delete(id),addEventListener:(type,fn)=>listeners.set(type,fn),matchMedia:()=>({matches:false,addEventListener(){}}),getComputedStyle:()=>({getPropertyValue:()=> '#fff'}),confirm:()=>true,fetch:async path=>new Response(JSON.stringify(path==='/api/auth'?{no_password:true,authenticated:true}:{nodes:[]}),{headers:{'Content-Type':'application/json'}}),EventSource:class{static opened=[];constructor(url){this.url=url;this.closed=false;this.constructor.opened.push(this);}close(){this.closed=true;}}};
  context.window=context; vm.createContext(context); for(const script of scripts)vm.runInContext(script,context);
  await new Promise(resolve=>setImmediate(resolve)); await new Promise(resolve=>setImmediate(resolve));
  vm.runInContext('stopAutoRefresh(); stopTrafficSSE(); authReady=true;',context); timers.clear(); intervals.clear();
  return {context,element,timers,intervals,listeners,run:code=>vm.runInContext(code,context)};
}
const nodes=()=>Array.from({length:10000},(_,i)=>({tag:`node-${i}`,name:`Fixture ${i}`,uri:'http://fixture.invalid:1',region:'us',source:'inline',initial_check_done:true,available:true,last_latency_ms:500-i%500,success_count:2,failure_count:1,timeline:Array.from({length:60},()=>({success:true,latency_ms:5}))}));
// Detail rows (id="debugDetailN") are collapsed panels, not table records.
const rows=el=>(el.innerHTML.match(/<tr(?![^>]*id="debugDetail)/g)||[]).length;

test('10k config and diagnostics render only 300 rows; timeline is bounded',async()=>{
 const f=await fixture(); f.context.fixtureNodes=nodes(); f.run('configNodes=fixtureNodes; window._debugNodes=fixtureNodes; renderConfigNodes(); renderDebugNodes();');
 assert.equal(rows(f.element('configNodesTableBody')),300); assert.equal(rows(f.element('debugNodesTableBody')),300); assert.equal((f.element('debugNodesTableBody').innerHTML.match(/tl-dot /g)||[]).length,9000);
 f.run('showMoreConfigNodes(); showMoreDebugNodes();'); assert.equal(rows(f.element('configNodesTableBody')),600); assert.equal(rows(f.element('debugNodesTableBody')),600);
 f.element('configNodeSearch').value='Fixture 9999';f.run('renderConfigNodes(true)');assert.equal(rows(f.element('configNodesTableBody')),1);
 f.element('debugNodeSearch').value='does not exist';f.run('renderDebugNodes(true)');assert.equal(rows(f.element('debugNodesTableBody')),0);assert.equal(f.element('debugNodesEmpty').hidden,false);
});
test('latency sort does not mutate cache and prioritizes measured healthy nodes',async()=>{
 const f=await fixture();f.context.fixtureNodes=[{tag:'unknown',available:true,initial_check_done:true,last_latency_ms:-1},{tag:'slow',available:true,initial_check_done:true,last_latency_ms:90},{tag:'fast',available:true,initial_check_done:true,last_latency_ms:2}];f.element('nodeSort').value='latency';f.run('allNodesCache=fixtureNodes; applyNodeFilters()');assert.ok(f.element('nodesTableBody').innerHTML.indexOf('fast')<f.element('nodesTableBody').innerHTML.indexOf('slow'));assert.equal(f.run('allNodesCache[0].tag'),'unknown');
});
test('SSE retries stop on visibility/auth/tab changes and stale callbacks',async()=>{
 const f=await fixture();f.run('connectTrafficSSE()');const source=f.run('trafficSource');source.onerror();assert.equal(f.timers.size,1);const retry=[...f.timers.values()][0];f.run('invalidateAuth()');assert.equal(f.timers.size,0);await retry.fn();assert.equal(f.run('trafficSource'),null);
 f.run('authReady=true; connectTrafficSSE()');const second=f.run('trafficSource');f.context.document.hidden=true;f.listeners.get('visibilitychange')();assert.equal(second.closed,true);assert.equal(f.run('trafficSource'),null);second.onmessage({data:'{"up":100}'});assert.equal(f.run('trafficDataUp.length'),0);
});
test('traffic history remains bounded and hidden chart is not updated',async()=>{
 const f=await fixture();f.run('connectTrafficSSE()');const source=f.run('trafficSource');for(let i=0;i<100;i++)source.onmessage({data:'{"up":1,"down":2}'});assert.equal(f.run('trafficTime.length'),60);assert.equal(f.element('trafficStatus').textContent,'实时');f.element('dashboardTab').classList.remove('active');source.onmessage({data:'{"up":999}'});assert.equal(f.run('trafficDataUp.at(-1)'),1);
});
test('log polling has one request in flight and suppresses hidden-page work',async()=>{
 const f=await fixture();f.element('dashboardTab').classList.remove('active');f.element('logsTab').classList.add('active');let calls=0,resolve;f.context.fetch=()=>{calls++;return new Promise(r=>resolve=r);};const first=f.run('pollLogs()');await f.run('pollLogs()');assert.equal(calls,1);resolve(new Response('{"logs":"fixture"}'));await first;assert.equal(f.element('consoleLogs').value,'fixture');f.context.document.hidden=true;await f.run('pollLogs()');assert.equal(calls,1);
});
test('finite request body reads include timeout; streams explicitly opt out',async()=>{
 const f=await fixture();f.context.fetch=(_,options)=>new Promise((resolve,reject)=>options.signal.addEventListener('abort',()=>reject(new Error('aborted'))));const request=f.run('apiFetch("/fixture",{timeoutMs:42})');const timer=[...f.timers.values()].find(t=>t.ms===42);timer.fn();await assert.rejects(request,/取消或超时/);assert.equal(f.run('activeRequests.size'),0);
 f.context.fetch=async()=>new Response('data: fixture\n\n');const stream=await f.run('apiFetch("/api/nodes/probe-all",{timeoutMs:0})');assert.equal(await stream.text(),'data: fixture\n\n');assert.equal(f.run('activeRequests.size'),0);
});
test('pool mode matches backend sequential spelling',()=>{assert.match(html,/<option value="sequential">/);assert.doesNotMatch(html,/<option value="round-robin">/);});

test('response-body timeout survives receiving headers',async()=>{
 const f=await fixture();
 f.context.fetch=async(_,options)=>new Response(new ReadableStream({start(controller){options.signal.addEventListener('abort',()=>controller.error(new Error('body aborted')));}}));
 const request=f.run('apiFetch("/fixture",{timeoutMs:43})');await new Promise(resolve=>setImmediate(resolve));
 const timer=[...f.timers.values()].find(t=>t.ms===43);assert.ok(timer);timer.fn();await assert.rejects(request,/取消或超时/);assert.equal(f.run('activeRequests.size'),0);
});
test('log request aborts on leaving log view',async()=>{
 const f=await fixture();f.element('dashboardTab').classList.remove('active');f.element('logsTab').classList.add('active');let signal;
 f.context.fetch=(_,options)=>new Promise((resolve,reject)=>{signal=options.signal;signal.addEventListener('abort',()=>reject(new Error('aborted')));});
 const request=f.run('pollLogs()');f.run('stopLogPolling()');assert.equal(signal.aborted,true);await request;assert.equal(f.run('logsLoading'),false);assert.equal(f.element('logStatus').textContent,'');
});

test('HTTP 200 busy SSE surfaces the backend reason and clears probe loading',async()=>{
 const f=await fixture(),toasts=[];
 f.context.showToast=(message,type)=>toasts.push({message,type});f.context.refresh=()=>{};
 f.context.fetch=async()=>new Response('data: {"type":"error","message":"批量探测已在进行中，请稍候"}\n\n',{headers:{'Content-Type':'text/event-stream'}});
 await f.run('probeAllNodes()');
 assert.deepEqual(toasts,[{message:'批量探测已在进行中，请稍候',type:'error'}]);assert.equal(f.run('isProbing'),false);assert.equal(f.element('probeProgress').classList.contains('show'),false);assert.equal(f.run('activeRequests.size'),0);
});

test('disabled GeoIP zero interval loads a valid default without blocking settings saves',async()=>{
 const f=await fixture();let interval='0s';
 f.element('settingSubInterval').options=[{value:'1h',dataset:{}},{value:'12h',dataset:{}}];
 f.context.fetch=async(path)=>new Response(JSON.stringify(path==='/api/settings'?{pool:{mode:'sequential'},geoip:{enabled:false,auto_update_interval:interval}}:{enabled:false,interval:'12h',subscriptions:[]}));
 await f.run('loadSettingsPage()');assert.equal(f.run('settingsLoaded'),true);assert.equal(f.element('settingGeoIPUpdateInterval').value,'24h');
 interval='6h';await f.run('loadSettingsPage()');assert.equal(f.element('settingGeoIPUpdateInterval').value,'6h');
});

test('account pool and user edit flows submit PUT with quota fields',async()=>{
 const f=await fixture(),calls=[];
 f.context.showToast=()=>{};
 f.context.fetch=async(path,options)=>{calls.push({path,method:options&&options.method,body:options&&options.body});
  return new Response(JSON.stringify({users:[],pools:[],audit:[]}),{headers:{'Content-Type':'application/json'}});};
 f.run(`editAccountPool({name:'team-a',nodes:['n1'],fallback:'default_pool',enabled:true,note:'edge'})`);
 assert.equal(f.element('accountPoolName').value,'team-a');
 assert.equal(f.element('accountPoolName').disabled,true);
 assert.equal(f.element('accountPoolSubmit').textContent,'保存修改');
 assert.equal(f.element('accountPoolFallback').value,'default_pool');
 await f.run('submitAccountPool()');
 const poolCall=calls.find(c=>c.path==='/api/accounts/pools/team-a');
 assert.ok(poolCall);assert.equal(poolCall.method,'PUT');
 assert.deepEqual(JSON.parse(poolCall.body).nodes,['n1']);
 assert.equal(f.element('accountPoolName').disabled,false);
 assert.equal(f.element('accountPoolSubmit').textContent,'新建分池');
 f.run(`editAccountUser({username:'alice',display_name:'A',pool:'team-a',enabled:true,max_sessions:5,max_conns:2,note:'note',expires_at:'',credential_version:1})`);
 assert.equal(String(f.element('accountMaxSessions').value),'5');
 assert.equal(f.element('accountUsername').disabled,true);
 await f.run('submitAccountUser()');
 const userCall=calls.find(c=>c.path==='/api/accounts/users/alice');
 assert.ok(userCall);assert.equal(userCall.method,'PUT');
 const body=JSON.parse(userCall.body);
 assert.equal(body.max_sessions,5);assert.equal(body.max_conns,2);assert.equal(body.note,'note');
 assert.equal(body.password,'');
});

test('accounts page warns when account routing cannot take effect',async()=>{
 const f=await fixture();
 f.context.showToast=()=>{};
 f.context.fetch=async path=>new Response(JSON.stringify(
  path==='/api/accounts'
   ?{users:[],pools:[{name:'team-a',nodes:[],fallback:'none',enabled:false,note:''}],audit:[],pool_routing:{active:false,reason:'主入口未配置用户名，账号认证与分池都不会生效。'}}
   :{nodes:[]}),{headers:{'Content-Type':'application/json'}});
 await f.run('loadAccounts()');
 assert.equal(f.element('accountsRoutingBanner').hidden,false);
 assert.match(f.element('accountsRoutingBanner').textContent,/主入口未配置用户名/);
});

test('pool node subset is picked from the node list instead of typed tags',async()=>{
 const f=await fixture(),calls=[];
 f.context.showToast=()=>{};
 f.context.fetch=async(path,options)=>{calls.push({path,method:options&&options.method,body:options&&options.body});
  return new Response(JSON.stringify({users:[],pools:[],audit:[]}),{headers:{'Content-Type':'application/json'}});};
 // "gone" 是历史 tag，当前节点列表里已不存在：编辑时必须保留可勾选状态并可移除。
 f.context.pickerNodes=[{tag:'n1',name:'Healthy One',region:'hk',initial_check_done:true,available:true,last_latency_ms:12},
  {tag:'n2',name:'Down Two',region:'us',initial_check_done:true,available:false,last_latency_ms:0}];
 f.run('allNodesCache=pickerNodes; poolNodeCacheLoaded=true; editingPool="team-a"; poolSelectedNodes=["gone"]; renderPoolNodeSelection();');
 assert.match(f.element('accountPoolNodesSummary').textContent,/已选 1 个节点.*未匹配 1/);
 await f.run('openPoolNodePicker()');
 assert.match(f.element('poolPickerStatus').textContent,/已选 1 个节点.*未匹配 1/);
 f.run("poolPickerBulk('matches')");
 assert.match(f.element('poolPickerStatus').textContent,/已选 3 个节点/);
 f.run("poolPickerBulk('healthy')");
 assert.match(f.element('poolPickerStatus').textContent,/已选 1 个节点 · 健康 1/);
 f.run("poolPickerBulk('clear')");
 assert.equal(f.element('poolPickerStatus').textContent,'未选择 · 该分池将使用全部节点');
 f.run("poolPickerBulk('matches')");
 f.run('confirmPoolNodePicker()');
 assert.match(f.element('accountPoolNodesSummary').textContent,/已选 2 个节点 · 健康 1/);
 assert.equal(f.element('accountPoolNodesChips').innerHTML.includes('gone'),false);
 f.element('accountPoolName').value='team-a';
 await f.run('submitAccountPool()');
 const call=calls.find(c=>c.path==='/api/accounts/pools/team-a');
 assert.ok(call);assert.equal(call.method,'PUT');
 assert.deepEqual(JSON.parse(call.body).nodes,['n1','n2']);
});

test('metrics window selector, SSE stream and node metric columns',async()=>{
 const f=await fixture(),paths=[];
 const payload={summary:{reroute_total:7,reroute_avg_ms:12.5,window:'5m',client_visible_failure_rate:0},
  by_node:[{tag:'n1',reroute_total:4,avg_ms:9.5,circuit_state:'open',evictions:1,recoveries:2}],
  events:[{ts:new Date().toISOString(),type:'reroute',from:'a',to:'b',duration_ms:8}],
  series:[{ts:Math.floor(Date.now()/1000),reroutes:3,avg_ms:9.5}]};
 f.context.fetch=async path=>{paths.push(path);return new Response(JSON.stringify(payload),{headers:{'Content-Type':'application/json'}});};
 f.element('metricWindowSelect').value='5m';
 await f.run('loadMetrics()');
 assert.ok(paths.some(p=>p.includes('window=5m')));
 assert.equal(f.element('metricReroutes').textContent,'7');
 assert.equal(f.element('metricRerouteAvg').textContent,'12.5 ms');
 assert.equal(f.element('metricWindow').textContent,'5m');
 assert.ok(f.element('metricEvents').innerHTML.includes('reroute'));
 f.run('connectMetricsSSE()');
 const source=f.run('metricsSource');assert.ok(source);
 source.onmessage({data:JSON.stringify(Object.assign({},payload,{summary:{reroute_total:9}}))});
 assert.equal(f.element('metricReroutes').textContent,'9');
 f.context.document.hidden=true;f.listeners.get('visibilitychange')();
 assert.equal(source.closed,true);assert.equal(f.run('metricsSource'),null);
 f.context.document.hidden=false;
 f.run(`allNodesCache=[{tag:'n1',name:'N1',success_count:9,failure_count:1,last_latency_ms:20,available:true,initial_check_done:true}];applyNodeFilters();`);
 const rows=f.element('nodesTableBody').innerHTML;
 assert.ok(rows.includes('90.0%'));assert.ok(rows.includes('改道 4'));assert.ok(rows.includes('熔断 open'));
});

test('new account and metric panels reuse the existing design system',()=>{
 const tab=html.slice(html.indexOf('id="accountsTab"'),html.indexOf('<!-- Session Routing Tab -->'));
 assert.ok(tab.includes('class="form-grid"'),'forms must use form-grid');
 assert.ok(tab.includes('class="table-container"'),'tables must use table-container');
 assert.ok(tab.includes('class="panel-title"'),'headers must use panel-title');
 assert.ok(tab.includes('class="empty-message"'),'empty states must use empty-message');
 assert.ok((tab.match(/class="setting-input"/g)||[]).length>=9,'inputs must use setting-input');
 assert.ok((tab.match(/scope="col"/g)||[]).length>=10,'table headers must declare scope');
 assert.doesNotMatch(tab,/<input id="accountPoolName" placeholder=/,'no bare inputs');
 assert.doesNotMatch(tab,/style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:12px"/,'no inline layout hack');
 assert.match(html,/class="filter-toolbar" style="margin-top:16px"/,'metrics toolbar must use filter-toolbar');
 assert.match(html,/btn\.className = action\.danger \? 'btn btn-sm btn-danger'/,'row actions must use btn-sm variants');
});

test('batch import and strict verification entry points exist',()=>{
 for (const fragment of [
  'id="nodeImportOverlay"','previewNodeImport','confirmNodeImport',
  'verifyNodeQuality','/api/nodes/verify','/api/nodes/preview','/api/nodes/config/batch',
  'cleanupInvalidNodes','/api/nodes/config/batch-delete',
 ]) {
  assert.ok(html.includes(fragment),'missing '+fragment);
 }
});

test('structured log view queries by level, category and keyword',async()=>{
 const f=await fixture(),paths=[];
 f.element('logsTab').classList.add('active');
 f.element('logLevelFilter').value='WARN';
 f.element('logCategoryFilter').value='access';
 f.element('logSearch').value='example.com';
 f.context.fetch=async path=>{paths.push(path);return new Response(JSON.stringify({logs:'',entries:[{ts:new Date().toISOString(),level:'WARN',category:'access',source:'node-1',message:'tcp alice -> example.com:443 via node-1 failed',fields:{target:'example.com:443'}}],total:1}),{headers:{'Content-Type':'application/json'}});};
 await f.run('pollLogEntries()');
 assert.ok(paths.some(p=>p.includes('level=WARN')));
 assert.ok(paths.some(p=>p.includes('category=access')));
 assert.ok(paths.some(p=>p.includes('q=example.com')));
 assert.ok(f.element('logEntriesBody').innerHTML.includes('example.com'));
 assert.equal(f.element('logEntryCount').textContent,'1 条');
 assert.equal(f.element('logEntriesEmpty').hidden,true);
 assert.ok(html.includes('id="logLevelFilter"')&&html.includes('id="logSearch"'));
 assert.ok(html.includes('id="consoleLogs"'),'raw console view must remain available');
});

test('zero-sense settings load their windowed values',async()=>{
 const f=await fixture();
 f.context.fetch=async path=>new Response(JSON.stringify(path==='/api/settings'
  ?{pool:{mode:'sequential',switch_budget:'4s',dial_timeout:'2s',health_interval:'30s',fallback:'default_pool',enable_circuit_breaker:false}}
  :{enabled:false,interval:'12h',subscriptions:[]}),{headers:{'Content-Type':'application/json'}});
 await f.run('loadSettingsPage()');
 assert.equal(f.element('settingPoolSwitchBudget').value,'4s');
 assert.equal(f.element('settingPoolDialTimeout').value,'2s');
 assert.equal(f.element('settingPoolHealthInterval').value,'30s');
 assert.equal(f.element('settingPoolFallback').value,'default_pool');
 assert.equal(f.element('settingPoolCircuitEnabled').checked,false);
});

test('dashboard delete, diagnostics detail and direct warning',async()=>{
 const f=await fixture();
 assert.ok(html.includes('id="settingModeReadonly"'),'mode switch must be read-only');
 assert.ok(!html.includes('id="settingMode"'),'legacy mode select must be gone');
 assert.ok(html.includes('id="poolFallbackWarning"'),'direct fallback warning missing');

 f.element('settingPoolFallback').value='direct';
 f.run('syncFallbackWarning()');
 assert.equal(f.element('poolFallbackWarning').hidden,false);
 f.element('settingPoolFallback').value='none';
 f.run('syncFallbackWarning()');
 assert.equal(f.element('poolFallbackWarning').hidden,true);

 const calls=[];
 f.context.showToast=()=>{}; f.context.refresh=()=>{};
 f.context.fetch=async(path,options)=>{calls.push({path,method:options&&options.method});return new Response('{}',{headers:{'Content-Type':'application/json'}});};
 await f.run("deleteNodeFromDashboard('node-1')");
 assert.ok(calls.some(c=>c.path==='/api/nodes/config/node-1'&&c.method==='DELETE'),'delete must call DELETE without confirmation');

 f.run("window._debugNodes=[{name:'n1',tag:'t1',success_count:1,failure_count:0,timeline:[]}]; renderDebugNodes()");
 const body=f.element('debugNodesTableBody').innerHTML;
 assert.ok(body.includes('debugDetail0'),'diagnostics detail row missing');
 assert.ok(body.includes('未严格验证'),'unverified hint missing');
});

test('dashboard node detail shows persisted strict verification',async()=>{
 const f=await fixture();
 const record={name:'strict-node',score:88,grade:'A',checked_at:'2026-11-30T12:00:00Z',result:{exit_ip:'203.0.113.9',direct_ip:'198.51.100.2',anonymity:'elite',latency_ms:120,genuine:true,mitm_suspected:false,dns_leak_risk:false,score:88,grade:'A',checked_at:'2026-11-30T12:00:00Z'}};
 let records=[record];
 f.context.fetch=async path=>{
  if(path==='/api/nodes/quality') return new Response(JSON.stringify({records}),{headers:{'Content-Type':'application/json'}});
  return new Response('{}',{headers:{'Content-Type':'application/json'}});
 };
 f.run("allNodesCache=[{tag:'t1',name:'strict-node',region:'cn',available:true,initial_check_done:true,last_latency_ms:10,success_count:1,failure_count:0,timeline:[]}]; openExtNodeDetail('t1')");
 await f.run('loadStrictQualityFor(allNodesCache[0], true)');
 const grid=f.element('strictQualityGrid').innerHTML;
 assert.ok(grid.includes('203.0.113.9'),'strict exit IP missing from dashboard detail');
 assert.ok(grid.includes('A · 88'),'strict score/grade missing');
 assert.ok(f.element('extNodeDetailHint').textContent.includes('非严格验证'),'extension result must be labelled as non-strict');

 records=[];
 await f.run('loadStrictQualityFor(allNodesCache[0], true)');
 assert.ok(f.element('strictQualityHint').innerHTML.includes('未严格验证'),'unverified hint missing');
 assert.ok(f.element('strictQualityHint').innerHTML.includes('严格验证'),'verify button missing');

 f.run("allNodesCache=[{tag:'u1',name:'Unknown node',region:'other',available:true,initial_check_done:true}]; applyNodeFilters()");
 f.element('nodeSearch').value='未知';
 f.run('applyNodeFilters(true)');
 assert.ok(f.element('nodesTableBody').innerHTML.includes('Unknown node'),'label search must match 未知');
});

test('diagnostics prefer persisted strict verification over extension results',async()=>{
 const f=await fixture();
 const strict={score:88,grade:'A',exit_ip:'203.0.113.9',direct_ip:'198.51.100.2',region:'JP',latency_ms:120,total_ms:400,speed_bps:1024,anonymity:'elite',dns_leak_risk:false,genuine:true,mitm_suspected:false,checks:{direct_ip:true},checked_at:'2026-11-30T12:00:00Z'};
 f.run(`extStatusCache={results:[
   {node:'shared',score:11,grade:'D',exit_ip:'10.0.0.1',checks:{},checked_at:'2026-11-29T00:00:00Z'},
   {node:'ext-only',score:55,grade:'C',exit_ip:'10.0.0.2',checks:{},checked_at:'2026-11-29T00:00:00Z'}
 ]};
 window._debugNodes=[
   {name:'shared',tag:'t1',success_count:1,failure_count:0,timeline:[],quality:{score:88,grade:'A',checked_at:'2026-11-30T12:00:00Z',result:${JSON.stringify(strict)}}},
   {name:'ext-only',tag:'t2',success_count:0,failure_count:0,timeline:[]},
   {name:'plain',tag:'t3',success_count:0,failure_count:0,timeline:[]}
 ]; renderDebugNodes(); renderStrictQuality();`);
 const body=f.element('debugNodesTableBody').innerHTML;
 const strictRow=(body.match(/debugDetail0[\s\S]*?<\/tr>/)||[''])[0];
 assert.ok(strictRow.includes('203.0.113.9'),'strict exit IP missing from detail');
 assert.ok(strictRow.includes('严格验证'),'strict source label missing');
 assert.ok(!strictRow.includes('10.0.0.1'),'extension result must not override strict result');
 assert.ok(body.includes('扩展候选验证'),'extension fallback label missing');
 assert.ok(body.includes('未严格验证'),'plain node hint missing');
 const stats=f.element('extQualityStats').innerHTML;
 assert.match(stats,/严格验证节点/);
 assert.match(stats,/最近验证/);
 assert.match(stats,/2026-11-30/);
});

test('region buckets and filters cover CN, overseas and unknown',async()=>{
 const f=await fixture();
 f.context.fixtureNodes=[
  {tag:'cn1',name:'CN node',uri:'http://a.invalid:1',region:'cn',available:true,initial_check_done:true,last_latency_ms:10},
  {tag:'ov1',name:'DE node',uri:'http://b.invalid:1',region:'overseas',available:true,initial_check_done:true,last_latency_ms:20},
  {tag:'un1',name:'Unknown node',uri:'http://c.invalid:1',region:'other',available:true,initial_check_done:true,last_latency_ms:30},
 ];
 f.run('allNodesCache=fixtureNodes; applyNodeFilters()');
 const body=f.element('nodesTableBody').innerHTML;
 assert.ok(body.includes('CN'),'CN bucket missing');
 assert.ok(body.includes('OVERSEAS'),'overseas bucket missing');
 assert.ok(body.includes('未知'),'unknown bucket should render as 未知');
 f.run("filterByRegion('overseas')");
 const filtered=f.element('nodesTableBody').innerHTML;
 assert.ok(filtered.includes('DE node') && !filtered.includes('CN node') && !filtered.includes('Unknown node'),'overseas filter mismatch');
 for (const fragment of ['data-region="cn"','data-region="overseas"','data-region="other"','>境外<','>未知<']) {
  assert.ok(html.includes(fragment),'missing region filter '+fragment);
 }
});

test('dashboard request timings panel renders phase breakdown',async()=>{
 const f=await fixture();
 const records=[{id:2,at:'2026-12-03T10:00:00Z',user:'alice',target:'example.test:443',node:'node-1',result:'ok',attempts:[{node:'node-1',select_ms:2,dial_ms:120,result:'ok'}],select_ms:2,dial_ms:120,wait_ms:0,first_byte_ms:340,total_ms:340}];
 f.context.fetch=async path=>new Response(JSON.stringify(path.includes('/api/requests/timings')?{records}:{nodes:[]}),{headers:{'Content-Type':'application/json'}});
 f.element('dashboardTab').classList.add('active');
 await f.run('loadRequestTimings()');
 const body=f.element('requestTimingsBody').innerHTML;
 assert.ok(html.includes('id="requestTimingsBody"'),'timings panel missing');
 assert.ok(body.includes('340ms'),'total must be rendered');
 assert.ok(body.includes('路由 2ms'),'select phase missing');
 assert.ok(body.includes('代理 120ms'),'dial phase missing');
 assert.ok(body.includes('req-seg'),'stacked bar missing');
 assert.ok(body.includes('成功'),'result badge missing');
});

test('geoip region DNS settings feed the core-change snapshot',async()=>{
 const f=await fixture();
 for (const id of ['settingGeoIPDNSServer','settingGeoIPDNSPort','settingGeoIPDNSFallback']) {
  assert.ok(html.includes('id="'+id+'"'),'missing '+id);
 }
 f.element('settingGeoIPDNSServer').value='223.5.5.5';
 f.element('settingGeoIPDNSPort').value='5353';
 f.element('settingGeoIPDNSFallback').value='8.8.8.8, 1.1.1.1';
 const snap=JSON.parse(f.run('_buildCoreSnapshot()'));
 assert.equal(snap.geoip_dns_server,'223.5.5.5');
 assert.equal(snap.geoip_dns_port,'5353');
 assert.equal(snap.geoip_dns_fallback,'8.8.8.8, 1.1.1.1');
 assert.ok(html.includes("dns_server: document.getElementById('settingGeoIPDNSServer').value"),'save payload missing dns_server');
});
