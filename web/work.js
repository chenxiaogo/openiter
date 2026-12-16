// 工作看板（对齐 Multica 的 Issue 看板）：任务指派给执行器 Agent，自动领取执行，
// 产出进评审门禁；Playbook 沉淀复用经验，Autopilots 定时跑重复工作，Inbox 只提醒需要人决策的事。
import { api, apiEventStream, runEventStream, readChatEvents, escape, ico, cwClock, cwRich, option, db, toast, refreshContent, navigate, can, askAssistant, openWorkIssueSession, dialog, confirmDialog, jump, pendingApprovals, refreshPendingApprovals, allAgentTeams, agentTeamInfo, agentTeamOf, agentCapabilityInfo, flowTeamId, listPageSlice, listPager } from './app.js'
import { orca, loadOrca, loadOrcaReviews } from './orca.js'
import { t } from './i18n/index.js'

// copyText 复制到剪贴板：app.js 的同名函数未导出，这里用同一套回落逻辑。
async function copyText(text) {
  const value = text == null ? '' : String(text)
  if (!value) return
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(value)
    } else {
      const area = document.createElement('textarea')
      area.value = value
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      document.execCommand('copy')
      area.remove()
    }
  } catch {
    // 剪贴板不可用时静默失败，避免打断操作。
  }
}

export const work = {
  loaded:false, loading:false, error:'',
  issues:[], skills:[], autopilots:[], inbox:[], reviewHistory:[], usage:[], squadUsage:[], executors:[], projects:[], blueprintProjects:[], blueprintAgents:{}, blueprintCLIProjects:{},
  tab:'board',          // board | skills | autopilots | inbox | usage
  detail:'',            // 展开详情的 Issue ID
  // 任务详情里内联展开的「开始执行」面板；不再另开弹窗，避免详情与弹窗两层框重叠。
  executing:false,
  comments:[],          // 当前 Issue 的评论时间线
  issueMessages:[],     // 当前任务关联会话中的执行对话与工具返回
  worktrees:[],         // 当前 Issue 的并行工作树（每个 worker 一份隔离副本）
  squads:[],            // 小队：人和 Agent 混编，leader 路由分派
  logs:[],              // 当前 Issue 的可回放执行日志
  issueUsage:null,      // 当前 Issue 的运行次数与成本
  children:[],          // 当前 Issue 的子任务（同 stage 并行，按屏障推进）
  compare:[],           // 多方案横向对比
  tokens:null,          // 真实 token 用量汇总
  issueCost:null,       // 当前 Issue 的真实 token 成本
  diff:null,            // 正在查看的工作树 diff
  triggers:[],          // 渠道建单接入规则
  issueElements:[],     // 当前任务关联的抓取元素（Orca Design Mode）
  issueReviews:[],      // 当前任务的 diff 行内批注（Orca 行内审阅）
  issueArtifacts:[],    // 当前任务关联的产物（Orca Artifacts）
  issueRuns:[],
  issueCalls:[],        // 任务关联的真实 Agent 调用记录（caller → callee）
  parent:null,          // 当前任务的父任务（子任务详情页用于返回上级）
  threads:{},           // 同一任务下各 Agent 正在跑的执行道数（per-thread 并发）
  // 实时链路画布：工作流走 /api/runs/{id}/events，CLI 执行走 /api/chat/executions/{id}/events。
  // 只跟随当前打开的任务详情，关闭详情时必须断开，避免后台持续拉流。
  liveFlow:{runId:'',executionId:'',run:null,execution:null,progress:null,source:null,controller:null,timer:null,tick:0,error:''},
  liveFlowTab:'flow',       // flow=执行链路 / agents=Agent 调用链
  triggerHighlight:'',  // 从通知渠道跳过来时要高亮的接入规则 id
  query:'',             // 看板搜索：标题/描述/标签/指派对象
  group:'all',          // 看板业务线筛选：all 或业务线 ID，与智能体/效能页同口径
  // 看板分页：每列只渲染前 N 条，避免「已完成」这类长列把页面撑爆。
  // page 记录各列当前页（key=state），pageSize 为每页条数（0=全部）。
  page:{},
  pageSize:10,
  visibleStates:null,      // null 表示尚未从本地偏好初始化，数组表示用户勾选的状态
  // boardMode 看板视图模式：column=按状态分列（默认），timeline=按时间倒序单列表。
  boardMode:'column',
  busy:false,
}

// workPageSizeOptions 每页条数选项，供看板工具栏下拉使用。
const workPageSizeOptions = [5, 10, 20, 0]

const workStates = [
  ['pending','待执行'],['running','执行中'],['review','待评审'],['done','已完成'],['cancelled','已取消'],
]
const workStateMeta = Object.fromEntries(workStates.map(([id,label])=>[id,{label,pill:{running:'running',review:'warning',done:'success',cancelled:'muted'}[id]||'pending'}]))
function workBoardState(state) {
  return state==='backlog'||state==='todo'?'pending':state
}
function workIssueStateMeta(issue) {
  const state=workBoardState(issue.state)
  if (state==='pending' && issue.triage) return {label:'待确认',pill:'warning'}
  return workStateMeta[state]||workStateMeta.pending
}
function workVisibleStateIDs() {
  if (work.visibleStates===null) {
    try {
      const stored=JSON.parse(localStorage.getItem('openiter-work-visible-states')||'null')
      const selected=Array.isArray(stored)?new Set(stored.map(workBoardState)):null
      work.visibleStates=workStates.map(([id])=>id).filter((id)=>!selected||selected.has(id))
    } catch {
      work.visibleStates=workStates.map(([id])=>id)
    }
  }
  return work.visibleStates
}
function setWorkVisibleStateIDs(states, source) {
  const open=Boolean(source.closest('.work-state-filter')?.open)
  work.visibleStates=workStates.map(([id])=>id).filter((id)=>states.includes(id))
  try { localStorage.setItem('openiter-work-visible-states',JSON.stringify(work.visibleStates)) } catch {}
  work.page={}
  refreshContent(false)
  if (open) requestAnimationFrame(()=>{ const menu=document.querySelector('.work-state-filter'); if (menu) menu.open=true })
}
const workInboxKinds = {review:['待评审','shield'], blocked:['被阻塞','bolt'], failed:['执行失败','activity'], mention:['提及','message']}

// workGroupOf 取任务归属业务线；历史任务没有 group 字段时按 delivery 兜底，
// 与后端 SaveWorkIssue/启动迁移的口径一致，避免旧数据在业务线筛选里消失。
const workGroupOf = (issue) => issue.group || 'delivery'
// workGroupMatches 判断任务是否命中当前看板业务线筛选。
const workGroupMatches = (issue) => work.group==='all' || workGroupOf(issue)===work.group

// 当前是否停留在消费看板数据的页面：work.js 是独立模块，拿不到 app.js 的 page 变量，
// 只能通过 DOM 判断，避免 ReferenceError: page is not defined。
// 概览首页的指标条/运行状态/Token 趋势也读 work.issues/usage/tokens，必须一并纳入，
// 否则进首页时先渲染空数据，loadWork 回来后不重绘，要等用户手动刷新才显示真实数字。
// 报告归档与效能看板要按 workIssueId 反查任务名，加载完成后同样需要重绘。
// 用页面容器判断而不是模块内 page 变量，避免 app.js 与 work.js 循环依赖。
function currentWorkPage() {
  return Boolean(document.querySelector('.work-page,.home-page,.reports-page,.metrics-page,.approval-desk,.inbox-page'))
}

let workLoad
let workRevision=0
export function loadWork(force=false) {
  if (work.loaded && !force) return
  if (workLoad?.revision===workRevision) return workLoad.promise
  const request={revision:workRevision}
  workLoad=request
  return request.promise=fetchWork(request)
}

export async function refreshWorkOnPulse() {
  await workLoad?.promise
  if (document.querySelector('.work-page')) await loadWork(true)
}

async function fetchWork(request) {
  work.loading=true
  work.error=''
  try {
    const data=await api('/work/bootstrap')
    if (request.revision!==workRevision) return
    Object.assign(work,{issues:data.issues||[],skills:data.skills||[],autopilots:data.autopilots||[],inbox:data.inbox||[],reviewHistory:data.reviewHistory||[],usage:data.usage||[],squadUsage:data.squadUsage||[],executors:data.executors||[],projects:data.projects||[],blueprintProjects:data.blueprintProjects||data.projects||[],blueprintAgents:data.blueprintAgents||{},blueprintCLIProjects:data.blueprintCLIProjects||{},squads:data.squads||[],tokens:data.tokens||null,triggers:data.triggers||[],loaded:true})
  } catch (error) {
    if (request.revision===workRevision) work.error=error.message
  } finally {
    if (workLoad===request) {
      work.loading=false
      workLoad=undefined
      if (request.revision===workRevision) renderWorkUpdate()
    }
  }
}

function renderWorkUpdate() {
  if (!currentWorkPage()) return
  if (document.querySelector('.work-page') && (work.executing || document.activeElement?.matches('.work-page input, .work-page textarea, .work-page select'))) {
    patchWorkBoard()
    return
  }
  const detailScroll=document.querySelector('.work-detail-scroll')?.scrollTop
  const boardScroll=document.querySelector('.work-board')?.scrollLeft
  refreshContent(false)
  const detail=document.querySelector('.work-detail-scroll')
  const board=document.querySelector('.work-board')
  if (detail && detailScroll) detail.scrollTop=detailScroll
  if (board && boardScroll) board.scrollLeft=boardScroll
}

function applyWorkIssue(issue) {
  const index=work.issues.findIndex((item)=>item.id===issue.id)
  if (index<0) work.issues.push(issue)
  else work.issues[index]=issue
}

function workExecutorName(id) {
  if (!id) return '平台助手'
  return work.executors.find((item)=>item.id===id)?.name || id
}

function workIssueAgentIDs(issue) {
  if (Array.isArray(issue.agentIds) && issue.agentIds.length) return issue.agentIds
  return db.configs?.[issue.assignee]?.kind==='agent'?[issue.assignee]:[]
}

function workIssueExecutorID(issue) {
  const agentID=workIssueAgentIDs(issue)[0]
  return agentID?(db.configs?.[agentID]?.executor||''):issue.assignee
}

function workIssueAssignmentLabel(issue) {
  const agentIDs=workIssueAgentIDs(issue)
  if (!agentIDs.length) {
    if (issue.workflowId) return db.workflows?.[issue.workflowId]?.name||issue.workflowId
    return issue.assignee?workExecutorName(issue.assignee):'待安排执行'
  }
  const name=db.configs?.[agentIDs[0]]?.name||agentIDs[0]
  return `${name} · ${workExecutorName(workIssueExecutorID(issue))}${agentIDs.length>1?` · ${agentIDs.length-1} 个附加能力来源`:''}`
}

// workIssueSources 任务卡片的「来源」链接：把任务和执行器 / 执行蓝图 / 研发项目 / 模型
// 这几处设置页里的对象接起来，点一下就能跳到对应配置，避免配完找不到谁在用。
// 只在有对应对象时渲染，空任务不会多出无效链接。
function workIssueSources(issue, linkedExecutorID='') {
  const chips=[]
  const agentIDs=workIssueAgentIDs(issue)
  for (const id of agentIDs) {
    const name=db.configs?.[id]?.name||id
    chips.push(jump('agent',name,`data-agent="${escape(id)}"`,'bot'))
  }
  const executorID=workIssueExecutorID(issue)
  if (executorID && executorID!==linkedExecutorID) chips.push(jump('executor',workExecutorName(executorID),`data-config="${escape(executorID)}"`,'terminal'))
  const flowId=issue.workflowId || (work.detail===issue.id?work.issueRuns[0]?.workflow:'') || ''
  if (flowId && db.workflows?.[flowId]) {
    chips.push(jump('canvas',db.workflows[flowId].name||flowId,`data-flow="${escape(flowId)}"`,'workflow'))
  }
  const project=(db.localProjects||[]).find((item)=>item.id===issue.workspaceId||item.id===issue.projectId)
  if (project) chips.push(jump('devices',project.name||project.id,'','monitor'))
  return chips.length?`<div class="work-card-sources">${chips.join('')}</div>`:''
}

function workCanDispatch(issue) {
  return Boolean(issue && !issue.triage && ['backlog','todo'].includes(issue.state))
}

function workIssueCard(issue) {
  const meta=workIssueStateMeta(issue)
  const unread=work.inbox.some((item)=>item.issueId===issue.id && !item.read)
  const linkedExecutorID=!issue.workflowId&&!workIssueAgentIDs(issue).length?workIssueExecutorID(issue):''
  const assignment=linkedExecutorID
    ? jump('executor',workExecutorName(linkedExecutorID),`data-config="${escape(linkedExecutorID)}"`,'terminal')
    : `${ico('bot',13)}${escape(workIssueAssignmentLabel(issue))}`
  return `<article class="work-card${issue.id===work.detail?' selected':''}" data-action="work-open" data-id="${escape(issue.id)}" tabindex="0" role="button" aria-pressed="${issue.id===work.detail}" aria-label="${escape(issue.title)}">
    <header><b>${escape(issue.title)}</b>${unread?'<i class="work-dot" aria-label="有未读提醒"></i>':''}</header>
    <div class="work-card-group">${ico('users',12)}<button type="button" class="work-group-chip" data-action="jump" data-target="metrics" data-group="${escape(workGroupOf(issue))}" title="查看该业务线效能">${escape(agentTeamInfo(workGroupOf(issue)).name)}</button></div>
    ${issue.body?`<p>${escape(issue.body.slice(0,120))}</p>`:''}
    ${issue.error?`<p class="work-card-error">${escape(issue.error)}</p>`:''}
    <footer><span class="work-assignee">${assignment}</span><span class="pill ${meta.pill}">${meta.label}</span></footer>
    ${workIssueSources(issue, linkedExecutorID)}
    <div class="work-card-actions">
      ${can('work:create')&&workCanDispatch(issue)?`<button type="button" class="button" data-action="work-dispatch" data-id="${escape(issue.id)}" title="开始执行">${ico('play',12)}</button>`:''}
      ${can('work:create')?`<button type="button" class="button danger" data-action="work-delete" data-id="${escape(issue.id)}" title="删除任务" aria-label="删除任务">${ico('x',12)}</button>`:''}
      ${issue.state==='review'?`<button type="button" class="button" data-action="work-review" data-id="${escape(issue.id)}" data-approve="1" title="评审通过">${ico('check',12)}</button><button type="button" class="button" data-action="work-review" data-id="${escape(issue.id)}" data-approve="0" title="驳回">${ico('x',12)}</button><button type="button" class="button" data-action="work-clarify" data-id="${escape(issue.id)}" title="需求澄清">${ico('edit',12)}</button>`:''}
    </div>
  </article>`
}

// workMatchesQuery 看板搜索：标题/描述/标签/执行器名，空串时全部命中。
function workMatchesQuery(issue, query) {
  const q=String(query||'').trim().toLowerCase()
  if (!q) return true
  const haystack=[issue.title, issue.body, (issue.labels||[]).join(' '), issue.priority, issue.assignee, workExecutorName(workIssueExecutorID(issue))].join(' ').toLowerCase()
  return haystack.includes(q)
}
export { workIssueCard, workMatchesQuery }

// workPageSize 当前每页条数：0 表示不分页（全部展开）。
function workPageSize() {
  const size=Number(work.pageSize)
  return Number.isFinite(size)&&size>0?size:0
}

// workPageOf 取某列当前页码（从 1 开始），越界时自动收敛到最后一页。
function workPageOf(state, total) {
  const size=workPageSize()
  if (!size) return 1
  const pages=Math.max(1, Math.ceil(total/size))
  const page=Math.min(Math.max(1, Number(work.page[state])||1), pages)
  if (work.page[state]!==page) work.page[state]=page
  return page
}

// workPager 列底部分页条：只在超过一页时出现，避免空列占位。
function workPager(state, total) {
  const size=workPageSize()
  if (!size || total<=size) return ''
  const pages=Math.ceil(total/size)
  const page=workPageOf(state, total)
  return `<div class="work-pager" data-state="${state}">
    <button type="button" class="button" data-action="work-page" data-state="${state}" data-page="${page-1}" ${page<=1?'disabled':''} aria-label="上一页">${ico('chevron-left',12)}</button>
    <span>${page} / ${pages}</span>
    <button type="button" class="button" data-action="work-page" data-state="${state}" data-page="${page+1}" ${page>=pages?'disabled':''} aria-label="下一页">${ico('chevron-right',12)}</button>
  </div>`
}

// workColumnItems 取某列当前页要渲染的条目（先过滤搜索词，再按页切片）。
function workColumnItems(state) {
  const items=work.issues.filter((issue)=>workBoardState(issue.state)===state && workGroupMatches(issue) && workMatchesQuery(issue, work.query))
  const size=workPageSize()
  if (!size) return {items, total:items.length}
  const page=workPageOf(state, items.length)
  return {items:items.slice((page-1)*size, page*size), total:items.length}
}

function workBoard() {
  const visible=new Set(workVisibleStateIDs())
  const states=workStates.filter(([id])=>visible.has(id))
  if (!states.length) return '<p class="work-board-empty">没有勾选显示状态，请打开“显示状态”重新选择。</p>'
  const columns=states.map(([id,label])=>{
    const {items,total}=workColumnItems(id)
    return `<section class="work-column" data-state="${id}">
      <h3>${label}<span>${total}</span></h3>
      <div class="work-column-body">${items.length?items.map(workIssueCard).join(''):'<p class="work-empty">暂无任务</p>'}</div>
      ${workPager(id, total)}
    </section>`
  }).join('')
  return `<div class="work-board" style="--work-column-count:${states.length}">${columns}</div>`
}

// workTime 把时间戳格式化为「今天 14:32 / 昨天 / 12-05」这类看板友好形式。
function workTime(value) {
  if (!value) return ''
  const date=new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const now=new Date()
  const sameDay=(a,b)=>a.getFullYear()===b.getFullYear()&&a.getMonth()===b.getMonth()&&a.getDate()===b.getDate()
  const pad=(n)=>String(n).padStart(2,'0')
  const hm=`${pad(date.getHours())}:${pad(date.getMinutes())}`
  if (sameDay(date, now)) return `今天 ${hm}`
  const yesterday=new Date(now.getFullYear(), now.getMonth(), now.getDate()-1)
  if (sameDay(date, yesterday)) return `昨天 ${hm}`
  if (date.getFullYear()===now.getFullYear()) return `${pad(date.getMonth()+1)}-${pad(date.getDate())} ${hm}`
  return `${date.getFullYear()}-${pad(date.getMonth()+1)}-${pad(date.getDate())}`
}

