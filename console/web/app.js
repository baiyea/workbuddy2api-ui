const $ = (id) => document.getElementById(id);
$('admin-key').value = globalThis.takeDesktopAdminKey?.() || '';
let desktopPrefilled = !!$('admin-key').value;
let csrf = '', modelList = [], accounts = [], history = [], conversation = newConversation(), activeRequest, flowID, flowTimer;
let page = 'overview', sessionGeneration = 0;
let protocol = 'openai';
let taskState = {items:[],active_run:null,latest_runs:[]}, taskHistory = [], taskBefore = null, taskStarting = false, taskSaving = false, stateGeneration = 0, taskPollTimer, taskRenderKey, detailController, detailGeneration = 0;
let selectedTaskRun, historyGeneration = 0, historyLoading = false, taskHistoryKey;
const taskIntents = new Map(), taskReads = new Set();
function newConversation() { return `web-${Date.now()}-${Math.random().toString(36).slice(2)}`; }
function notice(text = '') { $('notice').textContent = text; $('notice').hidden = !text; }
async function api(path, data, signal) {
 const generation = sessionGeneration;
 const response = await fetch('/admin/' + path, {method:data === undefined ? 'GET' : 'POST',credentials:'same-origin',headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},body:data === undefined ? undefined : JSON.stringify(data),signal});
 if (path !== 'logout' && generation !== sessionGeneration) throw new Error('管理会话已退出，请重新登录');
 if (response.status === 401 && path !== 'login' && path !== 'logout') {
  // An initial anonymous session check must not erase the tray's one-shot prefill.
  if (path !== 'session' || csrf || sessionGeneration !== 0) signedOut();
  throw new Error('管理会话已过期，请重新登录');
 }
 return response;
}
async function jsonAPI(path, data, signal) {
 const generation = sessionGeneration;
 const response = await api(path, data, signal); let result;
 try { result = await response.json(); } catch { throw new Error(`服务返回了非 JSON 响应（${response.status}）`); }
 if (path !== 'logout' && generation !== sessionGeneration) throw new Error('管理会话已退出，请重新登录');
 if (!response.ok) { const error=new Error(typeof result.error === 'string' ? result.error : result.error?.message || `请求失败（${response.status}）`);error.status=response.status;error.runID=result.run_id;throw error; }
 return result;
}
function signedOut() {
 desktopPrefilled = false;
 sessionGeneration++;
 csrf = ''; activeRequest?.abort(); clearTimeout(flowTimer); flowID = undefined; history = []; conversation = newConversation(); stopTaskReads(); taskIntents.clear(); taskState={items:[],active_run:null,latest_runs:[]};taskHistory=[];taskBefore=null;taskStarting=false;taskSaving=false;taskRenderKey=undefined;
 accounts=[];dayHistory=snapshot=dayKey=null;historyUIDs=[];$('day-account').replaceChildren();$('day-date').value='';$('day-rounds').replaceChildren();$('all-records').open=false;
 $('assigned-current').replaceChildren();$('snapshot-status').textContent='点击“查询”查看任务状态。';$('latest-record').hidden=true;
 $('messages').replaceChildren();$('task-list').hidden=true;$('task-history-body').replaceChildren();$('task-detail').hidden=true;$('assigned-latest').replaceChildren();$('assigned-detail').replaceChildren();$('task-accounts').textContent='';$('task-log').textContent=''; $('api-key').value = ''; $('api-key').type = 'password'; $('admin-key').value = ''; $('console-view').hidden = true; $('login-view').hidden = false;
 protocol='openai';$('prompt').value='';$('max-tokens').value='1024';$('usage').textContent='用量将在上游返回后显示';renderAccess();
}
async function signedIn(session) {
 desktopPrefilled = false;
 csrf = session.csrf; $('admin-key').value = ''; $('login-view').hidden = true; $('console-view').hidden = false;
 $('realm').querySelector('[value="global"]').disabled = !session.global_enabled;
 await refreshStatus(); await refreshModels();
}
function showPage(value) {
 if (page === 'tasks' && value !== 'tasks') stopTaskReads(true);
 page = value;
 document.querySelectorAll('[data-page]').forEach(el => el.hidden = el.dataset.page !== page);
 document.querySelectorAll('.nav').forEach(el => el.classList.toggle('active', el.dataset.view === page));
 $('breadcrumb-name').textContent = {overview:'运行概览',accounts:'账号管理',tasks:'自动任务',chat:'对话测试',access:'API 接入'}[page];
 if (page !== 'access') { $('api-key').value = ''; $('api-key').type = 'password'; }
 if (page === 'tasks') loadTaskPage();
}
document.querySelectorAll('[data-view]').forEach(button => button.addEventListener('click', () => showPage(button.dataset.view)));
$('login-form').addEventListener('submit', async event => {
 event.preventDefault(); const button = event.submitter; button.disabled = true; $('login-error').textContent = '';
 const key = $('admin-key').value;
 if (desktopPrefilled) { $('admin-key').value = ''; desktopPrefilled = false; }
 try { const session = await jsonAPI('login', {key}); await signedIn(session); } catch(error) { $('login-error').textContent = error.message; } finally { button.disabled = false; }
});
$('logout').addEventListener('click', async () => {$('login-error').textContent='';const pending=jsonAPI('logout', {});signedOut();try {await pending;} catch(e){$('login-error').textContent=e.message;} });
function cell(text, small) { const td = document.createElement('td'); td.textContent = text; if (small) { const s=document.createElement('small');s.textContent=small;td.append(s); } return td; }
function renderAccounts(data) {
 const ids=list=>JSON.stringify(list.map(a=>[a.uid,a.credential_realm,a.nickname]));
 const previous=ids(accounts);
 accounts = data.accounts || [];
 if(taskPageVisible()&&ids(accounts)!==previous)renderDay();
 $('count-total').textContent = data.total; $('count-healthy').textContent = data.healthy; $('count-limited').textContent = `${data.cooling} / ${data.disabled}`;
 $('count-flight').textContent = accounts.reduce((n,a) => n + a.in_flight, 0);
 $('service-state').textContent = data.total ? '网关运行中' : '运行中 · 等待添加账号';
 $('welcome-title').textContent = data.total ? '你的网关已连接账号' : '添加第一个账号';
 $('welcome-text').textContent = data.total ? '检查账号状态，或发出一个问题来验证模型当前的响应。' : '在浏览器中完成授权，网关会自动保存并加载账号。';
 $('accounts-body').replaceChildren(); $('accounts-empty').hidden = accounts.length > 0;
 for (const a of accounts) {
  const tr=document.createElement('tr');const state=a.disabled?'已禁用':a.cooling?'冷却中':'可用';
  const status=cell('');const badge=document.createElement('span');badge.className='badge'+(state==='可用'?'':' warn');badge.textContent=state;status.append(badge);
  const limits=(a.rate_limited_models||[]).map(m => `${m.model} 至 ${new Date(m.until).toLocaleString()}`).join('；');
  const version = a.credential_realm === 'global' ? '国际版' : '国内版';
  const identity = cell(a.nickname || a.uid, `${version} · ${a.uid}`);
  const remove = document.createElement('button');
  remove.type = 'button'; remove.className = 'remove-account'; remove.textContent = '移除';
  remove.setAttribute('aria-label', `移除 ${version}账号 ${a.uid}`);
  remove.addEventListener('click', () => removeAccount(a, version, remove));
  const action = document.createElement('td');
  action.className = 'account-action';
  action.append(remove);
  const credits = cell(a.credits_known ? String(a.credits) : a.credits>0 ? `${a.credits}（历史）` : '待确认');
  if (a.credential_realm === 'cn') {
   const query = document.createElement('button');
   query.type = 'button'; query.className = 'query-balance'; query.textContent = '查余额';
   query.setAttribute('aria-label', `查询 ${a.nickname || a.uid} 的余额`);
   query.addEventListener('click', () => queryBalance(a, query));
   credits.append(query);
  }
  tr.append(identity,status,credits,cell(`${a.success_count||0} / ${a.err_total||0}`),cell(String(a.in_flight)),cell(limits||a.disabled_reason||a.reason||'—', a.cool_remaining_sec ? `约 ${Math.ceil(a.cool_remaining_sec/60)} 分钟后恢复` : ''),action);
  $('accounts-body').append(tr);
 }
 updateModelHint();
}
let statusRead = 0;
async function queryBalance(account, button) {
 const generation = sessionGeneration;
 button.disabled = true;
 button.textContent = '查询中…';
 try {
  const result = await jsonAPI('accounts/balance', {uid:account.uid,realm:account.credential_realm});
  if (!Number.isSafeInteger(result.credits) || result.credits < 0) throw new Error('未能确认余额');
  notice(`${account.nickname || account.uid} 的积分余额为 ${result.credits}`);
  await refreshStatus();
 } catch (error) {
  if (generation === sessionGeneration) notice(error.message);
 } finally {
  button.disabled = false;
  button.textContent = '查余额';
 }
}
async function refreshStatus() {
 const read = ++statusRead;
 try {
  const status = await jsonAPI('status');
  if (read === statusRead) renderAccounts(status);
 } catch(e) { if (read === statusRead) notice(e.message); }
}
async function removeAccount(a, version, button) {
 if (!confirm(`从当前网关移除 ${version}账号 ${a.uid}（${a.nickname || '无昵称'}）？\n将删除本地登录凭据，保留任务历史。已开始的请求或任务可能继续。不会注销上游账号，也不会撤销上游授权。`)) return;
 button.disabled = true;
 const generation = sessionGeneration;
 try {
  const result = await jsonAPI('accounts/remove', {uid:a.uid, realm:a.credential_realm});
  if (result.removed !== a.uid) throw new Error('未收到移除确认，请刷新列表核对');
  notice(`已从当前网关移除账号 ${a.uid}。`);
  await refreshStatus();
 } catch(e) {
  if (generation === sessionGeneration) notice(`未确认移除账号 ${a.uid}。${e.message}`);
 } finally { button.disabled = false; }
 if (generation === sessionGeneration) $('notice').scrollIntoView({block:'nearest'});
}
async function refreshModels() {
 try {
  const models=(await jsonAPI('models')).data||[];if(activeRequest)return;
  const previous=$('model').value,previousAccess=$('access-model').value;modelList=models;$('model').replaceChildren();$('access-model').replaceChildren();
  for (const model of modelList) { $('model').append(new Option(model.id,model.id));$('access-model').append(new Option(model.id,model.id)); }
  if (modelList.some(m=>m.id===previous)) $('model').value=previous;
  else {const available=modelList.find(m=>accounts.some(a=>m.id.startsWith(`${a.realm||'cn'}:`)));if(available)$('model').value=available.id;}
  $('access-model').value=modelList.some(m=>m.id===previousAccess)?previousAccess:$('model').value;
  updateEfforts();renderAccess();
 } catch(e) { notice(e.message); }
}
function updateModelHint() { const realm=$('model').value.startsWith('global:')?'global':'cn'; $('model-hint').textContent=accounts.some(a=>(a.realm||'cn')===realm&&!a.disabled)?'模型列表可能包含静态候选；是否可调用以实际回答为准。':'当前没有此版本的已启用账号，请先添加对应账号。'; }
function updateEfforts() { const model=modelList.find(m=>m.id===$('model').value),previous=$('effort').value;$('effort').replaceChildren(new Option('默认',''));for(const e of model?.reasoning_supported_efforts||[])$('effort').append(new Option(e,e));$('effort').value=model?.reasoning_supported_efforts?.includes(previous)?previous:'';$('effort').disabled=!!activeRequest||protocol==='anthropic'||!model?.reasoning_supported_efforts?.length;updateModelHint(); }
$('model').addEventListener('change',updateEfforts);
$('refresh').addEventListener('click',async()=>{await refreshStatus();await refreshModels();});
setInterval(()=>{if(csrf&&!document.hidden)refreshStatus();},15000);

