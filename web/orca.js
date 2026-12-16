// Orca 能力前端：Automations（定时/事件/webhook/一次性）、Artifacts（产物分享）、
// Design Mode（元素抓取）、Split Anything（分屏布局）、diff 行内批注。
import { api, escape, ico, option, cwClock, toast, refreshContent, navigate, askAssistant, dialog, confirmDialog, listPageSlice, listPager } from './app.js'
import { work, openWorkIssue, loadWork } from './work.js'

export const orca = {
  loaded:false, loading:false, error:'',
  tab:'tools',              // tools | automations | artifacts | elements | layouts | reviews
  tools:[],                 // 可直调的本地工具目录
  tool:null,                // 当前选中工具
  toolResult:null,          // 最近一次工具输出
  toolBusy:false,
  projectStatus:null,       // 项目分支与未提交数
  projectId:'',             // Orca 当前选择的项目目录
  automations:[], artifacts:[], elements:[], layouts:[], reviews:[],
  runs:[],                  // 当前自动化的运行历史
  executors:[],             // 执行器目录（从 work 模块同步）
  runFor:'',                // 正在查看运行历史的自动化
  issueId:'',               // 关联任务（从看板进入时带过来）
  busy:false,
}

const automationTriggers = [
  ['schedule','定时（cron）'],['event','事件触发'],['webhook','Webhook'],['once','一次性等待'],
]
const automationStatusMeta = {
  pending:['排队中','pending'], dispatched:['已派发','running'], completed:['已完成','success'],
  skipped_precheck:['预检跳过','pending'], skipped_missed:['错过未跑','pending'],
  dispatch_failed:['派发失败','warning'], cancelled:['已取消','pending'],
}
const panelKinds = [['agent','Agent 会话'],['terminal','终端'],['diff','Diff'],['browser','浏览器'],['artifact','产物']]

async function orcaApi(path, method='GET', value) {
  return api(path, method, value)
}

export async function loadOrca(force=false) {
  if (orca.loading || (orca.loaded && !force)) return
  orca.loading=true
  orca.error=''
  try {
    const [automations,artifacts,elements,layouts]=await Promise.all([
      orcaApi('/work/automations').catch(()=>[]),
      orcaApi(`/work/artifacts${orca.issueId?`?issueId=${encodeURIComponent(orca.issueId)}`:''}`).catch(()=>[]),
      orcaApi(`/work/elements${orca.issueId?`?issueId=${encodeURIComponent(orca.issueId)}`:''}`).catch(()=>[]),
      orcaApi('/work/layouts').catch(()=>[]),
    ])
    const projectId=orca.projectId||work.projects?.[0]?.id||''
    const [tools, status]=await Promise.all([
      orcaApi('/orca/tools').catch(()=>[]),
      projectId?orcaApi(`/orca/project-status?projectId=${encodeURIComponent(projectId)}`).catch(()=>null):Promise.resolve(null),
    ])
    Object.assign(orca,{automations:automations||[],artifacts:artifacts||[],elements:elements||[],layouts:layouts||[],executors:work.executors||[],tools:tools||[],projectStatus:status,projectId,loaded:true})
  } catch (error) {
    orca.error=error.message
  } finally {
    orca.loading=false
    if (document.querySelector('.orca-page')) refreshContent(false)
  }
}

function orcaCurrent() {
  return Boolean(document.querySelector('.orca-page'))
}

async function openOrcaChat(prompt, projectId='') {
  let issue=orca.issueId?work.issues.find((item)=>item.id===orca.issueId):null
  if (orca.issueId && !issue) {
    await loadWork(true)
    issue=work.issues.find((item)=>item.id===orca.issueId)||{id:orca.issueId,title:'当前任务'}
  }
  askAssistant(issue,prompt,projectId)
}

// ---------- Automations ----------