// workTimeline 按时间显示：全部任务按更新时间倒序单列，分页展示，避免长列表一次铺满。
function workTimeline() {
  const visible=new Set(workVisibleStateIDs())
  const all=work.issues.filter((issue)=>visible.has(workBoardState(issue.state)) && workGroupMatches(issue) && workMatchesQuery(issue, work.query))
    .slice().sort((a,b)=>new Date(b.updated||b.created||0)-new Date(a.updated||a.created||0))
  const size=workPageSize()
  const page=workPageOf('__timeline', all.length)
  const items=size?all.slice((page-1)*size, page*size):all
  const rows=items.map((issue)=>{
    const meta=workIssueStateMeta(issue)
    return `<article class="work-card work-card-time${issue.id===work.detail?' selected':''}" data-action="work-open" data-id="${escape(issue.id)}" tabindex="0" role="button" aria-pressed="${issue.id===work.detail}">
      <header><b>${escape(issue.title)}</b><span class="pill ${meta.pill}">${meta.label}</span></header>
      ${issue.body?`<p>${escape(issue.body.slice(0,120))}</p>`:''}
      <footer><span class="work-assignee">${ico('bot',13)}${escape(workIssueAssignmentLabel(issue))}</span><time datetime="${escape(issue.updated||issue.created||'')}">${escape(workTime(issue.updated||issue.created))}</time></footer>
    </article>`
  }).join('')
  return `<div class="work-timeline">
    <div class="work-timeline-head"><span>共 ${all.length} 个任务，按更新时间倒序</span></div>
    <div class="work-timeline-body">${rows||'<p class="work-empty">暂无任务</p>'}</div>
    ${workPager('__timeline', all.length)}
  </div>`
}

export function updateWorkSearch(query) {
  work.query=query
  work.page={}
  patchWorkBoard()
}

function patchWorkBoard() {
  const view=document.querySelector('.work-page .work-board, .work-page .work-timeline')
  if (!view) return
  const scrollLeft=view.scrollLeft
  view.outerHTML=work.boardMode==='timeline'?workTimeline():workBoard()
  const board=document.querySelector('.work-page .work-board')
  if (board) board.scrollLeft=scrollLeft
}

export function featureDeliveryWorkflow() {
  const flow=db.workflows?.['openspec-requirement']
  return flow?.enabled && flow.nodes?.some((node)=>node.id==='architecture' && !node.optional) ? flow : null
}

function workExecutionForm(issue, append=false) {
  const previous=work.detail===issue.id?work.issueRuns[0]:null
  const workflowId=issue.workflowId||previous?.workflow||''
  const environment=issue.environment||previous?.environment||''
  const defaults={...issue,workflowId,environment,workspaceId:issue.workspaceId||previous?.localWorkspace?.id||''}
  // 关闭浏览器原生 required 拦截：否则空选项时点击提交毫无反馈，改由下面的校验给出明确提示。
  return `<form id="work-execution-form" class="work-form work-execution-body" novalidate data-id="${escape(issue.id)}" ${append?'data-append-blueprint':''}>
    ${workExecutionPanel(defaults,{append})}
    ${append&&issue.state!=='done'?`<label class="work-check"><input type="checkbox" name="afterReview" ${issue.state==='review'?'checked disabled':issue.state==='running'?'checked':''}> 当前任务评审通过后再启动</label>`:''}
    <div class="actions"><button type="submit" class="button primary" data-execution-submit>开始执行</button><button type="button" class="button" data-action="${append?'close':'work-execution-cancel'}">取消</button></div>
  </form>`
}

// 详情内联执行面板：点「开始执行」后就在「执行」分区展开，不再叠加弹窗。
function workExecutionInline(issue) {
  if (!work.executing || !workCanDispatch(issue)) return ''
  return `<div class="work-execution-inline">${workExecutionForm(issue)}</div>`
}

function workIssueDetail() {
  const issue=work.issues.find((item)=>item.id===work.detail)
  if (!issue) return ''
  const meta=workIssueStateMeta(issue)
  const comments=work.comments.map((comment)=>`<li class="${comment.role==='agent'?'agent':''}"><header><b>${escape(comment.author)}</b><small>${cwClock(comment.at)}</small></header><p>${cwRich(comment.content)}</p></li>`).join('')
  const canRun=workCanDispatch(issue)
  const activeWorkflow=work.issueRuns.some((run)=>['running','waiting','waiting_issue_review'].includes(run.status))
  const retryBlueprint=['failed','rejected'].includes(work.issueRuns[0]?.status)||(!work.issueRuns.length&&issue.executionMode==='workflow'&&issue.workflowId)
  const canSteer=issue.state==='running'&&!activeWorkflow
  // 阻塞关系：列出未完成的前置任务，派发按钮禁用并说明原因。
  const blocked=(issue.blockedBy||[]).map((id)=>work.issues.find((item)=>item.id===id)).filter(Boolean).filter((item)=>item.state!=='done')
  const btn=(action,label,attrs='',style='')=>`<button type="button" class="button ${style}" data-action="${action}" data-id="${escape(issue.id)}" ${attrs}>${label}</button>`
  const group=(title,items)=>items.length?`<div class="work-detail-group"><span class="work-detail-group-label">${title}</span><div class="work-detail-group-buttons">${items.join('')}</div></div>`:''
  const actionGroups=[
    group('执行',[
      // 每个写操作都按后端 requirePermission 的口径显式守卫：
      // 无权限时直接不渲染按钮，比渲染出来点下去才 403 体验好。
      canRun&&!activeWorkflow&&can('work:create')?btn('work-dispatch',work.executing?`${ico('x',13)} 收起执行设置`:`${ico('play',13)} ${retryBlueprint?'重试启动蓝图':issue.error?'重试执行':'开始执行'}`,`${work.busy||blocked.length?'disabled':''} title="${blocked.length?'存在未完成的前置任务':''}"`,'primary'):'',
      issue.state==='review'&&can('pr:review')?btn('work-review','评审通过','data-approve="1"','primary'):'',
      issue.state==='review'&&can('pr:review')?btn('work-review','驳回','data-approve="0"')+btn('work-clarify','需求澄清'):'',
      issue.triage&&can('work:create')?btn('work-accept','接受任务','','primary'):'',
      // 合并需要 pr:merge 权限（后端 MergeWorktree / MergeSelectedWorktree 都校验）。
      issue.state==='review'&&issue.selectedWorktree&&can('pr:merge')?btn('work-merge-selected','合并选中方案','','primary'):'',
      issue.squadId&&canRun&&can('work:create')?btn('work-route','交给小队'):'',
    ].filter(Boolean)),
    group('协作执行',[
      can('work:create')&&!issue.triage&&issue.state!=='cancelled'&&!activeWorkflow?btn('work-workflow-new','追加执行蓝图'):'',
      can('work:create')&&!issue.triage&&issue.state!=='done'?btn('work-worktree-new','并行方案'):'',
    ].filter(Boolean)),
    group('协作',[
      `<button type="button" class="button" data-action="work-open-session" data-id="${escape(issue.id)}" data-session="${escape(issue.sessionId)}" data-title="${escape(issue.title)}">查看会话</button>`,
      btn('work-ask-assistant',`${ico('sparkles',13)} 让助手接手`),
      btn('work-elements','Design Mode 元素'),
      btn('work-reviews','Orca 行内批注'),
      btn('work-artifact-new','Orca 新建产物'),
    ].filter(Boolean)),
    group('沉淀',[
      issue.state==='done'&&can('work:create')?btn('work-distill','沉淀 Playbook'):'',
      can('work:create')?btn('work-skill-from','按草稿沉淀'):'',
      issue.state==='done'&&can('work:create')?btn('work-move','重新打开','data-state="todo"'):'',
      can('work:create')?btn('work-delete','删除任务','','danger'):'',
    ].filter(Boolean)),
  ].filter(Boolean).join('')
  // 头部只保留「任务详情」小标签 + 标题 + 状态/执行器，关闭按钮固定在右上角；
  // 执行次数、优先级、标签、任务 ID 均为次要信息，不再占用头部。
  // 执行器名可点：跳到「执行器」配置页并直接打开对应条目，和设置页形成双向对应。
  const agentIDs=workIssueAgentIDs(issue)
  const executorID=workIssueExecutorID(issue)
  const assigneeChip=agentIDs.length
    ? `<span class="work-detail-meta-item">${ico('bot',13)} ${escape(workIssueAssignmentLabel(issue))}</span>`
    : issue.assignee
      ? jump('executor',escape(workExecutorName(executorID)),`data-config="${escape(executorID)}"`,'terminal')
      : `<span class="work-detail-meta-item">${ico('bot',13)} ${escape(workIssueAssignmentLabel(issue))}</span>`
  const groupChip=jump('metrics',agentTeamInfo(workGroupOf(issue)).name,`data-group="${escape(workGroupOf(issue))}"`,'users')
  const profile=db.configs?.[issue.profileId]
  const profileChip=profile?.cliProfile?jump('framework',`CLI 模板：${profile.name}`,`data-config="${escape(profile.id)}"`,'layers'):''
  const headMeta=[`<span class="pill ${meta.pill}">${meta.label}</span>`,`<span class="work-detail-group-chip">${ico('users',12)}${groupChip}</span>`,assigneeChip,profileChip].filter(Boolean).join('')
  // 详情分区：概览（描述/阻塞/用量）→ 操作 → 执行（蓝图/运行/日志/对话）→ 协作（Orca/子任务/方案/工作树）→ 评论。
  // 分区标题统一用 work-detail-section，避免子区块裸 <h3> 与正文标题混在同一层级。
  const section=(title,inner)=>inner?`<section class="work-detail-section"><h3>${title}</h3>${inner}</section>`:''
  const overview=[
    issue.body?`<div class="work-detail-body">${cwRich(issue.body)}</div>`:'<div class="work-detail-body work-detail-body-empty">暂无任务描述</div>',
    blocked.length?`<p class="work-card-error">${ico('bolt',13)} 被 ${blocked.length} 个前置任务阻塞：${escape(blocked.map((item)=>item.title).join('、'))}</p>`:'',
    workIssueSources(issue),
    workIssueUsageLine(issue),
  ].filter(Boolean).join('')
  const runs=[
    workLiveFlow(issue),
    workIssueWorkflowRuns(),
    workRunLogSection(issue),
    workConversationSection(issue),
  ].filter(Boolean).join('')
  const collab=[
    workOrcaSection(issue),
    workParentSection(issue),
    workThreadSection(issue),
    workChildrenSection(issue),
    workCompareSection(issue),
    workWorktreeSection(issue),
  ].filter(Boolean).join('')
  const sections=[
    section('执行配置',workExecutionInline(issue)),
    section('概览',overview),
    section('验收标准',issue.acceptance?`<div class="work-detail-body">${cwRich(issue.acceptance)}</div>`:''),
    section('操作',actionGroups?`<div class="work-detail-actions">${actionGroups}</div>`:''),
    section('执行',runs),
    section('协作',collab),
    section(`评论 <small>${work.comments.length}</small>`,`<ul class="work-comments">${comments||'<li class="work-empty">还没有评论</li>'}</ul>
      <form class="work-comment-form" data-id="${escape(issue.id)}"><textarea name="content" rows="2" placeholder="${canSteer?'输入要发送给当前执行器的消息…':'补充信息或提出修改意见…'}" aria-label="评论内容" required></textarea><button type="submit" class="button">${canSteer?'插话':'评论'}</button></form>`),
  ].filter(Boolean).join('')
  return `<div class="work-detail-layer">
    <div class="work-detail-backdrop" data-action="work-close" aria-label="关闭详情"></div>
    <aside class="work-detail" role="dialog" aria-modal="true" aria-label="任务详情">
      <header class="work-detail-head">
        <h2>${escape(issue.title)}</h2>
        <div class="work-detail-meta">${headMeta}</div>
        <button type="button" class="work-detail-close" data-action="work-close" aria-label="关闭详情" title="关闭">${ico('x',14)}</button>
      </header>
      <div class="work-detail-scroll">${sections}</div>
    </aside>
  </div>`
}

// ---------------------------------------------------------------------------
// 实时链路画布：把任务正在跑的工作流（Run.Steps）或 CLI 执行（工具调用链）
// 画成节点图，卡点节点脉冲高亮，顶部直接写出「卡在哪一步 / 等多久」。
// 节点尺寸偏小，按详情抽屉的实际宽度自动折行，窄屏也不会横向溢出。
// ---------------------------------------------------------------------------
const LIVE_CARD = {width:140,height:58}
const LIVE_GAP = {x:16,y:28}
const LIVE_AGENT_COLORS = ['#4f6ef7','#16a06a','#e07a3f','#8b5cf6','#0ea5e9','#ec4899']

function liveStageWidth() {
  const stage = document.querySelector('.work-live-stage')
  return Math.max(200,(stage?.clientWidth || 480)-24)
}
const liveKindIcons = {agent:'✦',approval:'✓',gate:'◇',deploy:'↗','post-test':'≡',archive:'▤',mcp:'⌁',command:'›',model:'◆'}
const liveKindLabels = {agent:'Agent',approval:'审批',gate:'闸门',deploy:'发布','post-test':'测试',archive:'归档',mcp:'工具',command:'命令',model:'模型'}
const liveStatusLabels = {pending:'待执行',running:'执行中',waiting:'待审批',completed:'已完成',skipped:'已跳过',failed:'失败',rejected:'已驳回',interrupted:'已中断',blocked:'未执行'}
const liveDoneStatuses = ['completed','skipped']
const liveAlertStatuses = ['running','waiting','failed','rejected','interrupted']

function normalizeLiveRun(run) {
  if (!run) return null
  const steps = run.steps || []
  return {
    id:run.id, status:run.status||'', workflow:run.workflow||'', environment:run.environment||'',
    created:run.created||'', updated:run.updated||'', events:run.events||[], decisions:run.decisions||[],
    pendingApproval:run.pendingApproval||steps.find((step)=>step.kind==='approval'&&step.status==='waiting')?.name||'',
    steps:steps.map((step)=>({
      id:step.id, name:step.name, kind:step.kind, status:step.status||'', agent:step.agent||'',
      needs:step.needs||[], position:step.position||null, attempts:step.attempts||0,
      started:step.started||'', finished:step.finished||'', error:step.error||'',
    })),
  }
}

function liveElapsed(from, to) {
  if (!from) return ''
  const start = new Date(from).getTime()
  if (!Number.isFinite(start)) return ''
  const end = to ? new Date(to).getTime() : Date.now()
  const seconds = Math.max(0, Math.round(((Number.isFinite(end)?end:Date.now())-start)/1000))
  if (seconds < 60) return `${seconds} 秒`
  const minutes = Math.floor(seconds/60)
  if (minutes < 60) return `${minutes} 分 ${seconds%60} 秒`
  return `${Math.floor(minutes/60)} 时 ${minutes%60} 分`
}

// 卡点判定按「等待审批 > 正在执行 > 失败」的优先级，保证顶部只报一个最需要人处理的点。
function liveStuck(info) {
  const nodes = info?.nodes || []
  if (info?.run?.status==='waiting_issue_review') return {id:'__issue_review',name:'任务评审',reason:'等待人工评审',since:info.run.updated,status:'waiting'}
  const waiting = nodes.find((node)=>node.status==='waiting')
  if (waiting) return {
    id:waiting.id, name:waiting.name,
    reason:waiting.id==='__review'?'等待任务评审':waiting.kind==='approval'?'等待人工审批':'等待前置条件',
    since:waiting.started||info.run?.updated||info.execution?.started, status:'waiting',
  }
  // 工具链里同时存在「Agent 执行中」和「某个工具执行中」时，卡点取更靠后的那个。
  const running = nodes.filter((node)=>node.status==='running').pop()
  if (running) return {id:running.id,name:running.name,reason:running.detail?`正在执行 · ${running.detail}`:'正在执行',since:running.started||info.run?.updated||info.execution?.started,status:'running'}
  const failed = nodes.find((node)=>['failed','rejected','interrupted'].includes(node.status))
  if (failed) return {id:failed.id,name:failed.name,reason:failed.error||'节点执行失败',since:failed.finished||info.run?.updated,status:'failed'}
  return null
}

function liveFlowNodes(issue) {
  const live = work.liveFlow
  if (live.run) {
    const nodes = (live.run.steps||[]).map((step)=>({...step,source:'workflow'}))
    if (live.run.status==='waiting_issue_review') {
      const tail = nodes[nodes.length-1]
      nodes.push({id:'__issue_review',name:'任务评审',kind:'approval',status:'waiting',needs:tail?[tail.id]:[],source:'workflow',virtual:true})
    }
    const info = {kind:'workflow',run:live.run,nodes}
    return {...info,stuck:liveStuck(info)}
  }
  const executionLogs = work.logs||[]
  const loggedExecutions = executionLogs.filter((item)=>item.executionId)
  const loggedExecutionID = loggedExecutions[loggedExecutions.length-1]?.executionId||''
  if (issue?.executionId || live.execution || executionLogs.length) {
    const executionID = issue?.executionId || live.execution?.id || loggedExecutionID
    const stateStatus = ({running:'running',review:'completed',done:'completed',todo:'pending'})[issue.state]||''
    const exec = live.execution || {id:executionID,status:stateStatus,started:'',finished:'',error:'',testStatus:''}
    const historyTools = (work.issueMessages||[]).flatMap((message)=>message.executionTools||[])
    const loggedTools = (work.logs||[]).filter((item)=>!item.executionId||item.executionId===executionID).map((item,index)=>({
      id:item.id||`log-${index}`, name:item.name||item.kind||'执行记录', status:item.status||'completed', detail:item.detail||'',
    }))
    const tools = live.progress?.tools?.length ? live.progress.tools : (historyTools.length?historyTools:loggedTools)
    const shown = tools.slice(-8)
    // 已经产出工具调用时，执行器节点标记为已完成，让卡点落到真正正在跑的工具上。
    const agentStatus = exec.status==='running'
      ? (shown.length?'completed':'running')
      : ({completed:'completed',failed:'failed',cancelled:'skipped'})[exec.status]
        || (issue.state==='running'?'running':['review','done'].includes(issue.state)?'completed':'pending')
    const tailTool = shown.length ? `tool-${shown[shown.length-1].id||shown.length-1}` : '__agent'
    const nodes = [
      {id:'__submit',name:'任务提交',kind:'gate',status:'completed',source:'cli'},
      {id:'__agent',name:`${workIssueAssignmentLabel(issue)} 执行`,kind:'agent',status:agentStatus,
        needs:['__submit'],started:exec.started,finished:exec.finished,error:exec.error,source:'cli'},
      ...shown.map((tool,index)=>({
        id:`tool-${tool.id||index}`,name:tool.name||'工具调用',kind:'mcp',status:tool.status||'running',
        detail:tool.detail||'',needs:[index?`tool-${shown[index-1].id||index-1}`:'__agent'],source:'cli',
      })),
      {id:'__test',name:'自动化测试',kind:'post-test',
        status:({passed:'completed',failed:'failed',skipped:'skipped',not_configured:'skipped'})[exec.testStatus]||'pending',needs:[tailTool],source:'cli'},
      {id:'__review',name:'人工评审',kind:'approval',
        status:issue.state==='review'?'waiting':issue.state==='done'?'completed':'pending',needs:['__test'],source:'cli'},
    ]
    const info = {kind:'cli',execution:exec,nodes}
    return {...info,stuck:liveStuck(info)}
  }
  return null
}