const dailyID='workbuddy_daily';
const taskNames={workbuddy_daily:'每日签到与任务',checkin:'签到',travel:'猫猫旅行',activity:'活跃上报',keepalive:'Token 保活',school:'开学季',cat:'夜猫子'};
const runStatuses={running:'运行中',success:'成功',partial_failure:'部分失败',failed:'失败',skipped:'已跳过',interrupted:'已中断（结果未确认）',unknown:'结果未确认'};
function formatTaskReward(value){return value===null||value===undefined?'未确认':String(value);}
function formatTaskAvailability(task){return task.enabled===false?'已禁用':task.enabled===true?'已启用':'状态未知';}
function formatRunStatus(status){return runStatuses[status]||'结果未确认';}
function formatTaskTime(value){if(!value)return '未知';const date=new Date(value);return Number.isNaN(date.getTime())?'未知':date.toLocaleString('zh-CN',{timeZone:'Asia/Shanghai',hour12:false});}
function createTaskRequestID(){
 if(typeof crypto.randomUUID==='function')return crypto.randomUUID();
 const bytes=new Uint8Array(16);crypto.getRandomValues(bytes);return Array.from(bytes,byte=>byte.toString(16).padStart(2,'0')).join('');
}
function cancelTaskDetail(hide=false){detailGeneration++;detailController?.abort();detailController=undefined;if(hide){selectedTaskRun=undefined;$('task-detail').hidden=true;}}
function stopTaskReads(hideDetail=false){dayGeneration++;cancelSnapshot();clearTimeout(taskPollTimer);taskPollTimer=undefined;stateGeneration++;historyGeneration++;historyLoading=false;for(const controller of taskReads)controller.abort();taskReads.clear();cancelTaskDetail(hideDetail);}
async function taskJSON(path){
 const controller=new AbortController();taskReads.add(controller);
 try{return await jsonAPI(path,undefined,controller.signal);}finally{taskReads.delete(controller);}
}
function taskPageVisible(){return page==='tasks'&&csrf&&!document.hidden;}
function scheduleTaskPoll(){
 clearTimeout(taskPollTimer);taskPollTimer=undefined;
 if(taskPageVisible())taskPollTimer=setTimeout(pollTaskRun,2000);
}
function scheduleTaskRetry(){clearTimeout(taskPollTimer);taskPollTimer=taskPageVisible()?setTimeout(loadTaskState,2000):undefined;}
async function loadTaskState(schedule=true){
 if(!taskPageVisible())return;
 const generation=++stateGeneration;
 try{
  const state=await taskJSON('tasks');
  if(generation!==stateGeneration||!taskPageVisible())return;
  const oldLatest=taskState.latest_runs?.find(r=>r.task_id===dailyID);
  taskState=state;renderTasks();
  const latest=state.latest_runs?.find(r=>r.task_id===dailyID);
  if($('day-date').max&&$('day-date').max!==beijingDay())changeDay(selectedDay()===$('day-date').max?beijingDay():selectedDay());
  else if(latest&&(oldLatest?.id!==latest.id||oldLatest?.status!==latest.status))loadDay();
  $('task-live').textContent=dailyTask()?'':'自动任务暂不可用。';
  if(schedule)scheduleTaskPoll();
  return true;
 }
 catch(error){if(generation===stateGeneration&&error.name!=='AbortError'){$('task-live').textContent=error.message;notice(error.message);if(schedule)scheduleTaskRetry();}}
}
function taskRunKey(){return JSON.stringify([taskState.active_run,taskState.latest_runs]);}
async function loadTaskHistory(reset=false,refresh=false){
 if(!taskPageVisible())return;
 if(reset){historyGeneration++;historyLoading=false;}
 if(historyLoading||(!reset&&!refresh&&!taskBefore))return;
 const generation=historyGeneration,key=taskRunKey();historyLoading=true;$('task-more').disabled=true;
 const path='task-runs?limit=20'+(!reset&&!refresh&&taskBefore?'&before='+encodeURIComponent(taskBefore):'');
 try{
  const result=await taskJSON(path);if(generation!==historyGeneration||!taskPageVisible())return;
  if(refresh){const ids=new Set(result.items.map(run=>run.id));if(!taskHistory.length)taskBefore=result.next_before;taskHistory=[...result.items,...taskHistory.filter(run=>!ids.has(run.id))];}
  else{taskHistory=reset?result.items:[...taskHistory,...result.items];taskBefore=result.next_before;}
  if(reset||refresh)taskHistoryKey=key;renderTaskHistory();
 }catch(error){if(generation===historyGeneration&&error.name!=='AbortError')notice(error.message);}
 finally{if(generation===historyGeneration){historyLoading=false;$('task-more').disabled=false;}}
}
async function loadTaskPage(){
 stopTaskReads();loadDay();taskHistory=[];taskBefore=null;renderTaskHistory();await Promise.all([loadTaskState(),loadTaskHistory(true)]);
}
function dailyTask(){return taskState.items?.find(task=>task.id===dailyID);}
function latestDailyRun(){return taskState.active_run||taskState.latest_runs?.find(run=>run.task_id===dailyID);}
function taskSource(run){return run.source==='scheduled'?'定时':'手动';}
function renderTasks(){
 const task=dailyTask(), latest=latestDailyRun(), active=taskState.active_run;
 const key=JSON.stringify([task,latest,taskStarting,taskSaving,taskIntents.has(dailyID)]);
 if(key===taskRenderKey)return;
 taskRenderKey=key;
 $('execution-round').textContent=latest?`最近一轮 · ${formatTaskTime(latest.started_at)} · ${taskSource(latest)}`:'最近一轮';
 $('latest-record').hidden=!latest;
 renderAssigned($('assigned-latest'),latest);
 $('task-list').hidden=!task;
 if(!task)return;
 const toggle=$('task-enabled'),run=$('task-run');
 toggle.setAttribute('aria-checked',String(task.enabled===true));
 toggle.textContent=taskSaving?'保存中':formatTaskAvailability(task);
 toggle.disabled=taskSaving||taskStarting||typeof task.enabled!=='boolean';
 run.textContent=active?'运行中':taskStarting?'提交中':taskIntents.has(dailyID)?'重试同一操作':'立即运行';
 run.disabled=task.enabled!==true||taskStarting||taskSaving||!!active;
 $('task-times').textContent=(task.times||[]).join(' · ')||'未知';
 $('task-next').textContent=task.enabled===false?'—':formatTaskTime(task.next_at);
 $('task-latest').textContent=latest?`${formatTaskTime(latest.started_at)} · ${taskSource(latest)} · ${formatRunStatus(latest.status)}`:'暂无记录';
 $('task-latest-detail').hidden=!latest;
 $('task-progress').hidden=!active;
 if(active)$('task-progress').textContent=`已收到 ${active.accounts?.length||0} 个账号的结果。关闭自动任务不会中断本轮运行。`;
}
async function toggleDailyTask(){
 const task=dailyTask();
 if(taskSaving||taskStarting||typeof task?.enabled!=='boolean')return;
 const enabled=!task.enabled;
 if(enabled&&!confirm('启用“每日签到与任务”后，将按页面时间自动运行国内及国际可用账号。上游可能发起真实对话、消耗额度或能量、创建云端会话及分享技能。确认启用？'))return;
 const generation=sessionGeneration;
 taskSaving=true;renderTasks();notice('');
 try{
  const result=await jsonAPI('tasks/'+dailyID+'/enabled',{enabled});
  if(generation!==sessionGeneration)return;
  if(result.enabled!==enabled)throw new Error('无法确认开关状态，请刷新任务。');
  if(dailyTask())dailyTask().enabled=enabled;
  await loadTaskState();
 }catch(error){
  if(generation===sessionGeneration)notice(error.message);
 }finally{
  if(generation===sessionGeneration){taskSaving=false;renderTasks();}
 }
}
$('task-enabled').addEventListener('click',toggleDailyTask);
$('task-run').addEventListener('click',()=>triggerTask(dailyID));
$('task-latest-detail').addEventListener('click',()=>{const run=latestDailyRun();if(run)loadTaskDetail(run.id);});
async function triggerTask(taskID){
 if(taskID!==dailyID||taskSaving||taskStarting||taskState.active_run||dailyTask()?.enabled!==true)return;
 const generation=sessionGeneration;taskStarting=true;const requestID=taskIntents.get(taskID)||createTaskRequestID();taskIntents.set(taskID,requestID);renderTasks();notice('');
 try{
  const run=await jsonAPI('tasks/'+taskID+'/runs',{request_id:requestID});if(generation!==sessionGeneration)return;taskIntents.delete(taskID);taskState.active_run=run;renderTaskDetail(run);await Promise.all([loadTaskState(),loadTaskHistory(true)]);
 }catch(error){if(generation!==sessionGeneration)return;if(error.status===409&&error.runID){taskIntents.delete(taskID);await loadTaskDetail(error.runID);await loadTaskState();}else notice(error.message+'；再次点击会沿用同一请求标识。');}
 finally{if(generation===sessionGeneration){taskStarting=false;renderTasks();}}
}
async function pollTaskRun(){
 if(!taskPageVisible())return;
 clearTimeout(taskPollTimer);taskPollTimer=undefined;
 try{
  if(!await loadTaskState(false))return;
  if(selectedTaskRun&&!$('task-detail').hidden)await loadTaskDetail(selectedTaskRun,false);
  if(taskHistoryKey!==taskRunKey())await loadTaskHistory(false,true);
 }finally{scheduleTaskPoll();}
}
function appendHistoryCell(row,text){const td=document.createElement('td');td.textContent=text;row.append(td);}
function renderTaskHistory(){
 const body=$('task-history-body');body.replaceChildren();$('task-history-empty').hidden=taskHistory.length>0;$('task-more').hidden=!taskBefore;
 for(const run of taskHistory){const row=document.createElement('tr');appendHistoryCell(row,taskNames[run.task_id]||run.task_id);appendHistoryCell(row,formatRunStatus(run.status));appendHistoryCell(row,formatTaskTime(run.started_at));appendHistoryCell(row,taskSource(run));const action=document.createElement('td');const button=document.createElement('button');button.className='quiet';button.textContent='查看详情';button.addEventListener('click',()=>loadTaskDetail(run.id));action.append(button);row.append(action);body.append(row);}
}
function formatBalance(balance){return balance?`余额 ${balance.value}（观测于 ${formatTaskTime(balance.observed_at)}）`:'余额未观测';}
const dailyDetails={daily_complete:'签到成功或今日已签到',daily_failed:'上游执行失败',daily_skipped:'上游已跳过',result_unconfirmed:'结果未确认',
 disabled:'账号已禁用',pending_activation:'账号待激活',ineligible:'账号不符合条件',no_credentials:'缺少登录凭据',token_expired:'上游已拒绝登录凭据，请检查账号授权',refresh_failed:'刷新凭据失败',script_failed:'脚本执行失败'};