// orcaFormDialog 统一「新建/编辑」弹窗：和看板的新建任务一致，不再在列表里内联展开表单。
function orcaFormDialog(title, content) {
  dialog(title, content)
  document.querySelector('#modal form input:not([type="hidden"]),#modal form select,#modal form textarea')?.focus()
}

function orcaFormError(form, message) {
  const box=form.closest('dialog')?.querySelector('.dialog-body > [role="alert"]')
  if (box) { box.textContent=message; box.hidden=false; box.scrollIntoView({block:'nearest'}) }
  else toast(message,true)
}

function automationFormView(form) {
  const trigger=form?.trigger||'schedule'
  // 四个触发方式的条件字段一次性渲染，靠 data-trigger-panel 控制显隐：
  // 弹窗里切换触发方式不能整窗重绘，否则已输入的指令会被清空。
  return `<form id="orca-automation-form" data-id="${escape(form?.id||'')}">
    <label>名称<input name="name" value="${escape(form?.name||'')}" required maxlength="80"></label>
    <label>指令<textarea name="prompt" rows="3" required>${escape(form?.prompt||'')}</textarea></label>
    <label>触发方式<select name="trigger">${automationTriggers.map(([id,label])=>option(id,label,trigger)).join('')}</select></label>
    <label data-trigger-panel="schedule" ${trigger==='schedule'?'':'hidden'}>cron（分 时 日 月 周）<input name="rrule" value="${escape(form?.rrule||'0 9 * * 1-5')}" ${trigger==='schedule'?'required':''}></label>
    <label data-trigger-panel="event" ${trigger==='event'?'':'hidden'}>事件（source:event，逗号分隔）<input name="events" value="${escape((form?.events||[]).join(', '))}" placeholder="github:pr_opened, linear:issue_moved" ${trigger==='event'?'required':''}></label>
    <label data-trigger-panel="webhook" ${trigger==='webhook'?'':'hidden'}>Webhook 密钥<input name="webhookKey" value="${escape(form?.webhookKey||'')}" placeholder="留空自动生成"></label>
    <label data-trigger-panel="once" ${trigger==='once'?'':'hidden'}>截止时间（RFC3339，留空 7 天后过期）<input name="onceBy" value="${escape(form?.onceBy||'')}" placeholder="2026-12-20T09:00:00Z"></label>
    <label>预检命令（失败则跳过本次运行）<input name="precheck" value="${escape(form?.precheck||'')}" placeholder="npm test"></label>
    <label>执行器<select name="executor"><option value="">平台助手</option>${(orca.executors||[]).map((item)=>option(item.id,item.name,form?.executor||'')).join('')}</select></label>
    <label class="work-check"><input type="checkbox" name="enabled" ${form?.enabled!==false?'checked':''}> 启用</label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

// 触发方式切换时只切换字段显隐，保留用户已填写的名称、指令等内容。
document.addEventListener('change',(event)=>{
  const select=event.target
  if (select.name!=='trigger' || select.form?.id!=='orca-automation-form') return
  select.form.querySelectorAll('[data-trigger-panel]').forEach((node)=>{
    const active=node.dataset.triggerPanel===select.value
    node.hidden=!active
    const input=node.querySelector('input')
    if (input) input.required=active
  })
})

function automationRunsView() {
  if (!orca.runs.length) return ''
  const key=`orca-runs:${orca.runFor||'all'}`
  return `<details class="work-logs" open><summary>运行历史 <small>${orca.runs.length} 条</small></summary><ol>${listPageSlice(key,orca.runs).map((run)=>{
    const meta=automationStatusMeta[run.status]||['未知','pending']
    return `<li><time>${cwClock(run.at)}</time><b>${escape(run.trigger)}</b><span class="pill ${meta.pill}">${meta.label}</span>${run.event?`<code>${escape(run.event)}</code>`:''}${run.error?`<code>${escape(run.error)}</code>`:''}</li>`
  }).join('')}</ol>${listPager(key,orca.runs.length)}</details>`
}

// 工具直调：本地 opencode 小操作，不建任务直接出结果。
function toolsView() {
  const status=orca.projectStatus
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Orca 工具箱</h2><p>可单次运行，也可把工具、项目和问题带入聊天；助手会先确认操作，再执行并把结果归档到当前任务。</p>${status?`<p class="work-usage-line">${status.branch?`${ico('git-fork',13)} ${escape(status.branch)}`:''}${status.dirty!==undefined?` · ${status.dirty} 个未提交文件`:''}</p>`:''}</div></div>
    <div class="orca-tools">${orca.tools.map((tool)=>`<button type="button" class="orca-tool ${orca.tool===tool.id?'picked':''}" data-action="orca-tool-pick" data-id="${escape(tool.id)}"><b>${ico(tool.icon||'bolt',15)} ${escape(tool.name)}</b><small>${escape(tool.description)}</small></button>`).join('')}</div>
    ${orca.tool?`<form id="orca-tool-form" class="work-form" data-id="${escape(orca.tool)}">
      <label>输入${orca.tool!=='ask'?'<small>（会自动带上项目上下文）</small>':''}<textarea name="prompt" rows="4" required placeholder="${orca.tool==='explain'?'server/main.go':orca.tool==='review'?'重点看鉴权改动':orca.tool==='test'?'只跑 handler 包':orca.tool==='plan'?'给登录页加验证码':orca.tool==='fix'?'修复 502 超时':'想问什么'}"></textarea></label>
      <label>项目目录<select name="projectId"><option value="">不指定</option>${(work.projects||[]).map((item)=>option(item.id,item.name,orca.projectId||work.projects?.[0]?.id||'')).join('')}</select></label>
      <label>超时（秒）<input name="timeoutSeconds" type="number" min="10" max="600" value="120"></label>
      <div class="actions"><button type="submit" class="button primary" ${orca.toolBusy?'disabled':''}>${orca.toolBusy?'执行中…':'直接运行'}</button><button type="button" class="button" data-action="orca-tool-chat" data-id="${escape(orca.tool)}">交给聊天助手</button></div>
      <p class="muted">聊天助手会使用所选 Orca 能力，并在执行前请求确认；关联任务时结果自动归档。</p>
    </form>`:''}
    ${orca.toolResult?`<div class="work-diff"><header><b>${escape(orca.toolResult.tool)}</b><small>${orca.toolResult.seconds?`${Math.round(orca.toolResult.seconds)} 秒`:''}</small><div class="actions"><button type="button" class="button" data-action="orca-tool-chat-result">继续聊结果</button><button type="button" class="button" data-action="orca-tool-promote" data-id="issue">转看板任务</button><button type="button" class="button" data-action="orca-tool-promote" data-id="artifact">转产物</button></div></header><pre>${escape(orca.toolResult.output||'没有输出')}</pre>${orca.toolResult.tools?.length?`<details><summary>工具调用 ${orca.toolResult.tools.length} 步</summary><ol class="cw-execution-tools">${orca.toolResult.tools.map((step)=>`<li><span class="cw-step-marker" data-state="${escape(step.status)}"></span><span>${escape(step.name)}</span>${step.detail?`<code>${escape(step.detail)}</code>`:''}</li>`).join('')}</ol></details>`:''}</div>`:''}
  </div>`
}

function automationsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Automations</h2><p>定时、事件、webhook 或一次性等待都能触发；预检失败自动跳过，不浪费执行器。</p></div><button type="button" class="button primary" data-action="orca-automation-new">${ico('plus',13)} 新建</button></div>
    <ul class="work-list">${orca.automations.length?listPageSlice('orca-automations',orca.automations).map((item)=>`<li>
      <header><b>${escape(item.name)}</b>${item.owner==='平台预置'?'<span class="pill pending" title="平台预置示例，改好触发条件再启用">示例</span>':''}<span class="pill ${item.enabled?'success':'pending'}">${item.enabled?'已启用':'已停用'}</span></header>
      <p class="muted">${escape((item.prompt||'').replace(/\s+/g,' ').slice(0,120))}${(item.prompt||'').length>120?'…':''}</p>
      <p>${escape(item.trigger)}${item.rrule?` · <code>${escape(item.rrule)}</code>`:''}${item.events?.length?` · ${escape(item.events.join(', '))}`:''}${item.onceBy?` · 截止 ${cwClock(item.onceBy)}`:''}${item.nextRunAt?` · 下次 ${cwClock(item.nextRunAt)}`:''} · 已运行 ${item.runs||0} 次</p>
      ${item.webhookKey?`<p>Webhook：<code>/public/work/automations/${escape(item.id)}/webhook/${escape(item.webhookKey)}</code>${item.owner==='平台预置'?' <small>（示例密钥，启用前请更换）</small>':''}</p>`:''}
      <div class="actions">
        <button type="button" class="button primary" data-action="orca-automation-trigger" data-id="${escape(item.id)}">立即运行</button>
        <button type="button" class="button" data-action="orca-automation-runs" data-id="${escape(item.id)}">运行历史</button>
        <button type="button" class="button" data-action="orca-automation-edit" data-id="${escape(item.id)}">编辑</button>
        <button type="button" class="button" data-action="orca-automation-delete" data-id="${escape(item.id)}">删除</button>
      </div>
      ${orca.runFor===item.id?automationRunsView():''}
    </li>`).join(''):'<li class="work-empty">还没有自动化。</li>'}</ul>${listPager('orca-automations',orca.automations.length)}
  </div>`
}

// ---------- Artifacts ----------

function artifactFormView(form) {
  const current=form?.contentType||'text/markdown'
  return `<form id="orca-artifact-form" data-id="${escape(form?.id||'')}">
    <label>名称<input name="name" value="${escape(form?.name||'')}" required maxlength="120"></label>
    <label>类型<select name="contentType">${option('text/markdown','Markdown',current)}${option('text/html','HTML',current)}</select></label>
    <label>内容<textarea name="content" rows="8" required>${escape(form?.content||'')}</textarea></label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function artifactsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>产物</h2><p>Agent 产出的报告、页面可直接预览；生成分享链接后匿名可读，过期自动失效。</p></div><button type="button" class="button primary" data-action="orca-artifact-new">${ico('plus',13)} 新建</button></div>
    <ul class="work-list">${orca.artifacts.length?listPageSlice('orca-artifacts',orca.artifacts).map((item)=>`<li>
      <header><b>${escape(item.name)}</b><span class="pill pending">${escape(item.contentType)}</span></header>
      <p>${item.size||0} 字节${item.shareToken?` · 已分享（${escape(item.shareExpires||'')} 过期）`:' · 未分享'}</p>
      <div class="actions">
        <button type="button" class="button" data-action="orca-artifact-preview" data-id="${escape(item.id)}">预览</button>
        <button type="button" class="button" data-action="orca-artifact-share" data-id="${escape(item.id)}">生成分享链接</button>
      </div>
    </li>`).join(''):'<li class="work-empty">还没有产物。</li>'}</ul>${listPager('orca-artifacts',orca.artifacts.length)}
  </div>`
}

// ---------- Design Mode ----------

function elementFormView() {
  return `<form id="orca-element-form">
    <label>页面 URL<input name="pageUrl" placeholder="https://example.com/page" required></label>
    <label>标签<input name="tagName" placeholder="button" required></label>
    <label>选择器<input name="selector" placeholder="#save-btn" required></label>
    <label>文本<input name="textSnippet" placeholder="保存"></label>
    <label>样式（key: value; 每行一个）<textarea name="styles" rows="3" placeholder="color: #fff&#10;fontSize: 14px"></textarea></label>
    <label>批注<textarea name="note" rows="3" placeholder="这里改成分主按钮"></textarea></label>
    <div class="actions"><button type="submit" class="button primary">添加元素</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function elementsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Design Mode</h2><p>在页面上点选元素，把选择器、文本与样式带进对话；URL 去参数、敏感样式自动丢弃。</p></div><button type="button" class="button primary" data-action="orca-element-new">${ico('plus',13)} 添加元素</button></div>
    <ul class="work-list">${orca.elements.length?listPageSlice('orca-elements',orca.elements).map((item)=>`<li>
      <header><b>&lt;${escape(item.tagName)}&gt; ${escape(item.selector)}</b><small>${cwClock(item.at)}</small></header>
      ${item.pageUrl?`<p>${escape(item.pageUrl)}</p>`:''}
      ${item.textSnippet?`<p>文本：${escape(item.textSnippet)}</p>`:''}
      ${item.styles&&Object.keys(item.styles).length?`<p>样式：${escape(Object.entries(item.styles).map(([k,v])=>`${k}: ${v}`).join('; '))}</p>`:''}
      ${item.note?`<p>批注：${escape(item.note)}</p>`:''}
    </li>`).join(''):'<li class="work-empty">还没有抓取元素。</li>'}</ul>${listPager('orca-elements',orca.elements.length)}
  </div>`
}

// ---------- Split Anything ----------

function layoutFormView(form) {
  if (!form) return ''
  const panels=form.panels||[{id:'p1',kind:'agent'},{id:'p2',kind:'diff'}]
  return `<form id="orca-layout-form" data-id="${escape(form.id||'')}">
    <label>布局名称<input name="name" value="${escape(form.name||'')}" maxlength="60"></label>
    <label>面板（逗号分隔，如 agent,diff,terminal）<input name="panels" value="${escape(panels.map((item)=>item.kind).join(','))}" required></label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function layoutsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Split Anything</h2><p>把 Agent、终端、Diff、浏览器、产物并排摆放，布局持久化，下次直接恢复。</p></div><button type="button" class="button primary" data-action="orca-layout-new">${ico('plus',13)} 新建布局</button></div>
    <ul class="work-list">${orca.layouts.length?listPageSlice('orca-layouts',orca.layouts).map((item)=>`<li>
      <header><b>${escape(item.name)}</b><small>${item.panels.length} 个面板</small></header>
      <div class="orca-split">${item.panels.map((panel)=>`<div class="orca-panel" style="flex:${panel.size||1}"><small>${escape(panel.kind)}</small><b>${escape(panel.title||panel.kind)}</b></div>`).join('')}</div>
      <div class="actions"><button type="button" class="button" data-action="orca-layout-delete" data-id="${escape(item.id)}">删除</button></div>
    </li>`).join(''):'<li class="work-empty">还没有分屏布局。</li>'}</ul>${listPager('orca-layouts',orca.layouts.length)}
  </div>`
}

// ---------- diff 行内批注 ----------

function reviewFormView() {
  return `<form id="orca-review-form">
    <label>任务 ID<input name="issueId" value="${escape(orca.issueId||'')}" placeholder="issue-xxx" required>${orca.issueId?'<small>已关联当前任务</small>':''}</label>
    <label>文件<input name="file" placeholder="web/app.js" required></label>
    <label>行号<input name="line" type="number" min="1" placeholder="42"></label>
    <label>批注<textarea name="content" rows="4" required></textarea></label>
    <div class="actions"><button type="submit" class="button primary">添加批注</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function reviewsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>行内批注</h2><p>在 diff 的具体行留意见，一键回传给执行器，自动派一轮修复。</p></div><div class="actions"><button type="button" class="button" data-action="orca-review-new">${ico('plus',13)} 添加批注</button>${orca.issueId&&orca.reviews.some((item)=>!item.resolved&&!item.sentToAgent)?`<button type="button" class="button primary" data-action="orca-review-send" data-id="${escape(orca.issueId)}">回传并修复</button>`:''}</div></div>
    <ul class="work-list">${orca.reviews.length?listPageSlice('orca-reviews',orca.reviews).map((item)=>`<li class="${item.resolved?'read':''}">
      <header><b>${escape(item.file)}${item.line?`:${item.line}`:''}</b><span class="pill ${item.sentToAgent?'success':'warning'}">${item.sentToAgent?'已回传':'待回传'}</span></header>
      <p>${escape(item.content)}</p>
      <div class="actions">${!item.resolved?`<button type="button" class="button" data-action="orca-review-resolve" data-id="${escape(item.id)}">标记已处理</button>`:''}</div>
    </li>`).join(''):'<li class="work-empty">还没有批注。</li>'}</ul>${listPager('orca-reviews',orca.reviews.length)}
  </div>`
}

export function orcaPage() {
  if (!orca.loaded && !orca.loading) void loadOrca()
  const tabs=[['tools','工具直调'],['automations','Automations'],['artifacts','产物'],['elements','Design Mode'],['layouts','分屏'],['reviews','行内批注']]
  const body=orca.error?`<p class="callout error" role="alert">${escape(orca.error)}</p>`
    : orca.loading&&!orca.loaded?'<p class="muted">正在载入 Orca 能力…</p>'
    : orca.tab==='tools'?toolsView()
    : orca.tab==='artifacts'?artifactsView()
    : orca.tab==='elements'?elementsView()
    : orca.tab==='layouts'?layoutsView()
    : orca.tab==='reviews'?reviewsView()
    : automationsView()
  return `<div class="work-page orca-page">
    <header class="work-head"><div><h1>Orca 能力</h1><p>并行开发环境：自动化触发、产物分享、页面元素抓取、分屏与 diff 审阅。</p></div><div class="actions"><button type="button" class="button" data-action="orca-refresh">刷新</button></div></header>
    <nav class="work-tabs" aria-label="Orca 视图">${tabs.map(([id,label])=>`<button type="button" data-action="orca-tab" data-id="${id}" aria-pressed="${orca.tab===id}">${label}</button>`).join('')}</nav>
    ${body}
  </div>`
}

export async function loadOrcaReviews(issueId) {
  orca.issueId=issueId||''
  try {
    orca.reviews=await orcaApi(`/work/review-comments${issueId?`?issueId=${encodeURIComponent(issueId)}`:''}`)
  } catch {
    orca.reviews=[]
  }
  if (orcaCurrent()) refreshContent(false)
}

export async function orcaAction(action, target) {
  if (orca.busy) return
  const id=target.dataset.id||''
  try {
    switch (action) {
      case 'orca-tab': orca.tab=id; orca.runFor=''; if (id==='tools') void loadOrca(); refreshContent(false); break
      case 'orca-tool-pick': orca.tool=orca.tool===id?'':id; orca.toolResult=null; refreshContent(false); break
      case 'orca-tool-chat': {
        const form=document.querySelector('#orca-tool-form')
        const value=form?Object.fromEntries(new FormData(form)):{}
        const prompt=String(value.prompt||'').trim()
        if (!prompt) { toast('先写清希望 Orca 处理什么',true); break }
        if (id!=='ask'&&!value.projectId) { toast('先选择一个项目目录',true); break }
        orca.projectId=String(value.projectId||'')
        await openOrcaChat(`请明确使用 Orca 工具「${id}」处理下面的请求。先结合当前任务和项目上下文理解范围；如果需要修改文件，先说明计划并等待我的确认。\n\n用户请求：${prompt}`,orca.projectId)
        break
      }
      case 'orca-tool-chat-result': {
        const result=orca.toolResult
        if (!result) break
        await openOrcaChat(`请基于 Orca「${result.tool}」刚才的结果继续协作：指出结论、风险和下一步；如果我要求修改，再调用合适的 Orca 工具。\n\nOrca 输出：\n${String(result.output||'').slice(0,8000)}`,result.projectId||'')
        break
      }
      case 'orca-tool-promote': {
        orca.busy=true
        const promoted=await orcaApi('/orca/tools/promote','POST',{result:orca.toolResult,target:id})
        toast(id==='issue'?'已转成看板任务，可去工作看板派发执行':'已保存为产物，可在产物页分享')
        if (id==='issue') { navigate('work'); await openWorkIssue(promoted.id) }
        else await loadOrca(true)
        break
      }
      case 'orca-refresh': await loadOrca(true); break
      case 'orca-automation-new': orcaFormDialog('新建自动化',automationFormView({trigger:'schedule',enabled:true})); break
      case 'orca-automation-edit': {
        const item=orca.automations.find((row)=>row.id===id)
        if (item) orcaFormDialog('编辑自动化 · '+escape(item.name),automationFormView(item))
        break
      }
      case 'orca-automation-delete': {
        if (!(await confirmDialog('删除这个自动化？'))) return
        await orcaApi(`/work/automations/${encodeURIComponent(id)}`,'DELETE')
        await loadOrca(true)
        break
      }
      case 'orca-automation-trigger': {
        orca.busy=true
        await orcaApi(`/work/automations/${encodeURIComponent(id)}/trigger`,'POST',{})
        toast('已触发一次运行')
        await loadOrca(true)
        break
      }
      case 'orca-automation-runs': {
        orca.runFor=orca.runFor===id?'':id
        orca.runs=orca.runFor?await orcaApi(`/work/automations/${encodeURIComponent(id)}/runs`):[]
        refreshContent(false)
        break
      }
      case 'orca-artifact-new': orcaFormDialog('新建产物',artifactFormView({})); break
      case 'orca-artifact-share': {
        const share=await orcaApi(`/work/artifacts/${encodeURIComponent(id)}/share`,'POST',{})
        await copyText(share.url||'')
        toast('分享链接已复制')
        await loadOrca(true)
        break
      }
      case 'orca-artifact-preview': {
        const list=await orcaApi(`/work/artifacts${orca.issueId?`?issueId=${encodeURIComponent(orca.issueId)}`:''}`)
        const item=list.find((row)=>row.id===id)
        if (item?.shareToken) window.open(`/public/artifacts/${item.shareToken}`,'_blank','noopener')
        else toast('请先生成分享链接再预览',true)
        break
      }
      case 'orca-layout-new': orcaFormDialog('新建分屏布局',layoutFormView({panels:[{id:'p1',kind:'agent'},{id:'p2',kind:'diff'}]})); break
      case 'orca-layout-delete': {
        if (!(await confirmDialog('删除这个布局？'))) return
        await orcaApi(`/work/layouts/${encodeURIComponent(id)}`,'DELETE')
        await loadOrca(true)
        break
      }
      case 'orca-review-new': orcaFormDialog('添加行内批注',reviewFormView()); break
      case 'orca-element-new': orcaFormDialog('添加页面元素',elementFormView()); break
      case 'orca-review-send': {
        orca.busy=true
        const sent=await orcaApi(`/work/issues/${encodeURIComponent(id)}/review-comments/send`,'POST',{})
        toast(sent.content?.includes('自动派发')?'批注已回传，修复执行已派发':'批注已回传')
        await loadOrcaReviews(id)
        break
      }
      case 'orca-review-resolve': {
        await orcaApi(`/work/review-comments/${encodeURIComponent(id)}/resolve`,'POST',{})
        await loadOrcaReviews(orca.issueId)
        break
      }
      default: return
    }
  } catch (error) {
    toast(error.message,true)
  } finally {
    orca.busy=false
    if (orcaCurrent()) refreshContent(false)
  }
}

export async function submitOrcaTool(form) {
  const value=Object.fromEntries(new FormData(form))
  orca.toolBusy=true
  orca.toolResult=null
  refreshContent(false)
  try {
    orca.projectId=String(value.projectId||'')
    const result=await orcaApi('/orca/tools/run','POST',{
      tool:orca.tool, prompt:value.prompt, projectId:orca.projectId, issueId:orca.issueId||'',
      timeoutSeconds:Number(value.timeoutSeconds)||120,
    })
    orca.toolResult={...result,projectId:orca.projectId}
    if (orca.toolResult.artifactId) {
      toast('Orca 结果已归档到当前任务')
      await loadOrca(true)
    }
  } catch (error) {
    toast(error.message,true)
  } finally {
    orca.toolBusy=false
    if (orcaCurrent()) refreshContent(false)
  }
}

export async function submitOrcaAutomation(form) {
  const value=Object.fromEntries(new FormData(form))
  const payload={
    name:value.name, prompt:value.prompt, trigger:value.trigger,
    rrule:value.rrule||'', events:String(value.events||'').split(',').map((item)=>item.trim()).filter(Boolean),
    webhookKey:value.webhookKey||'', onceBy:value.onceBy||'', precheck:value.precheck||'',
    executor:value.executor||'', enabled:form.elements.enabled.checked,
  }
  try {
    const id=form.dataset.id
    await orcaApi(id?`/work/automations/${encodeURIComponent(id)}`:'/work/automations',id?'PUT':'POST',payload)
    form.closest('dialog')?.close()
    toast('自动化已保存')
    await loadOrca(true)
  } catch (error) {
    orcaFormError(form,error.message)
  }
}

export async function submitOrcaArtifact(form) {
  const value=Object.fromEntries(new FormData(form))
  try {
    await orcaApi('/work/artifacts','POST',{name:value.name,contentType:value.contentType,content:value.content,issueId:orca.issueId||''})
    form.closest('dialog')?.close()
    toast('产物已保存')
    await loadOrca(true)
  } catch (error) {
    orcaFormError(form,error.message)
  }
}

export async function submitOrcaElement(form) {
  const value=Object.fromEntries(new FormData(form))
  const styles={}
  for (const line of String(value.styles||'').split('\n')) {
    const [key, ...rest]=line.split(':')
    if (!key||!rest.length) continue
    styles[key.trim()]=rest.join(':').trim()
  }
  try {
    await orcaApi('/work/elements','POST',{
      pageUrl:value.pageUrl, tagName:value.tagName, selector:value.selector,
      textSnippet:value.textSnippet, styles, note:value.note, issueId:orca.issueId,
    })
    form.closest('dialog')?.close()
    toast('已添加页面元素')
    await loadOrca(true)
  } catch (error) {
    orcaFormError(form,error.message)
  }
}

export async function submitOrcaLayout(form) {
  const value=Object.fromEntries(new FormData(form))
  const panels=String(value.panels||'').split(',').map((kind,index)=>({id:`p${index+1}`,kind:kind.trim(),size:1})).filter((item)=>item.kind)
  if (!panels.length) { orcaFormError(form,'请至少填写一个面板。'); return }
  try {
    await orcaApi('/work/layouts','POST',{name:value.name,panels,issueId:orca.issueId})
    form.closest('dialog')?.close()
    toast('布局已保存')
    await loadOrca(true)
  } catch (error) {
    orcaFormError(form,error.message)
  }
}

export async function submitOrcaReview(form) {
  const value=Object.fromEntries(new FormData(form))
  try {
    await orcaApi(`/work/issues/${encodeURIComponent(value.issueId)}/review-comments`,'POST',{
      file:value.file, line:Number(value.line)||0, content:value.content,
    })
    form.closest('dialog')?.close()
    toast('批注已添加')
    await loadOrcaReviews(value.issueId)
  } catch (error) {
    orcaFormError(form,error.message)
  }
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    // 剪贴板不可用时静默失败，避免打断操作。
  }
}