// 按依赖拓扑顺序铺进网格：每行能放几个取决于容器宽度，放不下自动折到下一行。
function liveFlowLayout(nodes, available) {
  const cols = Math.max(1,Math.floor(available/(LIVE_CARD.width+LIVE_GAP.x)))
  // 列数确定后把剩余宽度均摊到间隙，节点铺满画布而不是挤在左侧。
  const gapX = cols>1 ? Math.min(64,Math.max(LIVE_GAP.x,Math.floor((available-16-cols*LIVE_CARD.width)/(cols-1)))) : 0
  const stepX = LIVE_CARD.width+gapX
  const done = new Set()
  const ordered = []
  let pending = [...nodes]
  while (pending.length) {
    const ready = pending.filter((node)=>(node.needs||[]).every((id)=>done.has(id)))
    if (!ready.length) ready.push(pending[0])
    ready.forEach((node)=>{ ordered.push(node); done.add(node.id) })
    pending = pending.filter((node)=>!done.has(node.id))
  }
  const positions = new Map()
  ordered.forEach((node,index)=>positions.set(node.id,{
    x:8+(index%cols)*stepX,
    y:8+Math.floor(index/cols)*(LIVE_CARD.height+LIVE_GAP.y),
  }))
  const rows = Math.max(1,Math.ceil(ordered.length/cols))
  return {
    positions, measured:available,
    width:16+cols*LIVE_CARD.width+(cols-1)*gapX,
    height:Math.max(LIVE_CARD.height,rows*(LIVE_CARD.height+LIVE_GAP.y)-LIVE_GAP.y+8),
  }
}

// Agent 调用链：从步骤的 agent + needs 还原「哪个 Agent 把产物交给下一个 Agent」。
// 不新增后端字段；审批/闸门节点不占 Agent 节点，只作为寻找上游 Agent 的跳板。
function workAgentChainBody(info, available, edgeMarkup, issue) {
  if (!info) return ''
  const byId = new Map(info.nodes.map((node)=>[node.id,node]))
  const agentOf = (node)=>info.kind==='cli'
    ? (node.id==='__agent'||node.id.startsWith('tool-')?'__executor':'')
    : (node.agent||'')
  const display = (id)=>id==='__executor'?workExecutorName(workIssueExecutorID(issue)):(db.configs?.[id]?.name||id)
  const nodes = [{id:'__task',name:'任务发起',kind:'gate',status:'completed',needs:[],virtual:true}]
  const seen = new Set(['__task'])
  const calls = (work.issueCalls||[]).slice().sort((a,b)=>String(a.started||'').localeCompare(String(b.started||'')))
  if (calls.length) {
    // 真实调用记录优先：每条 call 直接是一条 caller → callee 的边。
    const typeLabel = {workflow_step:'工作流调用',squad_route:'小队路由',expert_stage:'专家调用',cli_tool:'工具调用'}
    for (const call of calls) {
      const callee = call.callee
      if (!callee) continue
      const caller = call.caller || '__task'
      if (!seen.has(caller)) {
        seen.add(caller)
        nodes.push({id:caller,kind:'agent',status:'completed',needs:['__task'],name:display(caller),agentKey:caller,steps:0,detail:'调用方'})
      }
      const detail = [typeLabel[call.callType]||call.callType||'调用',call.input].filter(Boolean).join(' · ')
      if (!seen.has(callee)) {
        seen.add(callee)
        nodes.push({id:callee,kind:'agent',status:call.status||'running',needs:[caller],name:display(callee),agentKey:callee,steps:1,detail,started:call.started||''})
      } else {
        const existing = nodes.find((node)=>node.id===callee)
        if (existing) {
          if (!existing.needs.includes(caller)) existing.needs.push(caller)
          if (['running','completed','failed'].includes(call.status)) existing.status = call.status
          existing.steps++
          existing.detail = detail
          // 同一 Agent 被多次调用时保留最早开始时间，卡点耗时从真正开始算。
          if (call.started && (!existing.started || String(call.started)<String(existing.started))) existing.started = call.started
        }
      }
    }
  } else {
    for (const node of info.nodes) {
      const key = agentOf(node)
      if (!key || seen.has(key)) continue
      seen.add(key)
      const owned = info.nodes.filter((item)=>agentOf(item)===key)
      const statuses = owned.map((item)=>item.status)
      const status = statuses.some((item)=>item==='running'||item==='waiting')?'running'
        : statuses.some((item)=>item==='failed'||item==='rejected')?'failed'
        : statuses.every((item)=>['completed','skipped'].includes(item))?'completed':'pending'
      const upstream = []
      const stack = [...(node.needs||[])]
      const visited = new Set()
      while (stack.length) {
        const id = stack.pop()
        if (visited.has(id)) continue
        visited.add(id)
        const parent = byId.get(id)
        if (!parent) continue
        const parentKey = agentOf(parent)
        if (parentKey && parentKey!==key) {
          if (!upstream.includes(parentKey)) upstream.push(parentKey)
        } else stack.push(...(parent.needs||[]))
      }
      const started = owned.map((item)=>item.started).filter(Boolean).sort()[0] || ''
      nodes.push({
        id:key, kind:'agent', status, needs:upstream.length?upstream:['__task'],
        name:display(key), agentKey:key, steps:owned.length, detail:owned.map((item)=>item.name).join('、'), started,
      })
    }
  }
  // 卡点定位：Agent 调用链里正在执行 / 失败的 Agent 就是「接力棒现在在谁手上」。
  const failedAgent = nodes.find((node)=>node.status==='failed')
  const runningAgent = nodes.filter((node)=>node.status==='running').pop()
  const agentStuck = failedAgent
    ? {id:failedAgent.id,name:failedAgent.name,status:'failed',reason:failedAgent.detail||'调用失败'}
    : runningAgent
      ? {id:runningAgent.id,name:runningAgent.name,status:'running',reason:'正在执行',since:runningAgent.started}
      : null
  const tail = nodes.length>1?nodes[nodes.length-1].id:'__task'
  nodes.push({id:'__review',name:'人工评审',kind:'approval',
    status:issue.state==='review'?'waiting':issue.state==='done'?'completed':'pending',
    needs:[tail],virtual:true})
  const colors = new Map()
  for (const node of nodes) {
    if (node.agentKey && !colors.has(node.agentKey)) colors.set(node.agentKey,LIVE_AGENT_COLORS[colors.size%LIVE_AGENT_COLORS.length])
  }
  const {positions,width,height} = liveFlowLayout(nodes,available)
  const cards = nodes.map((node)=>{
    const point = positions.get(node.id)||{x:8,y:8}
    const label = node.virtual ? (node.id==='__task'?'发起':'评审') : `${node.steps} 步`
    const color = colors.get(node.agentKey)
    const geometry = `left:${point.x}px;top:${point.y}px;width:${LIVE_CARD.width}px;height:${LIVE_CARD.height}px;position:absolute;box-sizing:border-box;display:flex;align-items:center;gap:6px;padding:6px 7px${color?`;border-left:3px solid ${color}`:''}`
    const openable = can('agent:view') && node.agentKey && node.agentKey!=='__executor'
    const tag = openable?'button':'div'
    const attrs = openable?` data-action="agent-open" data-id="${escape(node.agentKey)}"`:''
    const isStuck = Boolean(agentStuck) && agentStuck.id===node.id
    return `<${tag} class="work-live-node ${escape(node.status)}${isStuck?' stuck':''}" style="${geometry}"${attrs} title="${escape(node.detail||node.name)}"><span class="work-live-icon" style="flex:none;width:20px;height:20px;display:grid;place-items:center">${escape(liveKindIcons[node.kind]||'·')}</span><span class="work-live-copy" style="display:grid;min-width:0;flex:1;gap:1px"><small>${escape(`${label} · ${liveStatusLabels[node.status]||node.status}`)}</small><b>${escape(node.name)}</b>${node.detail?`<em>${escape(node.detail.slice(0,80))}</em>`:''}</span>${isStuck?'<i class="work-live-pulse" aria-label="卡点"></i>':''}</${tag}>`
  }).join('')
  const statusById = new Map(nodes.map((node)=>[node.id,node.status]))
  const agents = nodes.filter((node)=>node.agentKey)
  const html = `<div class="work-live-stage"><div class="work-live-canvas" style="width:${width}px;height:${height}px;position:relative"><svg class="work-live-edges" style="position:absolute;inset:0;pointer-events:none;overflow:visible" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true"><defs><marker id="wl-arrow-idle" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#a7b1c4"/></marker><marker id="wl-arrow-done" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#16a06a"/></marker><marker id="wl-arrow-active" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#e07a3f"/></marker></defs>${edgeMarkup(nodes,positions,(id)=>statusById.get(id)||'pending')}</svg>${cards}</div></div>`
  return {
    html, stuck:agentStuck,
    done:agents.filter((node)=>liveDoneStatuses.includes(node.status)).length,
    total:agents.length,
  }
}

function workLiveFlow(issue) {
  const live = work.liveFlow
  const info = liveFlowNodes(issue)
  const stuck = info?.stuck
  const now = Date.now()
  const available = liveStageWidth()
  // Agent 编排跟随链路一起显示：节点按 agent 上色，顶部列出参与的智能体与负责步数。
  const roster = []
  const agentColors = new Map()
  const agentKeyOf = (node)=>info?.kind==='cli'
    ? (node.id==='__agent'||node.id.startsWith('tool-')?'__executor':'')
    : (node.agent||'')
  if (info) {
    for (const node of info.nodes) {
      const key = agentKeyOf(node)
      if (key && !agentColors.has(key)) agentColors.set(key,LIVE_AGENT_COLORS[agentColors.size%LIVE_AGENT_COLORS.length])
    }
    for (const [key,color] of agentColors) {
      const owned = info.nodes.filter((node)=>agentKeyOf(node)===key)
      roster.push({
        key, color, count:owned.length,
        name:key==='__executor'?workExecutorName(workIssueExecutorID(issue)):(db.configs?.[key]?.name||key),
        description:db.configs?.[key]?.description||'',
        active:owned.some((node)=>['running','waiting'].includes(node.status)),
      })
    }
  }
  let body = ''
  // Agent 视图自己算卡点与完成度：执行链路的「哪一步卡住」和「接力棒在谁手上」不是一回事。
  let agentView = null
  if (!info) {
    body = `<div class="work-live-empty">${ico('activity',22)}<b>还没有执行链路</b><span>派发任务或追加执行蓝图后，这里会实时显示每一步的进度与卡点。</span></div>`
  } else {
    const {positions,width,height} = liveFlowLayout(info.nodes,available)
    const statusOf = (id)=>info.nodes.find((node)=>node.id===id)?.status||'pending'
    // statusFn 让不同视图（执行链路 / Agent 调用链）各自按自己的节点状态着色连线。
    const edgeMarkup = (nodes,positions,statusFn)=>nodes.flatMap((node)=>(node.needs||[]).map((dependency)=>{
      const from = positions.get(dependency), to = positions.get(node.id)
      if (!from || !to) return ''
      const lookup = statusFn || statusOf
      const sourceStatus = lookup(dependency), targetStatus = lookup(node.id)
      const tone = liveDoneStatuses.includes(sourceStatus)
        ? (liveAlertStatuses.includes(targetStatus)?'active':'done') : 'idle'
      const stroke = {idle:'#a7b1c4',done:'#16a06a',active:'#e07a3f'}[tone]
      const thickness = tone==='active'?2.4:tone==='done'?2:1.6
      let path
      if (to.y>from.y) {
        // 折行后的依赖：从上游底部连到下游顶部，避免从右往左横穿画布。
        const sx = from.x+LIVE_CARD.width/2, sy = from.y+LIVE_CARD.height
        const tx = to.x+LIVE_CARD.width/2, ty = to.y
        path = `M${sx} ${sy} C${sx} ${sy+18},${tx} ${ty-18},${tx} ${ty}`
      } else {
        const x1 = from.x+LIVE_CARD.width, y1 = from.y+LIVE_CARD.height/2
        const x2 = to.x, y2 = to.y+LIVE_CARD.height/2
        path = `M${x1} ${y1} C${(x1+x2)/2} ${y1},${(x1+x2)/2} ${y2},${x2} ${y2}`
      }
      // 内联 fill/stroke 兜底：即使浏览器拿到缓存的旧 CSS，也不会把开放路径填成黑块。
      return `<path class="work-live-edge ${tone}" fill="none" stroke="${stroke}" stroke-width="${thickness}" d="${path}" marker-end="url(#wl-arrow-${tone})"/>`
    })).join('')
    const edges = edgeMarkup(info.nodes,positions)
    const cards = info.nodes.map((node)=>{
      const point = positions.get(node.id)||{x:8,y:8}
      const isStuck = Boolean(stuck) && (stuck.id ? node.id===stuck.id : node.name===stuck.name)
      const time = node.started && !node.finished ? liveElapsed(node.started,now)
        : node.started && node.finished ? liveElapsed(node.started,node.finished) : ''
      const detail = node.error || node.detail || ''
      const agentKey = agentKeyOf(node)
      const agentColor = agentColors.get(agentKey)
      const agentName = agentKey==='__executor' ? workExecutorName(workIssueExecutorID(issue))
        : node.agent ? (db.configs?.[node.agent]?.name||node.agent) : ''
      const statusLabel = liveStatusLabels[node.status]||node.status
      const smallLabel = `${agentName||liveKindLabels[node.kind]||node.kind} · ${statusLabel}`
      const title = [agentName||liveKindLabels[node.kind]||node.kind,statusLabel,detail].filter(Boolean).join(' · ')
      const action = info.run?.id ? ` data-action="assistant-open-run" data-id="${escape(info.run.id)}"` : ''
      const geometry = `left:${point.x}px;top:${point.y}px;width:${LIVE_CARD.width}px;height:${LIVE_CARD.height}px;position:absolute;box-sizing:border-box;display:flex;align-items:center;gap:6px;padding:6px 7px${agentColor?`;border-left:3px solid ${agentColor}`:''}`
      return `<div class="work-live-node ${escape(node.status||'pending')}${isStuck?' stuck':''}" style="${geometry}"${action} title="${escape(title)}">
        <span class="work-live-icon" style="flex:none;width:20px;height:20px;display:grid;place-items:center">${escape(liveKindIcons[node.kind]||'·')}</span>
        <span class="work-live-copy" style="display:grid;min-width:0;flex:1;gap:1px"><small>${escape(smallLabel)}</small><b>${escape(node.name)}</b>${detail?`<em>${escape(detail.slice(0,80))}</em>`:''}</span>
        ${time?`<span class="work-live-time" data-since="${escape(node.started)}">${escape(time)}</span>`:''}
        ${isStuck?'<i class="work-live-pulse" aria-label="卡点"></i>':''}
      </div>`
    }).join('')
    body = `<div class="work-live-stage"><div class="work-live-canvas" style="width:${width}px;height:${height}px;position:relative">
      <svg class="work-live-edges" style="position:absolute;inset:0;pointer-events:none;overflow:visible" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}" aria-hidden="true">
        <defs>
          <marker id="wl-arrow-idle" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#a7b1c4"/></marker>
          <marker id="wl-arrow-done" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#16a06a"/></marker>
          <marker id="wl-arrow-active" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z" fill="#e07a3f"/></marker>
        </defs>${edges}
      </svg>${cards}
    </div></div>`
    if (work.liveFlowTab==='agents') {
      agentView = workAgentChainBody(info,available,edgeMarkup,issue)
      body = agentView.html
    }
  }
  const onAgents = work.liveFlowTab==='agents' && Boolean(agentView)
  const headStuck = onAgents ? agentView.stuck : stuck
  const badge = headStuck
    ? `<span class="work-live-badge stuck">${ico('bolt',13)} 卡在 ${escape(headStuck.name)} · ${escape(headStuck.reason||liveStatusLabels[headStuck.status]||headStuck.status)}${headStuck.since?` · <span data-since="${escape(headStuck.since)}">${escape(liveElapsed(headStuck.since,now))}</span>`:''}</span>`
    : `<span class="work-live-badge ok">${ico('check',13)} 链路无卡点</span>`
  const summary = info
    ? onAgents
      ? `<span class="work-live-summary">Agent 调用链 · ${agentView.done}/${agentView.total} 个 Agent 完成</span>`
      : `<span class="work-live-summary">${info.kind==='workflow'?'执行蓝图':'CLI 执行'} · ${info.nodes.filter((node)=>liveDoneStatuses.includes(node.status)).length}/${info.nodes.length} 步完成</span>`
    : ''
  // Agent 调用链视图已经逐个 Agent 画出来了，顶部编排带只在执行链路里显示，避免同一信息重复两遍。
  const rosterMarkup = roster.length && !onAgents
    ? `<div class="work-live-agents"><span class="work-live-agents-label">${ico('bot',12)} 编排</span>${roster.map((item)=>{
      const openable = can('agent:view') && item.key!=='__executor'
      const tag = openable?'button':'span'
      const attrs = openable
        ? ` type="button" data-action="agent-open" data-id="${escape(item.key)}" title="${escape(item.description||'查看智能体')}"`
        : ` title="${escape(item.description||item.name)}"`
      return `<${tag} class="work-live-agent${item.active?' active':''}" style="--wl-agent:${item.color}"${attrs}><i></i>${escape(item.name)}<small>${item.count} 步</small></${tag}>`
    }).join('')}</div>`
    : ''
  return `<div class="work-live-flow-host" data-width="${Math.round(available)}"><section class="work-live-flow" data-issue="${escape(issue.id)}">
    <header class="work-live-head"><div><h4>${ico('activity',15)} 实时链路</h4>${summary}</div>${badge}</header>
    <nav class="work-live-tabs" aria-label="链路视图"><button type="button" class="${work.liveFlowTab==='flow'?'active':''}" data-action="work-live-tab" data-id="flow">执行链路</button><button type="button" class="${work.liveFlowTab==='agents'?'active':''}" data-action="work-live-tab" data-id="agents">Agent 调用链</button></nav>
    ${rosterMarkup}
    ${live.error?`<p class="work-live-error">${escape(live.error)}</p>`:''}
    ${body}
  </section></div>`
}

// 局部替换画布容器：SSE 每几百毫秒就可能推一次，整页重绘会打断评论输入与滚动位置。
function patchWorkLiveFlow() {
  const host = document.querySelector('.work-live-flow-host')
  const issue = work.issues.find((item)=>item.id===work.detail)
  if (!host || !issue) return
  const template = document.createElement('template')
  template.innerHTML = workLiveFlow(issue)
  const next = template.content.firstElementChild
  if (next) host.replaceWith(next)
}

// 首次渲染时抽屉宽度还没成形，用估算值先画一次；DOM 落地后按真实宽度重排。
function relayoutWorkLiveFlow() {
  const host = document.querySelector('.work-live-flow-host')
  if (!host || !document.querySelector('.work-live-stage') || !work.detail) return
  const measured = Number(host.dataset.width || 0)
  const available = liveStageWidth()
  if (Math.abs(measured-available) < 8) return
  patchWorkLiveFlow()
}

let workDetailRequest

export function stopWorkLiveWatch() {
  workDetailRequest=undefined
  const live = work.liveFlow
  live.source?.close()
  live.controller?.abort()
  if (live.timer) clearInterval(live.timer)
  window.removeEventListener('resize',relayoutWorkLiveFlow)
  work.liveFlow={runId:'',executionId:'',run:null,execution:null,progress:null,source:null,controller:null,timer:null,tick:0,error:''}
}