function accountResult(account, daily){
 const detail=dailyDetails[account.detail]||account.detail||'无补充说明';
 const progress=account.done==null&&account.total==null?'未确认':`${account.done??'—'} / ${account.total??'—'}`;
 const lines=[`${account.uid} · ${formatRunStatus(account.status)} · ${detail}`];
 lines.push(`${daily?'上游进度 '+progress+' · ':''}已确认奖励：${formatTaskReward(account.reward)}${account.reward==null?'':' 积分'}`);
 if(account.before||account.after)lines.push(`${formatBalance(account.before)} → ${formatBalance(account.after)}`);
 return lines.join('\n');
}
const assignedStates={claimed:'已领取',completed:'已完成',accepted:'已接取',available:'可接取',
 not_accepted:'未接取',locked:'未解锁',pending:'待处理'};
function taskNode(tag,text,className){
 const el=document.createElement(tag);
 if(text!=null)el.textContent=text;
 if(className)el.className=className;
 return el;
}
const stepStates={called:'已调用',confirmed:'上游已确认',read:'仅查询',claimed:'已领取',
 skipped:'已跳过',error:'执行异常'};
function renderSteps(block,account,open){
 if(!account.steps?.length){
  block.append(taskNode('p','本轮执行过程未确认。','task-note small'));
  return;
 }
 const details=taskNode('details',null,'execution-steps');
 details.open=open;
 details.dataset.uid=account.uid;
 details.append(taskNode('summary',`本轮执行过程 · ${account.steps.length} 个步骤`));
 details.append(taskNode('p','“已调用”表示脚本进入过该流程。任务是否完成和积分是否到账，请看下方账号结果。','task-note small'));
 const list=taskNode('ul');
 for(const step of account.steps){
  const line=taskNode('li');
  const status=Object.hasOwn(stepStates,step.status)?stepStates[step.status]:'未确认';
  line.append(taskNode('span',step.name),taskNode('strong',status,step.status==='error'?'step-error':''));
  list.append(line);
 }
 details.append(list);block.append(details);
}
function renderAssigned(target,run){
 const expanded=new Set();
 if(target.dataset?.run===run?.id){
  for(const el of target.querySelectorAll?.('.execution-steps[open]')||[])expanded.add(el.dataset.uid);
 }
 if(target.dataset)target.dataset.run=run?.id||'';
 const accounts=run?.accounts||[];
 target.replaceChildren();
 if(!accounts.length){
  const text=!run?'暂无执行记录，账号任务清单未确认。':run.status==='running'?'等待上游返回账号任务…':'本轮未返回账号任务清单。';
  target.append(taskNode('p',text,'task-note small'));
 }
 for(const account of accounts){
  const block=taskNode('section',null,'assigned-group');
  const heading=taskNode('h3',account.uid);
  heading.append(taskNode('span','本轮已确认到账 '+(account.reward==null?'未确认':account.reward+' 积分'),'assigned-total'));
  block.append(heading);
  renderSteps(block,account,expanded.has(account.uid));
  const tasks=account.tasks||[];
  if(!tasks.length){
   const reason=dailyDetails[account.detail];
   block.append(taskNode('p',(reason||'无明细')+' · 任务清单未确认','task-note small'));
  }else{
   if(account.tasks_partial)block.append(taskNode('p','部分清单未确认，以下仅显示已收到的项目。','task-note small'));
   const table=taskNode('table',null,'assigned-table');
   table.setAttribute('aria-label',account.uid+' 的任务');
   const head=taskNode('thead'),header=taskNode('tr'),body=taskNode('tbody');
   for(const title of ['任务','完成状态','进度','本轮到账']){
    const th=taskNode('th',title);th.scope='col';header.append(th);
   }
   head.append(header);
   for(const item of tasks){
    const tr=taskNode('tr');
    const name=taskNode('th',item.name||'名称未确认');name.scope='row';
    if(item.id&&(!item.name||item.id.includes(':')))name.append(taskNode('small',item.id.replace(/^growth:/,'')));
    const status=Object.hasOwn(assignedStates,item.status)?assignedStates[item.status]:'未确认';
    const progress=dayProgress(item),reward=dayCredit(item.reward);
    tr.append(name,taskNode('td',status),taskNode('td',progress),taskNode('td',reward,item.reward==null?'':'confirmed-credit'));
    body.append(tr);
   }
   table.append(head,body);block.append(table);
  }
  target.append(block);
 }
}
function renderTaskDetail(run,scroll=true){
 if(scroll)$('all-records').open=true;
 selectedTaskRun=run.id;
 $('task-detail').hidden=false;$('task-detail-title').textContent=`${taskNames[run.task_id]||run.task_id} · ${formatRunStatus(run.status)}`;
 const finish=run.status==='interrupted'?`观察时间：${formatTaskTime(run.finished_at)}（不代表真实业务结束）`:`结束时间：${formatTaskTime(run.finished_at)}`;
 $('task-detail-meta').textContent=run.status==='running'?`开始时间：${formatTaskTime(run.started_at)} · 执行中，进度自动刷新`:`开始时间：${formatTaskTime(run.started_at)} · ${finish} · 耗时：${run.duration_ms===null||run.duration_ms===undefined?'未知':run.duration_ms+' ms'}`;
 const daily=run.task_id===dailyID;
 if(daily&&run.accounts?.length)renderAssigned($('assigned-detail'),run);
 else $('assigned-detail').replaceChildren();
 const empty=run.status==='running'?'等待上游返回账号结果…':daily&&run.status==='skipped'?'没有符合条件的账号，本轮已跳过。':'没有账号结果，奖励未确认。';
 $('task-accounts').textContent=(run.accounts||[]).map(account=>accountResult(account,daily)).join('\n\n')||empty;
 $('task-log').textContent=run.log||'没有日志摘要。';$('task-log-truncated').hidden=!run.log_truncated;if(scroll)$('task-detail').scrollIntoView({block:'start'});
}
async function loadTaskDetail(id,scroll=true){
 if(!scroll&&(detailController||selectedTaskRun!==id||$('task-detail').hidden))return;
 selectedTaskRun=id;
 cancelTaskDetail();const generation=detailGeneration;const controller=new AbortController();detailController=controller;taskReads.add(controller);
 try{const run=await jsonAPI('task-runs/'+encodeURIComponent(id),undefined,controller.signal);if(generation===detailGeneration&&selectedTaskRun===id&&taskPageVisible())renderTaskDetail(run,scroll);}
 catch(error){if(generation===detailGeneration&&error.name!=='AbortError')notice(error.message);}
 finally{taskReads.delete(controller);if(detailController===controller)detailController=undefined;}
}
let dayHistory, snapshot, dayGeneration=0, historyUIDs=[], dayKey;
function beijingDay(value=Date.now()){
 const d=new Date(new Date(value).getTime()+8*3600000);
 return Number.isFinite(+d)?d.toISOString().slice(0,10):'';
}
function selectedDay(){
 const input=$('day-date');
 return !input.value||input.value===input.max?beijingDay():input.value;
}
function accountDay(uid,date,runs,snap){
 const events=[],rows=new Map(),seen=new Set();
 function add(account,at,run){
  if(!account)return;
  const tasks=new Map((account.tasks||[]).map(item=>[item.id,item]));
  if(run&&account.detail==='daily_complete'&&!tasks.has('sign')){
   tasks.set('sign',{id:'sign',name:'每日签到',status:'completed'});
  }
  events.push({account,tasks,at,run});
 }
 for(const run of runs){
  if(run.task_id!==dailyID||seen.has(run.id)||beijingDay(run.started_at)!==date)continue;
  seen.add(run.id);
  add(run.accounts?.find(a=>a.uid===uid),run.finished_at||run.started_at,run);
 }
 if(snap?.observed_at&&beijingDay(snap.observed_at)===date){
  add(snap.accounts.find(a=>a.uid===uid),snap.observed_at);
 }
 events.sort((a,b)=>Date.parse(a.at)-Date.parse(b.at));
 for(const event of events){
  for(const [id,item] of event.tasks){
   const row=rows.get(id)||{id};
   if(item.name)row.name=item.name;
   if(Object.hasOwn(assignedStates,item.status))row.status=item.status;
   for(const field of ['current','target','streak_days','reward']){
    if(item[field]!=null)row[field]=item[field];
   }
   rows.set(id,row);
  }
 }
 return {events,rows};
}
function dayCredit(value){return value==null?'未确认':value+' 积分';}
function dayProgress(item){
 if(item.streak_days!=null)return '连签 '+item.streak_days+' 天';
 if(item.current==null&&item.target==null)return '未确认';
 return (item.current??'未确认')+' / '+(item.target??'未确认');
}
function dayCells(line,item,label){
 const status=Object.hasOwn(assignedStates,item.status)?assignedStates[item.status]:'未确认';
 const done=['claimed','completed'].includes(item.status);
 line.append(taskNode('span',label),taskNode('span',done&&item.id==='sign'?'已签到':status,done?'day-done':''),
  taskNode('span',dayProgress(item)),taskNode('span',dayCredit(item.reward),item.reward==null?'muted':'day-done'));
}
function eventLabel(event){
 const time=formatTaskTime(event.run?.started_at||event.at).split(' ').pop();
 return time+' · '+(event.run?taskSource(event.run):'只读查询');
}
function daySelector(){
 const select=$('day-account'),previous=select.value;
 const current=new Map(accounts.map(a=>[a.uid,a]));
 const ids=new Set([...current.keys(),...(snapshot?.accounts||[]).map(a=>a.uid),...historyUIDs]);
 select.replaceChildren();
 let index=0;
 for(const uid of ids){
  const account=current.get(uid);
  const region=account?(account.credential_realm==='global'?'国际版':'国内版'):'记录账号';
  const name=account?.nickname?.trim()||(uid.length>8?'尾号 '+uid.slice(-4):uid);
  const label=region+' · '+name;
  const opt=taskNode('option',(ids.size>1?(++index)+' · ':'')+label);
  opt.value=uid;opt.title=uid;select.append(opt);
 }
 if(!ids.size)select.append(taskNode('option','暂无账号'));
 select.disabled=!ids.size;
 select.value=ids.has(previous)?previous:ids.values().next().value||'';
 return select.value;
}
function renderDay(){
 const date=selectedDay(),today=beijingDay(),uid=daySelector();
 $('day-date').max=today;$('day-date').value=date;
 const live=date===today?snapshot:null;
 const {events,rows}=accountDay(uid,date,dayHistory?.date===date?dayHistory.items:[],live);
 const query=events.find(e=>!e.run),rounds=events.filter(e=>e.run);
 $('task-refresh').textContent=date===today?'↻ 刷新任务':'↻ 刷新记录';
 if(!snapshotController){
  $('snapshot-status').textContent=date!==today?'历史日期只读取保存的执行记录。':
   (query?'查询时间 '+formatTaskTime(query.at)+(query.account.tasks_partial||!query.tasks.size?' · 部分结果未确认':'')+'。':'')+
   '查询只读取可用账号的任务状态，不执行任务或领取奖励。';
 }
 const target=$('assigned-current'),key=JSON.stringify([date,uid]);
 const expanded=new Set(key===dayKey?Array.from(target.querySelectorAll?.('details[open]')||[],d=>d.dataset.id):[]);
 dayKey=key;target.replaceChildren();
 const latest=events.slice().reverse().find(e=>e.account.total!=null);
 const progress=latest?' · '+(accounts.find(a=>a.uid===uid)?.credential_realm==='global'?'等级任务':'成长任务')+' '+(latest.account.done??'未确认')+' / '+latest.account.total:'';
 $('day-count').textContent=rows.size+' 项任务 · '+rounds.length+' 轮执行'+progress;
 if(!rows.size){
  target.append(taskNode('p',!uid?'暂无账号，请先添加账号。':events.length?'任务清单未确认。':date===today?'暂无任务明细，请点击“查询”。':'该账号当天没有保留的任务明细。','empty'));
 }else{
  const head=taskNode('div',null,'day-grid day-head');
  for(const name of ['任务','状态','进度','确认到账'])head.append(taskNode('span',name));
  target.append(head);
 }
 for(const [id,item] of rows){
  const detail=taskNode('details',null,'day-item'),summary=taskNode('summary',null,'day-grid');
  detail.dataset.id=id;
  dayCells(summary,item,item.name||'名称未确认 · '+id);
  detail.append(summary);
  detail.addEventListener('toggle',()=>{
   if(!detail.open||detail.children.length>1)return;
   detail.append(taskNode('p','任务编号 '+id+' · 执行显示本轮到账，查询显示上游回执。','task-note small'));
   for(const e of events){
    const line=taskNode('div',null,'day-grid day-event');
    dayCells(line,e.tasks.get(id)||{},eventLabel(e));detail.append(line);
   }
  });
  target.append(detail);detail.open=expanded.has(id);
 }
 const records=$('day-rounds');records.replaceChildren();
 $('round-count').textContent=date+' · '+rounds.length+' 轮';
 if(!rounds.length)records.append(taskNode('p','该账号当天暂无执行记录。','task-note small'));
 for(const e of rounds.reverse()){
  const detail=taskNode('details',null,'day-round');
  const result=e.account.detail==='daily_complete'?'签到已确认':dailyDetails[e.account.detail]||'结果未确认';
  detail.append(taskNode('summary',eventLabel(e)+' · '+result+' · 本轮到账 '+dayCredit(e.account.reward)));
  renderSteps(detail,e.account,true);
  if(!e.account.tasks?.length||e.account.tasks_partial)detail.append(taskNode('p','本轮部分任务明细未确认。','task-note small'));
  records.append(detail);
 }
}
async function loadDay(){
 const date=selectedDay(),generation=++dayGeneration;
 if(dayHistory?.date!==date)dayHistory=null;
 renderDay();
 $('day-status').textContent='正在读取当天记录…';
 try{
  const data=await taskJSON('tasks/day?date='+date);
  if(generation!==dayGeneration||!taskPageVisible())return;
  if(data.date!==date||!Array.isArray(data.items))throw new Error('未收到当天记录');
  dayHistory=data;historyUIDs=data.uids||[];
  $('day-status').textContent='';
  renderDay();
 }catch(error){
  if(generation===dayGeneration)$('day-status').textContent='执行记录读取失败 · '+error.message;
 }
}
function changeDay(date){
 cancelSnapshot();
 $('day-date').max=beijingDay();
 $('day-date').value=date&&date<=beijingDay()?date:beijingDay();
 return loadDay();
}
$('day-account').addEventListener('change',renderDay);
$('day-date').addEventListener('change',()=>changeDay($('day-date').value));
let snapshotController;
function setSnapshotBusy(busy){
 $('task-refresh').disabled=busy;
 $('snapshot-refresh').disabled=busy;
 $('assigned-current').setAttribute('aria-busy',String(busy));
}
function cancelSnapshot(){
 if(!snapshotController)return;
 snapshotController.abort();snapshotController=undefined;
 setSnapshotBusy(false);
 $('snapshot-status').textContent='查询已取消，请重新查询。';
}
async function refreshTasks(){
 if(snapshotController||!taskPageVisible())return;
 const date=selectedDay();
 if(date!==beijingDay())return loadDay();
 if($('day-date').max&&$('day-date').max!==date)renderDay();
 $('day-date').value=date;$('day-date').max=date;
 const controller=snapshotController=new AbortController();
 const status=$('snapshot-status');
 setSnapshotBusy(true);
 status.textContent='正在查询账号任务…';
 $('assigned-panel').scrollIntoView({block:'start'});
 loadTaskState();
 loadTaskHistory(false,true);
 try{
  const data=await jsonAPI('tasks/snapshot',undefined,controller.signal);
  if(snapshotController!==controller||!taskPageVisible())return;
  if(!Array.isArray(data.accounts))throw new Error('未收到账号清单');
  if(!data.observed_at||beijingDay(data.observed_at)!==date||date!==selectedDay())throw new Error('查询日期不匹配，请重新查询');
  snapshot=data;
  snapshotController=undefined;setSnapshotBusy(false);
  loadDay();
 }catch(error){
  if(snapshotController===controller)status.textContent='查询结果未确认 · '+error.message;
 }finally{
  if(snapshotController===controller){snapshotController=undefined;setSnapshotBusy(false);}
 }
}
$('task-refresh').addEventListener('click',refreshTasks);
$('snapshot-refresh').addEventListener('click',refreshTasks);
$('task-more').addEventListener('click',()=>loadTaskHistory(false));
$('task-detail-close').addEventListener('click',()=>cancelTaskDetail(true));
document.addEventListener?.('visibilitychange',()=>{if(document.hidden)stopTaskReads();else if(page==='tasks'){loadDay();pollTaskRun();}});

$('add-account').addEventListener('submit',async event=>{
 event.preventDefault();clearTimeout(flowTimer);const button=event.submitter;button.disabled=true;notice('');
 const popup=window.open('about:blank','_blank');if(popup)popup.opener=null;
 try {
  const flow=await jsonAPI('oauth',{realm:$('realm').value});flowID=flow.id;renderFlow(flow);
  if(popup)popup.location=flow.auth_url;pollFlow();
 } catch(e){if(popup)popup.close();notice(e.message);}finally{button.disabled=false;}
});
function renderFlow(flow){
 $('flow').hidden=false;$('flow-label').textContent={waiting:'等待授权',retry:'等待重试',needs_region:'需要补充地区',complete:'授权完成',failed:'授权失败'}[flow.status]||flow.status;
 $('flow-message').textContent=flow.message;$('auth-link').href=flow.auth_url;$('auth-link').hidden=flow.status==='complete';
 $('region-form').hidden=flow.status!=='needs_region';$('flow-retry').hidden=flow.status!=='retry';
 if(flow.countries){$('region').replaceChildren(new Option('请选择你的注册地区',''));for(const c of flow.countries)$('region').append(new Option(c.Name||c.EnName,c.IOS2));}
}
async function pollFlow(){
 const id=flowID;if(!id||!csrf)return;
 try{const flow=await jsonAPI(`oauth/${id}/poll`,{});if(id!==flowID)return;renderFlow(flow);
  if(flow.status==='complete'){await refreshStatus();await refreshModels();return;}
  if(flow.status==='failed'||flow.status==='needs_region')return;
  flowTimer=setTimeout(pollFlow,flow.status==='retry'?10000:2500);
 }catch(e){$('flow-message').textContent=e.message;$('flow-retry').hidden=false;}
}
$('flow-retry').addEventListener('click',()=>{clearTimeout(flowTimer);pollFlow();});
$('region-form').addEventListener('submit',async event=>{
 event.preventDefault();if(!$('region').value)return;const button=event.submitter;button.disabled=true;
 try{const flow=await jsonAPI(`oauth/${flowID}/region`,{region:$('region').value});renderFlow(flow);if(flow.status==='complete'){await refreshStatus();await refreshModels();}else if(flow.status==='retry'){flowTimer=setTimeout(pollFlow,10000);}}catch(e){notice(e.message);}finally{button.disabled=false;}
});