function startWorkLiveWatch(issue) {
  stopWorkLiveWatch()
  const live = work.liveFlow
  const run = (work.issueRuns||[]).find((item)=>['running','waiting','waiting_issue_review'].includes(item.status)) || work.issueRuns?.[0]
  live.run = normalizeLiveRun(run)
  live.runId = run?.id||''
  live.executionId = issue?.executionId||''
  // 每秒只刷新耗时文本，不重建 DOM，避免卡点脉冲动画被打断。
  live.timer = setInterval(()=>{
    live.tick++
    const root = document.querySelector('.work-live-flow')
    if (!root) return
    const now = Date.now()
    root.querySelectorAll('[data-since]').forEach((item)=>{ item.textContent = liveElapsed(item.dataset.since,now) })
  },1000)
  window.addEventListener('resize',relayoutWorkLiveFlow)
  if (live.run && ['running','waiting'].includes(live.run.status)) watchWorkRun(live.run.id)
  else if (live.executionId && live.run?.status!=='waiting_issue_review') void watchWorkExecution(live.executionId)
}

async function refreshWorkCalls(live, issueID) {
  if (live.callsLoading) return
  live.callsLoading=true
  try {
    const data=await api(`/work/issues/${encodeURIComponent(issueID)}`)
    if (work.liveFlow!==live || work.detail!==issueID) return
    if (JSON.stringify(data.calls||[])===JSON.stringify(work.issueCalls)) return
    work.issueCalls=data.calls||[]
    if (work.liveFlowTab==='agents') patchWorkLiveFlow()
  } catch {
    // 调用链刷新失败不影响主链路展示。
  } finally {
    live.callsLoading=false
  }
}

function watchWorkRun(id) {
  const live=work.liveFlow
  const stream=runEventStream(id)
  live.source=stream
  stream.addEventListener('run',(event)=>{
    if (work.liveFlow!==live) { stream.close(); return }
    let run
    try { run=JSON.parse(event.data) } catch { return }
    live.run=normalizeLiveRun(run)
    work.issueRuns=work.issueRuns.map((item)=>item.id===id?run:item)
    patchWorkLiveFlow()
    if (!['running','waiting'].includes(run.status)) {
      stream.close()
      live.source=null
      if (work.detail) void refreshWorkIssueStatus(work.detail)
    } else if (work.detail && work.liveFlowTab==='agents') {
      void refreshWorkCalls(live,work.detail)
    }
  })
}

async function watchWorkExecution(id) {
  const live = work.liveFlow
  const controller = new AbortController()
  live.controller = controller
  try {
    const execution = await api(`/chat/executions/${encodeURIComponent(id)}`)
    if (work.liveFlow!==live || controller.signal.aborted) return
    live.execution = execution
    patchWorkLiveFlow()
    if (execution.status!=='running') return
    const stream = await apiEventStream(`/chat/executions/${encodeURIComponent(id)}/events`,controller.signal)
    if (!stream.ok || !stream.headers.get('Content-Type')?.includes('text/event-stream')) return
    await readChatEvents(stream,(event,data)=>{
      if (work.liveFlow!==live || controller.signal.aborted) return
      if (event==='progress' && data.version!==live.progress?.version) {
        live.progress = data
        patchWorkLiveFlow()
      }
      if (event==='done' && work.detail) void refreshWorkIssueStatus(work.detail)
    })
  } catch (error) {
    if (controller.signal.aborted || work.liveFlow!==live) return
    if ([401,403,404].includes(error.status)) return
    live.error = '实时进展暂不可用，可刷新任务详情重试'
    patchWorkLiveFlow()
  }
}

function workCollaborationSteps(steps, title, expanded=false, resolved=null) {
  if (!steps?.length) return ''
  const names=new Map(steps.map((step)=>[step.id,step.name]))
  const statuses={pending:'待执行',running:'执行中',waiting:'待审批',completed:'已完成',skipped:'已跳过',failed:'失败',rejected:'已驳回'}
  const kinds={agent:'Agent',approval:'审批关卡',mcp:'MCP 工具',command:'命令'}
  const items=steps.map((step)=>{
    const agentId=resolved?.[step.agentVariable]||resolved?.[step.id]||step.agent
    const agent=can('agent:view')&&agentId?db.configs?.[agentId]:null
    const capability=[step.group?agentTeamInfo(step.group).name:'',step.category?agentCapabilityInfo(step.category,step.group).name:''].filter(Boolean).join(' / ')
    let owner=agent?.name||kinds[step.kind]
    if (step.agentVariable) owner=agent?`${step.agentVariable}：${agent.name||agent.id}`:`${step.agentVariable}：跟随主 Agent`
    else if (resolved&&step.kind==='agent') {
      if (step.agent&&step.agent===agentId) owner=agent?`固定 Agent：${agent.name||agent.id}`:'固定 Agent'
      else if (capability) owner=`按能力匹配：${capability}${agent?` · 当前匹配 ${agent.name||agent.id}`:''}`
    } else if (!agent&&capability&&!step.status) {
      owner=`按能力匹配：${capability}`
    }
    const stageTools={'/opsx:explore':'OpenSpec 工具','/opsx:propose':'OpenSpec 工具','/opsx:apply':'OpenSpec 工具','/opsx:verify':'OpenSpec + 浏览器测试'}
    const stageTool=stageTools[step.command]
    const stage=stageTool?`${step.command}（${db.demo?'演示模拟':stageTool}）`:step.command==='local:code'?'编码 CLI':step.command==='local:test'?'项目测试命令':step.command
    const executor=stage||db.configs?.[agent?.executor]?.name||(agent?.executor==='model'?'平台模型':agent?.executor)
    const needs=(step.needs||[]).map((id)=>names.get(id)).filter(Boolean)
    const details=[owner,resolved&&executor?`执行：${executor}`:'',statuses[step.status]||step.status,step.optional?'可选 · 本次跳过':'',needs.length?`依赖 ${needs.join('、')}`:''].filter(Boolean)
    return `<li><strong>${escape(step.name)}</strong>${details.length?` <span class="work-collaboration-meta">${escape(details.join(' · '))}</span>`:''}</li>`
  }).join('')
  return `<details class="work-collaboration" ${expanded?'open':''}><summary>${escape(title)}</summary><ol>${items}</ol></details>`
}

// 任务关联的执行蓝图运行列表：展示工作流、状态与进度，可点击跳转运行详情。
function workIssueWorkflowRuns() {
  const rows=work.issueRuns||[]
  if (!rows.length) return ''
  const statuses={running:'执行中',waiting:'等待审批',waiting_issue_review:'等待任务评审',completed:'已完成',failed:'失败',rejected:'已驳回'}
  const items=rows.map((run)=>{
    const total=run.steps?.length||0
    const done=(run.steps||[]).filter((step)=>['completed','skipped'].includes(step.status)).length
    const step=run.pendingApproval||run.steps?.find((item)=>item.status==='running')?.name
    const detail=[run.environment,step,total?`${done}/${total} 步`:''].filter(Boolean).join(' · ')
    const agents=can('agent:view')?(run.agents||[]).map((id)=>db.configs?.[id]).filter((agent)=>agent?.kind==='agent'):[]
    return `<li class="work-run-row"><button type="button" data-action="assistant-open-run" data-id="${escape(run.id)}" title="查看运行与产物"><span class="pill ${escape(run.status)}">${escape(statuses[run.status]||run.status)}</span><b>${escape(db.workflows?.[run.workflow]?.name||run.workflow||'执行蓝图')}</b>${detail?`<small>${escape(detail)}</small>`:''}${ico('chevron-right',13)}</button>
      ${workCollaborationSteps(run.steps,'查看协作分工与进度')}
      ${agents.length?`<div class="actions">${agents.map((agent)=>`<button type="button" class="button" data-action="agent-open" data-id="${escape(agent.id)}">${ico('bot',13)} ${escape(agent.name||agent.id)}</button>`).join('')}</div>`:''}</li>`
  }).join('')
  return `<ul class="work-runs">${items}</ul>`
}

// 单任务成本：运行次数、耗时与折算成本，回答「这个任务花了多少」。
function workIssueUsageLine(issue) {
  const usage=work.issueUsage
  const cost=work.issueCost
  const parts=[]
  if (usage && usage.runs) {
    const token=cost&&(cost.promptTokens||cost.outputTokens)?` · ${cost.promptTokens}+${cost.outputTokens} tokens · ¥${(cost.cost||0).toFixed(4)}`:''
    parts.push(`运行 ${usage.runs} 次 · 完成 ${usage.completed} · 失败 ${usage.failed} · 耗时 ${Math.round(usage.seconds)} 秒 · 折算 ¥${(usage.cost||0).toFixed(2)}${token}`)
  }
  // 自动重试进度：达到上限前一直重试，到顶后停在待领取并附原因。
  // 之前这个字段后端一直在维护，前端完全不展示，用户不知道任务已经被重试过几次。
  // maxAttempts 手动建单时为 0，与后端 SyncWorkIssueExecution 一致按 2 兜底。
  const attempts=Number(issue.attempts)||0
  const maxAttempts=Number(issue.maxAttempts)||2
  if (attempts>0) parts.push(`已尝试 ${attempts}/${maxAttempts} 次`)
  // 评审人：通过/驳回是谁拍的板，追责与回溯都靠它。
  if (issue.review&&issue.reviewBy) {
    parts.push(`评审人 ${issue.reviewBy}`)
  }
  if (!parts.length) return ''
  return `<p class="work-usage-line">${ico('activity',13)} ${parts.join(' · ')}</p>`
}

// 可回放执行日志：工具调用、命令、错误按时间排开。
function workRunLogSection(issue) {
  if (!work.logs.length) return ''
  const items=work.logs.slice(-40).map((log)=>`<li data-kind="${escape(log.kind)}"><time>${cwClock(log.at)}</time><b>${escape(log.name||log.kind)}</b>${log.detail?`<code>${escape(log.detail)}</code>`:''}${log.status?`<small>${escape(log.status)}</small>`:''}</li>`).join('')
  return `<details class="work-logs"><summary>执行日志 <small>${work.logs.length} 条</small></summary><ol>${items}</ol></details>`
}

function workConversationSection(issue) {
  if (!issue.sessionId) return ''
  const messages=work.issueMessages||[]
  const items=messages.map((message)=>{
    const role=message.role==='assistant'?'assistant':'user'
    const label=role==='assistant'?`${workExecutorName(message.agent)} 返回`:'任务提交内容'
    const tools=(message.executionTools||[]).map((tool)=>`<details class="work-conversation-tool"><summary>${escape(tool.name||'工具调用')} · ${escape(({completed:'已完成',failed:'失败',running:'执行中',interrupted:'中断'})[tool.status]||tool.status||'未知')}</summary>${tool.detail?`<div class="work-conversation-value"><small>调用参数</small><pre>${escape(tool.detail)}</pre></div>`:''}${tool.result?`<div class="work-conversation-value"><small>工具返回</small><pre>${escape(tool.result)}</pre></div>`:''}</details>`).join('')
    const executionMeta={completed:{label:'执行完成',pill:'completed'},failed:{label:'执行失败',pill:'failed'},cancelled:{label:'已停止',pill:'pending'},running:{label:'执行中',pill:'running'}}[message.executionStatus]
    const testMeta={passed:{label:'测试通过',pill:'completed'},failed:{label:'测试未通过',pill:'failed'},skipped:{label:'已跳过测试',pill:'pending'},not_configured:{label:'未配置测试',pill:'pending'}}[message.testStatus]
    const test=message.testStatus?`<details class="cw-test-result ${testMeta?.pill||'pending'}" ${message.testStatus==='failed'?'open':''}><summary><span class="pill ${testMeta?.pill||'pending'}">${testMeta?.label||escape(message.testStatus)}</span><b>自动化测试</b></summary>${message.testOutput?`<pre>${escape(message.testOutput)}</pre>`:'<p>测试命令未配置。</p>'}</details>`:''
    return `<li class="${role}"><header><b>${escape(label)}</b><small>${cwClock(message.at)}</small></header><div class="work-conversation-content">${cwRich(message.content||'')}</div>${executionMeta?`<span class="pill ${executionMeta.pill} work-conversation-status">${executionMeta.label}</span>`:''}${test}${tools?`<div class="work-conversation-tools">${tools}</div>`:''}</li>`
  }).join('')
  return `<details class="work-conversation"><summary>执行对话与工具返回 <small>${messages.length} 条消息</small></summary>${items?`<ol>${items}</ol>`:'<p class="work-empty">关联会话里还没有保存的对话。</p>'}</details>`
}

// workOrcaSection 任务详情内嵌的 Orca 能力面板：抓取元素、行内批注、关联产物。
// 融合点：看板任务与 Orca 能力共享 issueId，数据就地展示，不再跳页。
// 排版：每条记录压成一行（名称 · 批注正文 · 状态 · 操作），正文过长时单行省略，
// 悬停 title 看全文；不再用「标题 / 正文 / 按钮」三行卡片，避免把抽屉撑得很长。
function workOrcaSection(issue) {
  const elements=work.issueElements||[]
  const reviews=work.issueReviews||[]
  const artifacts=work.issueArtifacts||[]
  if (!elements.length && !reviews.length && !artifacts.length) return ''
  const pending=reviews.filter((item)=>!item.resolved&&!item.sentToAgent).length
  const parts=[]
  if (elements.length) {
    const rows=elements.map((item)=>{
      const name=`<${item.tagName}> ${item.selector}`
      return `<li class="work-orca-row"><b title="${escape(name)}">${escape(name)}</b>${item.note?`<span class="work-orca-text" title="${escape(item.note)}">${escape(item.note)}</span>`:''}<small>${cwClock(item.at)}</small></li>`
    }).join('')
    parts.push(`<details class="work-logs"><summary>页面元素 <small>${elements.length} 个</small></summary><ul class="work-list work-orca-list">${rows}</ul></details>`)
  }
  if (reviews.length) {
    const rows=reviews.map((item)=>{
      const where=`${item.file}${item.line?':'+item.line:''}`
      return `<li class="work-orca-row${item.resolved?' read':''}"><b title="${escape(where)}">${escape(where)}</b><span class="work-orca-text" title="${escape(item.content)}">${escape(item.content)}</span><span class="pill ${item.sentToAgent?'success':'warning'}">${item.sentToAgent?'已回传':'待回传'}</span></li>`
    }).join('')
    const sendBtn=pending?`<div class="work-orca-foot"><button type="button" class="button primary" data-action="work-reviews-send" data-id="${escape(issue.id)}">回传并修复</button></div>`:''
    parts.push(`<details class="work-logs" open><summary>行内批注 <small>${pending} 条待回传</small></summary><ul class="work-list work-orca-list">${rows}</ul>${sendBtn}</details>`)
  }
  if (artifacts.length) {
    const rows=artifacts.map((item)=>`<li class="work-orca-row"><b title="${escape(item.name)}">${escape(item.name)}</b><div class="work-orca-tail"><span class="pill pending">${escape(item.contentType)}</span><div class="actions">${item.workflowRunId?`<button type="button" class="button" data-action="assistant-open-run" data-id="${escape(item.workflowRunId)}">查看工作流</button>`:''}<button type="button" class="button" data-action="work-artifact-share" data-id="${escape(item.id)}">分享</button></div></div></li>`).join('')
    parts.push(`<details class="work-logs"><summary>关联产物 <small>${artifacts.length} 份</small></summary><ul class="work-list work-orca-list">${rows}</ul></details>`)
  }
  return `<div class="work-detail-block"><h4>Orca 能力</h4>${parts.join('')}</div>`
}

// 子任务：同 stage 并行执行，后一 stage 等前一 stage 全部完成（有序屏障）。
// workParentSection 在子任务详情里显示所属父任务，支持一键回到上级。
// 没有它时，拆解出来的子任务在详情页里是「孤立」的：看不出自己属于哪个大任务。
function workParentSection(issue) {
  if (!issue.parentId) return ''
  const parent=work.parent
  const meta=parent?workIssueStateMeta(parent):null
  const stageText=issue.stage?`阶段 ${issue.stage}`:''
  return `<div class="work-detail-block"><h4>所属父任务</h4>
    ${parent?`<p class="work-parent-line">
      <button type="button" class="jump-chip" data-action="work-open" data-id="${escape(parent.id)}">${ico('arrow-up-right',12)}${escape(parent.title)}</button>
      <span class="pill ${meta.pill}">${meta.label}</span>
      ${stageText?`<span class="muted">· ${escape(stageText)}</span>`:''}
    </p>`:`<p class="muted">父任务 ${escape(issue.parentId)} 已不可见${stageText?` · ${escape(stageText)}`:''}</p>`}
  </div>`
}

// workThreadSection 展示同一任务下各 Agent 的执行道并发数。
// 对齐 Multica：同一线程内串行、不同线程可并发，避免同一上下文互相踩；
// 之前接口存在但前端完全不展示，用户看不到「谁在同时跑几路」。
function workThreadSection(issue) {
  const entries=Object.entries(work.threads||{}).filter(([,count])=>Number(count)>0)
  if (!entries.length) return ''
  const total=entries.reduce((sum,[,count])=>sum+Number(count),0)
  const rows=entries.sort((a,b)=>Number(b[1])-Number(a[1])).map(([executor,count])=>`
    <li><b>${ico('bot',13)}${escape(workExecutorName(executor))}</b><span class="pill running">${Number(count)} 路并行</span></li>`).join('')
  return `<div class="work-detail-block"><h4>并发执行 <small>${total}</small></h4>
    <p class="muted">同一 Agent 的同一线程内串行，不同线程可并行；并发过高时新任务会排队等待。</p>
    <ul class="work-list work-thread-list">${rows}</ul>
  </div>`
}

function workChildrenSection(issue) {
  const stages=[...new Set(work.children.map((item)=>item.stage||1))].sort((a,b)=>a-b)
  const rows=stages.map((stage)=>`<div class="work-stage"><h4>阶段 ${stage}</h4><ul>${work.children.filter((item)=>(item.stage||1)===stage).map((child)=>`<li><span class="pill ${workIssueStateMeta(child).pill}">${workIssueStateMeta(child).label}</span><b>${escape(child.title)}</b><small>${escape(workExecutorName(child.assignee))}</small>${(child.blockedBy||[]).length?'<span class="pill warning">阻塞</span>':''}</li>`).join('')}</ul></div>`).join('')
  return `<div class="work-detail-block"><h4>子任务 <small>${work.children.length}</small></h4>
    ${rows?`<div class="work-stages">${rows}</div>`:'<p class="work-empty">还没有子任务。</p>'}
    <div class="actions">
      <button type="button" class="button" data-action="work-split-new" data-id="${escape(issue.id)}">${ico('plus',13)} 拆分子任务</button>
      ${work.children.some((item)=>item.state==='todo')?`<button type="button" class="button primary" data-action="work-dispatch-children" data-id="${escape(issue.id)}">派发当前阶段</button>`:''}
    </div></div>`
}

// 多方案横向对比：文件数、增删行、状态，挑一个合并。
function workCompareSection(issue) {
  if (work.compare.length<2) return ''
  const rows=work.compare.map((row)=>`<tr class="${row.worktreeId===issue.selectedWorktree?'picked':''}"><td>${escape(row.variant||row.worktreeId)}</td><td>${escape(workExecutorName(row.executor))}</td><td>${row.files}</td><td class="add">+${row.additions}</td><td class="del">-${row.deletions}</td><td>${Math.round(row.seconds||0)}s</td><td>¥${(row.cost||0).toFixed(4)}</td><td><span class="pill ${(workStateMeta[row.status]||{}).pill||'pending'}">${escape(row.status)}</span></td><td>${row.status==='ready'&&can('pr:review')?`<button type="button" class="button" data-action="work-select" data-id="${escape(issue.id)}" data-worktree="${escape(row.worktreeId)}">${row.worktreeId===issue.selectedWorktree?'已选中':'选这个'}</button>`:''}</td></tr>`).join('')
  return `<div class="work-detail-block"><h4>方案对比</h4><div class="work-table-wrap"><table class="work-table work-compare"><thead><tr><th>方案</th><th>执行器</th><th>文件</th><th>新增</th><th>删除</th><th>耗时</th><th>成本</th><th>状态</th><th></th></tr></thead><tbody>${rows}</tbody></table></div></div>`
}

// 并行工作树：同一任务派生多个 worker，各自独立分支并行干活，结果以 diff 回传评审。
function workWorktreeSection(issue) {
  const treeMeta={pending:['准备中','pending'],running:['执行中','running'],ready:['待评审','warning'],merged:['已合并','success'],discarded:['已丢弃','pending']}
  const items=work.worktrees.map((tree)=>{
    const meta=treeMeta[tree.status]||treeMeta.pending
    return `<li><header><b>${ico('git-fork',14)}${escape(workExecutorName(tree.executor))}</b><span class="pill ${meta.pill}">${meta.label}</span></header>
      <p><code>${escape(tree.branch)}</code>${tree.summary?` · ${escape(tree.summary.slice(0,80))}`:''}${tree.error?` · ${escape(tree.error)}`:''}</p>
      <div class="actions">
        ${tree.status==='ready'||tree.status==='merged'?`<button type="button" class="button" data-action="work-diff" data-id="${escape(tree.id)}">查看 diff</button>`:''}
        ${tree.status==='ready'&&can('pr:merge')?`<button type="button" class="button primary" data-action="work-merge" data-id="${escape(tree.id)}">合并</button>`:''}
        ${tree.status!=='merged'&&tree.status!=='discarded'?`<button type="button" class="button" data-action="work-discard" data-id="${escape(tree.id)}">丢弃</button>`:''}
      </div></li>`
  }).join('')
  return `<div class="work-detail-block"><h4>并行工作树 <small>${work.worktrees.length}</small></h4>
    <div class="actions"><button type="button" class="button primary" data-action="work-worktree-new" data-id="${escape(issue.id)}">${ico('plus',13)} 派生 worker</button></div>
    <ul class="work-list">${items||'<li class="work-empty">还没有并行工作树，派生后每个 worker 会在独立分支里干活。</li>'}</ul>
    ${work.diff?`<div class="work-diff"><header><b>${escape(work.diff.branch)}</b><small>${work.diff.files} 个文件</small><button type="button" class="cw-msg-copy" data-action="work-diff-close" aria-label="关闭 diff">✕</button></header><pre>${escape(work.diff.stat||'没有改动')}</pre><pre>${escape(work.diff.patch||'')}</pre></div>`:''}</div>`
}

function workWorktreeForm(issue) {
  const executors=work.executors.filter((item)=>item.kind==='cli'&&item.available)
  const assigned=executors.find((item)=>item.id===workIssueExecutorID(issue))
  const choices=executors.map((item)=>`<label class="check"><input type="checkbox" name="parallelExecutor" value="${escape(item.id)}"><span>${escape(item.name||item.id)}</span></label>`).join('')
  const options=option('',assigned?`沿用 ${assigned.name}`:'请选择执行器','')+executors.map((item)=>option(item.id,item.name,'')).join('')
  const projectOptions=`<option value="">${issue.workspaceId?'沿用任务项目':'请选择项目目录（必选）'}</option>`+work.projects.map((item)=>option(item.id,item.name,issue.workspaceId||'')).join('')
  return `<form id="work-worktree-form" data-id="${escape(issue.id)}">
    <p class="muted">每个方案在独立 Git 工作树里执行，完成后可对比并选择合并。</p>
    <div data-parallel-default>
      <label>派生执行器<select name="executor" ${assigned?'':'required'}>${options}</select></label>
      <label>派生数量<select name="count">${[1,2,3,4].map((n)=>option(String(n),`${n} 个方案`, '1')).join('')}</select></label>
    </div>
    ${choices?`<details class="work-agent-sources"><summary>选择不同执行器（最多 4 个）</summary><div class="work-agent-source-options">${choices}</div></details>`:''}
    <label>项目目录<select name="workspaceId" ${issue.workspaceId?'':'required'}>${projectOptions}</select></label>
    <label>方案名<input name="variant" placeholder="例如：保守修复 / 重构版"></label>
    <label>补充指令<textarea name="question" rows="3" placeholder="例如：只改前端样式，不动接口"></textarea></label>
    <div class="actions"><button type="submit" class="button primary">派生 worker</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workSkillsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Playbook</h2><p>把解决过的问题沉淀成可复用经验，交给任意 Agent 复用。</p></div><button type="button" class="button primary" data-action="work-skill-new">${ico('plus',13)} 新建</button></div>
    <ul class="work-list">${work.skills.length?listPageSlice('work-skills',work.skills).map((skill)=>{
      // sourceIssue 记录这条经验来自哪个任务：点一下能回溯到原始上下文，
      // 否则 Playbook 里的经验无从考证是哪个问题的解法。
      const source=skill.sourceIssue
        ? `<button type="button" class="jump-chip" data-action="work-open" data-id="${escape(skill.sourceIssue)}" title="查看经验来源任务">${ico('layout-dashboard',11)}来源任务</button>`
        : ''
      // 平台预置的示例标出来：让用户知道这是可以直接改/删的模板，不是别人的数据。
      const sample=skill.owner==='平台预置'?'<span class="pill pending" title="平台预置示例，可直接改或删">示例</span>':''
      return `<li><header><b>${escape(skill.name)}</b>${sample}<small>${skill.uses?`复用 ${skill.uses} 次`:'未复用'}</small></header>${skill.description?`<p>${escape(skill.description)}</p>`:''}<details><summary>查看内容</summary><pre>${escape(skill.content)}</pre></details><div class="actions">${source}<button type="button" class="button" data-action="work-skill-edit" data-id="${escape(skill.id)}">编辑</button><button type="button" class="button" data-action="work-skill-delete" data-id="${escape(skill.id)}">删除</button></div></li>`
    }).join(''):'<li class="work-empty">还没有 Playbook，可以从已完成的任务一键沉淀。</li>'}</ul>${listPager('work-skills',work.skills.length)}
  </div>`
}

function workAutopilotsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>Autopilots</h2><p>按 cron 定时生成任务并交给 Agent，例如每日站会、周报、巡检。</p></div><button type="button" class="button primary" data-action="work-auto-new">${ico('plus',13)} 新建</button></div>
    <ul class="work-list">${work.autopilots.length?listPageSlice('work-autopilots',work.autopilots).map((job)=>{
      // lastRun 由调度器维护：没有它只能看到「已运行 N 次」，无法判断是否卡住没跑。
      const last=job.lastRun?` · 上次 ${cwClock(job.lastRun)}`:' · 尚未运行'
      const sample=job.owner==='平台预置'?'<span class="pill pending" title="平台预置示例，改好 cron 再启用">示例</span>':''
      return `<li><header><b>${escape(job.name)}</b>${sample}<span class="pill ${job.enabled?'success':'pending'}">${job.enabled?'已启用':'已暂停'}</span></header><p><code>${escape(job.schedule)}</code> · ${escape(workExecutorName(job.assignee))} · 已运行 ${job.runs||0} 次${last}${job.nextRun?` · 下次 ${cwClock(job.nextRun)}`:''}</p><div class="actions"><button type="button" class="button" data-action="work-auto-edit" data-id="${escape(job.id)}">编辑</button><button type="button" class="button" data-action="work-auto-delete" data-id="${escape(job.id)}">删除</button></div></li>`
    }).join(''):'<li class="work-empty">还没有定时任务。</li>'}</ul>${listPager('work-autopilots',work.autopilots.length)}
  </div>`
}

function workSquadsView() {
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>小队</h2><p>把人和 Agent 编进同一支小队，由 leader 路由分派工作。</p></div><button type="button" class="button primary" data-action="work-squad-new">${ico('plus',13)} 新建</button></div>
    <ul class="work-list">${work.squads.length?listPageSlice('work-squads',work.squads).map((squad)=>{
      const sample=squad.owner==='平台预置'?'<span class="pill pending" title="平台预置示例，可改成员或删掉">示例</span>':''
      return `<li><header><b>${escape(squad.name)}</b>${sample}<small>${squad.members.length} 名成员</small></header>${squad.purpose?`<p>${escape(squad.purpose)}</p>`:''}<p>leader：${escape(workExecutorName(squad.leader))} · 成员：${escape(squad.members.map(workExecutorName).join('、'))}</p><div class="actions"><button type="button" class="button" data-action="work-squad-edit" data-id="${escape(squad.id)}">编辑</button><button type="button" class="button" data-action="work-squad-delete" data-id="${escape(squad.id)}">删除</button></div></li>`
    }).join(''):'<li class="work-empty">还没有小队。</li>'}</ul>${listPager('work-squads',work.squads.length)}
  </div>`
}

function workInboxView(approvals) {
  const reminders = work.inbox.map((item)=>{
    const [label,icon] = workInboxKinds[item.kind] || ['提醒','bell']
    return {at:item.at, read:item.read, markup:`<li class="${item.read?'read':''}">
      <header><b>${ico(icon,14)}${escape(item.title)}</b><span class="pill ${item.read?'pending':'warning'}">${label}</span></header>
      ${item.detail?`<p>${escape(item.detail)}</p>`:''}
      <div class="actions">${item.issueId?`<button type="button" class="button" data-action="work-open" data-id="${escape(item.issueId)}">查看任务</button>`:''}${!item.read?`<button type="button" class="button" data-action="work-inbox-read" data-id="${escape(item.id)}">标记已读</button>`:''}</div>
    </li>`}
  })
  const pending = [
    ...approvals.map(({run,step,at})=>{
      // 审批条目要能回到发起它的任务：运行挂了 workIssueId 就直接给任务入口。
      const issue=run.workIssueId?work.issues.find((item)=>item.id===run.workIssueId):null
      const links=[
        issue?`<button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">打开任务</button>`:'',
        db.workflows?.[run.workflow]?jump('canvas',db.workflows[run.workflow].name||run.workflow,`data-flow="${escape(run.workflow)}"`,'workflow'):'',
      ].filter(Boolean)
      return {at,markup:`<li>
      <header><b>${ico('shield',14)}${escape(issue?.title||run.intent?.title||run.id)}</b><span class="pill waiting">${step.id.startsWith('prod-')?'生产发布审批':'流程审批'}</span></header>
      <p>${escape([step.name,db.configs[run.environment]?.name||run.environment,run.owner].filter(Boolean).join(' · '))}</p>
      <div class="actions"><button type="button" class="button primary" data-action="select-run" data-id="${escape(run.id)}" data-node="${escape(step.id)}">审阅材料</button>${links.join('')}</div>
    </li>`}}),
    ...reminders.filter((item)=>!item.read),
  ].sort((a,b)=>String(a.at||'').localeCompare(String(b.at||'')))
  const history = reminders.filter((item)=>item.read)
  return `<div class="work-panel">
    <div class="work-panel-head"><h2>待我处理</h2>${reminders.some((item)=>!item.read)?'<button type="button" class="button" data-action="work-inbox-read">提醒全部已读</button>':''}</div>
    <ul class="work-list">${pending.length?listPageSlice('work-inbox-pending',pending).map((item)=>item.markup).join(''):'<li class="work-empty">当前没有待处理事项。</li>'}</ul>${listPager('work-inbox-pending',pending.length)}
    ${history.length?`<details class="approval-related"><summary>已读提醒（${history.length}）</summary><ul class="work-list">${listPageSlice('work-inbox-history',history).map((item)=>item.markup).join('')}</ul>${listPager('work-inbox-history',history.length)}</details>`:''}
  </div>`
}