function message(role,text){
 $('messages').querySelector('.chat-empty')?.remove();const el=document.createElement('div');el.className='message '+role;
 const label=document.createElement('span');label.className='role';label.textContent=role==='user'?'你':'ASSISTANT';const content=document.createElement('div');content.textContent=text;
 el.append(label,content);$('messages').append(el);el.scrollIntoView({block:'nearest'});return{el,content};
}
function clearChat(){history=[];conversation=newConversation();$('messages').replaceChildren();$('usage').textContent='用量将在上游返回后显示';}
function setProtocol(value){
 if(activeRequest||!['openai','anthropic'].includes(value)||value===protocol)return;
 protocol=value;clearChat();updateEfforts();renderAccess();
}
function renderAccess(){
 const anthropic=protocol==='anthropic',model=$('access-model').value;
 document.querySelectorAll('[data-protocol]').forEach(button=>{button.setAttribute('aria-pressed',String(button.dataset.protocol===protocol));button.disabled=!!activeRequest;});
 $('effort').hidden=$('effort-label').hidden=anthropic;
 $('max-tokens').hidden=$('max-tokens-label').hidden=!anthropic;
 $('base-url').value=location.origin+(anthropic?'':'/v1');
 $('api-endpoint').value=location.origin+(anthropic?'/v1/messages':'/v1/chat/completions');
 $('api-auth').textContent=anthropic?'x-api-key 或 Authorization: Bearer <API Key> · anthropic-version: 2023-06-01 或 2026-10-21':'Authorization: Bearer <API Key>';
 $('protocol-support').textContent=anthropic?'Anthropic · Beta 测试 · Messages 转换':'OpenAI · Chat Completions';
 $('protocol-note').textContent=anthropic?'Base URL 使用站点根地址，SDK 会追加 /v1/messages。API 支持文本、工具、部分媒体与无签名 thinking 转换，能力取决于模型；网页用于对话测试。不支持显式 tool_choice、beta 扩展或完整 Claude Code；详细限制见 README。':'Base URL 包含 /v1，支持 Chat Completions 与无状态 POST /responses；Responses 多轮需发送完整历史，不提供 response 存储或 Files API，详细限制见 README。';
 const available=modelList.some(item=>item.id===model);
 $('copy-example').disabled=!available||!!activeRequest;$('go-chat').disabled=!available||!!activeRequest;
 if(!available){$('api-example').textContent='暂无可选模型，请先刷新模型列表。';return;}
 const body={model,...(anthropic?{max_tokens:1024}:{}),messages:[{role:'user',content:'你好'}],stream:true};
 const auth=anthropic?'  -H "x-api-key: <你的 API Key>" \\\n  -H "anthropic-version: 2023-06-01"':'  -H "Authorization: Bearer <你的 API Key>"';
 const json=JSON.stringify(body,null,2).replace(/'/g,"'\\''");
 $('api-example').textContent=`curl ${$('api-endpoint').value} \\\n${auth} \\\n  -H "Content-Type: application/json" \\\n  -d '${json}'`;
}
document.querySelectorAll('[data-protocol]').forEach(button=>button.addEventListener('click',()=>setProtocol(button.dataset.protocol)));
$('access-model').addEventListener('change',renderAccess);
$('copy-example').addEventListener('click',async()=>{if($('copy-example').disabled)return;try{await navigator.clipboard.writeText($('api-example').textContent);notice('调用示例已复制，请替换 API Key 占位符');}catch{notice('浏览器不允许自动复制，请手动复制下方示例');}});
$('go-chat').addEventListener('click',()=>{if(activeRequest||$('go-chat').disabled)return;$('model').value=$('access-model').value;updateEfforts();showPage('chat');});
function chatControls(){
 for(const id of ['model','access-model','clear-chat','send-chat','max-tokens'])$(id).disabled=!!activeRequest;
 $('stop-chat').hidden=!activeRequest;
 renderAccess();
}
$('clear-chat').addEventListener('click',()=>{if(activeRequest)return;clearChat();});
$('stop-chat').addEventListener('click',()=>activeRequest?.abort());
$('prompt').addEventListener('keydown', event => {
 if (event.key !== 'Enter' || event.shiftKey || event.ctrlKey || event.altKey || event.metaKey) return;
 // Safari 确认候选词时可能先结束组合输入，再发出 keyCode 229。
 if (event.isComposing || event.keyCode === 229) return;
 event.preventDefault();
 if (!event.repeat && !$('send-chat').disabled && event.target.value.trim()) {
  $('chat-form').requestSubmit($('send-chat'));
 }
});
$('chat-form').addEventListener('submit',async event=>{
 event.preventDefault();if(activeRequest)return;const text=$('prompt').value.trim();if(!text)return;
 const requestProtocol=protocol,generation=sessionGeneration;
 if(requestProtocol==='anthropic'&&(!Number.isSafeInteger(Number($('max-tokens').value))||Number($('max-tokens').value)<=0)){notice('最大输出 tokens 必须是安全的正整数');return;}
 notice('');message('user',text);$('prompt').value='';const answer=message('assistant','正在等待模型…');
 const controller=new AbortController();activeRequest=controller;chatControls();$('effort').disabled=true;
 let content='',reasoning='',details,reasonText,usage,finished=false;const tools=new Map();const outgoing=[...history,{role:'user',content:text}];
 try{
  const body={model:$('model').value,messages:outgoing,stream:true,conversationId:conversation};if($('effort').value)body.reasoning_effort=$('effort').value;
  const anthropicBody={model:$('model').value,max_tokens:Number($('max-tokens').value),messages:outgoing,stream:true};
  const response=requestProtocol==='anthropic'?await api('messages',{conversation_id:conversation,request:anthropicBody},controller.signal):await api('chat',body,controller.signal);
  if(!response.ok){const err=await response.json();throw new Error(err.error?.message||err.error||`HTTP ${response.status}`);}
  const reader=response.body.getReader(),decoder=new TextDecoder();let buffer='';
  const processFrame=frame=>{
   const payload=frame.split('\n').filter(l=>l.startsWith('data:')).map(l=>l.slice(5).trimStart()).join('\n');if(!payload)return;
   if(payload==='[DONE]'){if(requestProtocol==='openai')finished=true;return;}
   const part=JSON.parse(payload);if(part.error)throw new Error(part.error.message||'上游流式响应发生错误');
   if(requestProtocol==='anthropic'){
    if(part.type==='error')throw new Error('上游流式响应发生错误');
    if(part.type==='content_block_delta'&&part.delta?.type==='text_delta'){content+=part.delta.text||'';answer.content.textContent=content;}
    if(part.type==='message_delta'&&part.usage)usage=part.usage;
    if(part.type==='message_stop')finished=true;
    $('messages').scrollTop=$('messages').scrollHeight;return;
   }
   const delta=part.choices?.[0]?.delta||{};content+=delta.content||'';
   if(delta.reasoning_content){reasoning+=delta.reasoning_content;if(!details){details=document.createElement('details');const summary=document.createElement('summary');summary.textContent='查看推理内容';reasonText=document.createElement('pre');details.append(summary,reasonText);answer.el.insertBefore(details,answer.content);}reasonText.textContent=reasoning;}
   for(const call of delta.tool_calls||[]){const prev=tools.get(call.index)||{name:'',arguments:''};prev.name+=call.function?.name||'';prev.arguments+=call.function?.arguments||'';tools.set(call.index,prev);}
   const toolText=tools.size?'\n\n工具调用（仅展示，不执行）：\n'+[...tools.values()].map(t=>`${t.name}\n${t.arguments}`).join('\n'):'';
   answer.content.textContent=content+toolText||'模型正在思考…';
   if(part.usage)usage=part.usage;
   $('messages').scrollTop=$('messages').scrollHeight;
  };
  while(true){const{value,done}=await reader.read();if(controller.signal.aborted){const error=new Error('已停止生成');error.name='AbortError';throw error;}buffer+=done?decoder.decode():decoder.decode(value,{stream:true});buffer=buffer.replace(/\r\n/g,'\n');let split;while((split=buffer.indexOf('\n\n'))>=0){processFrame(buffer.slice(0,split));buffer=buffer.slice(split+2);}if(done){if(buffer.trim())processFrame(buffer);break;}}
  if(!finished)throw new Error('响应提前中断，可重新发送问题');
  if(!content&&!tools.size)answer.content.textContent='模型未返回文本内容。';
  history=[...outgoing,{role:'assistant',content:content||(requestProtocol==='openai'?'[本轮返回了工具调用，控制台未执行工具]':'')}];
  $('usage').textContent=requestProtocol==='anthropic'?(usage?.input_tokens!=null||usage?.output_tokens!=null?`输入 ${usage.input_tokens??'—'} · 输出 ${usage.output_tokens??'—'} tokens`:'上游未返回用量'):(usage?`输入 ${usage.prompt_tokens??'—'} · 输出 ${usage.completion_tokens??'—'} · 总计 ${usage.total_tokens??'—'} tokens`:'上游未返回用量');
 }catch(e){if(generation===sessionGeneration){const msg=e.name==='AbortError'?'已停止生成':e.message;answer.content.textContent=(content?content+'\n\n':'')+msg;$('usage').textContent=msg;}}
 finally{controller.abort();activeRequest=undefined;chatControls();updateEfforts();if(generation===sessionGeneration)refreshStatus();}
});
renderAccess();
$('reveal-key').addEventListener('click',async()=>{try{$('api-key').value=(await jsonAPI('access',{})).api_key;$('api-key').type='text';}catch(e){notice(e.message);}});
$('copy-key').addEventListener('click',async()=>{const generation=sessionGeneration;try{if(!$('api-key').value)$('api-key').value=(await jsonAPI('access',{})).api_key;await navigator.clipboard.writeText($('api-key').value);if(generation===sessionGeneration)notice('API Key 已复制');}catch{if(generation!==sessionGeneration)return;$('api-key').type='text';$('api-key').select();notice('浏览器不允许自动复制，请手动复制选中的密钥');}});
jsonAPI('session').then(signedIn).catch(()=>{});