function workUsageView() {
  const totals=work.usage.reduce((sum,item)=>({
    runs:sum.runs+(item.runs||0), completed:sum.completed+(item.completed||0), failed:sum.failed+(item.failed||0),
    seconds:sum.seconds+(item.seconds||0), cost:sum.cost+(item.cost||0),
  }),{runs:0,completed:0,failed:0,seconds:0,cost:0})
  const settled=totals.completed+totals.failed
  const successRate=settled?Math.round(totals.completed/settled*100):0
  const squadRows=(work.squadUsage||[]).filter((item)=>item.issues||item.runs)
  const tokenNote=work.tokens&&(work.tokens.prompt||work.tokens.output)
    ? `<p class="work-usage-token-note">真实 token：${Number(work.tokens.prompt||0).toLocaleString('zh-CN')} 输入 + ${Number(work.tokens.output||0).toLocaleString('zh-CN')} 输出，成本 ¥${(work.tokens.cost||0).toFixed(4)}</p>`
    : '<p class="work-usage-token-note">执行器未上报 token 时，成本按耗时折算。</p>'
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>用量</h2><div class="work-usage-summary"><span><b>${totals.runs}</b><small>运行次数</small></span><span><b>${totals.completed}</b><small>已完成</small></span><span><b>${totals.failed}</b><small>失败</small></span><span><b>${successRate}%</b><small>成功率</small></span><span><b>${Math.round(totals.seconds)} 秒</b><small>累计耗时</small></span><span><b>¥${totals.cost.toFixed(4)}</b><small>折算成本</small></span></div>${tokenNote}</div></div>
    <table class="work-table"><thead><tr><th>执行器</th><th>运行</th><th>完成</th><th>失败</th><th>耗时</th><th>成本</th><th>在办任务</th></tr></thead><tbody>${work.usage.length?listPageSlice('work-usage',work.usage).map((item)=>`<tr><td>${escape(workExecutorName(item.assignee))}</td><td>${item.runs}</td><td>${item.completed}</td><td>${item.failed}</td><td>${Math.round(item.seconds)} 秒</td><td>¥${(item.cost||0).toFixed(4)}</td><td>${item.issues||0}</td></tr>`).join(''):'<tr><td colspan="7" class="work-empty">还没有运行记录。</td></tr>'}</tbody></table>${listPager('work-usage',work.usage.length)}
    ${squadRows.length?`<h3>按小队</h3><table class="work-table"><thead><tr><th>小队</th><th>任务</th><th>运行</th><th>完成</th><th>失败</th><th>耗时</th><th>成本</th></tr></thead><tbody>${listPageSlice('work-squad-usage',squadRows).map((item)=>`<tr><td>${escape(item.squadName)}</td><td>${item.issues}</td><td>${item.runs}</td><td>${item.completed}</td><td>${item.failed}</td><td>${Math.round(item.seconds)} 秒</td><td>¥${(item.cost||0).toFixed(4)}</td></tr>`).join('')}</tbody></table>${listPager('work-squad-usage',squadRows.length)}`:''}
  </div>`
}

// workTriggerURL 生成渠道建单的完整 webhook 地址（当前页面 origin 拼接）。
function workTriggerURL(trigger) {
  return `${location.origin}/public/work/triggers/${encodeURIComponent(trigger.id)}/issue/${encodeURIComponent(trigger.key)}`
}

// workTriggerNotifyChannels 找出与该接入规则对应的出站通知渠道。
// 渠道接入是入站（IM → 建单），通知渠道是出站（建单 → IM 回推），
// 两者靠 source/type 对齐：source=dingtalk 对应 type=dingtalk 的通知渠道。
// 没有对应渠道时返回空数组，由调用方提示「回推未配置」。
function workTriggerNotifyChannels(trigger) {
  const source=String(trigger.source||'').toLowerCase()
  const channels=Object.values(db.channels||{})
  // 显式绑定的渠道优先；没绑定再按 source/type 包含匹配（兼容老数据）。
  if (trigger.notifyChannelId) {
    const bound=channels.find((channel)=>channel.id===trigger.notifyChannelId)
    return bound?[bound]:[]
  }
  if (!source) return []
  return channels.filter((channel)=>{
    const type=String(channel.type||'').toLowerCase()
    // source 常写成 dingtalk-bot / feishu_robot 这类带后缀的标识，用包含匹配更稳。
    if (!(source.includes(type) || type.includes(source))) return false
    return channel.enabled && (channel.events||[]).includes('work')
  })
}

// workTriggersView 渠道接入管理：IM / CI / 监控 → 看板 Issue。
function workTriggersView() {
  const rows=work.triggers.length?listPageSlice('work-triggers',work.triggers).map((trigger)=>{
    const mode=trigger.autoDispatch?` · 自动派发给 ${escape(workExecutorName(trigger.defaultAssignee))}`:' · 人工确认后派发'
    const labels=trigger.defaultLabels?.length?` · 标签 ${escape(trigger.defaultLabels.join('、'))}`:''
    const source=trigger.source?`<p><code>${escape(trigger.source)}</code>${mode}${labels}</p>`:''
    const last=trigger.lastEvent?` · 最近 ${cwClock(trigger.lastEvent)}`:''
    // 回推链路：同一 IM 群里建单后，通知渠道负责把评审/失败推回去。
    const notify=workTriggerNotifyChannels(trigger)
    const notifyLine=notify.length
      ? `<p class="work-trigger-notify">${ico('bell',12)} 回推：${notify.map((channel)=>`<button type="button" class="jump-chip" data-action="jump" data-target="channel" title="打开通知渠道">${escape(channel.name)}</button>`).join('')}</p>`
      : `<p class="work-trigger-notify muted">${ico('bell',12)} 回推未配置：建单后评审/失败结果不会推回该群 <button type="button" class="jump-chip" data-action="jump" data-target="channel">去配置通知渠道</button></p>`
    return `<li data-trigger-id="${escape(trigger.id)}" class="${work.triggerHighlight===trigger.id?'is-highlight':''}">
    <header><b>${escape(trigger.name)}</b><span class="pill ${trigger.enabled?'success':'pending'}">${trigger.enabled?'已启用':'已停用'}</span></header>
    ${source}
    <p>已建单 ${trigger.events||0} 次${last}</p>
    ${notifyLine}
    <p class="work-trigger-url"><code>${escape(workTriggerURL(trigger))}</code><button type="button" class="button" data-action="work-trigger-copy" data-id="${escape(trigger.id)}">复制 URL</button></p>
    <div class="actions">
      <button type="button" class="button" data-action="work-trigger-edit" data-id="${escape(trigger.id)}">编辑</button>
      <button type="button" class="button" data-action="work-trigger-rotate" data-id="${escape(trigger.id)}">重置密钥</button>
      <button type="button" class="button" data-action="work-trigger-toggle" data-id="${escape(trigger.id)}" data-enabled="${trigger.enabled?'0':'1'}">${trigger.enabled?'停用':'启用'}</button>
      <button type="button" class="button" data-action="work-trigger-delete" data-id="${escape(trigger.id)}">删除</button>
    </div>
  </li>`
  }).join(''):'<li class="work-empty">还没有渠道接入。配置后，钉钉/飞书机器人、CI、监控告警都能直接建单。</li>'
  return `<div class="work-panel">
    <div class="work-panel-head"><div><h2>渠道接入</h2><p>外部系统通过带密钥的 webhook 直接建看板任务。建单默认进入「待执行」并标记「待确认」，确认后才可派发；开启自动派发则建单即执行。同一渠道的回推由通知渠道负责，在这里直接配置并配对。</p></div><div class="actions"><button type="button" class="button" data-action="work-channel-new">${ico('bell',13)} 新增通知渠道</button><button type="button" class="button primary" data-action="work-trigger-new">${ico('plus',13)} 新建接入</button></div></div>
    <ul class="work-list">${rows}</ul>${listPager('work-triggers',work.triggers.length)}
    ${work.triggers.length?`<div class="callout"><p>调用示例：</p><pre>curl -X POST '${escape(workTriggerURL(work.triggers[0]))}' -H 'Content-Type: application/json' -d '{"title":"登录页 502","body":"来自监控告警","priority":"P1","labels":["线上问题"],"externalRef":"alert-123"}'</pre></div>`:''}
  </div>`
}

// workFormDialog 统一「新建/编辑」弹窗：标题 + 表单 + 取消，错误就地显示在弹窗顶部。
// 之前 Playbook / Autopilots / 小队 / 渠道接入都是页面内联展开表单，编辑态还会挤掉列表，
// 现在统一走 dialog，和「新建任务」保持一致的操作手感。
function workFormDialog(title, content) {
  dialog(title, content)
  const form=document.querySelector('#modal form')
  if (form?.querySelector('[data-execution-panel]')) {
    form.addEventListener('change',()=>syncWorkExecutionForm(form))
    syncWorkExecutionForm(form)
  }
  if (form?.id==='work-worktree-form') {
    form.addEventListener('change',(event)=>{
      if (event.target.name!=='parallelExecutor') return
      const selected=form.querySelectorAll('input[name="parallelExecutor"]:checked')
      const multiple=selected.length>0
      form.querySelector('[data-parallel-default]').hidden=multiple
      form.elements.executor.disabled=form.elements.count.disabled=multiple
      event.target.setCustomValidity(selected.length>4?'最多选择 4 个并行执行器':'')
      if (selected.length<=4) form.querySelectorAll('input[name="parallelExecutor"]').forEach((item)=>item.setCustomValidity(''))
    })
  }
  form?.querySelector('input:not([type="hidden"]),select,textarea')?.focus()
}

function workDialogError(form, message) {
  const box=form.closest('dialog')?.querySelector('.dialog-body > [role="alert"]')
  if (box) { box.textContent=message; box.hidden=false; box.scrollIntoView({block:'nearest'}) }
  else toast(message,true)
}

// 驳回与需求澄清是两个动作：驳回只写原因、按原需求重做；需求澄清修正需求后按新规格重做。
function workRejectForm(issue={}, inboxId='') {
  return `<form id="work-reject-form" data-id="${escape(issue.id||'')}" data-inbox="${escape(inboxId)}">
    <p class="muted">驳回表示<strong>这个需求不做了</strong>：任务关闭、不再执行，关联的待评审运行一并关闭。请说明驳回原因；需求只是要改清楚请改用「需求澄清」。</p>
    <label>驳回原因（会写进评论）<textarea name="note" rows="4" required placeholder="例如：没有跑自动化测试、结论缺少证据"></textarea></label>
    <div class="actions"><button type="submit" class="button danger">驳回并重做</button><button type="button" class="button danger" data-action="work-reject-direct">直接驳回</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workClarifyForm(issue={}, inboxId='') {
  return `<form id="work-clarify-form" data-id="${escape(issue.id||'')}" data-inbox="${escape(inboxId)}">
    <p class="muted">需求本身描述不清时在这里修正，保存后任务退回待执行，Agent 按<strong>新需求</strong>重做。</p>
    <label>澄清说明（会写进评论）<textarea name="note" rows="2" placeholder="例如：验收范围补充 Safari，去掉旧版兼容"></textarea></label>
    <label>需求标题<input name="title" value="${escape(issue.title||'')}" maxlength="120"></label>
    <label>需求描述<textarea name="body" rows="6">${escape(issue.body||'')}</textarea></label>
    <label>验收标准<textarea name="acceptance" rows="3">${escape(issue.acceptance||'')}</textarea></label>
    <div class="actions"><button type="submit" class="button primary">保存并重新执行</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

async function submitWorkReview(form, kind) {
  const data = Object.fromEntries(new FormData(form))
  const id = form.dataset.id||''
  const inboxId = form.dataset.inbox||''
  const payload = {approved:false, kind, note:data.note||''}
  if (kind==='clarify') {
    payload.title=data.title; payload.body=data.body; payload.acceptance=data.acceptance
  }
  try {
    const issue=await api(`/work/issues/${encodeURIComponent(id)}/review`,'POST',payload)
    confirmWorkTransition(issue)
    form.closest('dialog')?.close()
    toast(kind==='clarify'?'需求已澄清，任务退回待执行':'已驳回，任务关闭（需求不做）')
    syncWorkTransition(id,inboxId)
    if (currentWorkPage()) refreshContent(false)
  } catch (error) {
    workDialogError(form, error.message)
  }
}

export async function submitWorkReject(form) { return submitWorkReview(form,'reject') }
export async function submitWorkClarify(form) { return submitWorkReview(form,'clarify') }

function workSkillForm(form={}) {
  return `<form id="work-skill-form" data-id="${escape(form.id||'')}">
    <label>名称<input name="name" value="${escape(form.name||'')}" required maxlength="80"></label>
    <label>适用场景<input name="description" value="${escape(form.description||'')}" maxlength="160"></label>
    <label>内容（步骤、约束、验收标准）<textarea name="content" rows="8" required>${escape(form.content||'')}</textarea></label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workAutopilotForm(form={}) {
  const executorOptions=[['','平台助手'],...work.executors.map((item)=>[item.id,item.name])].map(([id,name])=>option(id,name,form.assignee||'')).join('')
  return `<form id="work-auto-form" data-id="${escape(form.id||'')}">
    <label>名称<input name="name" value="${escape(form.name||'')}" required maxlength="80"></label>
    <label>调度（5 段 cron：分 时 日 月 周）<input name="schedule" value="${escape(form.schedule||'0 9 * * 1-5')}" required></label>
    <label>执行器<select name="assignee">${executorOptions}</select></label>
    <label>指令<textarea name="prompt" rows="5" required>${escape(form.prompt||'')}</textarea></label>
    <label class="work-check"><input type="checkbox" name="enabled" ${form.enabled!==false?'checked':''}> 启用</label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workSquadForm(form={}) {
  const selected=new Set((form.members||[]).map(String))
  // 候选并入已选成员，避免编辑时丢掉既不在执行器目录、也不是系统用户的历史成员。
  const candidates=[...new Set([...work.executors.map((item)=>item.id),...(db.users||[]).map((item)=>item.name),...selected])]
  const memberOptions=candidates.map((name)=>`<label class="work-check" title="${escape(name)}"><input type="checkbox" name="members" value="${escape(name)}" ${selected.has(name)?'checked':''}> ${escape(workExecutorName(name))}</label>`).join('')
  return `<form id="work-squad-form" data-id="${escape(form.id||'')}">
    <label>名称<input name="name" value="${escape(form.name||'')}" required maxlength="80"></label>
    <label>目标<textarea name="purpose" rows="3" maxlength="160" placeholder="这支小队负责什么">${escape(form.purpose||'')}</textarea></label>
    <div class="work-squad-member-field"><span>成员（勾选执行器或成员）</span><div class="work-squad-members">${memberOptions||'<span class="muted">暂无可选成员</span>'}</div></div>
    <label>leader<input name="leader" value="${escape(form.leader||'')}" placeholder="必须是成员之一"></label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workTriggerForm(form={}) {
  const executorOptions=[['','不指派'],...work.executors.map((item)=>[item.id,item.name])].map(([id,name])=>option(id,name,form.defaultAssignee||'')).join('')
  const channelOptions=Object.values(db.channels||{}).map((channel)=>option(channel.id,`${channel.name}（${{dingtalk:'钉钉',feishu:'飞书',webhook:'Webhook'}[channel.type]||channel.type||channel.id}）`,form.notifyChannelId||'')).join('')
  return `<form id="work-trigger-form" data-id="${escape(form.id||'')}">
    <label>名称<input name="name" value="${escape(form.name||'')}" required maxlength="80" placeholder="例如：钉钉客户反馈"></label>
    <label>来源标识<input name="source" value="${escape(form.source||'')}" maxlength="40" placeholder="dingtalk / feishu / jenkins / monitoring"></label>
    <label>默认执行器<select name="defaultAssignee">${executorOptions}</select></label>
    <label>回推通知渠道<select name="notifyChannelId">${option('','不绑定（按来源自动匹配）',form.notifyChannelId||'')}${channelOptions}</select><small>选一个已有通知渠道，建单后的评审/失败结果会回推到它</small></label>
    <label>预置标签（逗号分隔）<input name="labels" value="${escape((form.defaultLabels||[]).join(', '))}" placeholder="客户反馈, 线上问题"></label>
    <label class="work-check"><input type="checkbox" name="enabled" ${form.enabled!==false?'checked':''}> 启用</label>
    <label class="work-check"><input type="checkbox" name="autoDispatch" ${form.autoDispatch?'checked':''}> 自动派发（建单即执行，需先选默认执行器）</label>
    <div class="actions"><button type="submit" class="button primary">保存</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workSplitForm(issueId) {
  return `<form id="work-split-form" data-id="${escape(issueId)}">
    <label>子任务（每行一个，按顺序作为阶段）<textarea name="parts" rows="6" required placeholder="拆解需求&#10;实现接口&#10;补测试"></textarea></label>
    <div class="actions"><button type="submit" class="button primary">拆分</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

function workflowAgentOptions() {
  return Object.values(db.configs||{}).filter((item)=>item.kind==='agent').sort((a,b)=>String(a.name||a.id).localeCompare(String(b.name||b.id),'zh'))
}

export function workflowAgentBindings(flow,bindings={}) {
  const variables=[...new Set((flow?.nodes||[]).filter((node)=>node.kind==='agent'&&node.agentVariable).map((node)=>node.agentVariable))]
  if (!variables.length) return ''
  const agents=workflowAgentOptions()
  return `<details class="work-agent-sources"><summary>步骤分工</summary>${variables.map((variable)=>`<label>${escape(variable)}<select name="agentBinding:${escape(variable)}">${option('','跟随主 Agent','')}${agents.map((agent)=>option(agent.id,agent.name||agent.id,bindings?.[variable]||'')).join('')}</select></label>`).join('')}</details>`
}

export function readWorkflowAgentBindings(fields) {
  const prefix='agentBinding:'
  return Object.fromEntries([...fields].filter(([key,value])=>key.startsWith(prefix)&&value).map(([key,value])=>[key.slice(prefix.length),value]))
}

function workExecutionPanel(issue, {append=false,create=false}={}) {
  const [legacyPrimary='',...attached]=workIssueAgentIDs(issue)
  const primary=issue.primaryAgentId||legacyPrimary
  const clis=work.executors.filter((item)=>item.kind==='cli')
  // 只有一个可用 CLI 时直接选中，省掉一次无意义的选择。
  const onlyCLI=clis.filter((item)=>item.available!==false)
  const executor=issue.executorId||(primary?db.configs?.[primary]?.executor:issue.assignee)||(onlyCLI.length===1?onlyCLI[0].id:'')
  const agents=workflowAgentOptions()
  const sources=agents.map((item)=>`<label class="check"><input type="checkbox" name="capabilityAgent" value="${escape(item.id)}" ${attached.includes(item.id)?'checked':''}><span>${escape(item.name||item.id)}</span></label>`).join('')
  const savedEnvironment=db.configs?.[issue.environment]
  const environment=savedEnvironment?.kind==='environment'&&(!db.demo||savedEnvironment.id!=='prod')?savedEnvironment.id:'dev'
  const projects=[...new Map([...work.blueprintProjects,...work.projects].map((item)=>[item.id,item])).values()]
  const workspace=issue.workspaceId||(projects.length===1?projects[0].id:'')
  const workflows=Object.values(db.workflows||{}).filter((flow)=>flow.enabled).sort((a,b)=>String(a.name||a.id).localeCompare(String(b.name||b.id),'zh'))
  const flow=db.workflows?.[issue.workflowId]
  const squadOptions=option('','不指定小队','')+(work.squads||[]).map((squad)=>option(squad.id,squad.name,issue.squadId||'')).join('')
  return `<fieldset class="work-execution-settings" data-execution-panel data-profile="${escape(issue.profileId||'')}" data-squad="${escape(issue.squadId||'')}">
    <input type="hidden" name="runMode" value="execute">
    <label>所属小队<select name="squadId">${squadOptions}</select></label>
    <fieldset data-work-execution-fields>
      <div class="work-execution-row">
        <label>CLI<select name="executorId" required>${option('','请选择 CLI','')}${clis.map((item)=>option(item.id,item.available?item.name:`${item.name}（未安装）`,executor)).join('')}</select></label>
        <label>执行方式<select name="workflowId" ${append?'required':''}>${option('',append?'请选择工作流':'自由执行','')}${workflows.map((item)=>option(item.id,item.name||item.id,issue.workflowId||'')).join('')}</select></label>
      </div>
      <label data-blueprint-project>项目目录<select name="executionWorkspace" required>${option('','请选择项目目录','')}${projects.map((item)=>option(item.id,item.name,workspace)).join('')}</select></label>
      <input type="hidden" name="environment" value="${escape(environment)}" data-saved-workflow="${escape(issue.workflowId||'')}" data-saved-environment="${escape(environment)}">
      <details class="work-agent-sources" data-work-agent-section ${attached.length||primary?'open':''}><summary>Agent 分工（可选）</summary>
        <label>主 Agent<select name="primaryAgent">${option('','不指定，直接用 CLI','')}${agents.map((item)=>option(item.id,item.name||item.id,primary)).join('')}</select></label>
        ${sources?`<div class="work-agent-source-options">${sources}</div>`:''}
        <div data-work-agent-bindings data-workflow="${escape(issue.workflowId||'')}">${workflowAgentBindings(flow,issue.agentBindings)}</div>
      </details>
      <p class="muted" data-blueprint-note></p>
      <div data-blueprint-preview></div>
    </fieldset>
  </fieldset>`
}

function syncWorkExecutionForm(form) {
  const panel=form.querySelector('[data-execution-panel]')
  if (!panel) return
  const fields=form.elements
  const run=fields.runMode?.value||'execute'
  const manual=run==='manual'
  const creating=form.id==='work-issue-form'
  for (const fieldset of panel.querySelectorAll('[data-work-execution-fields]')) {
    fieldset.hidden=fieldset.disabled=manual
  }
  const submit=form.querySelector('[data-execution-submit]')
  if (submit) submit.textContent=manual?'创建任务':creating?'创建并执行':fields.afterReview?.checked?'安排评审后执行':'开始执行'
  if (manual) {
    if (submit) {
      submit.disabled=false
      submit.title=''
    }
    return
  }
  const flow=db.workflows?.[fields.workflowId?.value]
  const localDevelopment=Boolean(flow?.nodes?.some((node)=>['local:code','local:test'].includes(node.command)))
  // 自由执行和本机 CLI 都要在项目里跑，所以项目目录始终需要。
  const needsProject=true
  const project=panel.querySelector('[data-blueprint-project]')
  if (project) project.hidden=fields.executionWorkspace.disabled=!needsProject
  if (fields.environment) fields.environment.value=!localDevelopment&&flow?.id===fields.environment.dataset.savedWorkflow?fields.environment.dataset.savedEnvironment:'dev'
  const openSpec=flow?.nodes?.some((node)=>!node.optional&&node.command?.startsWith('/opsx:'))
  const executor=work.executors.find((item)=>item.id===fields.executorId?.value)
  const note=[!flow?'由所选 CLI 自行规划步骤。':'',
    executor&&!executor.available?'所选 CLI 在当前运行端不可用，安装后即可执行。':'',
    localDevelopment&&db.demo?'本地研发需要正式账号，并在开发环境运行。':'',
    openSpec&&db.demo?'演示模式模拟 OpenSpec 阶段。正式运行需要本机 OpenSpec 与编码 CLI。':'',
    openSpec&&!db.demo?'OpenSpec 阶段会在所选项目的独立工作区中运行，并检查本机工具是否可用。':''].filter(Boolean).join(' ')
  const bindings=panel.querySelector('[data-work-agent-bindings]')
  if (bindings&&bindings.dataset.workflow!==(flow?.id||'')) {
    bindings.innerHTML=workflowAgentBindings(flow,{})
    bindings.dataset.workflow=flow?.id||''
  }
  const resolved={...(work.blueprintAgents?.[flow?.id]||{})}
  for (const [variable,agent] of Object.entries(readWorkflowAgentBindings(new FormData(form)))) resolved[variable]=agent
  const participants=new Set((flow?.nodes||[]).filter((node)=>node.kind==='agent'&&!node.optional).map((node)=>resolved[node.agentVariable]||resolved[node.id]||node.agent).filter(Boolean))
  const title=participants.size?`节点分工 · ${participants.size} 位 Agent`:'节点分工'
  panel.querySelector('[data-blueprint-preview]').innerHTML=flow?workCollaborationSteps(flow.nodes,title,true,resolved):''
  // 缺必填项不禁用按钮（禁用后点了毫无反馈），而是在面板里直接写出缺什么。
  const missing=!fields.executorId?.value?'请先选择 CLI':!fields.executionWorkspace?.value?'请先选择项目目录':''
  const noteNode=panel.querySelector('[data-blueprint-note]')
  if (noteNode) noteNode.textContent=[missing,note].filter(Boolean).join(' ')
  if (submit) submit.disabled=false
}

function workIssueForm(form) {
  const groupDefault=form.group||(work.group!=='all'?work.group:'delivery')
  const priorities=['P0','P1','P2','P3'].map((p)=>option(p,p,form.priority||'P2')).join('')
  const groupOptions=allAgentTeams().map((team)=>option(team.id,team.name,groupDefault)).join('')
  if (form.businessIntake) {
    const flow=db.workflows?.[form.workflowId]
    const local=work.blueprintCLIProjects[flow?.id]||flow?.nodes?.some((node)=>['local:code','local:test'].includes(node.command))
    return `<form id="work-issue-form" class="work-form work-form-inline" data-business-intake>
    <label>需求标题<input name="title" required maxlength="120" placeholder="希望解决什么业务问题"></label>
    <label>业务背景与范围<textarea name="body" rows="3" required placeholder="谁遇到了什么问题，有哪些业务约束"></textarea></label>
    <label>验收标准<textarea name="acceptance" rows="3" required placeholder="描述业务方如何确认需求已达成"></textarea></label>
    <label>优先级<select name="priority">${priorities}</select></label>
    <input type="hidden" name="executionMode" value="workflow"><input type="hidden" name="workflowId" value="${escape(form.workflowId)}"><input type="hidden" name="environment" value="dev"><input type="hidden" name="labels" value="业务需求"><input type="hidden" name="group" value="${escape(groupDefault)}">
    ${local?`<label>项目目录<select name="blueprintWorkspace" required>${option('','请选择项目目录','')}${work.blueprintProjects.map((item)=>option(item.id,item.name,work.blueprintProjects.length===1?item.id:'')).join('')}</select></label>`:''}
    ${workCollaborationSteps(flow?.nodes,`${flow?.name||form.workflowId} · 节点分工`,true,work.blueprintAgents[flow?.id]||{})}
    <div class="actions"><button type="submit" class="button primary">提交并启动</button><button type="button" class="button" data-action="work-issue-cancel">取消</button></div>
  </form>`
  }
  return `<form id="work-issue-form" class="work-form work-form-inline">
    <label>标题<input name="title" value="${escape(form.title||'')}" required maxlength="120" placeholder="要完成什么任务"></label>
    <label>描述<textarea name="body" rows="3" placeholder="背景、约束、验收标准">${escape(form.body||'')}</textarea></label>
    <label>优先级<select name="priority">${priorities}</select></label>
    <label>业务线<select name="group">${groupOptions}</select></label>
    <label class="work-issue-options">标签（逗号分隔）<input name="labels" placeholder="前端, 线上问题"></label>
    ${workExecutionPanel({...form,group:groupDefault},{create:true})}
    <div class="actions"><button type="submit" class="button primary" data-execution-submit>创建并执行</button><button type="button" class="button" data-action="work-issue-cancel">取消</button></div>
  </form>`
}

export function workPage() {
  if (!work.loaded && !work.loading) void loadWork()
  const tabs=[['board','看板'],['squads','小队'],['skills','Playbook'],['autopilots','Autopilots'],['inbox','待我处理'],['usage','用量'],['triggers','接入']]
  const approvals=pendingApprovals()
  const unread=work.inbox.filter((item)=>!item.read).length+approvals.length
  const body=work.error?`<p class="callout error" role="alert">${escape(work.error)}</p>`
    : work.loading&&!work.loaded?'<p class="muted">正在载入工作看板…</p>'
    : work.tab==='squads'?workSquadsView()
    : work.tab==='skills'?workSkillsView()
    : work.tab==='autopilots'?workAutopilotsView()
    : work.tab==='inbox'?workInboxView(approvals)
    : work.tab==='usage'?workUsageView()
    : work.tab==='triggers'?workTriggersView()
    : work.boardMode==='timeline'?workTimeline()
    : workBoard()
  const searchBox=work.tab==='board'?`<input type="search" class="work-search" data-action-input="work-search" value="${escape(work.query||'')}" placeholder="搜索标题、描述、标签、执行器…" aria-label="搜索任务">`:''
  // 业务线筛选：与智能体页/效能洞察共用 allAgentTeams，只显示有任务的业务线，
  // 点胶囊直接过滤看板；「按业务线」把三处页面串成同一个组织维度。
  const groupChips=work.tab==='board'?(()=>{
    const teams=allAgentTeams()
    const counts=new Map()
    work.issues.forEach((issue)=>{ const g=workGroupOf(issue); counts.set(g,(counts.get(g)||0)+1) })
    const items=[{id:'all',name:'全部业务线',count:work.issues.length}]
    teams.filter((team)=>counts.has(team.id)).forEach((team)=>items.push({id:team.id,name:team.name,count:counts.get(team.id)}))
    // 任务里出现但目录里没有的业务线也要露出，否则这些数据无法被筛选。
    counts.forEach((count,g)=>{ if (!teams.some((team)=>team.id===g)) items.push({id:g,name:agentTeamInfo(g).name,count}) })
    return `<div class="work-group-tabs" role="group" aria-label="按业务线筛选任务">${items.map((item)=>`<button type="button" class="work-group-tab${work.group===item.id?' active':''}" data-action="work-group" data-id="${escape(item.id)}" aria-pressed="${work.group===item.id}">${escape(item.name)} <em>${item.count}</em></button>`).join('')}</div>`
  })():''
  // 状态显示筛选收在紧凑菜单里，避免六种状态的选项挤占看板工具栏。
  const visibleStateIDs=work.tab==='board'?workVisibleStateIDs():[]
  const stateFilter=work.tab==='board'?`<details class="work-state-filter"><summary>显示状态 <b>${visibleStateIDs.length}/${workStates.length}</b></summary><div class="work-state-filter-menu">
    <div class="work-state-filter-actions"><button type="button" data-action="work-state-all">全选</button><button type="button" data-action="work-state-clear">清空</button></div>
    <div class="work-state-filter-list">${workStates.map(([id,label])=>`<label><input type="checkbox" data-action-change="work-state-filter" value="${id}" ${visibleStateIDs.includes(id)?'checked':''}>${escape(label)}</label>`).join('')}</div>
  </div></details>`:''
  // 看板工具栏：视图切换 + 状态显隐 + 每页条数，收起选项为看板列留出空间。
  const boardTools=work.tab==='board'?`<div class="work-board-tools">
    <div class="work-seg" role="group" aria-label="看板视图模式">
      <button type="button" data-action="work-board-mode" data-id="column" aria-pressed="${work.boardMode!=='timeline'}">${ico('columns',12)}分列</button>
      <button type="button" data-action="work-board-mode" data-id="timeline" aria-pressed="${work.boardMode==='timeline'}">${ico('clock',12)}按时间</button>
    </div>
    ${stateFilter}
    <label class="work-page-size" title="每列/每页显示的卡片数量">
      <span>每页</span>
      <select data-action-change="work-page-size" aria-label="每页条数">${workPageSizeOptions.map((size)=>`<option value="${size}" ${size===work.pageSize?'selected':''}>${size?t('{n} 条',{n:size}):t('全部')}</option>`).join('')}</select>
    </label>
  </div>`:''
  // 任务工作台是统一入口：审批待办与效能洞察是它的下游（评审门禁 / 结果度量），页头直接给出入口。
  const pendingCount=typeof pendingApprovals==='function'?pendingApprovals().length:0
  const workLinks=[
    can('work:approve')?jump('inbox',pendingCount?`审批待办 ${pendingCount}`:'审批待办','','check-circle'):'',
    can('metrics:view')?jump('metrics','效能看板','','bar-chart'):'',
    can('report:view')?jump('reports','报告归档','','file-text'):'',
  ].filter(Boolean)
  return `<div class="work-page">
    <header class="work-head"><div><h1>任务工作台</h1><p>任务是统一入口；Agent、Orca 和执行蓝图围绕同一任务协作，过程与产物回到评审。</p>${workLinks.length?`<div class="catalog-links work-head-links">${workLinks.join('')}</div>`:''}</div><div class="actions">${searchBox}<button type="button" class="button primary" data-action="work-issue-new" ${can('work:create')?'':'disabled'}>${ico('plus',13)} 新建任务</button><button type="button" class="button" data-action="work-refresh">刷新</button></div></header>
    <div class="work-toolbar">
      <nav class="work-tabs" aria-label="看板视图">${tabs.map(([id,label])=>`<button type="button" data-action="work-tab" data-id="${id}" aria-pressed="${work.tab===id}">${label}${id==='inbox'&&unread?`<sup>${unread}</sup>`:''}</button>`).join('')}</nav>
      ${boardTools}
    </div>
    ${groupChips}
    ${body}
    ${workIssueDetail()}
  </div>`
}

export async function openWorkIssue(id) {
  const request={}
  workDetailRequest=request
  try {
    const [data,trees,logs,usage,children,compare,cost,elements,reviews,artifacts,threads]=await Promise.all([
      api(`/work/issues/${encodeURIComponent(id)}`),
      api(`/work/issues/${encodeURIComponent(id)}/worktrees`),
      api(`/work/issues/${encodeURIComponent(id)}/logs`).catch(()=>[]),
      api(`/work/issues/${encodeURIComponent(id)}/usage`).catch(()=>null),
      api(`/work/issues/${encodeURIComponent(id)}/children`).catch(()=>[]),
      api(`/work/issues/${encodeURIComponent(id)}/compare`).catch(()=>[]),
      api(`/work/issues/${encodeURIComponent(id)}/cost`).catch(()=>null),
      api(`/work/elements?issueId=${encodeURIComponent(id)}`).catch(()=>[]),
      api(`/work/review-comments?issueId=${encodeURIComponent(id)}`).catch(()=>[]),
      api(`/work/artifacts?issueId=${encodeURIComponent(id)}`).catch(()=>[]),
      // 线程并发：同一任务下各 Agent 正在跑的执行道数（对齐 Multica 的 per-thread 并发）。
      api(`/work/issues/${encodeURIComponent(id)}/threads`).catch(()=>({})),
    ])
    if (workDetailRequest!==request) return
    const {sessionId,parentId}=data.issue
    const [messages,parent]=await Promise.all([
      sessionId?api(`/chat/sessions/${encodeURIComponent(sessionId)}/messages`).catch(()=>[]):[],
      parentId?(work.issues.find((item)=>item.id===parentId) || api(`/work/issues/${encodeURIComponent(parentId)}`).then((res)=>res.issue).catch(()=>null)):null,
    ])
    if (workDetailRequest!==request) return
    work.detail=id
    work.executing=false
    work.diff=null
    const index=work.issues.findIndex((issue)=>issue.id===id)
    if (index>=0) work.issues[index]=data.issue
    else work.issues.push(data.issue)
    work.issueRuns=data.runs||[]
    work.issueCalls=data.calls||[]
    work.comments=data.comments||[]
    work.issueMessages=messages||[]
    work.worktrees=trees||[]
    work.logs=logs||[]
    work.issueUsage=usage
    work.children=children||[]
    work.compare=compare||[]
    work.issueCost=cost
    work.issueElements=elements||[]
    work.issueReviews=reviews||[]
    work.issueArtifacts=artifacts||[]
    work.threads=threads||{}
    work.parent=parent
    startWorkLiveWatch(data.issue)
    if (currentWorkPage()) refreshContent(false)
    relayoutWorkLiveFlow()
  } catch (error) {
    if (workDetailRequest===request) toast(error.message,true)
  } finally {
    if (workDetailRequest===request) workDetailRequest=undefined
  }
}

function confirmWorkTransition(issue) {
  workRevision++
  if (issue) applyWorkIssue(issue)
}

function syncWorkTransition(id, inboxId='') {
  const inboxItem=inboxId && work.inbox.find((item)=>item.id===inboxId)
  if (inboxItem) inboxItem.read=true
  const markRead=inboxId?api('/work/inbox/read','POST',{id:inboxId}).catch(()=>{}):Promise.resolve()
  void markRead.then(()=>loadWork(true))
  if (work.detail===id && !workDetailRequest) void refreshWorkIssueStatus(id)
}

async function refreshWorkIssueStatus(id) {
  const live=work.liveFlow
  const revision=workRevision
  try {
    const data=await api(`/work/issues/${encodeURIComponent(id)}`)
    if (work.detail!==id || work.liveFlow!==live || workDetailRequest || revision!==workRevision) return
    applyWorkIssue(data.issue)
    work.issueRuns=data.runs||[]
    work.issueCalls=data.calls||[]
    work.comments=data.comments||[]
    startWorkLiveWatch(data.issue)
    renderWorkUpdate()
    const nextLive=work.liveFlow
    const [logs,messages]=await Promise.all([
      api(`/work/issues/${encodeURIComponent(id)}/logs`).catch(()=>null),
      data.issue.sessionId?api(`/chat/sessions/${encodeURIComponent(data.issue.sessionId)}/messages`).catch(()=>null):[],
    ])
    if (work.detail!==id || work.liveFlow!==nextLive || workDetailRequest || revision!==workRevision) return
    if (logs) work.logs=logs
    if (messages) work.issueMessages=messages
    renderWorkUpdate()
  } catch {
    // 保留写接口已确认的状态，工作台仍可手动刷新。
  }
}

// workActionPerm 是写操作的权限闸门：前端渲染时可能漏加守卫，
// 这里在统一入口再拦一次，避免用户点了才收到 403。
// 只登记「后端 requirePermission 会拒绝」的动作；读操作不登记。
const workActionPerm = {
  'work-dispatch':'work:create', 'work-delete':'work:create', 'work-accept':'work:create',
  'work-route':'work:create', 'work-distill':'work:create', 'work-move':'work:create',
  'work-merge':'pr:merge', 'work-merge-selected':'pr:merge', 'work-select':'pr:review',
  'work-review':'pr:review', 'work-clarify':'pr:review', 'work-reject-direct':'pr:review', 'work-discard':'work:create',
  'work-split-new':'work:create', 'work-dispatch-children':'work:create',
  'work-worktree-new':'work:create', 'work-workflow-new':'work:create',
  'work-skill-new':'work:create', 'work-auto-new':'work:create', 'work-squad-new':'work:create',
  'work-trigger-new':'work:create', 'work-trigger-edit':'work:create',
  'work-trigger-delete':'work:create', 'work-trigger-rotate':'work:create',
  'work-issue-new':'work:create', 'work-feature-intake':'work:create',
  'work-reviews-send':'pr:review', 'work-comment-send':'work:create',
}

export async function workAction(action, target) {
  if (work.busy) return
  const id=target.dataset.id||''
  const required=workActionPerm[action]
  if (required && !can(required)) { toast(`缺少权限：${required}`,true); return }
  try {
    switch (action) {
      case 'work-live-tab':
        work.liveFlowTab=id
        patchWorkLiveFlow()
        if (id==='agents' && work.detail && work.liveFlow.source) void refreshWorkCalls(work.liveFlow,work.detail)
        break
      case 'work-tab':
        stopWorkLiveWatch(); work.tab=id; work.detail=''; refreshContent(false)
        if (id==='inbox') {
          await Promise.all([loadWork(true),refreshPendingApprovals()])
          if (document.querySelector('.work-page') && work.tab==='inbox') refreshContent(false)
        }
        break
      // 看板分页：只改当前列页码，翻页时保留详情与搜索词。
      case 'work-page': {
        const state=target.dataset.state||''
        const page=Number(target.dataset.page)||1
        if (!state) break
        work.page[state]=Math.max(1, page)
        refreshContent(false)
        break
      }
      case 'work-board-mode': work.boardMode=id==='timeline'?'timeline':'column'; refreshContent(false); break
      case 'work-state-filter': {
        const selected=new Set(workVisibleStateIDs())
        if (target.checked) selected.add(target.value)
        else selected.delete(target.value)
        setWorkVisibleStateIDs([...selected],target)
        break
      }
      case 'work-state-all': setWorkVisibleStateIDs(workStates.map(([state])=>state),target); break
      case 'work-state-clear': setWorkVisibleStateIDs([],target); break
      // 业务线筛选：切业务线后各列页码重置，避免停在不存在的页。
      case 'work-group': work.group=id||'all'; work.page={}; refreshContent(false); break
      // 每页条数：切换后各列回到第一页，避免页码越界。
      case 'work-page-size': {
        const size=Number(target.value)
        work.pageSize=Number.isFinite(size)&&size>0?size:0
        work.page={}
        refreshContent(false)
        break
      }
      case 'work-refresh':
        await Promise.all([loadWork(true),work.tab==='inbox' && refreshPendingApprovals()])
        if (document.querySelector('.work-page') && work.tab==='inbox') refreshContent(false)
        if (work.detail) await openWorkIssue(work.detail)
        break
      case 'work-issue-new':
      case 'work-feature-intake':
      case 'work-blueprint-select': {
        if (!can('work:create')) break
        if (action!=='work-issue-new' && !document.querySelector('.work-page')) {
          work.tab='board'; work.detail=''
          navigate('work')
        }
        const businessIntake=action==='work-feature-intake'
        if (!work.loaded) {
          await loadWork()
          if (!document.querySelector('.work-page')) break
        }
        workFormDialog(businessIntake?'提交业务需求':'新建任务',workIssueForm({workflowId:id,businessIntake}))
        break
      }
      case 'work-issue-cancel': target.closest('dialog')?.close(); break
      case 'work-execution-cancel': work.executing=false; refreshContent(false); break
      case 'work-workflow-new': {
        const issue=work.issues.find((item)=>item.id===id)
        if (issue) workFormDialog('追加执行蓝图',workExecutionForm(issue,true))
        break
      }
      case 'work-open':
        if (!document.querySelector('.work-page')) {
          work.tab='board'
          navigate('work')
        }
        await openWorkIssue(id)
        break
      case 'work-close': stopWorkLiveWatch(); work.detail=''; work.executing=false; work.issueElements=[]; work.issueReviews=[]; work.issueArtifacts=[]; refreshContent(false); break
      case 'work-delete': {
        if (!(await confirmDialog('删除这个任务及其评论、产物和运行记录？此操作不可撤销。'))) break
        work.busy=true
        try {
          await api(`/work/issues/${encodeURIComponent(id)}`,'DELETE')
          stopWorkLiveWatch()
          work.detail=''
          work.executing=false
          toast('任务已删除')
          await loadWork(true)
          refreshContent(false)
        } finally { work.busy=false }
        break
      }
      case 'work-move': {
        work.busy=true
        const issue=await api(`/work/issues/${encodeURIComponent(id)}/move`,'POST',{state:target.dataset.state})
        confirmWorkTransition(issue)
        syncWorkTransition(id)
        break
      }
      case 'work-dispatch': {
        if (work.detail!==id) await openWorkIssue(id)
        const issue=work.issues.find((item)=>item.id===id)
        if (!workCanDispatch(issue)) break
        if (work.detail===id&&work.issueRuns.some((run)=>['running','waiting','waiting_issue_review'].includes(run.status))) {
          toast('任务已有未结束的执行蓝图',true)
          break
        }
        // 再次点击同一个按钮时收起，避免"点了没反应"。
        if (work.executing&&work.detail===id) {
          work.executing=false
          refreshContent(false)
          break
        }
        // 在详情里就地展开执行设置，不再叠一层弹窗。
        work.executing=true
        refreshContent(false)
        const inline=document.querySelector('.work-execution-inline form')
        if (inline) {
          inline.addEventListener('change',()=>syncWorkExecutionForm(inline))
          syncWorkExecutionForm(inline)
          inline.scrollIntoView({block:'start',behavior:'smooth'})
        }
        break
      }
      case 'work-review': {
        const approved=target.dataset.approve==='1'
        const inboxId=target.dataset.inbox||''
        if (!approved) {
          // 必须带上当前任务，否则表单 data-id 为空，提交会打到 /work/issues//review 报「任务不存在」。
          const issue=work.issues.find((item)=>item.id===id)||{id}
          workFormDialog('驳回评审',workRejectForm(issue,inboxId))
          break
        }
        work.busy=true
        const issue=await api(`/work/issues/${encodeURIComponent(id)}/review`,'POST',{approved:true,note:''})
        confirmWorkTransition(issue)
        toast('已通过评审')
        syncWorkTransition(id,inboxId)
        break
      }
      case 'work-clarify': {
        const issue=work.issues.find((item)=>item.id===id)||{}
        workFormDialog('需求澄清 · 修改后重做',workClarifyForm(issue,target.dataset.inbox||''))
        break
      }
      case 'work-reject-direct': {
        const form=target.closest('#work-reject-form')
        if (!form) break
        const issueID=form.dataset.id||''
        const inboxId=form.dataset.inbox||''
        if (!issueID) break
        work.busy=true
        const issue=await api(`/work/issues/${encodeURIComponent(issueID)}/review`,'POST',{approved:false,kind:'reject',note:'直接驳回'})
        confirmWorkTransition(issue)
        form.closest('dialog')?.close()
        toast('已直接驳回，任务关闭（需求不做）')
        syncWorkTransition(issueID,inboxId)
        break
      }
      case 'work-open-session':
        await openWorkIssueSession({ id, sessionId: target.dataset.session||'', title: target.dataset.title||'' })
        break
      case 'work-squad-new': workFormDialog('新建小队',workSquadForm({})); break
      case 'work-squad-edit': {
        const squad=work.squads.find((item)=>item.id===id)
        if (squad) workFormDialog('编辑小队 · '+escape(squad.name),workSquadForm(squad))
        break
      }
      case 'work-squad-delete': {
        if (!(await confirmDialog('删除这支小队？'))) return
        await api(`/work/squads/${encodeURIComponent(id)}`,'DELETE')
        await loadWork(true)
        break
      }
      case 'work-skill-new': workFormDialog('新建 Playbook',workSkillForm({})); break
      case 'work-skill-edit': {
        const skill=work.skills.find((item)=>item.id===id)
        if (skill) workFormDialog('编辑 Playbook · '+escape(skill.name),workSkillForm(skill))
        break
      }
      case 'work-skill-delete': {
        if (!(await confirmDialog('删除这条 Playbook？'))) return
        await api(`/work/skills/${encodeURIComponent(id)}`,'DELETE')
        await loadWork(true)
        break
      }
      case 'work-skill-from': {
        const issue=work.issues.find((item)=>item.id===id)
        workFormDialog('沉淀 Playbook',workSkillForm({name:issue?`经验：${issue.title}`:'',description:'',content:issue?[issue.body,`验收：${issue.title}`].filter(Boolean).join('\n\n'):''}))
        break
      }
      case 'work-auto-new': workFormDialog('新建定时任务',workAutopilotForm({schedule:'0 9 * * 1-5',enabled:true})); break
      case 'work-auto-edit': {
        const job=work.autopilots.find((item)=>item.id===id)
        if (job) workFormDialog('编辑定时任务 · '+escape(job.name),workAutopilotForm(job))
        break
      }
      case 'work-auto-delete': {
        if (!(await confirmDialog('删除这个定时任务？'))) return
        await api(`/work/autopilots/${encodeURIComponent(id)}`,'DELETE')
        await loadWork(true)
        break
      }
      case 'work-route': {
        work.busy=true
        const routed=await api(`/work/issues/${encodeURIComponent(id)}/route`,'POST',{})
        toast(`已交给 ${workExecutorName(routed.assignee)} 执行`)
        await openWorkIssue(id)
        break
      }
      case 'work-distill': {
        const skill=await api(`/work/issues/${encodeURIComponent(id)}/distill`,'POST',{})
        toast(`已沉淀为 Playbook：${skill.name}`)
        await loadWork(true)
        break
      }
      case 'work-elements':
        orca.issueId=id; orca.tab='elements'; navigate('orca'); await loadOrca(true); break
      case 'work-reviews':
        orca.issueId=id; orca.tab='reviews'; navigate('orca'); await loadOrca(true); await loadOrcaReviews(id); break
      case 'work-artifact-new':
        orca.issueId=id; orca.tab='artifacts'; navigate('orca'); await loadOrca(true); break
      case 'work-accept': {
        await api(`/work/issues/${encodeURIComponent(id)}/accept`,'POST',{})
        toast('已接受任务')
        await openWorkIssue(id)
        break
      }
      case 'work-split-new': workFormDialog('拆分子任务',workSplitForm(id)); break
      case 'work-worktree-new': {
        const issue=work.issues.find((item)=>item.id===id)
        if (issue) workFormDialog('派生 worker',workWorktreeForm(issue))
        break
      }
      case 'work-dispatch-children': {
        work.busy=true
        const list=await api(`/work/issues/${encodeURIComponent(id)}/children/dispatch`,'POST',{})
        toast(list?.length?`已派发 ${list.length} 个子任务`:'当前阶段没有可派发的子任务')
        await openWorkIssue(id)
        break
      }
      case 'work-select': {
        await api(`/work/issues/${encodeURIComponent(id)}/select-worktree`,'POST',{worktreeId:target.dataset.worktree})
        toast('已选中该方案')
        await openWorkIssue(id)
        break
      }
      case 'work-merge-selected': {
        if (!(await confirmDialog('合并选中方案？其余方案会被自动丢弃。'))) return
        work.busy=true
        await api(`/work/issues/${encodeURIComponent(id)}/merge-selected`,'POST',{})
        toast('已合并选中方案')
        await openWorkIssue(id)
        break
      }
      case 'work-diff': {
        work.diff=await api(`/work/worktrees/${encodeURIComponent(id)}/diff`)
        refreshContent(false)
        break
      }
      case 'work-diff-close': work.diff=null; refreshContent(false); break
      case 'work-merge': {
        if (!(await confirmDialog('合并这条工作树到主分支？'))) return
        await api(`/work/worktrees/${encodeURIComponent(id)}/merge`,'POST',{})
        toast('已合并到主分支')
        await openWorkIssue(work.detail)
        break
      }
      case 'work-discard': {
        if (!(await confirmDialog('丢弃这条工作树及其改动？'))) return
        await api(`/work/worktrees/${encodeURIComponent(id)}/discard`,'POST',{})
        await openWorkIssue(work.detail)
        break
      }
      case 'work-reviews-send': {
        work.busy=true
        const sent=await api('/work/issues/'+encodeURIComponent(id)+'/review-comments/send','POST',{})
        toast(sent.content&&sent.content.includes('自动派发')?'批注已回传，修复执行已派发':'批注已回传')
        await openWorkIssue(id)
        break
      }
      case 'work-artifact-share': {
        const share=await api('/work/artifacts/'+encodeURIComponent(id)+'/share','POST',{})
        await copyText(share.url||'')
        toast('分享链接已复制')
        break
      }
      case 'work-inbox-read': {
        await api('/work/inbox/read','POST',{id})
        await loadWork(true)
        toast(id?'已标记已读，可在收件箱「消息记录」回看':'提醒已全部标为已读，可在收件箱「消息记录」回看')
        break
      }
      case 'work-ask-assistant': {
        const issue=work.issues.find((item)=>item.id===id)
        if (!issue) break
        askAssistant(issue)
        break
      }
      case 'work-trigger-new': workFormDialog('新建渠道接入',workTriggerForm({enabled:true})); break
      case 'work-trigger-edit': {
        const trigger=work.triggers.find((item)=>item.id===id)
        if (trigger) workFormDialog('编辑渠道接入 · '+escape(trigger.name),workTriggerForm(trigger))
        break
      }
      case 'work-trigger-delete': {
        if (!(await confirmDialog('删除这条渠道接入？使用它的 webhook 将立即失效。'))) return
        await api(`/work/triggers/${encodeURIComponent(id)}`,'DELETE')
        await loadWork(true)
        break
      }
      case 'work-trigger-rotate': {
        if (!(await confirmDialog('重置建单密钥？旧 URL 立即失效。'))) return
        await api(`/work/triggers/${encodeURIComponent(id)}/rotate`,'POST',{})
        toast('已重置密钥')
        await loadWork(true)
        break
      }
      case 'work-trigger-toggle': {
        const trigger=work.triggers.find((item)=>item.id===id)
        if (!trigger) break
        await api(`/work/triggers/${encodeURIComponent(id)}`,'PUT',{name:trigger.name,source:trigger.source||'',defaultAssignee:trigger.defaultAssignee||'',defaultLabels:trigger.defaultLabels||[],autoDispatch:!!trigger.autoDispatch,enabled:target.dataset.enabled==='1'})
        await loadWork(true)
        break
      }
      case 'work-trigger-copy': {
        const trigger=work.triggers.find((item)=>item.id===id)
        if (trigger) await copyText(workTriggerURL(trigger))
        break
      }
      default: return
    }
  } catch (error) {
    toast(error.message,true)
  } finally {
    work.busy=false
    if (currentWorkPage()) refreshContent(false)
  }
}

function workExecutionInput(form, fields, value) {
  const panel=form.querySelector('[data-execution-panel]')
  const agentBindings=readWorkflowAgentBindings(fields)
  const squadId=value.squadId||''
  const shared={executorId:value.executorId||'',primaryAgentId:value.primaryAgent||'',agentBindings,workspaceId:value.executionWorkspace||value.blueprintWorkspace||'',squadId,clearSquad:!squadId&&Boolean(panel?.dataset.squad)}
  const agentIds=[...(value.primaryAgent?[value.primaryAgent]:[]),...fields.getAll('capabilityAgent')].filter(Boolean)
  // 工作流模式按蓝图分工执行，不叠加附加 Agent 能力。
  if (value.workflowId) {
    return {...shared,executionMode:'workflow',workflowId:value.workflowId,environment:value.environment||'dev'}
  }
  if (value.primaryAgent||agentIds.length) {
    return {...shared,executionMode:'agent',agentIds}
  }
  return {...shared,executionMode:'custom',assignee:value.executorId,profileId:panel?.dataset.profile||''}
}

// 启动前就地校验：工作流需要 CLI、需要项目、以及每个 Agent 变量都要有承接的 Agent。
// 先拦住能省掉「任务建了但没跑起来」的来回。
function workExecutionError(form, value, input) {
  if (input.executionMode==='workflow') {
    if (!input.executorId) return '请选择执行用的 CLI。'
    const flow=db.workflows?.[input.workflowId]
    if (!flow) return '请选择有效的工作流。'
    const variables=[...new Set((flow.nodes||[]).filter((node)=>node.kind==='agent'&&!node.optional&&node.agentVariable).map((node)=>node.agentVariable))]
    const missing=variables.filter((variable)=>!input.agentBindings?.[variable]&&!input.primaryAgentId)
    if (missing.length) return `请为步骤分工里的「${missing.join('、')}」指定 Agent，或选择一个主 Agent。`
    if (!input.workspaceId&&form.elements.executionWorkspace&&!form.elements.executionWorkspace.disabled) return '请选择项目目录。'
  }
  if (input.executionMode==='agent'&&!input.agentIds.length) return '请选择主执行 Agent。'
  if (input.executionMode==='custom'&&!input.executorId) return '请选择执行用的 CLI。'
  return ''
}

async function startWorkExecution(id, input, afterReview=false) {
  const path=`/work/issues/${encodeURIComponent(id)}`
  if (input.executionMode==='workflow') {
    const run=await api(`${path}/runs`,'POST',{workflow:input.workflowId,environment:input.environment,workspaceId:input.workspaceId,executorId:input.executorId,primaryAgentId:input.primaryAgentId,agentBindings:input.agentBindings,afterReview})
    confirmWorkTransition()
    if (work.detail===id) work.issueRuns=[run,...work.issueRuns.filter((item)=>item.id!==run.id)]
    return run.status==='waiting_issue_review'?'已安排在任务评审通过后启动工作流':'工作流已启动'
  }
  const issue=await api(`${path}/dispatch`,'POST',{executorId:input.executorId})
  confirmWorkTransition(issue)
  return '任务已派发'
}

export async function submitWorkIssue(form, submitter) {
  if (form.dataset.submitting) return
  const modal=form.closest('dialog')
  const alert=modal?.querySelector('.dialog-body > [role="alert"]')
  if (alert) alert.hidden=true
  const fields=new FormData(form)
  const value=Object.fromEntries(fields)
  if (form.hasAttribute('data-business-intake') && (!value.body?.trim() || !value.acceptance?.trim())) {
    workDialogError(form,'请填写业务背景与验收标准。')
    return
  }
  const labels=String(value.labels||'').split(/[,\s]+/).filter(Boolean)
  const input=workExecutionInput(form,fields,value)
  const problem=workExecutionError(form,value,input)
  if (problem) {
    workDialogError(form,problem)
    return
  }
  form.dataset.submitting='true'
  const submit=submitter||form.querySelector('button[type="submit"]')
  submit.disabled=true
  try {
    const issue=await api('/work/issues','POST',{...input,title:value.title,body:value.body,acceptance:value.acceptance,priority:value.priority,labels,group:value.group})
    if (modal?.contains(form)) modal.close()
    try {
      const message=await startWorkExecution(issue.id,input)
      toast(`任务已创建，${message}`)
    } catch (error) {
      toast(`任务已创建，执行未启动。可打开任务重试。${error.message}`,true)
    }
    await loadWork(true)
  } catch (error) {
    workDialogError(form,error.message)
  } finally {
    delete form.dataset.submitting
    submit.disabled=false
  }
}

export async function submitWorkTrigger(form) {
  const value=Object.fromEntries(new FormData(form))
  const labels=String(value.labels||'').split(/[,\s]+/).map((item)=>item.trim()).filter(Boolean)
  try {
    const id=form.dataset.id
    await api(id?`/work/triggers/${encodeURIComponent(id)}`:'/work/triggers',id?'PUT':'POST',{name:value.name,source:value.source||'',defaultAssignee:value.defaultAssignee||'',defaultLabels:labels,autoDispatch:form.elements.autoDispatch.checked,notifyChannelId:value.notifyChannelId||'',enabled:form.elements.enabled.checked})
    form.closest('dialog')?.close()
    toast('渠道接入已保存')
    await loadWork(true)
  } catch (error) {
    workDialogError(form,error.message)
  }
}

export async function submitWorkExecution(form) {
  if (form.dataset.submitting) return
  const fields=new FormData(form)
  const value=Object.fromEntries(fields)
  const input=workExecutionInput(form,fields,value)
  const id=form.dataset.id
  const modal=form.closest('dialog')
  const alert=modal?.querySelector('.dialog-body > [role="alert"]')
  if (alert) alert.hidden=true
  const problem=workExecutionError(form,value,input)
  if (problem) {
    workDialogError(form,problem)
    return
  }
  const submit=form.querySelector('[data-execution-submit]')
  form.dataset.submitting='true'
  submit.disabled=true
  try {
    if (!form.hasAttribute('data-append-blueprint')) {
      const issue=await api(`/work/issues/${encodeURIComponent(id)}/execution`,'PATCH',input)
      applyWorkIssue(issue)
    }
    const message=await startWorkExecution(id,input,Boolean(form.elements.afterReview?.checked))
    if (modal?.contains(form)) modal.close()
    if (work.detail===id) work.executing=false
    toast(message)
    syncWorkTransition(id)
    if (currentWorkPage()) refreshContent(false)
  } catch (error) {
    workDialogError(form,error.message)
    if (currentWorkPage()) refreshContent(false)
  } finally {
    delete form.dataset.submitting
    submit.disabled=false
  }
}

export async function submitWorkSkill(form) {
  const value=Object.fromEntries(new FormData(form))
  try {
    const id=form.dataset.id
    await api(id?`/work/skills/${encodeURIComponent(id)}`:'/work/skills',id?'PUT':'POST',value)
    form.closest('dialog')?.close()
    toast('Playbook 已保存')
    await loadWork(true)
  } catch (error) {
    workDialogError(form,error.message)
  }
}

export async function submitWorkComment(form) {
  const content=String(new FormData(form).get('content')||'')
  const id=form.dataset.id
  const issue=work.issues.find((item)=>item.id===id)
  try {
    if (issue?.state==='running'&&!work.issueRuns.some((run)=>run.status==='running'||run.status==='waiting')) {
      await api(`/work/issues/${encodeURIComponent(id)}/steer`,'POST',{message:content})
      toast('已注入当前运行')
    } else {
      await api(`/work/issues/${encodeURIComponent(id)}/comments`,'POST',{content})
    }
    form.reset()
    await openWorkIssue(id)
  } catch (error) {
    toast(error.message,true)
  }
}

export async function submitWorkSplit(form) {
  const parts=String(new FormData(form).get('parts')||'').split('\n').map((line)=>line.trim()).filter(Boolean).map((title)=>({title}))
  if (!parts.length) { workDialogError(form,'请至少填写一个子任务。'); return }
  try {
    await api(`/work/issues/${encodeURIComponent(form.dataset.id)}/split`,'POST',{parts})
    form.closest('dialog')?.close()
    toast(`已拆出 ${parts.length} 个子任务`)
    await openWorkIssue(form.dataset.id)
  } catch (error) {
    workDialogError(form,error.message)
  }
}

export async function submitWorkSquad(form) {
  const value=Object.fromEntries(new FormData(form))
  const members=new FormData(form).getAll('members').map(String).map((item)=>item.trim()).filter(Boolean)
  if (!members.length) { workDialogError(form,'请至少选择一名成员'); return }
  try {
    const id=form.dataset.id
    await api(id?`/work/squads/${encodeURIComponent(id)}`:'/work/squads',id?'PUT':'POST',{name:value.name,purpose:value.purpose,leader:value.leader,members})
    form.closest('dialog')?.close()
    toast('小队已保存')
    await loadWork(true)
  } catch (error) {
    workDialogError(form,error.message)
  }
}

export async function submitWorkWorktree(form) {
  if (form.dataset.submitting) return
  const fields=new FormData(form)
  const value=Object.fromEntries(fields)
  const executors=fields.getAll('parallelExecutor')
  form.dataset.submitting='true'
  const submit=form.querySelector('button[type="submit"]')
  submit.disabled=true
  try {
    const result=await api(`/work/issues/${encodeURIComponent(form.dataset.id)}/worktrees`,'POST',{executor:value.executor,executors,question:value.question,variant:value.variant,count:Number(value.count||1),workspaceId:value.workspaceId})
    form.closest('dialog')?.close()
    const count=result.worktrees?.length||1
    if (result.warning) toast(`已启动 ${count} 个方案。${result.warning}`,true)
    else toast(count>1?`已启动 ${count} 个方案，完成后可横向对比`:'已启动一个方案，正在独立工作树执行')
    await openWorkIssue(form.dataset.id)
  } catch (error) {
    workDialogError(form,error.message)
  } finally {
    delete form.dataset.submitting
    submit.disabled=false
  }
}

export async function submitWorkAutopilot(form) {
  const value=Object.fromEntries(new FormData(form))
  try {
    const id=form.dataset.id
    const payload={name:value.name,schedule:value.schedule,assignee:value.assignee,prompt:value.prompt,enabled:form.elements.enabled.checked}
    await api(id?`/work/autopilots/${encodeURIComponent(id)}`:'/work/autopilots',id?'PUT':'POST',payload)
    form.closest('dialog')?.close()
    toast('定时任务已保存')
    await loadWork(true)
  } catch (error) {
    workDialogError(form,error.message)
  }
}
