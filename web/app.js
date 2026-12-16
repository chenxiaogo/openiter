// OpenIter · Agentic Delivery OS
// 许可：个人学习、研究及非商业用途可免费使用；商业使用须事先取得作者书面授权。
// 详见仓库根目录 README.md 的「许可与授权」章节。
import {work,workPage,loadWork,refreshWorkOnPulse,workAction,submitWorkIssue,submitWorkExecution,submitWorkSkill,submitWorkAutopilot,submitWorkWorktree,submitWorkComment,submitWorkSquad,submitWorkSplit,submitWorkTrigger,submitWorkReject,submitWorkClarify,openWorkIssue,updateWorkSearch,featureDeliveryWorkflow,stopWorkLiveWatch} from './work.js'
import {orca,orcaPage,loadOrca,orcaAction,submitOrcaAutomation,submitOrcaArtifact,submitOrcaElement,submitOrcaLayout,submitOrcaReview,loadOrcaReviews,submitOrcaTool} from './orca.js'
import { t, locale, isEnglish, setLocale, toggleLocale, applyDOM, restoreDOM, initI18n, LOCALE_OPTIONS } from './i18n/index.js'
// work.js 在 dev 模式下以独立 ES 模块加载，需显式导出它用到的模块级工具，避免 ReferenceError。
export { api, escape, ico, cwClock, cwRich, option, db, toast, refreshContent, navigate, can, dialog, confirmDialog, promptDialog, jump, allAgentTeams, agentTeamInfo, agentTeamOf, listPageSlice, listPager }

const $ = (selector) => document.querySelector(selector)
const escape = (value) => String(value ?? '').replace(/[&<>"']/g, (char) => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'})[char])

// ---------- 通用列表分页 ----------
// key 区分同页多张列表（如收件箱的待办 / 审批历史），size=0 表示全部展开。
// 有实时搜索的列表把渲染函数登记到 listRenderers，翻页时只重绘列表容器，不重建整页（保住输入框焦点）。
const listPaging = {}
const listRenderers = {}
const listPageSizes = [10, 20, 50, 0]
function listPagingOf(key, total, defaultSize=10) {
  const state = listPaging[key] ||= {page:1,size:defaultSize}
  const size = Number(state.size)>0 ? Number(state.size) : 0
  const pages = size ? Math.max(1,Math.ceil(total/size)) : 1
  state.page = Math.min(Math.max(1,Number(state.page)||1),pages)
  return {page:state.page,size,pages}
}
function listPageSlice(key, items, defaultSize=10) {
  const {page,size} = listPagingOf(key,items.length,defaultSize)
  return size ? items.slice((page-1)*size,page*size) : items
}
function listPager(key, total, defaultSize=10) {
  if (!total) return ''
  const {page,size,pages} = listPagingOf(key,total,defaultSize)
  const sizes = listPageSizes.includes(size) ? listPageSizes : [size,...listPageSizes]
  return `<div class="list-pager" data-pager="${escape(key)}">
    <span>共 ${total} 条</span>
    <label>每页 <select data-action-change="list-page-size" data-key="${escape(key)}" aria-label="每页条数">${sizes.map((n)=>`<option value="${n}" ${n===size?'selected':''}>${n||'全部'}</option>`).join('')}</select></label>
    ${size?`<button type="button" class="button" data-action="list-page" data-key="${escape(key)}" data-page="${page-1}" ${page<=1?'disabled':''} aria-label="上一页">${ico('chevron-left',12)}</button><span>${page} / ${pages}</span><button type="button" class="button" data-action="list-page" data-key="${escape(key)}" data-page="${page+1}" ${page>=pages?'disabled':''} aria-label="下一页">${ico('chevron-right',12)}</button>`:''}
  </div>`
}
function listRegion(key, html) { return `<div class="list-region" data-list-host="${escape(key)}">${html}</div>` }
function renderListRegion(key) {
  const host = [...document.querySelectorAll('[data-list-host]')].find((node)=>node.dataset.listHost===key)
  const render = listRenderers[key]
  if (host && render) {
    host.innerHTML = render()
    // 成员表分页/搜索会换掉行，清掉上次勾选残留的批量操作栏。
    if (key==='members') updateMemberBatch()
  } else refreshContent()
}
// 通用岗位角色：不绑定研发职能，任何行业的租户都能直接用；平台级特权由用户类型决定。
const roles = {superadmin:'平台管理员', owner:'负责人', admin:'管理员', member:'成员', viewer:'只读成员'}
// 历史研发岗位角色的展示兜底（后端启动时已自动迁移，这里只防旧缓存）。
const legacyRoleNames = {lead:'管理员', product:'成员', developer:'成员', qa:'成员', ops:'成员'}
const roleLabel = (id) => roles[id] || legacyRoleNames[id] || id || '成员'
// 四层租户身份：平台管理者看全域，客户管理员管本客户，客户成员只读协作，C 端用户只能用已发布 Agent。
const identities = {platform_admin:'平台管理者', enterprise_admin:'客户管理员', enterprise_member:'客户成员', consumer:'C 端用户', ...roles}
const identityGroups = [
  {label:'租户身份', ids:['platform_admin','enterprise_admin','enterprise_member','consumer']},
  {label:'岗位角色', ids:['owner','admin','member','viewer']},
]
const statuses = {running:'运行中', waiting:'待审批', waiting_issue_review:'等待看板评审', completed:'已完成', failed:'失败', rejected:'已打回', pending:'未开始', skipped:'已跳过'}
const kinds = {agent:'Agent', mcp:'MCP 工具', approval:'人工审批', gate:'预检门禁', deploy:'发布', 'post-test':'发布后测试', archive:'归档'}
const pageCatalog = {
  home:['layout-dashboard','概览'],
  chat:['sparkles','AI 协作'],
  work:['layout-dashboard','任务工作台'],
  orca:['terminal','Orca 上下文'],
  agent:['bot','智能体'],
  orgs:['building','租户与成员'],
  templates:['workflow','执行蓝图'],
  canvas:['git-fork','编排画布'],
  // 收件箱是唯一注意力入口：审批待办与「待我处理」提醒合并到这里，
  // 不再让用户在两处来回找「现在需要我做什么」。
  inbox:['inbox','收件箱'],
  approvals:['check-circle','审批待办'],
  releases:['rocket','发布与测试'],
  drafts:['git-pull-request','代码评审'],
  metrics:['bar-chart','效能洞察'],
  reports:['file-text','报告归档'],
  integration:['plug','能力中心'],
  'mcp-server':['box','MCP 服务'],
  skills:['book-open','Skills 技能'],
  plugins:['package','插件市场'],
  executor:['terminal','执行器'],
  environment:['globe','环境管理'],
  export:['download','能力下沉'],
  permission:['key','治理中心'],
  policy:['scale','权限策略'],
  audit:['file-text','审计日志'],
  gates:['shield','闸门策略'],
  ai:['sliders','设置'],
  framework:['layers','框架注册'],
  channel:['bell','通知渠道'],
  'event-rule':['bolt','事件规则'],
  devices:['monitor','研发机'],
}
const hubs = {
  workflows:{label:'任务工作台',base:'work',tabs:[['work','任务看板'],['orca','Orca 上下文'],['templates','执行蓝图'],['canvas','编排画布']]},
  // 「交付」不再是独立分组：发布与测试、代码评审是效能洞察的下游结论页，合并后 4 个 tab 更好扫。
  insights:{label:'洞察',base:'metrics',tabs:[['metrics','效能洞察'],['releases','发布与测试'],['drafts','代码评审'],['reports','报告归档']]},
  // groups 是可选的分段标题：7 个平铺 tab 超出扫描上限，按「接入 / 运行」两段更易找。
  capabilities:{label:'能力中心',base:'integration',groups:[['接入','integration','mcp-server','skills','plugins'],['运行','executor','environment','export']],tabs:[['integration','集成中心'],['mcp-server','MCP 服务'],['skills','Skills 技能'],['plugins','插件市场'],['executor','执行器'],['environment','环境管理'],['export','能力下沉']]},
  // base 必须与侧栏菜单 id 一致，否则停在治理中心时 currentKey 对不上、菜单高亮失效。
  governance:{label:'治理中心',base:'permission',tabs:[['orgs','租户与成员'],['permission','角色权限'],['policy','权限策略'],['audit','审计日志'],['gates','闸门策略']]},
  settings:{label:'设置',base:'ai',tabs:[['ai','AI 与模型'],['framework','框架注册'],['channel','通知渠道'],['event-rule','事件规则'],['devices','研发机']]},
}
// 侧栏只保留四个分组：工作（干活）/ 洞察（看结果）/ 管理（配能力）/ 设置（配平台）。
// 设置独立成顶级而不是塞进「管理」，避免「配 Agent」与「配平台」被混为一谈。
const nav = [
  ['工作', [['home','查看待办和交付进度'],['work','统一创建任务、选择执行蓝图、协作与评审'],['inbox','需要你决策的审批与提醒'],['chat','直接对话、选模型与技能，处理日常协作']]],
  ['洞察', [['metrics','交付效能、发布与评审结论']]],
  ['管理', [['agent','配置智能体和子能力'],['integration'],['permission']]],
  ['设置', [['ai']]],
]
const pages = Object.fromEntries(Object.entries(pageCatalog).map(([id,[icon,label]])=>[id,{icon,label}]))
const iconPaths = {
  'layout-dashboard':'<rect x="3" y="3" width="7" height="7" rx="2"/><rect x="14" y="3" width="7" height="7" rx="2"/><rect x="3" y="14" width="7" height="7" rx="2"/><rect x="14" y="14" width="7" height="7" rx="2"/>',
  sparkles:'<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z"/><path d="M19 15l.9 2.1L22 18l-2.1.9L19 21l-.9-2.1L16 18l2.1-.9z"/>',
  'book-open':'<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v16H6.5A2.5 2.5 0 0 0 4 21.5z"/><path d="M4 5.5v16"/><path d="M8 7h8"/><path d="M8 11h6"/>',
  package:'<path d="M21 8l-9-5-9 5 9 5z"/><path d="M3 8v8l9 5 9-5V8"/><path d="M12 13v8"/><path d="M7.5 5.5l9 5"/>',
  palette:'<circle cx="12" cy="12" r="9"/><circle cx="7.5" cy="10" r="1"/><circle cx="10" cy="6.5" r="1"/><circle cx="15" cy="7" r="1"/><path d="M12 21a3 3 0 0 1 0-6h1a2 2 0 0 0 0-4"/>',
  sun:'<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="M4.9 4.9l1.4 1.4"/><path d="M17.7 17.7l1.4 1.4"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="M4.9 19.1l1.4-1.4"/><path d="M17.7 6.3l1.4-1.4"/>',
  moon:'<path d="M21 12.8A8.5 8.5 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/>',
  workflow:'<rect x="3" y="3" width="6" height="6" rx="2"/><rect x="15" y="15" width="6" height="6" rx="2"/><path d="M9 6h4a2 2 0 0 1 2 2v7"/><path d="M15 18h-2"/>',
  'git-fork':'<circle cx="6" cy="5" r="2.5"/><circle cx="6" cy="19" r="2.5"/><circle cx="18" cy="12" r="2.5"/><path d="M6 7.5v9"/><path d="M8.5 5h3a3 3 0 0 1 3 3v1.5"/>',
  activity:'<path d="M3 12h4l2-7 4 14 2-7h6"/>',
  'check-circle':'<circle cx="12" cy="12" r="9"/><path d="M8 12.5l2.5 2.5L16 9.5"/>',
  'git-pull-request':'<circle cx="6" cy="5" r="2.5"/><circle cx="6" cy="19" r="2.5"/><circle cx="18" cy="19" r="2.5"/><path d="M6 7.5v9"/><path d="M18 16.5V9a3 3 0 0 0-3-3h-3"/><path d="M14 8l2-2-2-2"/>',
  rocket:'<path d="M5 15c-1 2-1 4-1 4s2 0 4-1"/><path d="M9 15l-3-3c1-5 5-9 12-9 0 7-4 11-9 12z"/><circle cx="14" cy="8" r="1.5"/>',
  'file-text':'<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/><path d="M9 12h6"/><path d="M9 16h6"/>',
  'bar-chart':'<path d="M4 20V10"/><path d="M10 20V4"/><path d="M16 20v-7"/><path d="M22 20H2"/>',
  shield:'<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="M9 12l2 2 4-4"/>',
  key:'<circle cx="8" cy="15" r="4"/><path d="M11 12l8-8"/><path d="M16 7l2 2"/><path d="M19 4l2 2"/>',
  scale:'<path d="M12 3v18"/><path d="M5 7h14"/><path d="M7 7l-3 6h6z"/><path d="M17 7l-3 6h6z"/><path d="M8 21h8"/>',
  sliders:'<path d="M4 6h10"/><path d="M18 6h2"/><circle cx="16" cy="6" r="2"/><path d="M4 12h4"/><path d="M12 12h8"/><circle cx="10" cy="12" r="2"/><path d="M4 18h10"/><path d="M18 18h2"/><circle cx="16" cy="18" r="2"/>',
  bot:'<rect x="4" y="7" width="16" height="13" rx="4"/><path d="M12 7V3"/><circle cx="9" cy="13" r="1"/><circle cx="15" cy="13" r="1"/><path d="M9 17h6"/><path d="M2 11v4"/><path d="M22 11v4"/>',
  layers:'<path d="M12 3l9 5-9 5-9-5z"/><path d="M3 12l9 5 9-5"/><path d="M3 16l9 5 9-5"/>',
  paperclip:'<path d="M20 11l-8.5 8.5a4.5 4.5 0 0 1-6.4-6.4L13.6 4.6a3 3 0 0 1 4.3 4.3l-8.5 8.5a1.5 1.5 0 0 1-2.1-2.1l7.8-7.8"/>',
  camera:'<path d="M3 8h3l2-3h8l2 3h3v11H3z"/><circle cx="12" cy="13" r="3.5"/>',
  folder:'<path d="M3 6h6l2 2h10v11H3z"/>',
  user:'<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-6 8-6s8 2 8 6"/>',
  link:'<path d="M10 13a4 4 0 0 0 6 .5l2-2a4 4 0 0 0-5.7-5.7L11 7"/><path d="M14 11a4 4 0 0 0-6-.5l-2 2a4 4 0 0 0 5.7 5.7L13 17"/>',
  unlock:'<rect x="4" y="10" width="16" height="11" rx="3"/><path d="M8 10V7a4 4 0 0 1 7.5-2"/>',
  plug:'<path d="M9 3v6"/><path d="M15 3v6"/><path d="M6 9h12v2a6 6 0 0 1-12 0z"/><path d="M12 17v4"/>',
  terminal:'<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M7 9l3 3-3 3"/><path d="M13 15h4"/>',
  globe:'<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18"/><path d="M12 3a14 14 0 0 0 0 18"/>',
  box:'<path d="M21 8l-9-5-9 5 9 5z"/><path d="M3 8v8l9 5 9-5V8"/><path d="M12 13v8"/>',
  download:'<path d="M12 3v12"/><path d="M7 10l5 5 5-5"/><path d="M4 21h16"/>',
  bell:'<path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9"/><path d="M10 21h4"/>',
  bolt:'<path d="M13 2L4 14h7l-1 8 9-12h-7z"/>',
  monitor:'<rect x="2" y="3" width="20" height="14" rx="3"/><path d="M8 21h8"/><path d="M12 17v4"/>',
  search:'<circle cx="11" cy="11" r="7"/><path d="M20 20l-4-4"/>',
  'chevron-down':'<path d="M6 9l6 6 6-6"/>',
  'chevron-right':'<path d="M9 6l6 6-6 6"/>',
  'chevron-left':'<path d="M15 6l-6 6 6 6"/>',
  // 看板「分列」视图图标：三根竖列。
  columns:'<rect x="3" y="4" width="5" height="16" rx="1.5"/><rect x="9.5" y="4" width="5" height="16" rx="1.5"/><rect x="16" y="4" width="5" height="16" rx="1.5"/>',
  'panel-left':'<rect x="3" y="3" width="18" height="18" rx="3"/><path d="M9 3v18"/>',
  // 收件箱：托盘 + 向下箭头，与「审批勾选」区分开，避免两个注意力入口图标雷同。
  inbox:'<path d="M4 13h4l1.5 3h5L16 13h4"/><path d="M4 13l2.5-8h11L20 13v6H4z"/>',
  'arrow-up-right':'<path d="M7 17L17 7"/><path d="M8 7h9v9"/>',
  plus:'<path d="M12 5v14"/><path d="M5 12h14"/>',
  // 图片：方框 + 山形 + 太阳点，用于输入区的「添加图片」按钮。
  image:'<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="M4 17l5-4.5 4 3.5 3-2.5 4 3.5"/>',
  check:'<path d="M5 12l5 5L20 7"/>',
  clock:'<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  'thumbs-up':'<path d="M7 21V10l5-7a2 2 0 0 1 2.8 1.8V9H20a2 2 0 0 1 2 2.4l-1.6 7A2 2 0 0 1 18.4 20H7z"/><rect x="3" y="10" width="4" height="11" rx="1"/>',
  'thumbs-down':'<path d="M7 3v11l5 7a2 2 0 0 0 2.8-1.8V15H20a2 2 0 0 0 2-2.4l-1.6-7A2 2 0 0 0 18.4 4H7z"/><rect x="3" y="3" width="4" height="11" rx="1"/>',
  coins:'<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6"/><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/>',
  database:'<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>',
  settings:'<path d="M10 3h4l.6 2.6 1.8 1 2.5-.8 2 3.4-1.9 1.8v2l1.9 1.8-2 3.4-2.5-.8-1.8 1L14 21h-4l-.6-2.6-1.8-1-2.5.8-2-3.4L5 13v-2L3.1 9.2l2-3.4 2.5.8 1.8-1L10 3z"/><circle cx="12" cy="12" r="3"/>',
  x:'<path d="M6 6l12 12"/><path d="M18 6L6 18"/>',
  'refresh-cw':'<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>',
  menu:'<path d="M4 7h16"/><path d="M4 12h16"/><path d="M4 17h16"/>',
  sparkle:'<path d="M12 3l2 6 6 2-6 2-2 6-2-6-6-2 6-2z"/>',
  // 对话气泡：输入区「普通聊天」模式图标
  message:'<path d="M21 12a8 8 0 0 1-8 8H8l-5 2 1.5-4.5A8 8 0 1 1 21 12z"/><path d="M8.5 12h.01"/><path d="M12 12h.01"/><path d="M15.5 12h.01"/>',
  wrench:'<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.1-3.1a6 6 0 0 1-7.6 7.6l-6.1 6.1a2.1 2.1 0 0 1-3-3l6.1-6.1a6 6 0 0 1 7.6-7.6z"/>',
  chart:'<path d="M3 3v18h18"/><path d="M8 17v-5"/><path d="M13 17V8"/><path d="M18 17v-8"/>',
  film:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 4v16"/><path d="M17 4v16"/><path d="M3 9h4"/><path d="M17 9h4"/><path d="M3 15h4"/><path d="M17 15h4"/>',
  cart:'<circle cx="9" cy="20" r="1"/><circle cx="18" cy="20" r="1"/><path d="M2 3h2l2.5 12h11l2.5-8H6"/>',
  compass:'<circle cx="12" cy="12" r="9"/><path d="M15.5 8.5l-2 5-5 2 2-5z"/>',
  target:'<circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="4"/><circle cx="12" cy="12" r="1"/>',
  'circle-alert':'<circle cx="12" cy="12" r="9"/><path d="M12 8v5"/><path d="M12 16.5h.01"/>',
  users:'<circle cx="9" cy="8" r="3"/><path d="M3 20a6 6 0 0 1 12 0"/><path d="M16 5a3 3 0 0 1 0 6"/><path d="M21 20a6 6 0 0 0-4-5"/>',
  play:'<path d="M8 5l11 7-11 7z"/>',
  building:'<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M8 7h2"/><path d="M14 7h2"/><path d="M8 11h2"/><path d="M14 11h2"/><path d="M8 15h2"/><path d="M14 15h2"/><path d="M10 21v-3h4v3"/>',
}
const ico = (name,size=18) => `<svg class="ico" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${iconPaths[name]||iconPaths.sparkle}</svg>`
const themes = [
  {id:'orange',name:'暖橙',hint:'暖白底 · 橙红强调'},
  {id:'forest',name:'森林',hint:'中性底 · 森绿强调'},
  {id:'ocean',name:'海岸',hint:'冷白底 · 海蓝强调'},
  {id:'violet',name:'紫罗兰',hint:'柔白底 · 紫罗兰强调'},
  {id:'graphite',name:'石墨',hint:'纸白底 · 石墨灰强调'},
  {id:'cyan',name:'青碧',hint:'冷白底 · 青碧强调'},
  {id:'rose',name:'玫红',hint:'柔白底 · 玫红强调'},
]
let theme = localStorage.getItem('openiter-theme') || 'orange'
let mode = localStorage.getItem('openiter-mode') || 'light'
const uiScaleOptions = [80, 90, 100, 110]
let uiScale = Number(localStorage.getItem('openiter-ui-scale')) || 90
function applyUiScale(value) {
  if (!uiScaleOptions.includes(Number(value))) value=90
  uiScale=Number(value)
  document.documentElement.style.setProperty('--ui-zoom',String(uiScale/100))
  localStorage.setItem('openiter-ui-scale',String(uiScale))
}
function applyTheme(id) {
  if (!themes.some((item)=>item.id===id)) id='orange'
  theme=id
  document.documentElement.dataset.theme=id
  localStorage.setItem('openiter-theme',id)
}
function applyMode(id) {
  if (id!=='dark') id='light'
  mode=id
  document.documentElement.dataset.mode=id
  localStorage.setItem('openiter-mode',id)
}
applyTheme(theme)
applyMode(mode)
applyUiScale(uiScale)
initI18n()
window.addEventListener('openiter:localechange', () => render())
function themeMenu() {
  return `<div class="theme-menu" id="theme-menu" hidden><div class="theme-locale" role="group" aria-label="界面语言">${LOCALE_OPTIONS.map((item)=>`<button type="button" class="${locale()===item.id?'active':''}" data-action="locale-pick" data-id="${item.id}">${item.id==='en-US'?'EN':'中'}</button>`).join('')}</div><div class="theme-mode" role="group" aria-label="明暗模式"><button type="button" class="${mode==='light'?'active':''}" data-action="mode-pick" data-id="light">${ico('sun',13)} 浅色</button><button type="button" class="${mode==='dark'?'active':''}" data-action="mode-pick" data-id="dark">${ico('moon',13)} 深色</button></div><p class="theme-menu-title">界面缩放</p><div class="theme-scale" role="group" aria-label="界面缩放">${uiScaleOptions.map((item)=>`<button type="button" class="${uiScale===item?'active':''}" data-action="scale-pick" data-id="${item}" title="界面整体缩放 ${item}%">${item}%</button>`).join('')}</div><p class="theme-menu-title">强调色</p>${themes.map((item)=>`<button type="button" class="theme-option ${item.id===theme?'active':''}" data-action="theme-pick" data-id="${item.id}"><span class="theme-swatch ${item.id}"></span><span><b>${item.name}</b><small>${item.hint}</small></span></button>`).join('')}</div>`
}

// 能力资产：Skills 技能库 + 插件包 + MCP 分组。
// 与后端 model/capability_seed.go 的 builtinAssistantSkills / builtinMCPServers 保持同一套 ID：
// 新库启动即装好这批内置资产，前端这里只用于「技能库」展示与按包安装，不重复造数据。
const mcpGroupOptions = ['研发工具','数据服务','运维监控','协作办公','其他']
const mcpPackNames = {github:'GitHub',gitlab:'GitLab',jenkins:'Jenkins',context7:'Context7 文档检索',playwright:'Playwright 浏览器',postgres:'PostgreSQL',mysql:'MySQL',analytics:'分析平台',k8s:'Kubernetes',prometheus:'Prometheus',grafana:'Grafana',feishu:'飞书',dingtalk:'钉钉',slack:'Slack'}
const skillLibrary = [
  {id:'code-review',name:'代码评审清单',group:'研发规范',description:'按正确性、可读性、测试与风险四个维度评审变更。',content:'评审代码时，先确认变更目标与影响面，再依次检查：边界条件、错误处理、并发与幂等、权限与敏感信息、测试覆盖、回滚方案。输出必须给出文件与行号，区分阻塞项和建议项。'},
  {id:'commit-style',name:'提交信息规范',group:'研发规范',description:'生成符合 Conventional Commits 的提交说明与变更摘要。',content:'根据变更内容生成提交信息：type(scope): subject，正文说明动机、影响范围与验证方式；破坏性变更标注 BREAKING CHANGE。'},
  {id:'change-impact',name:'变更影响分析',group:'研发规范',description:'从调用链、数据与配置三个角度评估改动影响。',content:'分析变更影响时，列出直接调用方、间接依赖、数据迁移、配置变更、监控与回滚路径，并给出需要回归的模块清单。'},
  {id:'api-design',name:'API 设计检查单',group:'研发规范',description:'设计或评审接口时核对契约、错误语义与兼容性。',content:'设计或评审 API 时，先确认资源模型与调用方，再检查：命名与幂等语义、请求/响应字段的必填与类型、错误码与重试策略、鉴权与限流、版本兼容与迁移路径。输出契约定义、风险与验证方式。'},
  {id:'test-case-design',name:'测试用例设计',group:'研发规范',description:'把验收点展开成可执行的正常/边界/异常用例。',content:'为变更设计测试用例：先列验收点，再按正常路径、边界值、异常与并发四类补齐；每条用例写清前置条件、输入、预期输出。优先覆盖状态流转与数据一致性，标注哪些可做自动化。'},
  {id:'bug-diagnosis',name:'缺陷定位四步法',group:'研发规范',description:'先确认现象再缩小范围，避免没定位就改代码。',content:'生产报错、用户反馈异常、监控告警时：1. 确认现象（谁、什么操作、报什么错）；2. 按堆栈找到第一个我方代码帧；3. 只关注数据流，验证并写下一个根因；4. 只改根因相关代码，补复现用例。没确认根因前不改代码，不声称测试通过。'},
  {id:'sql-assistant',name:'SQL 查询助手',group:'数据分析',description:'把业务问题翻译成可审查的 SQL，并解释口径。',content:'写 SQL 前先确认指标口径、时间范围与过滤条件；优先使用只读查询，限制返回行数；输出 SQL、口径说明与结果解读。'},
  {id:'insight-summary',name:'指标洞察摘要',group:'数据分析',description:'把指标波动整理成结论、原因与下一步动作。',content:'汇总指标时，先给结论，再列关键变化与可能原因，最后给出 3 条可执行建议。区分相关性与因果性，标注数据缺口。'},
  {id:'weekly-report',name:'周报生成',group:'数据分析',description:'把运行与交付数据整理成管理层可读的周报。',content:'生成周报：本周完成、关键指标、风险与阻塞、下周计划。控制在一页内，数字必须来自实际运行记录。'},
  {id:'alert-triage',name:'告警研判',group:'运维响应',description:'按影响面、紧急度与可恢复性给出处置顺序。',content:'收到告警后，先确认影响用户与业务范围，再判断是单点还是系统性故障；给出立即止损、根因排查与升级路径。'},
  {id:'postmortem',name:'故障复盘模板',group:'运维响应',description:'输出时间线、根因、影响、改进项与责任人。',content:'复盘故障：按时间线记录发现、响应、恢复与验证；区分直接原因与系统性原因；改进项必须有负责人和截止时间。'},
  {id:'release-checklist',name:'发布前自查',group:'运维响应',description:'发布前把回滚路径想清楚，比发布本身更重要。',content:'发布前自查：1. 变更清单（本次包含哪些改动）；2. 回滚方案（回滚到哪个版本、命令、执行人）；3. 观测点（发布后 5 分钟看哪些指标）；4. 通知（告知谁，异常找谁）。生产发布需独立审批人，没有回滚方案不允许执行。'},
  {id:'meeting-notes',name:'会议纪要',group:'协作沟通',description:'把讨论整理成决策、待办与风险。',content:'输出会议纪要：结论与决策、待办（负责人/时间）、未决问题与风险。不要逐字记录。'},
  {id:'release-notice',name:'发布通知',group:'协作沟通',description:'生成面向业务方的发布说明与回滚提示。',content:'发布通知包含：变更内容、影响范围、发布时间、验证结果、回滚方式与联系人。用业务语言描述，避免堆砌技术细节。'},
]
const capabilityPacks = [
  {id:'dev-efficiency',name:'研发效能包',group:'研发',icon:'terminal',description:'评审、提交规范、影响分析、接口设计与测试设计，覆盖日常研发协作。',skills:['code-review','commit-style','change-impact','api-design','test-case-design','bug-diagnosis'],mcp:['github','gitlab','jenkins','context7','playwright']},
  {id:'data-insight',name:'数据洞察包',group:'数据',icon:'bar-chart',description:'SQL 查询、指标解读与周报生成，让数据结论更快抵达决策。',skills:['sql-assistant','insight-summary','weekly-report'],mcp:['postgres','mysql','analytics']},
  {id:'ops-guardian',name:'运维守护包',group:'运维',icon:'shield',description:'告警研判、故障复盘与发布自查，帮助团队在压力下保持处置秩序。',skills:['alert-triage','postmortem','release-checklist'],mcp:['k8s','prometheus','grafana']},
  {id:'collab-suite',name:'协作办公包',group:'协作',icon:'users',description:'会议纪要与发布通知，让跨团队信息保持一致。',skills:['meeting-notes','release-notice'],mcp:['feishu','dingtalk','slack']},
  {id:'code-quality',name:'代码质量门禁包',group:'研发',icon:'shield',description:'覆盖缺陷定位、测试用例设计与代码评审，适合合并请求前检查。',skills:['bug-diagnosis','test-case-design','code-review'],mcp:['github','gitlab','jenkins']},
  {id:'api-engineering',name:'API 设计与联调包',group:'研发',icon:'workflow',description:'从接口契约、变更影响到提交规范，支持接口评审和联调交付。',skills:['api-design','change-impact','commit-style'],mcp:['github','context7','playwright']},
  {id:'release-delivery',name:'发布交付包',group:'研发',icon:'rocket',description:'整理发布检查、通知和回滚要点，贯通构建与代码托管流程。',skills:['release-checklist','release-notice','commit-style'],mcp:['jenkins','gitlab']},
  {id:'data-query',name:'数据库查询包',group:'数据',icon:'database',description:'生成可审查的只读 SQL，并把查询结果整理成指标结论。',skills:['sql-assistant','insight-summary'],mcp:['postgres','mysql']},
  {id:'data-reporting',name:'经营分析与周报包',group:'数据',icon:'bar-chart',description:'结合指标变化与交付数据，输出周报、风险和下一步建议。',skills:['insight-summary','weekly-report'],mcp:['analytics','postgres']},
  {id:'incident-response',name:'故障应急响应包',group:'运维',icon:'activity',description:'从告警研判、发布检查到故障复盘，形成可追踪的处置记录。',skills:['alert-triage','release-checklist','postmortem'],mcp:['prometheus','grafana','k8s']},
  {id:'cluster-operations',name:'集群巡检包',group:'运维',icon:'monitor',description:'面向 Kubernetes 与监控数据的日常巡检、异常定位和风险汇总。',skills:['alert-triage','insight-summary','postmortem'],mcp:['k8s','prometheus','grafana']},
  {id:'meeting-followup',name:'会议跟进包',group:'协作',icon:'users',description:'把会议结论转成负责人、截止时间和发布同步内容。',skills:['meeting-notes','release-notice','weekly-report'],mcp:['feishu','dingtalk']},
  {id:'engineering-onboarding',name:'研发入门包',group:'研发',icon:'book-open',description:'帮助新成员理解项目规范、接口约定和代码变更流程。',skills:['api-design','code-review','commit-style','change-impact'],mcp:['context7','github']},
]
const agentTeams = [
  {id:'delivery',name:'研发交付',icon:'workflow',description:'需求、开发、测试与发布',status:'active'},
  {id:'ai-drama',name:'AI 短剧创作',icon:'sparkles',description:'剧本、分镜与视频生成',status:'planned'},
  {id:'commerce',name:'电商运营',icon:'users',description:'选品、内容与客服协作',status:'planned'},
]

// 业务线是场景分组，子能力挂在业务线下；Agent 是能力的具体实现。
const agentCapabilityCatalog = {
  delivery: [
    {id:'general',name:'通用协作',description:'跨角色的日常协作、问答与信息整理。'},
    {id:'requirement',name:'需求理解',description:'梳理需求边界、验收标准与未知信息。'},
    {id:'architecture',name:'技术方案设计',description:'依据业务需求设计系统方案、接口和数据变更，并说明风险与验证方式。'},
    {id:'coding',name:'功能开发',description:'按评审设计实现代码、单测与变更说明。'},
    {id:'testing',name:'自动化测试',description:'生成并执行回归测试、自动化用例与验证结论。'},
    {id:'defect',name:'缺陷分析',description:'定位缺陷根因、影响范围与修复建议。'},
    {id:'release',name:'发布与交付',description:'执行发布、回滚与上线后健康检查。'},
  ],
  'ai-drama': [
    {id:'general',name:'通用协作',description:'创作业务线内的通用问答与协作。'},
    {id:'script',name:'剧本创作',description:'生成或改写短剧剧本、人物小传与对白。'},
    {id:'storyboard',name:'分镜设计',description:'拆解镜头、画面描述与转场节奏。'},
    {id:'character',name:'角色设定',description:'维护角色形象、性格与视觉一致性。'},
    {id:'video',name:'视频生成',description:'根据分镜生成或拼接视频片段。'},
  ],
  commerce: [
    {id:'general',name:'通用协作',description:'运营业务线内的通用问答与协作。'},
    {id:'selection',name:'选品分析',description:'分析商品、竞品与市场机会。'},
    {id:'content',name:'内容生成',description:'生成商品标题、详情页与投放素材。'},
    {id:'service',name:'客服助手',description:'处理售前售后咨询与话术建议。'},
    {id:'campaign',name:'活动策划',description:'设计促销活动、节奏与复盘指标。'},
  ],
}
const fallbackAgentCapability = {id:'general',name:'通用协作',description:'业务线内的通用问答与协作。'}
const agentCapabilityPool = Object.values(agentCapabilityCatalog).flat()
// 旧数据的 role 映射：兼容历史上只填了角色、没有填能力的 Agent。
const agentRoleCapabilities = {analyst:'requirement',coder:'coding',developer:'coding',tester:'testing',qa:'testing',investigator:'defect',ops:'release',release:'release'}
const agentTeamOf = (agent) => agent.group || 'delivery'
const storedAgentTeams = () => Object.values(db.configs||{}).filter((config)=>config.kind==='agent-line'||config.kind==='agent-team').map((config)=>({
  id:config.id,
  kind:config.kind,
  name:config.name||config.id,
  icon:'users',
  description:config.description||'自定义业务线',
  status:'active',
  orgId:config.orgId||'',
  capabilities:Array.isArray(config.capabilities)?config.capabilities:[],
}))
function storedTeamCapabilities(teamId) {
  const stored=storedAgentTeams().find((team)=>team.id===teamId)
  return stored?.capabilities?.length?stored.capabilities:[]
}
function baseAgentCapabilities(teamId) {
  const stored=storedTeamCapabilities(teamId)
  return stored.length?stored:(agentCapabilityCatalog[teamId] || [fallbackAgentCapability])
}
export function agentCapabilityInfo(id, team='') {
  return storedTeamCapabilities(team).find((cap)=>cap.id===id)
    || (agentCapabilityCatalog[team]||[]).find((cap)=>cap.id===id)
    || agentCapabilityPool.find((cap)=>cap.id===id)
    || {id,name:agentCategoryNames[id]||id,description:''}
}
function agentCapabilityOf(agent) {
  const team=agentTeamOf(agent)
  const list=baseAgentCapabilities(team)
  const category=agent.category
  // 已选过能力就尊重它；只有历史空值才按角色自动归位，避免覆盖人工选择。
  if (category && list.some((cap)=>cap.id===category)) return category
  const mapped=agentRoleCapabilities[agent.role]
  if (!category && mapped && (list.some((cap)=>cap.id===mapped) || agentCapabilityPool.some((cap)=>cap.id===mapped))) return mapped
  if (category) return category
  return list[0]?.id || 'general'
}
function agentCapabilitiesForTeam(teamId, items=configList('agent')) {
  const base=baseAgentCapabilities(teamId).slice()
  const members=items.filter((agent)=>agentTeamOf(agent)===teamId)
  for (const id of new Set(members.map(agentCapabilityOf))) {
    if (!base.some((cap)=>cap.id===id)) base.push(agentCapabilityInfo(id, teamId))
  }
  return base
}
const agentTeamInfo = (id) => allAgentTeams().find((team)=>team.id===id) || {id,name:id,icon:'users',description:'自定义业务线',status:'active'}
function allAgentTeams(items=configList('agent')) {
  const memberTeams=new Set(items.map(agentTeamOf))
  const stored=storedAgentTeams()
  const merged=agentTeams.map((team)=>{
    const saved=stored.find((item)=>item.id===team.id)
    return saved?{...team,...saved,icon:team.icon}:team
  })
  const ids=[...new Set([...stored.map((team)=>team.id),...memberTeams])]
  const custom=ids.filter((id)=>!agentTeams.some((team)=>team.id===id)).map((id)=>stored.find((team)=>team.id===id) || {id,name:id,icon:'users',description:'自定义业务线',status:'active',capabilities:[]})
  return [...merged,...custom]
}
const mcpGroupOf = (server) => {
  if (server.group) return server.group
  const text=`${server.id||''} ${server.name||''}`.toLowerCase()
  if (/git|jenkins|ci|code|build|sonar/.test(text)) return '研发工具'
  if (/sql|postgres|mysql|db|data|analytic|warehouse/.test(text)) return '数据服务'
  if (/k8s|kuber|prometheus|grafana|monitor|alert|ops/.test(text)) return '运维监控'
  if (/feishu|dingtalk|slack|mail|meeting|chat/.test(text)) return '协作办公'
  return '其他'
}
const assistantSkillList = () => (ai.assistant?.skills || [])
const skillInstalled = (entry) => assistantSkillList().find((skill)=>skill.id===entry.id || skill.name===entry.name)
const skillCanInstall = () => can('agent:edit')

async function saveAssistantSkills(skills) {
  const cfg=ai.assistant||{}
  const value={systemPrompt:cfg.systemPrompt||'',promptExtra:cfg.promptExtra||'',maxSteps:cfg.maxSteps||6,approvalMode:cfg.approvalMode||'manual',skills}
  const result=await api('/ai/assistant','PUT',value)
  Object.assign(ai,result)
  aiAssistantDraft=undefined
}

async function installSkillEntries(entries) {
  const skills=[...assistantSkillList()]
  let added=0
  for (const entry of entries) {
    if (!entry || skills.some((skill)=>skill.id===entry.id || skill.name===entry.name)) continue
    skills.push({id:entry.id,name:entry.name,group:entry.group||'自定义',description:entry.description||'',content:entry.content||'',enabled:true})
    added++
  }
  if (added) await saveAssistantSkills(skills)
  return added
}

async function removeSkillEntries(entries) {
  const keys=new Set(entries.filter(Boolean).map((entry)=>entry.id||entry.name))
  const skills=assistantSkillList().filter((skill)=>!keys.has(skill.id) && !keys.has(skill.name))
  await saveAssistantSkills(skills)
}

async function enablePackMCP(pack) {
  const missing=[]
  for (const id of pack.mcp) {
    const server=db.mcpServers?.[id]
    if (!server) { missing.push(id); continue }
    if (server.enabled) continue
    const saved=await api(`/mcp-servers/${encodeURIComponent(id)}`,'PUT',{...server,enabled:true})
    db.mcpServers[id]=saved
  }
  return missing
}
// 页面 → 权限码，与后端 apiPermission 同一套口径；对齐 k8s 的路由守卫。
// 收件箱是聚合入口：只要能看任务或能审批就该进得来，具体 tab 再各自校验，
// 因此权限码取最宽松的 work:view（审批 tab 内部仍按 work:approve 过滤）。
const pagePerm = {home:'', work:'work:view', inbox:'work:view', orca:'work:view', chat:'agent:view', templates:'framework:view', canvas:'work:create', approvals:'work:approve', drafts:'pr:review', releases:'work:release', reports:'report:view', metrics:'metrics:view', gates:'gate:edit', ai:'agent:edit', agent:'agent:view', framework:'framework:edit', integration:'integration:edit', skills:'agent:edit', plugins:'integration:edit', executor:'framework:edit', environment:'environment:view', 'mcp-server':'integration:edit', export:'integration:view', devices:'integration:view', channel:'integration:edit', 'event-rule':'integration:edit', permission:'rbac:policy:view', policy:'rbac:policy:view', audit:'audit:view', orgs:'org:view'}
let db = {configs:{}, workflows:{}, runs:{}, channels:{}, eventRules:{}, mcpServers:{}, permissions:{}, rolePerms:{}, roles:[], user:{}, effectiveCodes:null}
let evidence = {runId:'',type:'',data:[]}
let selectedRuns = new Set()
let chat = {sessions:[],messages:[],tools:[],sessionId:'',busy:false,talking:false,activeTask:'',controller:null,lastQuestion:'',modelName:'',model:localStorage.getItem('openiter-chat-model')||'',tab:'chat',quickOpen:false,expertOpen:false,skillsOpen:false,draft:'',group:localStorage.getItem('openiter-chat-team')||'',
  // 本次提问启用的技能 ID 集合（空表示用助手默认启用的技能）。
  skills:new Set(),
  // 刚复制过的消息下标：按钮短暂变成 ✓，给一次可见的反馈。
  copiedIndex:-1,
  // 当前展开「更多」菜单的消息下标（null 表示都收起）。
  execMoreIndex:null,
  // 待发送的图片附件：[{id,name,dataUrl}]，发送即清空。
  images:[],
  // 图片读取中（FileReader 异步），期间禁止发送避免漏图。
  imagesLoading:false,
  // AI 助手统一按阶段化交付：一次说清需求，专家分步产出结果。
  pipeline:null,
  // 当前正在查看的流水线阶段（点击左侧导航切换）。
  pipelineStage:'',
  // 正在编辑的阶段文档：{stageId, output}；为 null 表示不在编辑态。
  pipelineEdit:null,
  // 「＋」菜单 / 分组 / 权限 / 模式 四个弹层的展开状态，同时只开一个。
  menu:'',            // '' | 'add' | 'group' | 'perm' | 'mode'
  // 发送模式：chat=普通聊天（只对话）；workflow=执行工作流（专家流水线）；local=本地研发任务。
  // 选择结果持久化，再次进入工作台时沿用。
  mode:localStorage.getItem('openiter-chat-mode')||'chat',
  // 会话所属分组（项目目录）：空串表示未指定。选择结果落 localStorage，
  // 刷新或再次进入工作台时沿用上次的项目，不用每次重选。
  workspaceId:localStorage.getItem('openiter-chat-workspace')||'',
  // 权限档位：full=允许完整访问（新建会话默认）；sandbox=安全沙箱（越界要确认）。同样持久化。
  perm:localStorage.getItem('openiter-chat-perm')==='sandbox'?'sandbox':'full',
  // 执行器：builtin=系统自带助手；其余为本机已安装的编码 Agent CLI（codex / opencode / codebuddy / claude）。
  // 目录由后端探测 PATH 后下发，选择结果持久化。
  executor:localStorage.getItem('openiter-chat-executor')||'builtin',
  executors:[],
  executorName:'',
  // 工作流：空串表示自由执行，由模型自行规划步骤；选了就按该工作流的顺序执行。
  // 与执行器相互独立：工作流决定顺序，执行器决定用什么 CLI 跑。
  workflowId:localStorage.getItem('openiter-chat-workflow')||'',
  // 一键安装进行中：按钮显示「安装中…」并禁用，避免重复触发。
  executorInstalling:false}
let ai = {providers:[],models:[],assistant:{},modelPool:false,envFallback:false,tokens:[],usage:null}
let aiTab = 'providers'
let aiList = { expanded:new Set() }
let aiProviderDraft
let aiModelDraft
let aiAssistantDraft
let aiTokenDraft
let aiTokenPlain = ''
let aiUsageRange = '7d'
let aiRouteDraft
let frameworkDraft = null
let chatSource
let page = 'home'
let exportTarget = 'codebuddy'
let exportBundle = null
let exportTargets = []
let exportDevices = []
let exportQueue = []
let exportDevice = ''
let exportAgent = ''
// 默认装到「当前电脑」：多数人只想把技能/命令写进自己本机的项目，
// 而不是虚机上的平台主机或未接入的研发机。
let exportDestination = 'local'
let exportProjects = []
let exportProjectID = ''
let exportProjectsError = ''
let exportPreviewError = ''
let exportRequest = 0
let exportScope = 'project'
let exportProjectDir = ''
let deviceOutput = ''
// 目录选择器状态：记录调用方（哪个表单字段回填）、当前目录与最近一次列表结果。
let dirPicker = null
// 群聊转开发任务时的中间态：保存要带入的讨论摘要，避免二次解析。
let chatDeliver = null
// 工作台上选的执行模式，带进确认页作为默认值。
let runApprovalDefault = 'manual'
let role = localStorage.getItem('openiter-role') || 'lead'
let navCollapsed = localStorage.getItem('openiter-nav-collapsed')!=='0'
// 工作区实时摘要：由 /api/work/events 推送，驱动侧栏角标、收件箱与指标条。
// loaded=false 时各处回落本地快照，避免旧后端（无该接口）下数字恒为 0。
const pulse = {loaded:false, source:null, retry:null, version:0, data:{pendingApprovals:0,inboxUnread:0,reviewIssues:0,failedIssues:0,issues:{},totalRuns:0,totalCost:0}}
let selected = new URLSearchParams(location.search).get('run') || ''
let runView = 'pending'
let packFilter = 'all'
let agentTeam = localStorage.getItem('openiter-agent-team') || 'all'
// 效能洞察的业务线筛选：与智能体页/看板共用同一口径，跳转时通过 data-group 带上。
let metricsGroup = localStorage.getItem('openiter-metrics-group') || 'all'
// 顶栏全局搜索：输入框里的词按回车直接出结果面板，不再弹窗打断操作。
let globalSearchValue = ''
let globalSearchTerm = ''
let homeTeam = localStorage.getItem('openiter-home-team') || 'delivery'
let selectedStep = ''
let selectedConfig = ''
let permUser = ''
let permPreviewType = ''
let agentTab = 'basic'
let showEmptyTeams = false
let runDrawerOpen = false
let selectedTemplate = ''
let flowDraft
let flowIsPreview = false
// 节点库跟随业务线：研发交付有发布链路（门禁/G1/G2/CR/发布），创作与运营类业务线只有创作、评审与归档。
// 空串表示「跟随当前工作流归属的业务线」，显式选择后记住，便于跨业务线拼流程。
let paletteTeam = localStorage.getItem('openiter-palette-team') || ''
// 画布试运行：只跑 Agent 节点，结果留在面板里，不进运行中心。
let trial = {open:false,busy:false,input:'',model:'',variables:{},result:null,error:'',sets:[],setId:'',loaded:false}
let source
let toastTimer
const modal = $('#modal')
const sortName = (a,b) => a.name.localeCompare(b.name,'zh')
const date = (value) => value && !value.startsWith('0001') ? new Date(value).toLocaleString('zh-CN',{hour12:false}) : '—'
const configList = (kind) => Object.values(db.configs).filter((item) => item.kind === kind).sort(sortName)
const runs = () => Object.values(db.runs).sort((a,b) => b.created.localeCompare(a.created))
const runLabel = (run) => escape(run.intent.title)
// 渲染层直接翻译：后端返回的权限名/角色名/分组名不经过 applyDOM 的精确匹配时也能生效。
const label = (name) => escape(t(name))
const pill = (value) => `<span class="pill ${escape(value)}"><i></i>${escape(t(statuses[value] || value))}</span>`
const button = (text, action, attrs = '', style = '') => `<button type="button" class="button ${style}" data-action="${action}" ${attrs}>${t(text)}</button>`
// 关联跳转胶囊：各页面用它互相指向真实存在的对象（框架→蓝图、规则→工作流、任务→执行器…），
// 统一 data-action="jump"，由 jump 处理器按 target 分派，避免每处各写一套跳转逻辑。
// target 取值：work | templates | canvas | agent | devices | event-rule | channel | framework | ai | runs
const jump = (target, text, attrs = '', icon = '') => `<button type="button" class="jump-chip" data-action="jump" data-target="${escape(target)}" ${attrs}>${icon?ico(icon,12):''}${t(text)}</button>`

// pageLinks 页面级「相关功能」条：把上下游页面接成可点链条。
// 传空数组返回空串，避免在无关联时留下空白条。
const pageLinks = (links, label='相关功能') => links.length
  ? `<nav class="page-links" aria-label="${escape(t(label))}"><span class="page-links-label">${ico('link',11)} ${escape(t(label))}</span>${links.join('')}</nav>`
  : ''
const empty = (text, extra = '') => `<div class="empty"><span>◇</span><p>${t(text)}</p>${extra}</div>`
const option = (id,name,current) => `<option value="${escape(id)}" ${id===current?'selected':''}>${escape(t(name))}</option>`

// ---------- 胶囊筛选条（业务线 / 运行状态 / 作用域通用） ----------
// 统一出口，避免智能体页、运行中心、能力中心各自拼 HTML 造成样式漂移。
//
// 两种视觉变体，渲染逻辑共用一套：
//   pill      —— 独立圆角胶囊，用于业务线/状态切换（智能体页、运行中心）
//   segmented —— 内嵌灰槽的分段控件，用于作用域切换（能力中心）
//
// 用法：
//   chipTabs({items:[{id,name,count,empty}], active:'all', action:'agent-team',
//             extras:[chipTabAction('更多','agent-team-more')]})
const CHIP_VARIANTS = {
  pill: {wrap:'integ-tabs', chip:'integ-tab', active:'active', empty:'empty', more:'integ-tab-more'},
  segmented: {wrap:'catalog-chips', chip:'catalog-chip', active:'chosen', empty:'', more:''},
}

const chipVariant = (variant) => CHIP_VARIANTS[variant] || CHIP_VARIANTS.pill

const chipTab = ({id,name,count,empty=false,active=false,action,attrs='',title='',variant='pill'}) => {
  const style=chipVariant(variant)
  const classes=[style.chip, active?style.active:'', empty&&style.empty?style.empty:''].filter(Boolean).join(' ')
  return `<button type="button" class="${classes}" data-action="${escape(action)}" data-id="${escape(id)}"${title?` title="${escape(title)}"`:''}${attrs?` ${attrs}`:''}><b>${label(name)}</b>${count===undefined||count===null?'':`<em>${escape(count)}</em>`}</button>`
}

// 虚线样式的辅助按钮（更多 / 收起 / 新建），只在 pill 变体下有意义。
// tone 区分语义：more=更多/收起，new=新建（两者视觉一致，仅类名不同便于区分）。
const chipTabAction = (text,action,attrs='',tone='more',variant='pill') =>
  `<button type="button" class="${chipVariant(variant).chip} ${tone==='new'?'integ-tab-new':'integ-tab-more'}" data-action="${escape(action)}"${attrs?` ${attrs}`:''}>${label(text)}</button>`

// 整条筛选条：items 为空且没有辅助按钮时不渲染容器，避免留下一块空白。
function chipTabs({items=[],active='',action,extras=[],className='',variant='pill'}) {
  if (!items.length && !extras.length) return ''
  const style=chipVariant(variant)
  const chips=items.map((item)=>chipTab({...item,active:item.id===active,action:item.action||action,variant})).join('')
  return `<div class="${style.wrap}${className?' '+escape(className):''}">${chips}${extras.join('')}</div>`
}

const hubOf = (id) => Object.entries(hubs).find(([,hub])=>hub.base===id || hub.tabs.some(([tid])=>tid===id))
const canNavigateItem = (id) => {
  if (can(pagePerm[id])) return true
  const hub=hubOf(id)?.[1]
  return Boolean(hub?.base===id && hub.tabs.some(([tab])=>can(pagePerm[tab])))
}
function navGroupFor(id) {
  const key=hubOf(id)?.[1].base || id
  for (const [group,items] of nav) if (items.some(([pageId])=>pageId===key)) return group
  return '平台'
}
const heading = (title,details,actions='') => `<header class="page-heading"><div class="page-heading-copy"><span class="page-eyebrow"><i></i>${escape(t(navGroupFor(page)))}</span><h1>${t(title)}</h1>${details?`<p>${t(details)}</p>`:''}</div><div class="actions">${actions}</div></header>`
function hubTabs() {
  const entry=hubOf(page)
  if (!entry) return ''
  const [,hub]=entry
  const allowed=hub.tabs.filter(([id])=>can(pagePerm[id]))
  if (!allowed.length) return ''
  const tabButton=([id,label])=>`<button type="button" class="hub-tab ${id===page?'active':''}" data-action="navigate" data-id="${id}" ${id===page?'aria-current="page"':''}>${t(label)}</button>`
  // 有 groups 时按分段渲染（如能力中心：接入 / 运行），无 groups 保持单行平铺。
  let list
  if (hub.groups?.length) {
    const grouped=new Set()
    const sections=hub.groups.map(([title,...ids])=>{
      const tabs=allowed.filter(([id])=>ids.includes(id))
      if (!tabs.length) return ''
      tabs.forEach(([id])=>grouped.add(id))
      return `<div class="hub-tab-group"><span class="hub-tab-group-label">${escape(t(title))}</span>${tabs.map(tabButton).join('')}</div>`
    }).filter(Boolean)
    // groups 里没覆盖到的 tab 兜底放进最后一段，避免新增 tab 被漏掉。
    const rest=allowed.filter(([id])=>!grouped.has(id))
    if (rest.length) sections.push(`<div class="hub-tab-group">${rest.map(tabButton).join('')}</div>`)
    list=sections.join('')
  } else {
    list=allowed.map(tabButton).join('')
  }
  return `<nav class="hub-tabs" aria-label="${t(hub.label)}"><div class="hub-tabs-head"><span class="hub-tabs-icon">${ico(pageCatalog[hub.base][0],16)}</span><b>${t(hub.label)}</b></div><div class="hub-tabs-list">${list}</div></nav>`
}
const field = (name,title,value='',type='text',required=false) => `<label>${t(title)}${type==='textarea'?`<textarea name="${name}" ${required?'required':''}>${escape(value)}</textarea>`:`<input name="${name}" type="${type}" value="${escape(value)}" ${required?'required':''}>`}</label>`
const select = (name,title,options) => `<label>${t(title)}<select name="${name}">${options}</select></label>`
const runLink = (run, text = runLabel(run)) => `<button type="button" class="text-button" data-action="run" data-id="${escape(run.id)}">${text}</button>`
// 权限判断：null 表示接口暂不可用，此时不拦截页面，避免误锁死界面。
const can = (code) => !code || db.effectiveCodes === null || (db.effectiveCodes||[]).some((item)=>item==='*'||item===code)
// 组织名解析：优先用 /tenants/overview 的结果，其次用 bootstrap 下发的 organizations。
const orgName = (id) => (db.tenants?.organizations||[]).find((org)=>org.id===id)?.name || (db.organizations||{})[id]?.name || id || '平台共享'
const identityLabel = () => {
  const user = db.user||{}
  const scope = user.orgId ? orgName(user.orgId) : (user.type==='platform_admin' ? '全域' : user.type==='consumer' ? '个人空间' : '')
  return `${identities[user.type] || roleLabel(user.role)}${scope?' · '+scope:''}`
}

async function api(url, method='GET', value) {
  const response = await fetch('/api'+url,{method,credentials:'same-origin',headers:{'X-Demo-Role':role,...(value===undefined?{}:{'Content-Type':'application/json'})},body:value===undefined?undefined:JSON.stringify(value)})
  if (!response.ok) {
    const result = await response.json().catch(() => ({}))
    const error = new Error(result.error || `请求失败（${response.status}）`)
    error.status = response.status
    // 会话过期或被注销：直接回到登录页，避免停在半渲染的界面。
    if (response.status === 401 && !['/session','/login'].includes(url.split('?')[0])) {
      showLogin('登录已过期，请重新登录')
    }
    throw error
  }
  return response.json()
}

// 任务详情的实时链路画布复用同一套 SSE 读取：带上演示身份头，返回原始响应流。
export function apiEventStream(url, signal) {
  return fetch('/api'+url,{credentials:'same-origin',headers:{'X-Demo-Role':role},signal})
}

// 统一的「复制到剪贴板」：navigator.clipboard 只在 https / localhost 可用，
// 用 http://内网IP 打开管理后台时它是 undefined，必须回落到 textarea + execCommand。
async function copyText(text) {
  const value = text == null ? '' : String(text)
  if (!value) return false
  if (navigator.clipboard && window.isSecureContext) {
    try { await navigator.clipboard.writeText(value); return true } catch { /* 继续走兜底 */ }
  }
  try {
    const area = document.createElement('textarea')
    area.value = value
    area.setAttribute('readonly', '')
    area.style.cssText = 'position:fixed;top:-9999px;left:-9999px;opacity:0'
    document.body.appendChild(area)
    area.select()
    area.setSelectionRange(0, value.length)
    const ok = document.execCommand('copy')
    area.remove()
    return ok
  } catch { return false }
}

// copyWithToast 复制并给统一提示，返回是否成功。
async function copyWithToast(text, success = '已复制') {
  const ok = await copyText(text)
  toast(ok ? success : '复制失败，请手动选择文本', !ok)
  return ok
}

function friendlyError(text) {
  const raw=String(text||'')
  if (/unknown field "(description|group|kind)"|json: unknown field|未知配置类型/.test(raw)) return '当前后端版本较旧，缺少业务线/组织能力。请重启 OpenIter 服务后重试。'
  if (/智能体类型无效/.test(raw)) return '后端尚未重启，仍在用旧的固定类型校验；请重启 OpenIter 服务后再保存子能力。'
  if (/401|Unauthorized/.test(raw)) return '登录状态已失效，请重新登录。'
  return raw
}

function toast(text, error=false) {
  if (error) text=friendlyError(text)
  text = t(text)
  const alert = modal.open && modal.querySelector('[role="alert"]')
  if (alert && error) {
    alert.hidden = false
    alert.textContent = text
    return
  }
  const node = $('#toast')
  node.textContent = text
  node.className = error ? 'visible error' : 'visible'
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => { node.className = '' },4200)
}

async function load() {
  db = await api('/bootstrap')
  syncLocalState()
  // 还原上次选的项目：项目已被删除时清掉，避免底部按钮显示「选择项目」但内部还带着失效 id。
  if (chat.workspaceId && !localWorkspaces().some((item)=>item.id===chat.workspaceId)) {
    chat.workspaceId=''
    cwRememberConfig('workspace','')
  }
  // 生效权限先落地：后面 AI 管理相关请求统一用 can('agent:edit') 判断，
  // 与后端 /ai/tokens、/ai/usage 的校验口径一致（之前只判 role==='admin'，
  // 会让 superadmin / owner 以及被授予 agent:edit 的自定义角色拉不到数据）。
  try { db.effectiveCodes=(await api('/permissions/effective')).codes||[] } catch { db.effectiveCodes=null }
  // 会话标签要用任务名，而任务名在看板数据里：有权限时补拉一次，加载完重画标签。
  if (can('work:view')) void loadWork()?.then(()=>{ if (page==='chat') refreshChatTabs() })
  // 上次选的「本地研发任务」模式当前不可用时，回落到普通聊天，避免发送键一直是不可执行状态。
  // 必须放在权限落地之后判断：can() 依赖 effectiveCodes。
  if (chat.mode==='local' && !localDevelopmentButton()) {
    chat.mode='chat'
    cwRememberConfig('mode','')
  }
  try {
    const boot = await api('/chat/bootstrap')
    // 只取需要的字段，不能 Object.assign 整个响应：
    // 后端的 model 是「模型池是否就绪」的布尔值，而 chat.model 是用户选中的模型名（字符串），
    // 直接合并会把字符串覆盖成 true，随后请求体里的 model 就变成布尔值，后端解析直接失败。
    chat.sessions = boot.sessions || []
    chat.tools = boot.tools || []
    chat.scopes = boot.scopes || []
    chat.modelPool = Boolean(boot.model)
    // 执行器目录由后端按 PATH 探测：上次选的 CLI 被卸载后回落到系统自带，避免发出去才报错。
    chat.executors = boot.executors || []
    if (!chat.approval) chat.approval = boot.approvalMode || 'manual'
    chat.tab = 'chat'
    if (!chat.scope) chat.scope = 'all'
    if (!chat.sessionId) {
      const conversation = chat.sessions.find((item)=>!item.conversationId)
      if (conversation) {
        chat.sessionId = conversation.id
        // 回到上次的会话时，恢复它自己保存的设置，而不是全局默认值。
        const saved = cwReadSessionConfig(chat.sessionId)
        if (saved) cwApplySessionConfig(saved)
        const messages = await api('/chat/sessions/' + encodeURIComponent(conversation.id) + '/messages')
        chat.messages = Array.isArray(messages)?messages:[]
      }
    }
    // 执行器校验放在会话设置恢复之后：恢复出来的 CLI 可能已被卸载，需要回落系统自带。
    if (!chat.executors.some((item)=>item.id===chat.executor && item.available)) {
      chat.executor = 'builtin'
      cwRememberConfig('executor', '')
    }
    // 恢复的项目可能已被删除：清掉失效 id，避免底部显示项目名却写不到目录。
    if (chat.workspaceId && !localWorkspaces().some((item)=>item.id===chat.workspaceId)) {
      chat.workspaceId = ''
      cwRememberConfig('workspace', '')
    }
    for (const job of boot.executions || []) void watchChatExecution(job)
  } catch { }
  try { Object.assign(ai, await api('/ai/catalog')) } catch { }
  // 账号体系（调用令牌）与用量统计：与模型目录一起加载，切 Tab 不再发请求。
  // 权限口径与后端一致（agent:edit），不要按角色名硬编码，否则 superadmin/owner 会被漏掉。
  const aiAdmin = can('agent:edit')
  try { ai.tokens = aiAdmin ? await api('/ai/tokens') : [] } catch { ai.tokens = [] }
  try { ai.usage = aiAdmin ? await api('/ai/usage?range='+aiUsageRange) : null } catch { ai.usage = null }
  try { db.policies=await api('/policies') } catch { db.policies=[] }
  await loadRoles()
  await loadTenants()
}

// 角色目录：内置岗位 + 自定义角色，权限页与成员角色下拉共用。
async function loadRoles() {
  try { db.roles = await api('/roles') } catch { db.roles = [] }
}

// 组织总览：平台管理者拿到全量组织，客户身份只拿到本组织，C 端会 403（忽略即可）。
async function loadTenants() {
  try { db.tenants = await api('/tenants/overview') } catch { db.tenants = undefined }
}
const orgOptions = (current='') => [option('','平台共享（所有客户可见）','')].concat((db.tenants?.organizations||[]).map((org)=>option(org.id,org.name,current))).join('')

const channelTypes = {dingtalk:'钉钉', feishu:'飞书', webhook:'Webhook'}

const cwQuickPrompts = [
  ['列出所有可用工作流','看看当前空间里有哪些交付流程'],
  ['通过最近的运行记录','汇总最近几条运行的进度与阻塞'],
  ['最近一次失败的运行怎么排查？','从日志、产物和回滚三个角度分析'],
  ['这个需求还有哪些风险？','产品、开发、测试、运维各提一条'],
]

// 把这一轮群聊（用户提问 + 各 Agent 回答）压成一段可执行的需求描述，
// 让「讨论完直接开工」不用再手写一遍需求。
function cwDiscussionBrief(messages = chat.messages) {
  // 找到最近一次用户提问的位置，只取这一轮的讨论内容。
  const start = messages.map((item)=>item.role).lastIndexOf('user')
  const round = start >= 0 ? messages.slice(start) : messages.slice(-8)
  const question = round.find((item)=>item.role==='user')?.content || ''
  const answers = round.filter((item)=>item.role==='assistant' && !item.error)
  const lines = []
  if (question) lines.push(`目标：${question.trim()}`)
  if (answers.length) {
    lines.push('协作组结论：')
    answers.forEach((item)=>{
      const who = cwAgentBy(item.agent||item.name)?.name || item.name || 'Agent'
      // 每条回答压成 2 行以内，避免把整段长文塞进需求描述。
      const text = String(item.content||'').replace(/\s+/g,' ').trim().slice(0,220)
      if (text) lines.push(`- ${who}：${text}`)
    })
  }
  return {question: question.trim(), brief: lines.join('\n'), answers: answers.length}
}

// 群成员顺序与后端一致：业务线 → 子能力顺序 → 已发布优先 → Agent ID。
const cwRoleNames={analyst:'需求分析',coder:'功能开发',investigator:'缺陷排查',tester:'测试验证',general:'通用协作',product:'产品经理',qa:'测试',dev:'开发',ops:'运维',lead:'研发负责人'}
const cwTeam = () => chat.group&&chat.group!=='all' ? agentTeamInfo(chat.group) : {id:'all',name:'全部业务线'}

function cwAgents() {
  const group=chat.group||'all'
  const rank=group==='all'?[]:agentCapabilitiesForTeam(group).map((cap)=>cap.id)
  return configList('agent')
    .filter((agent)=>group==='all'||agentTeamOf(agent)===group)
    .sort((a,b)=>{
      if (group==='all' && agentTeamOf(a)!==agentTeamOf(b)) return String(agentTeamOf(a)).localeCompare(String(agentTeamOf(b)))
      const capRank=(agent)=>{const index=rank.indexOf(agentCapabilityOf(agent));return index<0?999:index}
      const byCap=capRank(a)-capRank(b)
      if (byCap) return byCap
      if (Boolean(a.version)!==Boolean(b.version)) return b.version?1:-1
      return String(a.id).localeCompare(String(b.id))
    })
    .map((agent,index)=>({
      id:agent.id,
      name:agent.name||agent.id,
      avatar:agent.avatar||['✦','◈','◇','⬡','✧','⌘','⊞'][index%7],
      role:agentCapabilityInfo(agentCapabilityOf(agent),agentTeamOf(agent)).name||cwRoleNames[agent.role]||agent.role||'协作成员',
      description:agent.description||'',
      color:index%7,
    }))
}

function cwAgentBy(value) {
  return cwAgents().find((agent)=>agent.id===value||agent.name===value) || {id:value||'assistant',name:value||'研发助手',avatar:'✦',role:'协作成员',description:'',color:0}
}

function cwAvatar(agent) {
  const raw=String(agent.avatar||'✦')
  if (/^https?:\/\//.test(raw)) return `<span class="cw-avatar"><img src="${escape(raw)}" alt=""></span>`
  return `<span class="cw-avatar cw-a${agent.color||0}">${escape(Array.from(raw)[0]||'✦')}</span>`
}

function cwModelName() {
  if (chat.modelName) return chat.modelName
  const explicit=(ai.models||[]).find((model)=>model.name===chat.model)
  if (explicit) return explicit.name
  return (ai.models||[]).find((model)=>model.default)?.name || '自动选择'
}

// 平台模型通道只接受 /ai/catalog 里的模型或路由组；本机执行器的模型名（如 opencode/xxx）
// 不能发给平台网关，否则会被当成平台模型查不到而 404。从看板任务进来的会话常残留执行器模型名。
function cwPlatformModel(value) {
  if (typeof value!=='string' || !value) return ''
  const names=(ai.models||[]).map((model)=>model.name).concat((ai.routeGroups||[]).filter((group)=>group.enabled).map((group)=>group.name))
  return names.includes(value)?value:''
}

// 当前执行器：builtin 用平台模型对话；其余把需求交给本机 CLI 在所选项目里执行。
const cwExecutorFallback = {id:'builtin',name:'系统自带',kind:'builtin',available:true,description:'平台内置助手'}
function cwExecutor() {
  return (chat.executors||[]).find((item)=>item.id===chat.executor) || cwExecutorFallback
}
function cwExecutorNeedsProject() {
  return cwExecutor().kind !== 'builtin'
}
// 普通对话、以及从看板任务接手的会话，只要选了本机执行器都交给它在本机项目里执行；
// 这样从任务进来的实现也能带上自动化/浏览器测试闭环，与直接对话的方式一致。
// 发起任务走平台流水线，本地研发走固定 OpenCode 流程。
function cwExecutorActive() {
  return chat.mode==='chat' && cwExecutorNeedsProject()
}
// 执行器下拉：未安装的 CLI 标注「未安装」，在设置菜单里提供一键安装。
function cwExecutorSelect(disabled=false) {
  const list=(chat.executors||[]).length?chat.executors:[cwExecutorFallback]
  const current=cwExecutor()
  const install=current.available===false
    ? `<button type="button" class="cw-executor-install" data-action="chat-executor-install" data-id="${escape(current.id)}" ${chat.executorInstalling||disabled?'disabled':''} title="在服务所在机器安装 ${escape(current.name)}">${chat.executorInstalling?'安装中…':'安装插件'}</button>`
    : ''
  return `<select name="executor" aria-label="选择执行器" ${disabled?'disabled':''}>${list.map((item)=>`<option value="${escape(item.id)}" ${item.id===chat.executor?'selected':''}>${escape(item.name)}${item.available===false?'（未安装）':''}</option>`).join('')}</select>${install}`
}

function cwModelSelect(disabled=false) {
  const usingExecutor=cwExecutorActive()
  const executor=usingExecutor?cwExecutor():null
  const models=executor?.models||[]
  const options=usingExecutor
    ? models.map((name)=>option(name,name,chat.model)).join('')
    : `${(ai.models||[]).map((model)=>option(model.name,model.name+(model.default?' · 默认':''),chat.model)).join('')}${(ai.routeGroups||[]).filter((group)=>group.enabled).map((group)=>option(group.name,group.name+' · 路由组',chat.model)).join('')}`
  const emptyHint=usingExecutor&&!models.length?'<small class="cw-model-hint">未探测到该执行器的模型，可留空用默认</small>':''
  const hint=usingExecutor?'<small class="cw-model-hint">来自所选执行器</small>':''
  return `<select name="model" aria-label="选择模型" ${disabled?'disabled':''}>${option('','自动',chat.model)}${options}</select>${emptyHint||hint}`
}

function cwRunSettingsMenu({usingExecutor, running}) {
  const summary=usingExecutor?cwExecutor().name:(chat.model?chat.model:'自动')
  const note=usingExecutor
    ? '本机执行器会在所选项目目录里执行；这里选的模型会传给执行器，留空则用它的默认模型。未选择项目时无法发送。'
    : '系统自带使用平台模型；本机执行器会在所选项目目录里执行，图片附件会临时保存到该项目。'
  return `<div class="cw-run-menu" id="cw-run-menu" role="dialog" aria-label="运行设置">
    <div class="cw-run-head"><b>运行设置</b><small>${escape(summary)}</small></div>
    <div class="cw-run-row"><span>执行器</span>${cwExecutorSelect(running)}</div>
    <div class="cw-run-row"><span>模型</span>${cwModelSelect(running)}</div>
    ${usingExecutor?`<div class="cw-run-row">${button(chat.approveTests?'本轮测试需审批 · 已开启':'本轮测试需审批','chat-test-approval-toggle',`aria-pressed="${Boolean(chat.approveTests)}" ${running?'disabled':''}`,'ghost')}</div>`:''}
    <p class="cw-run-note">${escape(note)}</p>
  </div>`
}

// 工作流与 CLI 是两个独立选择：工作流决定步骤顺序，CLI 决定用什么执行。
// 留空表示自由执行，由模型按目标自行规划步骤。
function cwWorkflows() {
  return Object.values(db.workflows||{})
    .filter((flow)=>flow.enabled && flow.framework!=='local-development')
    .sort((a,b)=>String(a.name||a.id).localeCompare(String(b.name||b.id),'zh'))
}

function cwWorkflowChip() {
  // 已绑定看板任务的会话走任务自己的执行设置，这里不再提供工作流选择。
  if (cwWorkIssueID()) return ''
  const current=cwWorkflows().find((flow)=>flow.id===chat.workflowId)
  return `<div class="cw-foot-wrap"><button type="button" class="cw-mode-chip ${chat.menu==='flow'?'open':''}" data-action="chat-menu-toggle" data-id="flow" aria-haspopup="menu" aria-expanded="${chat.menu==='flow'?'true':'false'}" title="${current?`按「${escape(current.name||current.id)}」的顺序执行`:'自由执行：由模型自行规划步骤'}">${ico('workflow',14)}<b>${current?escape(current.name||current.id):'自由执行'}</b><i aria-hidden="true">▾</i></button>${chat.menu==='flow'?cwWorkflowMenu():''}</div>`
}

function cwWorkflowMenu() {
  const flows=cwWorkflows()
  const item=(id,name,desc,active)=>`<button type="button" class="cw-group-item ${active?'active':''}" role="menuitemradio" aria-checked="${active?'true':'false'}" data-action="chat-workflow-pick" data-id="${escape(id)}"><span class="cw-group-icon">${ico(id?'workflow':'sparkles',14)}</span><span class="cw-group-copy"><b>${escape(name)}</b><small>${escape(desc)}</small></span><span class="cw-group-check">${active?'✓':''}</span></button>`
  return `<div class="cw-group-menu" id="cw-workflow-menu" role="menu" aria-label="选择工作流">
    <div class="cw-group-head">${ico('workflow',13)}<b>工作流</b><small>决定执行顺序</small></div>
    <div class="cw-group-list">${item('','自由执行','由模型根据任务自行规划步骤',!chat.workflowId)}${flows.map((flow)=>item(flow.id,flow.name||flow.id,`${(flow.nodes||[]).length} 个节点`,chat.workflowId===flow.id)).join('')}</div>
  </div>`
}

// 从 AI 协作发起工作流：与看板同一套接口，先建任务再启动运行，进度回到任务详情看。
async function cwLaunchWorkflow(question) {
  const flow=db.workflows?.[chat.workflowId]
  if (!flow) throw new Error('所选工作流不存在，请重新选择')
  const executor=cwExecutor()
  if (executor?.available===false) throw new Error(`${executor.name} 尚未安装，请先安装`)
  // 工作流只选一个 CLI：所有需要执行的节点都用它，所以必须是本机 CLI。
  // 只有平台模型节点（Agent 的执行器为 model）不需要 CLI。
  const needsCLI=flow.nodes?.some((node)=>node.kind==='agent'&&!node.optional&&db.configs?.[node.agent]?.executor!=='model')
  if (needsCLI&&(!executor||executor.kind==='builtin')) throw new Error('这个工作流需要本机 CLI，请先在「执行器」里选一个已安装的 CLI')
  const executorId=executor&&executor.kind!=='builtin'?executor.id:''
  const needsProject=workflowNeedsWorkspace(chat.workflowId)
  if (needsProject&&!chat.workspaceId) throw new Error('这个工作流需要本机项目，请先在输入框下方选择项目')
  const lines=String(question||'').split('\n').map((line)=>line.trim()).filter(Boolean)
  const title=(lines[0]||'').slice(0,120)
  if (!title) throw new Error('请描述要交付的内容')
  const issue=await api('/work/issues','POST',{title,body:question,priority:'P2',labels:[],executionMode:'workflow',workflowId:chat.workflowId,executorId,environment:'dev',workspaceId:chat.workspaceId||''})
  try {
    await api(`/work/issues/${encodeURIComponent(issue.id)}/runs`,'POST',{workflow:chat.workflowId,environment:'dev',workspaceId:chat.workspaceId||'',executorId})
    toast(`任务已创建，工作流已启动：${issue.title}`)
  } catch (error) {
    toast(`任务已创建，工作流未启动。可在任务详情重试：${error.message}`,true)
  }
  chat.draft=''
  chat.images=[]
  await loadWork(true)
  navigate('work')
}

function cwDay(value) {
  const target=new Date(value||Date.now())
  const start=new Date(); start.setHours(0,0,0,0)
  const day=new Date(target.getFullYear(),target.getMonth(),target.getDate())
  const diff=Math.round((start.getTime()-day.getTime())/86400000)
  if (diff<=0) return '今天'
  if (diff===1) return '昨天'
  if (diff<7) return target.toLocaleDateString('zh-CN',{weekday:'long'})
  return target.toLocaleDateString('zh-CN',{month:'long',day:'numeric'})
}

function cwClock(value) {
  if (!value) return ''
  return new Date(value).toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit',hour12:false})
}

function cwSessionTime(value) {
  const target=new Date(value||Date.now())
  const start=new Date(); start.setHours(0,0,0,0)
  if (target.getTime()>=start.getTime()) return cwClock(target)
  if (target.getTime()>=start.getTime()-86400000) return '昨天'
  return target.toLocaleDateString('zh-CN',{month:'2-digit',day:'2-digit'})
}

// 轻量 Markdown：先转义再补格式，链接只允许 http(s)，避免把模型输出直接当 HTML 执行。
// diff 行着色：+ 新增、- 删除、@@ 位置、diff/index/---/+++ 文件头。
// 非 diff 内容返回 null，交回普通代码块渲染。
// cwStripAnsi 去掉 ANSI 转义序列，保留可读文本。
function cwStripAnsi(text) {
  return text.replace(/\u001b\[[0-9;?]*[ -/]*[@-~]/g,'').replace(/\u001b\][^\u0007]*\u0007/g,'')
}

function cwDiffLines(body) {
  const lines=body.split('\n')
  const isDiff=lines.some((line)=>/^(diff --git |--- |\+\+\+ |@@ )/.test(line))
  if (!isDiff) return null
  return lines.map((line)=>{
    let cls=''
    if (/^diff --git /.test(line) || /^index /.test(line)) cls='dl-file'
    else if (/^\+\+\+ /.test(line) || /^--- /.test(line)) cls='dl-file'
    else if (/^@@/.test(line)) cls='dl-hunk'
    else if (/^\+/.test(line)) cls='dl-add'
    else if (/^-/.test(line)) cls='dl-del'
    else if (/^\\ /.test(line)) cls='dl-note'
    const text=line===''?'&nbsp;':escape(line)
    return cls?`<span class="dl ${cls}">${text}</span>`:`<span class="dl">${text}</span>`
  }).join('')
}

function cwRich(text, options={}) {
  const fileOperations=options.fileOperations
  const commandCards=options.commandCards
  const collapseSearch=options.collapseSearch
  // 执行器输出常带终端控制序列（颜色、光标移动），不清掉会显示成乱码。
  return cwStripAnsi(String(text??'')).split(/```/).map((part,index)=>{
    if (index%2) {
      const body=part.replace(/^[a-zA-Z0-9_+-]*\n/,'').replace(/\n$/,'')
      const diff=cwDiffLines(body)
      if (diff!==null) return `<div class="cw-code-wrap"><button type="button" class="cw-code-copy" data-action="chat-copy-code" title="复制这段内容" aria-label="复制这段内容">复制</button><pre class="cw-code cw-diff"><code>${diff}</code></pre></div>`
      if (commandCards) return `<div class="cw-cmd-card cw-code-wrap"><span class="cw-cmd-icon">&gt;_</span><code>${escape(body.trim())}</code><button type="button" class="cw-code-copy" data-action="chat-copy-code" title="复制命令" aria-label="复制命令">复制</button></div>`
      return `<div class="cw-code-wrap"><button type="button" class="cw-code-copy" data-action="chat-copy-code" title="复制这段内容" aria-label="复制这段内容">复制</button><pre class="cw-code"><code>${escape(body)}</code></pre></div>`
    }
    // 执行器（尤其 OpenCode）常在段落间回传多个换行，收敛为一个空行，避免大片空白。
    const lines=part.replace(/\r\n?/g,'\n').replace(/\n{3,}/g,'\n\n').split('\n')
    const out=[]
    let search=[]
    let reads=[]
    const flushSearch=()=>{
      if (!search.length) return
      out.push({block:true,html:`<details class="cw-search-block"><summary>检索过程 · ${search.length} 次搜索 <small>展开查看</small></summary><div>${search.join('<br>')}</div></details>`})
      search=[]
    }
    const flushReads=()=>{
      if (!reads.length) return
      // 读取不产生变更，逐行平铺只会占满整屏；收成一组，展开后仍能看到读了哪些文件。
      const count=reads.length
      out.push({block:true,html:`<details class="cw-search-block cw-read-block"><summary>读取文件 · ${count} 个 <small>展开查看</small></summary><div>${reads.join('<br>')}</div></details>`})
      reads=[]
    }
    const flush=()=>{flushSearch();flushReads()}
    for (let i=0;i<lines.length;i++) {
      const operation=fileOperations && cwFileOperation(lines[i])
      if (operation) {
        flushSearch()
        const next=!operation.path && cwFileOperation(lines[i+1])
        const file=next?.path && next.verb===operation.verb?next:operation
        if (file!==operation) i++
        if (file.verb==='读取') {
          reads.push(cwExecutionReadRow(file))
          continue
        }
        flushReads()
        out.push({block:true,html:cwExecutionFileRow(file)})
        continue
      }
      const line=escape(lines[i])
        .replace(/`([^`]+)`/g,'<code>$1</code>')
        .replace(/\*\*([^*]+)\*\*/g,'<strong>$1</strong>')
        .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,'<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>')
      if (collapseSearch && /^搜索(\s|$|<)/.test(line.trim())) {
        search.push(line)
        continue
      }
      flush()
      const heading=line.match(/^#{1,4}\s+(.+)$/)
      const bullet=line.match(/^\s*[-*]\s+(.+)$/)
      const html=heading?`<b class="cw-md-h">${heading[1]}</b>`:bullet?`<span class="cw-md-li">• ${bullet[1]}</span>`:line
      out.push({html})
    }
    flush()
    return out.map(({html,block},i)=>i && !block && !out[i-1].block?'<br>'+html:html).join('')
  }).join('')
}

function cwFileOperation(line='') {
  const generic={'查看文件':'读取','读取文件':'读取','修改文件':'修改','写入文件':'写入'}
  const text=line.trim()
  if (Object.hasOwn(generic,text)) return {verb:generic[text],path:''}
  const match=text.match(/^(读取|写入|修改|新增|创建|编辑)\s+(?:文件\s+)?(.+)$/)
  if (!match) return
  const path=match[2].replace(/^`(.+)`$/,'$1')
  if (!/^(?:[A-Za-z]:[\\/]|\.{0,2}[\\/]|[\w.-]+[\\/][^\\/]|[\w.-]+\.[\w.-]+$|\.[\w.-]+$)/.test(path) || /[，。；]/.test(path)) return
  return {verb:match[1]==='编辑'?'修改':match[1],path}
}

function cwExecutionReadRow({path}) {
  if (!path) return `<span class="cw-read-row">${escape('读取文件')}</span>`
  const name=path.split(/[\\/]/).pop()||path
  const ext=(name.match(/\.([a-z\d]+)$/i)?.[1]||'文件').toUpperCase()
  return `<span class="cw-read-row"><span class="cw-diff-ext" aria-hidden="true">${escape(ext.length<=5?ext:'FILE')}</span><span class="cw-file-name" title="${escape(path)}">${escape(name)}</span><code class="cw-diff-path cw-file-location" title="${escape(path)}">${escape(path)}</code><span class="cw-read-status">读取</span></span>`
}

function cwExecutionFileRow({verb,path}) {
  return `<div class="cw-file-operation">${cwFileIdentity(path,`${verb}文件`)}${path?`<span class="cw-diff-status">${verb}</span>`:''}</div>`
}

function cwFileIdentity(path,fallback) {
  const name=path.split(/[\\/]/).pop()||fallback
  const ext=(name.match(/\.([a-z\d]+)$/i)?.[1]||'FILE').toUpperCase()
  return `<span class="cw-diff-ext" aria-hidden="true">${escape(ext.length<=5?ext:'FILE')}</span><span class="cw-file-name" title="${escape(path||name)}">${escape(name)}</span>${path && path!==name?`<code class="cw-diff-path cw-file-location" title="${escape(path)}">${escape(path)}</code>`:''}`
}

// 有差异内容时整行就是展开入口（和 git 客户端一样点开看 patch），没内容时只显示文件与状态。
function cwDiffFileCard(file) {
  const status=file.status.includes('?')||file.status.includes('A')?'新增':file.status.includes('D')?'删除':file.status.includes('R')?'重命名':'修改'
  const identity=cwFileIdentity(file.path,'文件')
  const meta=`<span class="cw-diff-status" data-status="${file.status.includes('D')?'deleted':file.status.includes('A')||file.status.includes('?')?'added':'modified'}">${status}</span>`
  if (!file.patch) {
    return `<div class="cw-diff-file cw-diff-file-static">${identity}${meta}<span class="cw-diff-added">+${file.added}</span><span class="cw-diff-removed">-${file.deleted}</span><span class="cw-diff-unavailable-inline">无文本差异</span></div>`
  }
  return `<details class="cw-diff-file"><summary>${identity}${meta}<span class="cw-diff-added">+${file.added}</span><span class="cw-diff-removed">-${file.deleted}</span><span class="cw-diff-toggle"><i>查看变更</i><i>收起</i><span class="cw-file-chevron" aria-hidden="true"></span></span></summary><pre class="cw-diff-patch">${cwDiffHtml(file.patch)}</pre></details>`
}

// 执行产物：内容含 unified diff 就按 git 变更渲染，否则按文件（Markdown/HTML）渲染。
function cwArtifactCard(artifact) {
  const content=String(artifact.content||'')
  const diffish=/^(diff --git |diff --file |--- a\/|\+\+\+ b\/|@@ )/m.test(content)
  const name=String(artifact.name||'未命名产物')
  const ext=(name.split('.').pop()||'FILE').toUpperCase()
  const size=Number(artifact.size)||content.length
  if (diffish) {
    const rows=cwExecutionDiffFiles({patch:content,files:[]})
    const rowsHtml=rows.length?rows.map(cwDiffFileCard).join(''):`<div class="cw-execution-diff"><pre class="cw-diff-patch">${cwDiffHtml(content)}</pre></div>`
    return `<details class="cw-artifact-card cw-diff-artifact"><summary><span class="cw-diff-ext">GIT</span><code class="cw-diff-path">${escape(name)}</code><span class="cw-diff-status">（git 变更）</span><small>${escape(diffSummaryText(rows))}</small><span class="cw-diff-toggle"><i>查看变更</i><i>收起</i></span></summary>${rowsHtml}</details>`
  }
  return `<details class="cw-artifact-card"><summary><span class="cw-diff-ext">${escape(ext.length<=5?ext:'FILE')}</span><code class="cw-diff-path">${escape(name)}</code><span class="cw-diff-status">（${artifact.contentType==='text/html'?'HTML':'文档'}）</span><small>${escape(sizeText(size))}</small><span class="cw-diff-toggle"><i>查看内容</i><i>收起</i></span></summary><div class="cw-artifact-body">${artifact.contentType==='text/html'?`<pre class="cw-code">${escape(content)}</pre>`:cwRich(content)}</div></details>`
}

function diffSummaryText(rows) {
  if (!rows.length) return ''
  return `${rows.length} 个文件 · +${rows.reduce((sum,file)=>sum+file.added,0)} -${rows.reduce((sum,file)=>sum+file.deleted,0)}`
}

function sizeText(size) {
  if (size<1024) return size+' B'
  if (size<1024*1024) return (size/1024).toFixed(1)+' KB'
  return (size/1024/1024).toFixed(1)+' MB'
}

const cwToolNames={openiter_list_files:'查看项目目录',openiter_read_file:'读取项目文件',openiter_write_file:'写入项目文件',openiter_run_script:'执行脚本',openiter_create_work_item:'创建工作项',openiter_start_run:'安排工作流运行',openiter_decide:'审批决定',openiter_list_workflows:'查看工作流',openiter_list_runs:'查看运行列表',openiter_get_run:'查看运行进度',openiter_list_issues:'查看看板',openiter_get_issue:'查看任务进度',openiter_create_issue:'创建看板任务',openiter_update_issue:'修改任务',openiter_move_issue:'调整任务状态',openiter_comment_issue:'追加任务评论',openiter_split_issue:'拆解子任务',openiter_list_inbox:'查看收件箱',openiter_distill_issue:'沉淀 Playbook 经验',openiter_issue_usage:'查看任务用量',openiter_issue_logs:'查看执行日志',openiter_list_worktrees:'查看并行工作树',openiter_list_artifacts:'查看任务产物',openiter_list_squads:'查看小队',openiter_save_squad:'保存小队',openiter_route_issue:'交给小队路由',openiter_list_autopilots:'查看定时任务',openiter_save_autopilot:'保存定时任务',openiter_list_skills:'查看 Playbook',openiter_save_skill:'保存 Playbook',openiter_dispatch_issue:'派发任务',openiter_review_issue:'评审任务',openiter_list_targets:'查看可用环境、项目和执行器',openiter_list_experts:'查看可用专家',openiter_prepare_orca:'准备 Orca 与专家工具',openiter_consult_expert:'咨询专家流水线',openiter_run_orca:'调用 Orca',openiter_list_hosts:'查看运维主机',openiter_exec_host:'在运维主机执行命令',openiter_list_host_files:'查看主机目录',openiter_read_host_file:'读取主机文件',openiter_write_host_file:'写入主机文件'}

function cwToolMessage(message,index) {
  const risk=message.risk==='critical'?'高风险':message.risk==='high'?'需审批':''
  const args=message.args?`<details class="cw-tool-args"><summary>查看调用参数</summary><pre>${escape(typeof message.args==='string'?message.args:JSON.stringify(message.args,null,2))}</pre></details>`:''
  const isPlaywright=message.tool==='openiter_playwright'
  const name=isPlaywright?'Playwright 页面检查':cwToolNames[message.tool]||message.tool||'工具调用'
  const output=String(message.content||'')
  const visualState=isPlaywright?({captured:'已截图',failed:'检查失败',not_run:'未检查'}[message.visualStatus]||'进行中'):''
  const visualPreview=message.visualImage?cwMessageImages([message.visualImage],'页面截图'):''
  const progress=message.content==='执行中…'&&message.progressStage?`<div class="cw-tool-progress"><b>${escape(message.progressStage)} · ${escape(message.progressStatus||'进行中')}</b>${message.progressText?`<pre>${escape(message.progressText.slice(-1200))}</pre>`:''}</div>`:''
  const copy=output&&output!=='执行中…'?`<button type="button" class="cw-tool-copy" data-action="chat-copy-tool" title="复制输出" aria-label="复制输出">复制</button>`:''
  // 长输出默认折叠在 220px 内滚动，避免一张卡片占满整屏；展开状态记在消息上，重渲染不丢。
  const expandable=output&&output!=='执行中…'&&(output.split('\n').length>14||output.length>1200)
  const expand=expandable?`<button type="button" class="cw-tool-expand" data-action="chat-tool-expand" data-id="${Number.isInteger(index)?index:''}" aria-expanded="${message.expanded?'true':'false'}">${message.expanded?'收起':'展开全文'}</button>`:''
  const links=[message.workIssueId&&button('打开看板任务','assistant-open-issue',`data-id="${escape(message.workIssueId)}"`),message.runId&&button('查看工作流运行','assistant-open-run',`data-id="${escape(message.runId)}"`)].filter(Boolean)
  return `<div class="cw-tool ${message.cancelled||message.failed?'cw-tool-off':''} ${message.expanded?'cw-tool-open':''}"><div class="cw-tool-head"><span class="cw-tool-icon">⚙</span><b title="${escape(message.tool||'')}">${label(name)}</b>${risk?`<span class="cw-tag">${risk}</span>`:''}${visualState?`<span class="cw-tag">${visualState}</span>`:message.cancelled?'<span class="cw-tag">已取消</span>':''}<span class="cw-tool-step">第 ${message.step||'—'} 步</span>${expand}${copy}</div>${progress}<pre class="cw-tool-pre">${escape(output)}</pre>${visualPreview}${args}${links.length?`<div class="actions">${links.join('')}</div>`:''}</div>`
}

// cwLastToolIndex 找回占位中的工具消息，把执行结果补到同一张卡片上。
function cwLastToolIndex(name,step) {
  for (let index=chat.messages.length-1;index>=0;index--) {
    const item=chat.messages[index]
    if (item.role==='tool' && item.tool===name && item.content==='执行中…' && (!step || item.step===step)) return index
  }
  return -1
}

function cwApprovalMessage(message) {
  const name=message.tool==='project_test'?'项目测试':cwToolNames[message.tool]||message.tool||'工具调用'
  if (message.status!=='pending') {
    return `<div class="cw-tool cw-tool-off"><div class="cw-tool-head"><span class="cw-tool-icon">⚙</span><b>${label(name)}</b><span class="cw-tag">${message.status==='approved'?'已允许':'已拒绝'}</span></div></div>`
  }
  const args=typeof message.args==='string'?message.args:JSON.stringify(message.args||{},null,2)
  return `<div class="cw-tool cw-approval"><div class="cw-tool-head"><span class="cw-tool-icon">⚠</span><b>需要确认：${label(name)}</b><span class="cw-tag">需审批</span></div><p class="cw-approval-reason">${escape(message.reason||'该操作会修改本机项目')}</p><pre class="cw-tool-pre">${escape(args)}</pre><div class="actions">${button('允许','chat-approve',`data-id="${escape(String(message.approvalId))}" data-approved="true"`,'primary')}${button('拒绝','chat-approve',`data-id="${escape(String(message.approvalId))}" data-approved="false"`,'ghost')}</div>${message.hint?`<small class="muted">${escape(message.hint)}</small>`:''}</div>`
}

function cwErrorFriendly(detail) {
  if (/InvalidSubscription|subscription|quota|balance|insufficient|余额|额度|套餐/i.test(detail)) return {title:'上游模型账号不可用',hint:'账号的订阅或额度可能已过期，请到「AI 管理」检查账号与模型绑定。'}
  if (/timeout|deadline|超时/i.test(detail)) return {title:'模型响应超时',hint:'可以稍后重新提问，或换一个模型再试。'}
  return {title:'模型调用失败',hint:'请检查模型账号配置，或稍后重新提问。'}
}

function chatMessage(message,index) {
  const at=cwClock(message.at)
  if (message.role==='notice') return `<div class="cw-notice">${cwRich(message.content)}</div>`
  if (message.role==='assistant_tools') return ''
  if (message.role==='tool') return cwToolMessage(message,index)
  if (message.role==='approval') return cwApprovalMessage(message)
  if (message.role==='user') {
    // 用户消息可能只带图片（没有文字），此时不渲染空气泡。
    const text=String(message.content||'').trim()
    const body=text?`<div class="cw-bubble">${cwRich(message.content)}</div>`:''
    return `<div class="cw-msg self"><div class="cw-msg-body">${cwMessageImages(message.images)}${body}<div class="cw-msg-foot"><span class="cw-msg-time">${at}</span>${Number.isInteger(index)?`<button type="button" class="cw-msg-copy" data-action="chat-copy-msg" data-id="${index}" title="复制内容" aria-label="复制内容">⧉</button>`:''}</div></div><span class="cw-avatar cw-me">我</span></div>`
  }
  const agent=cwAgentBy(message.agent||message.name)
  // 每位 Agent 一个色相：名字、左侧色条与气泡底色一致，方便在长对话里区分谁在说。
  const tone=`cw-msg cw-c${agent.color||0}`
  const copied=chat.copiedIndex===index
  const copy=Number.isInteger(index)?`<button type="button" class="cw-msg-copy ${copied?'done':''}" data-action="chat-copy-msg" data-id="${index}" title="${copied?'已复制':'复制内容'}" aria-label="复制内容">${copied?'✓':'⧉'}</button>`:''
  if (message.error) {
    const head=`<div class="cw-msg-head"><b>${label(agent.name)}</b><span class="cw-role error">回复失败</span><span class="cw-msg-time">${at}</span></div>`
    if (message.duplicate) return `<div class="${tone}">${cwAvatar(agent)}<div class="cw-msg-body">${head}<div class="cw-bubble cw-error cw-error-compact">模型调用失败（与上一条相同）</div></div></div>`
    const friendly=cwErrorFriendly(String(message.content||''))
    return `<div class="${tone}">${cwAvatar(agent)}<div class="cw-msg-body">${head}<div class="cw-bubble cw-error"><b class="cw-error-title">${friendly.title}</b><p class="cw-error-hint">${friendly.hint}</p><details class="cw-error-detail"><summary>查看错误详情</summary><pre>${escape(String(message.content||''))}</pre></details></div><div class="cw-msg-actions"><button type="button" class="cw-retry" data-action="chat-retry">↺ 重新提问</button><button type="button" class="cw-retry" data-action="navigate" data-id="ai">去 AI 管理 →</button></div></div></div>`
  }
  return `<div class="${tone}">${cwAvatar(agent)}<div class="cw-msg-body">${headMarkup(agent,at,copy)}<div class="cw-bubble">${cwRich(message.content)}</div></div></div>`
}

// cwMessageImages 渲染消息里的图片：历史消息存的是 JSON 字符串，
// 刚发送的消息存的是数组，两种形态都要兼容。
function cwMessageImages(raw,alt='') {
  let list=[]
  if (Array.isArray(raw)) list=raw
  else if (typeof raw==='string' && raw.trim()) {
    try { const parsed=JSON.parse(raw); if (Array.isArray(parsed)) list=parsed } catch { list=[] }
  }
  const urls=list.filter((item)=>typeof item==='string' && item.startsWith('data:image/'))
  if (!urls.length) return ''
  return `<div class="cw-msg-images">${urls.map((url,index)=>`<button type="button" class="cw-msg-image" data-action="chat-image-preview" data-id="${index}" title="点击查看大图"><img src="${escape(url)}" alt="${escape(alt||`图片 ${index+1}`)}"></button>`).join('')}</div>`
}

function headMarkup(agent,at,copy) {
  return `<div class="cw-msg-head"><b>${label(agent.name)}</b><span class="cw-role">${label(agent.role)}</span><span class="cw-msg-time">${at}</span>${copy}</div>`
}

// 看板派发来的会话，标题优先取关联任务名：问题正文是一整段验收要求，
// 截前 24 字只剩「请按任务描述和验收…」，用户认不出来是哪件事。
function cwSessionTitle(session) {
  const issueID=session.workIssueId
  if (issueID) {
    const issue=(work.issues||[]).find((item)=>item.id===issueID)
    if (issue?.title) return issue.title
  }
  return session.title||'未命名会话'
}
function cwTitleFromQuestion(question) {
  const match=String(question||'').match(/(?:^|\n)\s*任务：\s*([^\n]+)/)
  return (match?.[1]||'').trim()
}

function cwSessionItem(session) {
  const title=cwSessionTitle(session)
  const members=(session.members||[]).length
  // 会话列表按「哪位专家」归类，而不是业务线 ID，用户更容易认。
  const team=session.group&&session.group!=='all'?expertOf(session.group).name:'全部专家'
  const search=[title,session.id,team,...(session.members||[])].join(' ').toLowerCase()
  const pipeline=session.mode==='pipeline'
  // 流水线会话显示「交付 · 几/几步」，群聊显示成员数，两者在列表里一眼可分。
  const stageTotal=(session.pipeline?.stages||[]).length
  const stageDone=(session.pipeline?.stages||[]).filter((stage)=>stage.status==='completed').length
  const meta=pipeline
    ? `交付${stageTotal?' · '+stageDone+'/'+stageTotal+' 步':''}`
    : (members?members+' 位成员':'群聊')
  return `<div class="cw-session ${session.id===chat.sessionId?'active':''}" data-search="${escape(search)}"><button type="button" class="cw-session-open" data-action="chat-open" data-id="${escape(session.id)}"><span class="cw-session-avatar ${pipeline?'pipe':''}">${pipeline?'◆':escape(Array.from(title)[0]||'群')}</span><span class="cw-session-info"><b>${label(title)}</b><small>${label(team)} · ${meta}${session.updated?' · '+label(cwSessionTime(session.updated)):''}</small></span></button><button type="button" class="cw-session-del" data-action="chat-delete" data-id="${escape(session.id)}" title="删除会话" aria-label="删除会话 ${escape(title)}">×</button></div>`
}

function setChatHistoryOpen(open) {
  const drawer=$('#cw-history')
  const toggle=$('#cw-history-toggle')
  if (!drawer || !toggle) return
  drawer.closest('.cw-shell').classList.toggle('cw-side-open',open)
  drawer.inert=!open
  toggle.setAttribute('aria-expanded',String(open))
  if (open) $('#cw-session-search')?.focus()
  else toggle.focus()
}

// 会话是否正在执行：后端恢复的 boot.executions 和本轮新起的执行都在 chatExecutions 里，
// 标签栏据此给非当前会话挂加载圈，切回来也能直接看到「这个会话还在跑」。
function cwSessionRunning(sessionId) {
  return [...chatExecutions.values()].some((job)=>job.sessionId===sessionId && job.status==='running')
}

// 会话标签：执行中的标签左侧换成加载圈并带「执行中」角标，比只靠下划线更容易区分；
// 当前标签再叠一层加粗下划线，扫一眼就能分清「正在跑的」和「正在看的」。
function cwSessionTabs() {
  const sessions=(chat.sessions||[]).filter((session)=>!session.conversationId).sort((a,b)=>String(b.updated||b.created||'').localeCompare(String(a.updated||a.created||'')))
  return sessions.map((session)=>{
    const title=cwSessionTitle(session)
    const active=session.id===chat.sessionId
    const running=cwSessionRunning(session.id)
    return `<div class="cw-tab ${active?'active':''} ${running?'running':''}"><button type="button" class="cw-tab-open" data-action="chat-open" data-id="${escape(session.id)}" title="${escape(title)}${running?' · 正在执行':''}">${running?'<span class="cw-tab-spin" role="status" aria-label="正在执行"></span>':`<span>${session.mode==='pipeline'?'◆':'✳'}</span>`}<b>${label(title)}</b>${running?'<em class="cw-tab-badge">执行中</em>':''}</button><button type="button" class="cw-tab-close" data-action="chat-delete" data-id="${escape(session.id)}" title="关闭会话" aria-label="关闭会话 ${escape(title)}">×</button></div>`
  }).join('')
}

function cwSessionList() {
  const sorted=chat.sessions.filter((session)=>!session.conversationId).sort((a,b)=>String(b.updated||b.created||'').localeCompare(String(a.updated||a.created||'')))
  const start=new Date(); start.setHours(0,0,0,0)
  const buckets=[['今天',[]],['昨天',[]],['近 7 天',[]],['更早',[]]]
  for (const session of sorted) {
    const time=new Date(session.updated||session.created||Date.now()).getTime()
    const bucket=time>=start.getTime()?0:time>=start.getTime()-86400000?1:time>=start.getTime()-6*86400000?2:3
    buckets[bucket][1].push(session)
  }
  const groups=buckets.filter(([,items])=>items.length).map(([title,items])=>`<section class="cw-session-group"><p><span>${title}</span><span>${items.length}</span></p>${items.map(cwSessionItem).join('')}</section>`).join('')
  return `${groups||'<p class="cw-session-empty">还没有会话<br><small>发送第一条消息即可创建</small></p>'}<p class="cw-session-empty" id="cw-session-empty" hidden>没有匹配的会话</p>`
}

function cwQuickMenu() {
  return `<div class="cw-quick-menu" id="cw-quick-menu" role="menu">${cwQuickPrompts.map(([title,desc])=>`<button type="button" class="cw-quick-option" role="menuitem" data-action="chat-quick-fill" data-id="${escape(title)}"><b>${label(title)}</b><small>${label(desc)}</small></button>`).join('')}</div>`
}

// 「＋」菜单：把散落在各处的入口收进一个列表，和输入区共用一套弹层样式。
function cwAddMenu() {
  const items = [

    ['add-shot','camera','截图提问','粘贴剪贴板截图直接提问','chat-add-shot'],
    ['add-mode','layers','常用问法','从内置示例里挑一条改成自己的需求','chat-quick-toggle'],
    ['add-skill','sparkles','技能','勾选本次要额外遵循的规范','chat-skills-toggle'],
    ['add-conn','link','连接器','选择可用的外部工具与数据源','chat-add-conn'],
  ]
  return `<div class="cw-add-menu" id="cw-add-menu" role="menu" aria-label="更多操作">${items.map(([id,icon,title,desc,action])=>
    `<button type="button" class="cw-add-item" role="menuitem" data-action="${action}" data-id="${id}"><span class="cw-add-item-icon">${ico(icon,15)}</span><span class="cw-add-item-copy"><b>${title}</b><small>${desc}</small></span><i class="cw-add-item-arrow">›</i></button>`
  ).join('')}</div>`
}

// 分组菜单：会话归属到哪个本地项目目录。选中后本次交付的读写都被限定在该目录内。
function cwGroupMenu() {
  const list = localWorkspaces()
  const current = list.find((item)=>item.id===chat.workspaceId)
  const options = list.length
    ? list.map((item)=>`<button type="button" class="cw-group-item ${item.id===chat.workspaceId?'active':''}" role="menuitemradio" aria-checked="${item.id===chat.workspaceId?'true':'false'}" data-action="chat-group-pick" data-id="${escape(item.id)}"><span class="cw-group-icon">${ico('folder',14)}</span><span class="cw-group-copy"><b>${escape(item.name)}</b><small>${escape(item.aliases?.[0]||item.test||'本地项目')}</small></span><span class="cw-group-check">${item.id===chat.workspaceId?'✓':''}</span></button>`).join('')
    : `<p class="cw-group-empty">${label(db.localWorkspaceError || '还没有可用的本机项目。')}</p>`
  return `<div class="cw-group-menu" id="cw-group-menu" role="menu" aria-label="选择项目">
    <div class="cw-group-head">${ico('folder',13)}<b>选择项目</b><small>${current?escape(current.name):'未指定'}</small></div>
    <div class="cw-group-list">${options}${current?'<button type="button" class="cw-group-item" role="menuitem" data-action="chat-group-pick">清除项目选择</button>':''}</div>
    ${!db.demo&&can('work:create')?`<div class="cw-group-foot"><button type="button" data-action="chat-group-browse">${ico('folder',13)} 选择本地文件夹</button></div>`:''}
  </div>`
}

// 权限菜单：说明当前权限档位的作用范围，并提供「允许完整访问」的开关。
// 注意：开关只能收敛到用户自身权限以内，不会突破平台授予的上限。
function cwPermMenu() {
  const full = chat.perm==='full'
  return `<div class="cw-perm-menu" id="cw-perm-menu" role="dialog" aria-label="权限设置">
    <p class="cw-perm-note">${full
      ? '当前允许完整访问：本次交付可直接读写所选目录，不再逐次确认。请仅在可信项目中使用。'
      : '当前为默认权限，所有操作都会在安全沙箱约束内进行，超出范围会请求你的允许。'}</p>
    <button type="button" class="cw-perm-toggle ${full?'on':''}" data-action="chat-perm-toggle" role="switch" aria-checked="${full?'true':'false'}">
      <span>${full?'允许完整访问':'允许完整访问'}</span>
      <i class="cw-switch" aria-hidden="true"></i>
    </button>
  </div>`
}

function cwExpertUnavailable() {
  if (!cwWorkIssueID()) {
    if (chat.mode==='local') return '本地研发使用预设流程。'
    if (chat.workflowId) return '本次按所选工作流的 Agent 节点执行。'
  }
  // 本机执行器不再禁用业务线选择：所选协作对象会作为上下文随任务一起交给 CLI。
  return ''
}

function cwExpertChip() {
  const unavailable=cwExpertUnavailable()
  const selected=!unavailable && chat.group && chat.group!=='all' ? expertOf(chat.group) : null
  return `<div class="cw-expert-wrap"><button type="button" class="cw-agent-chip" data-action="chat-expert-toggle" aria-expanded="${chat.expertOpen?'true':'false'}" title="${escape(unavailable||'Agent 协作设置')}"><span class="cw-agent-avatar">${ico(expertIcon(selected),14)}</span><b>${escape(selected?.name||'Agent')}</b><i aria-hidden="true">▾</i></button>${chat.expertOpen?(unavailable?`<div class="cw-expert-menu"><p class="cw-expert-empty">${escape(unavailable)}</p></div>`:cwExpertMenu()):''}</div>`
}

function cwExpertMenu() {
  const teams=chatTeamCatalog().filter((item)=>item.agentCount>0).map((team)=>({...team,count:`${team.agentCount} 个 Agent`}))
  const squads=can('work:view') ? (work.squads||[]) : []
  const packs=capabilityPacks
  const current = chat.group && chat.group!=='all' ? chat.group : ''
  const option=(item)=>{
    const active=current===item.id
    return `<button type="button" class="cw-expert-option ${active?'active':''}" role="menuitemradio" aria-checked="${active?'true':'false'}" data-action="chat-expert" data-id="${escape(item.id)}">
      <span class="cw-expert-option-avatar" aria-hidden="true">${ico(item.icon||'users',15)}</span>
      <span class="cw-expert-option-copy"><b>${escape(item.name)}${item.count?` · ${item.count}`:''}</b><small>${escape(item.description||'')}</small></span>
      <span class="cw-expert-option-check">${active?'✓':''}</span>
    </button>`
  }
  const section=(title,items)=>items.length?`<div class="cw-expert-section"><p>${escape(title)}</p>${items.map(option).join('')}</div>`:''
  const task=chat.mode==='workflow' && !cwWorkIssueID()
  return `<div class="cw-expert-menu" id="cw-expert-menu" role="menu" aria-label="Agent 协作设置">
    <div class="cw-expert-section">${option({id:'',name:'自动选择',icon:'sparkles',description:'由平台按任务选择合适的 Agent'})}</div>
    ${section(task?'执行团队（按业务线）':'优先咨询的业务线',teams)}
    ${section('参考小队分工',squads.map((squad)=>({id:`squad:${squad.id}`,name:squad.name,icon:'users',count:`${(squad.members||[]).length} 人`,description:squad.purpose||'参考成员分工'})))}
    ${section('参考能力包',packs.map((pack)=>({id:`pack:${pack.id}`,name:pack.name,icon:pack.icon||'package',description:pack.description||''})))}
  </div>`
}

// 技能菜单：多选，只影响本次对话的提示词；不选即跟随「AI 管理 → 助手设置」的默认启用项。
function cwSkillsMenu() {
  const skills = assistantSkillList()
  const chosen = chat.skills instanceof Set ? chat.skills : new Set()
  if (!skills.length) {
    return `<div class="cw-skills-menu" id="cw-skills-menu"><div class="cw-skills-head"><b>Skills</b><small>还没有可用的技能</small></div><p class="cw-skills-empty">到「AI 管理 → 助手设置」里添加技能后，就能在提问时单独启用。<button type="button" class="cw-skills-link" data-action="navigate" data-id="ai">去添加 →</button></p></div>`
  }
  const groups = [...new Set(skills.map((skill)=>skill.group||'自定义'))]
  return `<div class="cw-skills-menu" id="cw-skills-menu"><div class="cw-skills-head"><b>Skills</b><small>勾选后对本会话生效</small></div>${groups.map((group)=>`<section class="cw-skills-group"><p><span>${escape(group)}</span><span>${skills.filter((skill)=>(skill.group||'自定义')===group).length}</span></p>${skills.filter((skill)=>(skill.group||'自定义')===group).map((skill)=>{
    const on = chosen.has(skill.id)
    return `<button type="button" class="cw-skills-option ${on?'active':''}" role="menuitemcheckbox" aria-checked="${on?'true':'false'}" data-action="chat-skill-toggle" data-id="${escape(skill.id)}"><span class="cw-skills-check">${on?'✓':''}</span><span class="cw-skills-copy"><b>${escape(skill.name)}${skill.enabled?'':'（已停用）'}</b><small>${escape(skill.description||'')}</small></span></button>`
  }).join('')}</section>`).join('')}${chosen.size?`<div class="cw-skills-foot"><span>已选 ${chosen.size} 项</span><button type="button" data-action="chat-skill-clear">清空</button></div>`:''}</div>`
}

// ---------- 协作对象 ----------
// 完全从真实配置派生，不再写死固定的专家 persona 卡片。
// 业务线（agent-line/agent-team）是后端唯一认可的协作组 ID：chat.group 下发后由
// 服务端校验该配置可见、且确实挂了 Agent；所以这里只列真的有 Agent 的业务线。
function chatTeamCatalog() {
  const agents=configList('agent')
  return allAgentTeams(agents).map((team,index)=>{
    const members=agents.filter((agent)=>agentTeamOf(agent)===team.id)
    const capabilities=agentCapabilitiesForTeam(team.id,agents).filter((item)=>item.id!=='general')
    return {
      id:team.id,
      name:team.name||team.id,
      icon:team.icon||['workflow','box','sparkles','users'][index%4],
      description:team.description||'',
      skills:capabilities.map((item)=>item.name),
      agentCount:members.length,
    }
  })
}

// 兼容旧调用名：会话列表、chip 标题仍按业务线名回显。
const chatExpertCatalog = chatTeamCatalog
const expertUnset = {id:'all',name:'全部业务线',icon:'sparkles',tagline:'由助手按任务自行选择合适的 Agent',skills:[],agentCount:0}
function expertOf(id) {
  if (!id || id==='all') return expertUnset
  if (id.startsWith('squad:')) {
    const squad=(work.squads||[]).find((item)=>item.id===id.slice(6))
    return squad?{id,name:squad.name,icon:'users',tagline:squad.purpose||'小队协作',skills:[],agentCount:(squad.members||[]).length}:{id,name:id.slice(6),icon:'users',tagline:'小队',skills:[],agentCount:0}
  }
  if (id.startsWith('pack:')) {
    const pack=capabilityPacks.find((item)=>item.id===id.slice(5))
    return pack?{id,name:pack.name,icon:pack.icon||'package',tagline:pack.description||'能力包',skills:[],agentCount:0}:{id,name:id.slice(5),icon:'package',tagline:'能力包',skills:[],agentCount:0}
  }
  return chatTeamCatalog().find((item)=>item.id===id) || {id,name:id,icon:'users',tagline:'',skills:[],agentCount:0}
}
const expertIcon = (expert) => expert?.icon || 'sparkles'

// 下发到后端的业务线 ID：小队/能力包是本机前缀，后端只认 agent-line/agent-team，
// 前缀项一律回落为空（= 由助手按任务自行选 Agent），避免后端 DisallowUnknownFields 报错。
function cwExpertGroup() {
  const group=chat.group && chat.group!=='all' ? chat.group : ''
  return group.startsWith('squad:') || group.startsWith('pack:') ? '' : group
}

// 把选中的小队/能力包作为一行上下文注入问题：后端无需新字段也能让助手按所选协作对象作答。
function cwExpertContext() {
  const group=chat.group && chat.group!=='all' ? chat.group : ''
  if (group.startsWith('squad:')) {
    const squad=(work.squads||[]).find((item)=>item.id===group.slice(6))
    if (!squad) return ''
    const members=(squad.members||[]).map((id)=>work.executors?.find((item)=>item.id===id)?.name||id)
    return `【本次协作小队：${squad.name}${squad.purpose?`（${squad.purpose}）`:''}；leader：${work.executors?.find((item)=>item.id===squad.leader)?.name||squad.leader||'—'}；成员：${members.join('、')||'—'}。请优先按该小队的分工与能力组织协作。】`
  }
  if (group.startsWith('pack:')) {
    const pack=capabilityPacks.find((item)=>item.id===group.slice(5))
    if (!pack) return ''
    const skills=(pack.skills||[]).map((id)=>skillLibrary.find((item)=>item.id===id)?.name||id)
    return `【本次启用能力包：${pack.name}${pack.description?`（${pack.description}）`:''}；包含能力：${skills.join('、')||'—'}。请优先运用这些能力完成任务。】`
  }
  // 普通业务线走后端 group 字段；本机执行器链路不传该字段，改成文本上下文注入。
  const team=chatTeamCatalog().find((item)=>item.id===group)
  if (team) {
    return `【本次优先协作业务线：${team.name}${team.description?`（${team.description}）`:''}；可用 Agent ${team.agentCount} 个${team.skills?.length?`，能力：${team.skills.join('、')}`:''}。请优先由该业务线的 Agent 承担相应工作。】`
  }
  return ''
}

// 流水线阶段由业务线子能力派生，与后端 BuildPipelineStages 保持同一套规则。
const pipelineStatusMeta = {
  pending:  {label:'待开始', pill:'pending'},
  running:  {label:'进行中', pill:'running'},
  completed:{label:'已完成', pill:'completed'},
  failed:   {label:'失败',   pill:'failed'},
  // 用户停止任务 / 连接断开导致的中止，与「失败」区分开。
  cancelled:{label:'已中止', pill:'pending'},
  skipped:  {label:'已跳过', pill:'skipped'},
}

// 开始页：空会话首屏只列三种起步方式与一个大幅吉祥物。
// 示例仅用于展示，不写入输入框。
const cwStartExamples = [
  '快速 MVP 原型开发',
  'Figma 设计稿转可维护源码',
  '0 后端经验开发动态网站',
]

// 大幅吉祥物：窝在豆袋里看平板的小猫，上方撒一圈彩带。
const cwWelcomeMascot = `<svg class="cw-start-mascot-art" viewBox="0 0 220 190" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
  <defs>
    <linearGradient id="cwBean" x1="0" y1="0" x2="0.25" y2="1"><stop offset="0" stop-color="#6098f0"/><stop offset=".55" stop-color="#315fa9"/><stop offset="1" stop-color="#17346e"/></linearGradient>
    <linearGradient id="cwBeanHi" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#a9c9fa" stop-opacity=".7"/><stop offset="1" stop-color="#a9c9fa" stop-opacity="0"/></linearGradient>
    <linearGradient id="cwFur" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#f4f6fa"/><stop offset="1" stop-color="#b6c0d0"/></linearGradient>
  </defs>
  <ellipse cx="112" cy="184" rx="72" ry="6" fill="#000" opacity=".18"/>
  <g class="cw-start-confetti">
    <path d="M150 28 l6 -4 3 7 -6 4z" fill="#ff4d6d"/>
    <circle cx="178" cy="20" r="3.5" fill="#ffd43b"/>
    <path d="M196 40 l7 5 -5 6 -7 -5z" fill="#22c55e"/>
    <path d="M132 18 l3 -6 6 3 -3 6z" fill="#8b5cf6"/>
    <circle cx="164" cy="10" r="2.5" fill="#06b6d4"/>
    <path d="M208 18 l2 -6 6 2 -2 6z" fill="#f97316"/>
  </g>
  <path d="M52 152 C42 122 62 96 110 94 C158 92 184 118 176 152 C168 180 60 180 52 152 Z" fill="url(#cwBean)"/>
  <path d="M64 152 C72 134 96 126 110 126 C130 126 156 134 164 152" fill="none" stroke="#12306a" stroke-opacity=".45" stroke-width="2"/>
  <ellipse cx="88" cy="120" rx="26" ry="12" fill="url(#cwBeanHi)" transform="rotate(-20 88 120)"/>
  <path d="M92 138 C84 112 92 88 110 88 C128 88 136 112 128 138 C124 148 96 148 92 138 Z" fill="url(#cwFur)"/>
  <circle cx="110" cy="92" r="24" fill="url(#cwFur)"/>
  <path d="M92 80 L90 58 L107 73 Z" fill="#c7d0dd"/>
  <path d="M128 80 L130 58 L113 73 Z" fill="#c7d0dd"/>
  <path d="M95 76 L94 66 L102 73 Z" fill="#f2a9b8"/>
  <path d="M125 76 L126 66 L118 73 Z" fill="#f2a9b8"/>
  <path d="M97 91 q5 -5 10 0" fill="none" stroke="#4b5563" stroke-width="2" stroke-linecap="round"/>
  <path d="M113 91 q5 -5 10 0" fill="none" stroke="#4b5563" stroke-width="2" stroke-linecap="round"/>
  <path d="M107 99 l6 0 -3 4 z" fill="#f2a9b8"/>
  <path d="M110 104 q-3 4 -6 1 M110 104 q3 4 6 1" fill="none" stroke="#6b7280" stroke-width="1.4" stroke-linecap="round"/>
  <rect x="95" y="118" width="30" height="18" rx="2" fill="#26344d" transform="rotate(-8 110 127)"/>
  <rect x="98" y="121" width="24" height="12" rx="1" fill="#8bd3f8" transform="rotate(-8 110 127)"/>
  <circle cx="96" cy="129" r="5" fill="#eceff5"/>
  <circle cx="124" cy="125" r="5" fill="#eceff5"/>
  <path d="M52 152 C58 140 82 136 110 136 C138 136 170 140 176 152 C168 180 60 180 52 152 Z" fill="url(#cwBean)"/>
</svg>`

function cwPipelineWelcome() {
  return `<div class="cw-start">
    <p class="cw-start-lead">想做点什么？下面是几个常见起点</p>
    <ul class="cw-start-examples">${cwStartExamples.map((title)=>`<li>${escape(title)}</li>`).join('')}</ul>
    <div class="cw-start-mascot">${cwWelcomeMascot}</div>
  </div>`
}

// 工作模式：决定这条消息是「只聊天」「走专家流水线」还是「交给本机项目执行」。
const cwChatModes = [
  {id:'chat', name:'对话', icon:'message', action:'发送', desc:'直接对话；选中项目后助手可读写文件、执行脚本'},
  {id:'workflow', name:'发起任务', icon:'play', action:'发起任务', desc:'按专家流水线分步产出，过程与产物留痕'},
  {id:'local', name:'本地研发', icon:'terminal', action:'开始本地研发', desc:'在本机项目里改代码、跑测试并归档补丁'},
]

function cwChatMode() {
  const mode=cwWorkIssueID()?'chat':chat.mode
  return cwChatModes.find((item)=>item.id===mode) || cwChatModes[0]
}

// 本地研发要有登记项目 + 创建任务权限；其它模式始终可用（无专家时按钮自己会禁用）。
function cwChatModeEnabled(mode) {
  if (!mode) return false
  if (mode.id==='local') return Boolean(localDevelopmentButton())
  return true
}

function cwChatModeMenu() {
  const current=cwChatMode()
  return `<div class="cw-mode-menu" role="menu" aria-label="工作模式">
    <div class="cw-mode-head"><b>工作模式</b><small>决定这条消息怎么处理</small></div>
    ${cwChatModes.map((mode)=>{
      const enabled=cwChatModeEnabled(mode)
      return `<button type="button" class="cw-mode-item ${mode.id===current.id?'is-current':''}" role="menuitemradio" aria-checked="${mode.id===current.id?'true':'false'}" data-action="chat-mode-pick" data-id="${mode.id}">
        <span class="cw-mode-item-icon">${ico(mode.icon,15)}</span>
        <span class="cw-mode-item-copy"><b>${label(mode.name)}</b><small>${escape(enabled?mode.desc:'先在「研发机」登记本机项目')}</small></span>
        <span class="cw-mode-item-mark">${mode.id===current.id?ico('check',13):''}</span>
      </button>`
    }).join('')}
  </div>`
}

function cwSubmitButton({ready, noAgents, execution, running}) {
  if (running) {
    const stopping=execution?.stopping||chat.controller?.signal.aborted
    const action=execution?'chat-execution-stop':'chat-stop'
    const name=stopping?'正在停止':execution||chat.busy?'停止执行':'停止生成'
    return `<button type="button" class="cw-send cw-stop" data-action="${action}" ${execution?`data-id="${escape(execution.id)}"`:''} title="${name}" aria-label="${name}" ${stopping||(!execution&&!chat.controller)?'disabled':''}><span class="cw-stop-square" aria-hidden="true"></span></button>`
  }
  const mode = cwChatMode()
  if (mode.id==='chat') {
    return `<button type="submit" class="cw-send" id="cw-send-btn" title="发送消息" aria-label="发送消息" ${ready?'':'disabled'}>↑</button>`
  }
  const blocked = mode.id==='workflow' && noAgents
  return `<button type="submit" class="button primary cw-task-send" id="cw-send-btn" title="${escape(blocked?'当前业务线没有可用专家':mode.desc)}" ${ready&&!blocked?'':'disabled'} ${blocked?'data-unavailable="true"':''}>${ico('play',13)} ${mode.action}</button>`
}

// 工作台底部配置（专家 / 项目 / 权限）统一落 localStorage：
// 刷新页面或再次进入工作台时沿用上次选择，不再每次重置成默认值。
const CW_CONFIG_KEYS = { group:'openiter-chat-team', workspace:'openiter-chat-workspace', perm:'openiter-chat-perm', mode:'openiter-chat-mode', executor:'openiter-chat-executor', model:'openiter-chat-model', workflow:'openiter-chat-workflow' }
// 每个会话各自记住自己的设置：模型、执行器、权限、模式、项目、专家。
// 只用一个全局 key 会让新会话沿用上一个会话的选择，用户会看到「每个会话这里的设置都不一样」。
// 约定：有 sessionId 时存到该会话名下；没有会话（草稿）时存到 DRAFT 名下，
// 发送生成会话后迁到会话名下，保证草稿期改的设置也能跟随第一条消息落地。
const CW_SESSION_CFG_PREFIX = 'openiter-chat-cfg:'
const CW_SESSION_CFG_DRAFT = CW_SESSION_CFG_PREFIX + '__draft__'
function cwSessionConfigKey(sessionId) {
  return CW_SESSION_CFG_PREFIX + (sessionId || '__draft__')
}
function cwReadSessionConfig(sessionId) {
  try {
    const raw = localStorage.getItem(cwSessionConfigKey(sessionId))
    return raw ? JSON.parse(raw) : null
  } catch { return null }
}
// 快照当前内存里的会话设置，供保存/迁移复用。
function cwSnapshotConfig() {
  return {
    group: chat.group || '',
    mode: chat.mode || 'chat',
    executor: chat.executor || 'builtin',
    model: chat.model || '',
    workflow: chat.workflowId || '',
    perm: chat.perm === 'sandbox' ? 'sandbox' : 'full',
    workspaceId: chat.workspaceId || '',
    skills: [...(chat.skills || [])],
  }
}
function cwSaveSessionConfig(sessionId) {
  try { localStorage.setItem(cwSessionConfigKey(sessionId), JSON.stringify(cwSnapshotConfig())) } catch { }
}
// 把某个会话的设置应用到内存；缺失字段回落默认值，避免串到别的会话。
// 权限缺省为完整访问（与新建会话默认一致），显式存过 sandbox 的会话仍恢复为沙箱。
function cwApplySessionConfig(cfg) {
  const next = cfg || {}
  chat.group = next.group || ''
  chat.mode = next.mode || 'chat'
  chat.executor = next.executor || 'builtin'
  chat.workflowId = next.workflow || ''
  chat.model = next.model || ''
  chat.perm = next.perm === 'sandbox' ? 'sandbox' : 'full'
  chat.workspaceId = next.workspaceId || ''
  chat.skills = new Set(Array.isArray(next.skills) ? next.skills : [])
}
function cwRememberConfig(name, value) {
  const key = CW_CONFIG_KEYS[name]
  if (key) {
    if (value) localStorage.setItem(key, value)
    else localStorage.removeItem(key)
  }
  // 同时把当前设置写回当前会话，切换回来时按会话恢复。
  cwSaveSessionConfig(chat.sessionId)
}

function cwRememberSession(session) {
  chat.sessions=[session,...chat.sessions.filter((item)=>item.id!==session.id)]
  // 会话信息更新完顺手重画标签，避免接收执行任务的标题要等下一次整页渲染才出现。
  refreshChatTabs()
}

// 运行中阶段的实时增量：模型边生成边推 stage_delta，界面跟着长出来。
function cwLiveStage(taskId,stage) {
  const live=chat.liveStage
  if (!live || live.taskId!==taskId || live.id!==stage.id || stage.status!=='running') return {text:'',wait:0}
  return {text:live.text||'',wait:live.wait||0}
}

// 阶段产物：错误、已产出文档、实时增量、等待心跳按优先级渲染。
function cwStageOutput(taskId,stage,emptyText) {
  const live=cwLiveStage(taskId,stage)
  const body=stage.output||live.text
  const parts=[]
  if (stage.error) parts.push(`<p class="callout error">${label(stage.error)}</p>`)
  if (body) parts.push(`<div class="run-output">${cwRich(body)}</div>`)
  if (!stage.error && !body) {
    const waiting=live.wait>0?`，已等待 ${live.wait} 秒`:''
    const text=stage.status==='running'?`正在生成…${waiting}`:emptyText
    parts.push(`<p class="muted"${stage.status==='running'?' role="status"':''}>${text}</p>`)
  } else if (!stage.error && live.text) {
    parts.push('<p class="muted" role="status">正在生成…</p>')
  }
  return parts.join('')
}

function cwTaskStage(task, stage, active) {
  const editing=chat.pipelineEdit?.taskId===task.id && chat.pipelineEdit.stageId===stage.id
  const body=stage.output||cwLiveStage(task.id,stage).text
  const actions=body?`<div class="actions">${button('复制','pipeline-copy',`data-id="${escape(stage.id)}"`,'ghost')}${stage.status==='completed'&&!active?button('修改','pipeline-edit',`data-id="${escape(stage.id)}"`,'ghost'):''}</div>`:''
  const result=editing
    ? `<form id="pipeline-edit-form" data-task="${escape(task.id)}" data-stage="${escape(stage.id)}"><textarea name="output" aria-label="修改结果" required>${escape(chat.pipelineEdit.output)}</textarea><div class="actions"><button type="submit" class="button primary">保存</button>${button('取消','pipeline-edit-cancel','','ghost')}</div></form>`
    : cwStageOutput(task.id,stage,'当前没有产物。')+actions
  return `<details data-stage="${escape(stage.id)}" ${editing||stage.status==='running'?'open':''} ${stage.status==='running'?'data-stage-running':''}><summary>${label(stage.name)} <span>${label(pipelineStatusMeta[stage.status]?.label || stage.status)}</span></summary><div>${result}</div></details>`
}

function cwTaskStatus(task) {
  if (chat.busy && task.id===chat.activeTask) return {label:'运行中',pill:'running'}
  if (task.pipeline?.stages?.some((stage)=>stage.status==='failed')) return pipelineStatusMeta.failed
  if (task.pipeline?.stages?.some((stage)=>stage.status==='cancelled')) return pipelineStatusMeta.cancelled
  if (task.pipeline?.status==='running') return {label:'已中断',pill:'pending'}
  if (task.pipeline?.status==='waiting') return {label:'等待继续',pill:'pending'}
  return pipelineStatusMeta[task.pipeline?.status] || pipelineStatusMeta.pending
}

function cwTaskFlowMarkup(task, selected='') {
  const stages=task.pipeline?.stages || []
  const stage=stages.find((item)=>item.id===selected) || stages.find((item)=>item.status==='running') || stages.find((item)=>item.status==='failed') || stages.findLast((item)=>item.status==='completed') || stages[0]
  const stageStatus=(item)=>item.status==='running' && cwTaskStatus(task).pill!=='running' ? {label:'已中断',pill:'pending'} : (pipelineStatusMeta[item.status] || pipelineStatusMeta.pending)
  return `<section class="cw-task-flow" data-task="${escape(task.id)}" data-stage="${escape(stage?.id || '')}">
    <div class="cw-task-flow-head"><b>${label(task.title)}</b><span class="pill ${cwTaskStatus(task).pill}">${cwTaskStatus(task).label}</span></div>
    <div class="cw-task-flow-layout">
      <div class="cw-task-flow-canvas" tabindex="0" aria-label="任务步骤流程图"><ol>${stages.map((item)=>`<li><button type="button" data-action="task-flow-stage" data-id="${escape(item.id)}" aria-pressed="${item.id===stage?.id}"><b>${label(item.name)}</b><span class="pill ${stageStatus(item).pill}">${stageStatus(item).label}</span></button></li>`).join('')}</ol></div>
      <section class="cw-task-flow-output" aria-label="节点详情" aria-live="polite">
        ${stage?`<div class="cw-task-flow-head"><h3>${label(stage.name)}</h3><span class="pill ${stageStatus(stage).pill}">${stageStatus(stage).label}</span></div>${cwStageOutput(task.id,stage,'此步骤暂时没有输出。')}`:'<p class="muted">此任务暂时没有步骤。</p>'}
      </section>
    </div>
  </section>`
}

function refreshTaskFlow(selected) {
  const flow=modal.open && modal.querySelector('.cw-task-flow')
  if (!flow) return
  const task=chat.sessions.find((item)=>item.id===flow.dataset.task)
  if (!task) return
  const canvas=flow.querySelector('.cw-task-flow-canvas')
  const scroll=canvas.scrollLeft
  const focus=canvas.contains(document.activeElement)
  const template=document.createElement('template')
  template.innerHTML=cwTaskFlowMarkup(task,selected ?? flow.dataset.stage)
  patchChatNode(flow,template.content.firstElementChild)
  const next=modal.querySelector('.cw-task-flow-canvas')
  next.scrollLeft=scroll
  if (focus && selected) next.querySelector('[aria-pressed="true"]')?.focus({preventScroll:true})
}

function cwTaskCard(task) {
  const stages=task.pipeline?.stages || []
  const done=stages.filter((stage)=>stage.status==='completed').length
  const current=stages.find((stage)=>stage.status==='running')
  const active=chat.busy && task.id===chat.activeTask
  const status=cwTaskStatus(task)
  return `<details class="cw-task-card cw-activity" data-task="${escape(task.id)}" ${active?'open':''}>
    <summary><span class="cw-task-icon">${ico('workflow',15)}</span><span class="cw-task-title"><b>${label(task.title)}</b><small>${current&&active?`${label(current.name)} · `:''}${done}/${stages.length} 步完成</small></span><span class="pill ${status.pill}">${status.label}</span>${ico('chevron-down',14)}</summary>
    <div class="cw-task-details">${stages.map((stage)=>cwTaskStage(task,stage,active)).join('')}
    ${stages.length?button('查看流程','task-flow',`data-id="${escape(task.id)}"`,'ghost'):''}
    ${active?button('停止任务','chat-stop','','ghost'):''}
    ${!chat.busy&&task.pipeline?.status==='waiting'?button('继续任务','pipeline-run',`data-id="${escape(task.id)}"`,'ghost'):''}
    ${!active&&done&&can('work:create')?button('转成看板任务','chat-to-deliver',`data-id="${escape(task.id)}"`,'ghost'):''}</div>
  </details>`
}

const executionToolNames = {read:'读取文件',write:'写入文件',edit:'编辑文件',bash:'执行命令',grep:'搜索内容',glob:'查找文件',command_execution:'执行命令',file_change:'修改文件',mcp_tool_call:'调用工具',web_search:'搜索网页'}

// 把 unified diff 渲染成 git 风格行级高亮：文件头灰、hunk 头蓝、新增绿、删除红。
function cwDiffHtml(text) {
  return String(text||'').split('\n').map((line)=>{
    let cls=''
    if (/^(diff --git |diff --file |index |new file|deleted file|similarity |rename |old mode|new mode)/.test(line)) cls='d-head'
    else if (line.startsWith('@@')) cls='d-hunk'
    else if (line.startsWith('+++')||line.startsWith('---')) cls='d-meta'
    else if (line.startsWith('+')) cls='d-add'
    else if (line.startsWith('-')) cls='d-del'
    return cls?`<span class="${cls}">${escape(line)}</span>`:escape(line)
  }).join('\n')
}

function cwExecutionDiffFiles(diff) {
  const files=new Map()
  for (const entry of Array.isArray(diff.files)?diff.files:[]) {
    const match=String(entry).match(/^(\?\?|[A-Z ]{1,2})\s+(.+)$/)
    if (!match) continue
    const status=match[1].trim()||'M'
    files.set(match[2],{path:match[2],status,patch:'',added:0,deleted:0})
  }
  for (const chunk of String(diff.patch||'').split(/(?=^diff --(?:git|file) )/m)) {
    if (!chunk.trim()) continue
    const header=chunk.match(/^diff --(?:git|file) a\/.+ b\/(.+)$/m)
    if (!header) continue
    const path=header[1].trim()
    const file=files.get(path)||{path,status:'M',patch:'',added:0,deleted:0}
    file.patch+=chunk
    for (const line of chunk.split('\n')) {
      if (line.startsWith('+++')||line.startsWith('---')) continue
      if (line.startsWith('+')) file.added++
      else if (line.startsWith('-')) file.deleted++
    }
    files.set(path,file)
  }
  return [...files.values()]
}

function cwTokenText(value) {
  const n=Number(value)||0
  if (n>=10000) return (n/10000).toFixed(n>=100000?0:1)+'万'
  return n.toLocaleString('zh-CN')
}

function cwDurationText(ms) {
  const n=Number(ms)||0
  if (!n) return '—'
  const seconds=Math.max(1,Math.round(n/1000))
  const minutes=Math.floor(seconds/60)
  return minutes?`${minutes}m ${String(seconds%60).padStart(2,'0')}s`:`${seconds}s`
}

// 上下文用量：已用 token + 窗口大小 → 「19.8% · 190.6K / 960.0K 上下文已使用」。
// 拿不到窗口时只显示已用量；两者都没有返回空串（不显示）。
function cwContextText(value) {
  const used=Number(value?.contextTokens)||0
  const window=Number(value?.contextWindow)||0
  if (!used && !window) return ''
  const fmt=(n)=>n>=1000?(n/1000).toFixed(1)+'K':String(n)
  if (!used) return `${fmt(window)} 上下文窗口`
  if (!window) return `${fmt(used)} 上下文已使用`
  const percent=(used/window*100).toFixed(1)
  return `${percent}% · ${fmt(used)} / ${fmt(window)} 上下文已使用`
}

function cwExecutionToolbar(execution) {
  const index=execution.index
  const usage=execution.usage||{}
  const copy=`<button type="button" class="cw-msg-copy" data-action="chat-copy-msg" data-id="${Number.isInteger(index)?index:''}" title="复制结果" aria-label="复制结果">${chat.copiedIndex===index?'✓':'⧉'}</button>`
  const like=`<button type="button" class="cw-feedback-btn ${execution.feedback==='like'?'on':''}" data-action="chat-feedback" data-id="${Number.isInteger(index)?index:''}" data-value="like" title="有帮助" aria-label="有帮助">${ico('thumbs-up',15)}</button>`
  const dislike=`<button type="button" class="cw-feedback-btn ${execution.feedback==='dislike'?'on':''}" data-action="chat-feedback" data-id="${Number.isInteger(index)?index:''}" data-value="dislike" title="没帮助" aria-label="没帮助">${ico('thumbs-down',15)}</button>`
  const moreOpen=chat.execMoreIndex===index
  const more=`<span class="cw-more-wrap"><button type="button" class="cw-feedback-btn" data-action="chat-exec-more" data-id="${Number.isInteger(index)?index:''}" title="更多" aria-label="更多">···</button>${moreOpen?`<div class="cw-more-menu" role="menu">
    <button type="button" role="menuitem" data-action="chat-msg-delete" data-id="${Number.isInteger(index)?index:''}">删除</button>
    <button type="button" role="menuitem" data-action="chat-msg-feedback" data-id="${Number.isInteger(index)?index:''}">反馈</button>
    <button type="button" role="menuitem" data-action="chat-msg-stats" data-id="${Number.isInteger(index)?index:''}">回复统计</button>
    <button type="button" role="menuitem" data-action="chat-msg-copy-id" data-id="${Number.isInteger(index)?index:''}">复制请求ID</button>
  </div>`:''}</span>${moreOpen?'<div class="cw-more-backdrop" data-action="chat-more-close"></div>':''}`
  const prompt=Number(usage.promptTokens)||0
  const output=Number(usage.outputTokens)||0
  const total=Number(usage.totalTokens)||prompt+output
  const points=Number(usage.points)||0
  const hasUsage=total>0||Number(usage.durationMs)>0
  const chipStyle='display:inline-flex;align-items:center;gap:5px;padding:4px 9px;border:1px solid var(--border);border-radius:999px;background:var(--surface);color:var(--ink-2);font-size:11px;line-height:1.2;white-space:nowrap'
  const detail=hasUsage?`<span class="cw-usage-wrap"><button type="button" class="cw-usage-chip has-info" style="${chipStyle};cursor:pointer" data-action="chat-usage-detail" data-id="${Number.isInteger(index)?index:''}">${ico('database',13)} Tokens: ${cwTokenText(total)} <i>ⓘ</i></button><div class="cw-usage-pop" hidden><b>Token 消耗明细</b><div class="cw-usage-row"><span>输入</span><b>${cwTokenText(prompt)}</b></div><div class="cw-usage-row"><span>输出</span><b>${cwTokenText(output)}</b></div><div class="cw-usage-row total"><span>总计</span><b>${cwTokenText(total)}</b></div><p class="muted">执行器仅上报输入/输出，缓存命中与思考过程暂无数据。</p></div></span>`:`<span class="cw-usage-chip" style="${chipStyle}">${ico('database',13)} Tokens: —</span>`
  const ctx=cwContextText(usage)
  const ctxChip=ctx?`<span class="cw-usage-chip" style="${chipStyle}" title="${escape(ctx)}">${ico('database',13)} ${escape(ctx)}</span>`:''
  const chips=hasUsage?`<span class="cw-usage-chip" style="${chipStyle}">${ico('coins',13)} 积分: ${points.toFixed(2)}</span>${detail}${ctxChip}<span class="cw-usage-chip" style="${chipStyle}">${ico('clock',13)} 耗时: ${cwDurationText(usage.durationMs)}</span>`:(ctx?ctxChip:'')
  return `<div class="cw-execution-toolbar" style="display:flex;align-items:center;gap:10px;flex-wrap:wrap"><div class="cw-execution-actions" style="display:flex;align-items:center;gap:4px">${copy}${like}${dislike}${more}</div>${chips}</div>`
}

function cwExecutionProgress(execution) {
  const progress=execution.progress
  const running=!execution.status || execution.status==='running'
  const approval=running&&!execution.stopping?progress?.approval:null
  const approvalCard=approval?cwApprovalMessage({...approval,approvalId:approval.id,status:execution.approvalDecision?.id===approval.id?execution.approvalDecision.status:'pending'}):''
  const meta=running?{pill:approval?'pending':'running',label:execution.stopping?'正在停止…':execution.reconnecting?'正在重连…':approval?'等待测试审批':'正在执行'}:(pipelineStatusMeta[execution.status]||{pill:'pending',label:'执行结果'})
  const tools=(progress?.tools||[]).map((tool)=>{
    const name=Object.hasOwn(executionToolNames,tool.name.toLowerCase())?executionToolNames[tool.name.toLowerCase()]:tool.name
    const state={completed:'已完成',failed:'失败',interrupted:'已中断'}[tool.status]||'进行中'
    const detail=String(tool.detail||'').trim()
    const result=String(tool.result||'').trim()
    const extra=detail||result?`<div><code>${escape(detail||result)}</code>${detail&&result?`<code>${escape(result)}</code>`:''}</div>`:''
    return `<li><span class="cw-step-marker" data-state="${escape(tool.status)}" aria-hidden="true"></span><span>${escape(name)}</span><small>${state}</small>${extra}</li>`
  }).join('')
  const action=running?button('停止执行','chat-execution-stop',`data-id="${escape(execution.id)}" ${execution.stopping?'disabled':''}`,'ghost'):(Number.isInteger(execution.index)?`<button type="button" class="cw-msg-copy" data-action="chat-copy-msg" data-id="${execution.index}" aria-label="复制结果">${chat.copiedIndex===execution.index?'✓':'⧉'}</button>`:'')
  // 执行器的完整输出原样平铺：思考、搜索、文件变更、命令、linter 结果按 CLI 返回顺序展示。
  const text=String(progress?.text||'').trim()
  const diff=execution.diff||{}
  const diffFiles=cwExecutionDiffFiles(diff).filter(({path})=>!path.split(/[\\/]/).includes('.playwright-cli'))
  const body=text?`<div class="cw-execution-text">${cwRich(text,{fileOperations:true,commandCards:true,collapseSearch:true})}</div>`:(running?'<p class="muted cw-execution-text">等待执行器输出…</p>':'')
  const diffRows=diffFiles.map(cwDiffFileCard).join('')
  const diffTitle=diff.scope==='git-worktree'?'Git 工作区改动':diff.scope==='directory-snapshot'?'执行期间的工作区改动':'历史工作区快照'
  const diffSummary=diffFiles.length?diffSummaryText(diffFiles):''
  const diffNote=!diff.scope && diffRows?'<p class="cw-diff-review-note">这份历史快照无法确认文件属于哪次操作。</p>':''
  const diffBody=diffRows||diff.error?`<details class="cw-execution-diff cw-diff-review"><summary><b>${diffTitle}</b>${diffSummary?`<small>${escape(diffSummary)}</small>`:''}<span class="cw-file-chevron" aria-hidden="true"></span></summary>${diffNote}${diff.error?`<p class="cw-diff-review-note">${escape(diff.error)}</p>`:''}<div class="cw-diff-review-files">${diffRows}</div></details>`:''
  const testMeta={passed:{label:'测试通过',pill:'completed'},failed:{label:'测试未通过',pill:'failed'},skipped:{label:'已跳过测试',pill:'pending'},not_configured:{label:'未配置测试',pill:'pending'}}[execution.testStatus]
  const test=execution.testStatus?`<details class="cw-test-result ${testMeta?.pill||'pending'}" ${['failed','skipped'].includes(execution.testStatus)?'open':''}><summary><span class="pill ${testMeta?.pill||'pending'}">${testMeta?.label||escape(execution.testStatus)}</span><b>自动化测试</b></summary>${execution.testOutput?`<pre>${escape(execution.testOutput)}</pre>`:'<p>测试命令未配置。</p>'}</details>`:''
  const visualRunning=running&&progress?.tools?.some((tool)=>tool.id==='platform-playwright'&&tool.status==='running')
  const visualMeta={captured:['已截图','completed'],failed:['检查失败','failed'],not_run:['未检查','pending']}[execution.visualStatus]
  const visual=visualMeta?`<details class="cw-test-result cw-visual-result" open><summary><span class="pill ${visualMeta[1]}">${visualMeta[0]}</span><b>Playwright 页面检查</b></summary><p>${escape(execution.visualDetail||'')}</p>${execution.visualImage?cwMessageImages([execution.visualImage],'页面截图'):''}</details>`:visualRunning?'<p class="cw-notice" role="status">Playwright 正在打开项目预览并截图…</p>':''
  const artifacts=Array.isArray(execution.artifacts)?execution.artifacts:[]
  const artifactBody=artifacts.length?`<div class="cw-execution-artifacts"><header><b>产物</b><small>${artifacts.length} 个</small></header>${artifacts.map(cwArtifactCard).join('')}</div>`:''
  // 对话式执行（让助手接手）回传的看板状态：让用户在对话里直接看到任务到了哪一步。
  const issueStateLabels={backlog:'待规划',todo:'待领取',running:'执行中',review:'待评审',done:'已完成'}
  const issueStatePills={backlog:'pending',todo:'pending',running:'running',review:'warning',done:'success'}
  const issueBody=execution.workIssueState?`<div class="cw-execution-issue" role="status"><span class="pill ${issueStatePills[execution.workIssueState]||'pending'}">${issueStateLabels[execution.workIssueState]||escape(execution.workIssueState)}</span><span>关联任务已更新为「${issueStateLabels[execution.workIssueState]||escape(execution.workIssueState)}」</span>${execution.workIssueId?button('打开看板任务','assistant-open-issue',`data-id="${escape(execution.workIssueId)}"`,'ghost'):''}</div>`:''
  const toolbar=cwExecutionToolbar(execution)
  return `<section class="cw-execution-progress cw-activity" aria-label="执行记录"><div class="cw-execution-head"><span class="cw-task-icon cw-task-icon-tall">${ico('terminal',24)}</span><div><b>${label(execution.executor)}</b></div><span class="pill ${meta.pill}" role="status">${meta.label}</span>${action}</div><div class="cw-activity-body">${body}${issueBody}${approvalCard}${visual}${diffBody}${artifactBody}${test}${tools?`<details class="cw-execution-steps"><summary>工具调用 <small>${progress.tools.length} 步</small></summary><ol class="cw-execution-tools">${tools}</ol></details>`:''}</div>${toolbar}</section>`
}

function cwConversationContent() {
  const tasks=chat.sessions.filter((session)=>chat.sessionId && (session.conversationId===chat.sessionId || (session.id===chat.sessionId && session.pipeline)))
  const entries=chat.messages.map((message,index)=>{
    if (message.role==='assistant' && message.id?.startsWith('reply-')) {
      const id=message.id.slice(6)
      const status=message.executionStatus||(message.content==='执行已停止'?'cancelled':'unknown')
      return {key:`execution:${id}`,at:message.at,html:cwExecutionProgress({id,index,status,executor:message.agent,diff:message.executionDiff,artifacts:message.artifacts,usage:message.usage,feedback:message.feedback||'',testStatus:message.testStatus,testOutput:message.testOutput,visualStatus:message.visualStatus,visualDetail:message.visualDetail,visualImage:message.visualImage,workIssueId:message.workIssueId,workIssueState:message.workIssueState,progress:{text:message.content,tools:message.executionTools}})}
    }
    return {key:`message:${index}`,at:message.at,html:chatMessage(message,index)}
  })
  for (const task of tasks) entries.push({key:`task:${task.id}`,at:task.created,html:cwTaskCard(task)})
  const execution=currentChatExecution()
  if (execution) entries.push({key:`execution:${execution.id}`,at:execution.started,html:cwExecutionProgress(execution)})
  if (chat.talking) entries.push({key:'replying',at:new Date().toISOString(),html:'<p class="cw-notice" role="status">助手正在回复…</p>'})
  if (chat.busy && !chat.activeTask) entries.push({key:'creating',at:new Date().toISOString(),html:'<p class="cw-notice" role="status">正在创建任务…</p>'})
  entries.sort((a,b)=>new Date(a.at)-new Date(b.at))
  return entries.length?entries.map(({key,html})=>html.replace(/^<([\w-]+)/,`<$1 data-chat-key="${escape(key)}"`)).join(''):`<div class="cw-start-wrap" data-chat-key="welcome">${cwPipelineWelcome()}</div>`
}

const teamModules = [
  ['brief','需求简报','file-text'], ['tasks','共享任务板','workflow'],
  ['approval','计划审批','shield'], ['board','团队黑板','message'], ['files','文件认领','folder'],
]
const teamActions = {running:'开始处理',completed:'完成',failed:'执行失败',cancelled:'停止',
  'submit-plan':'提交计划','approve-plan':'通过计划','reject-plan':'驳回计划',
  post:'发布帖子',claim:'认领文件',release:'释放文件'}
const teamPlanStatus = {pending:'待审批',approved:'已通过',rejected:'已驳回'}
const teamTasks = () => chat.sessions.filter((session)=>session.pipeline &&
  (!chat.sessionId || session.conversationId===chat.sessionId || session.id===chat.sessionId))
  .sort((a,b)=>String(b.created).localeCompare(String(a.created)))
const currentTeamTask = () => {
  const tasks=teamTasks()
  return tasks.find((task)=>task.id===chat.teamTask) || tasks.find((task)=>task.id===chat.activeTask) || tasks[0]
}
const teamAgent = (id) => cwAgentBy(id) || db.configs?.[id]
const teamAgentName = (id) => id ? (teamAgent(id)?.name || id) : '协调器'
const teamLive = (task) => (chat.busy && task.id===chat.activeTask) ||
  (task.teamActive && task.pipeline.status==='running')
const teamStageLabel = (task,stage) => stage.status==='running'&&!teamLive(task) ? '已中断' :
  (pipelineStatusMeta[stage.status]?.label || stage.status)

function teamFlowMarkup() {
  const tasks=teamTasks()
  const task=chat.teamStarting?null:currentTeamTask()
  const {stages=[],team={}}=task?.pipeline || {}
  const active=task && teamLive(task)
  const brief=stages.find((stage)=>stage.id==='requirement')
  const members=task?[...new Set([...(task.members||[]),...stages.flatMap((stage)=>stage.agents||[])])]:cwAgents().map((agent)=>agent.id)
  const people=['',...members]
  const counts=stages.reduce((result,stage)=>({...result,[stage.status]:(result[stage.status]||0)+1}),{})
  const summaries=[brief?teamStageLabel(task,brief):'本工作流没有需求阶段',
    `${active?(counts.running||0):0} 进行中 · ${counts.pending||0} 待办 · ${counts.completed||0} 已完成`,
    teamPlanStatus[team.plan?.status]||'待提交计划',`${team.posts?.length||0} 条帖子`,
    team.claims?.length?`${team.claims.length} 个文件已认领`:'暂无认领']
  const events=team.events?.slice()||[]
  for (const stage of stages) {
    if (!stage.updated || stage.status==='pending' || events.some((event)=>
      event.action===stage.status && event.subject===stage.name && (event.actor||'')===(stage.agents?.[0]||''))) continue
    events.push({at:stage.updated,actor:stage.agents?.[0],target:stage.id==='requirement'&&stage.status==='completed'?'brief':'tasks',action:stage.status,subject:stage.name})
  }
  return `<section class="team-flow" data-chat-key="team-flow" aria-label="团队数据流">
    <header class="team-flow-head"><div><h2>团队数据流</h2><small class="team-state ${active?'live':''}"><i></i>${active?'实时协作中':task?cwTaskStatus(task).label:chat.busy?'正在创建任务…':'待启动'}</small></div>
    <div>${tasks.length?`<select id="team-task-select" aria-label="团队任务" ${chat.busy?'disabled':''}>${task?'':option('','新团队任务','')}${tasks.map((item)=>option(item.id,item.title,task?.id)).join('')}</select>`:''}
    ${chat.busy&&chat.controller?button('停止任务','chat-stop','','ghost'):task?button('新建团队任务','chat-team-start','','primary'):''}</div></header>
    ${!task&&!chat.busy?`<p class="team-start-hint">${members.length?'填写需求后启动团队，成员会按工作流分步协作。':'当前业务线暂无专家，请先切换专家团队。'}</p>`:''}
    ${task&&chat.sendError?`<p class="callout error" role="alert">${label(chat.sendError)}</p>`:''}
    <div class="team-flow-map">
      <section class="team-map-panel" aria-label="团队成员">
        <h3>协作链路 <small>${people.length} 位成员</small></h3>
        <div class="team-column">${people.map((id)=>{
          const assigned=stages.filter((stage)=>id?stage.agents?.[0]===id:!stage.agents?.length)
          const stage=assigned.find((item)=>item.status==='running')||assigned.find((item)=>item.status==='failed')||assigned.find((item)=>item.status==='cancelled')||assigned.findLast((item)=>item.status==='completed')||assigned[0]
          return `<div class="team-node ${stage?.status==='running'&&active?'active':''}"><span class="team-node-icon">${id?label(teamAgent(id)?.avatar||id.slice(0,1)):ico('workflow',16)}</span><div><b>${label(teamAgentName(id))}</b><small>${stage?`${label(stage.name)} · ${label(teamStageLabel(task,stage))}`:id?'待分配':'流水线调度'}</small></div></div>`
        }).join('')}</div>
      </section>
      <section class="team-map-panel" aria-label="协作模块">
        <h3>协作模块 <small>${task?'点击查看详情':'待启动'}</small></h3>
        <div class="team-column">${teamModules.map(([id,title,icon],index)=>`<button type="button" class="team-node team-module" data-action="chat-team-module" data-id="${id}" ${task?'':'disabled'}><span class="team-node-icon">${ico(icon,16)}</span><div><b>${title}</b><small>${task?label(summaries[index]):'待启动'}</small></div>${task?'<span class="team-chevron">›</span>':''}</button>`).join('')}</div>
      </section>
    </div>
    <section class="team-activity"><h3>最近的数据流</h3>${events.length?`<ol>${events.slice().sort((a,b)=>Date.parse(b.at)-Date.parse(a.at)).slice(0,12).map((event)=>{
      const title=teamModules.find(([key])=>key===event.target)?.[1]||'团队'
      const who=['running','completed','failed','cancelled'].includes(event.action)?teamAgentName(event.actor):event.actor
      return `<li><time datetime="${escape(event.at)}">${label(date(event.at))}</time><div><b>${label(title)}</b><span>${label(who)} · ${label(teamActions[event.action]||event.action)}${event.subject?` · ${label(event.subject)}`:''}</span></div></li>`
    }).join('')}</ol>`:'<p class="muted">暂无协作记录</p>'}</section>
  </section>`
}

function renderTeamModule(task, key) {
  const {stages,team={}}=task.pipeline
  const editable=can('work:create')
  const title=teamModules.find(([id])=>id===key)?.[1]
  const form=(action,name,type,submit)=>editable?`<form id="team-action-form" data-task="${escape(task.id)}" data-module="${key}" data-kind="${action}">${field('content',name,'',type,true)}<button class="button primary">${submit}</button></form>`:''
  const action=(name,kind,data='')=>button(name,'chat-team-change',`data-id="${kind}" data-task="${escape(task.id)}" data-module="${key}" ${data}`,'ghost')
  let body=''
  if (key==='brief') {
    const stage=stages.find((item)=>item.id==='requirement')
    body=stage?cwStageOutput(task.id,stage,'需求简报将在需求阶段生成。'):'<p class="muted">本工作流没有需求阶段。</p>'
  } else if (key==='tasks') {
    body=`<ol class="team-detail-list">${stages.map((stage)=>`<li><b>${label(stage.name)}</b><span>${label(teamAgentName(stage.agents?.[0]))}</span><span>${label(teamStageLabel(task,stage))}</span></li>`).join('')}</ol>${button('查看阶段与产物','task-flow',`data-id="${escape(task.id)}"`,'ghost')}`
  } else if (key==='approval') {
    const plan=team.plan
    body=plan?`<p class="team-detail-meta">${label(teamPlanStatus[plan.status])} · ${label(plan.author)} 提交${plan.reviewer?` · ${label(plan.reviewer)} 审批`:''}</p><pre>${label(plan.content)}</pre>`:''
    if (plan?.status==='pending') {
      if (editable) body+=`<div class="actions">${action('通过','approve-plan',`data-plan="${escape(plan.id)}"`)}${action('驳回','reject-plan',`data-plan="${escape(plan.id)}"`)}</div>`
    } else body+=form('submit-plan','计划内容','textarea','提交审批')
  } else if (key==='board') {
    body=team.posts?.length?`<ol class="team-detail-list team-posts">${team.posts.slice().reverse().map((post)=>`<li><b>${label(post.author)}</b><time>${label(date(post.at))}</time><p>${label(post.content)}</p></li>`).join('')}</ol>`:'<p class="muted">暂无帖子。</p>'
    body+=form('post','协作消息','textarea','发布')
  } else if (key==='files') {
    body=team.claims?.length?`<ol class="team-detail-list">${team.claims.map((claim)=>`<li><code>${label(claim.path)}</code><span>${label(claim.owner)}</span>${editable&&claim.owner===db.user.name?action('释放','release',`data-path="${escape(claim.path)}"`):''}</li>`).join('')}</ol>`:'<p class="muted">暂无文件认领。</p>'
    body+=form('claim','项目内相对路径','text','认领文件')
  }
  dialog(title,`<div class="team-detail">${body}</div>`)
}

function updateTeamSnapshot(taskId, {active,...pipeline}) {
  const task=chat.sessions.find((item)=>item.id===taskId)
  if (!task || (Date.parse(pipeline.updated)||0)<(Date.parse(task.pipeline?.updated)||0)) return task
  const teamActive=active ?? task.teamActive
  if (pipeline.updated===task.pipeline?.updated && teamActive===task.teamActive) return task
  const updated={...task,pipeline,teamActive}
  cwRememberSession(updated)
  return updated
}

const teamURL = (taskId) => `/chat/sessions/${encodeURIComponent(taskId)}/team`
async function changeChatTeam(taskId, module, payload) {
  const pipeline=await api(teamURL(taskId),'POST',payload)
  const task=updateTeamSnapshot(taskId,pipeline)
  if (task && modal.open && currentTeamTask()?.id===taskId && page==='chat') renderTeamModule(task,module)
}

let teamSyncPending=false
async function syncChatTeam() {
  if (teamSyncPending || page!=='chat' || chat.tab!=='team' || document.hidden) return
  const task=currentTeamTask()
  if (!task) return
  const user=db.user.name
  teamSyncPending=true
  try {
    const pipeline=await api(teamURL(task.id))
    if (user===db.user.name) updateTeamSnapshot(task.id,pipeline)
  } catch {
    // 下次轮询重试，当前会话可继续查看最后一次加载成功的数据。
  } finally {
    teamSyncPending=false
  }
}

function chatPage() {
  const group=cwAgents()
  const noAgents=!group.length
  const conversationCount=chat.sessions.filter((item)=>!item.conversationId).length
  const draft=chat.draft||''
  const ready = (draft.trim() || chat.images.length) && !chat.imagesLoading
  const execution=currentChatExecution()
  const running=Boolean(execution || chat.busy || chat.talking)
  const runStatus=execution?.stopping||chat.controller?.signal.aborted?'正在停止':execution||chat.busy?'正在执行':'正在响应'
  const draftRows=Math.min(4,Math.max(2,draft.split('\n').length+(draft.length>110?2:0)))
  const usingExecutor=cwExecutorActive()
  const runSummary=usingExecutor?cwExecutor().name:(chat.model||'自动')
  const mode=cwChatMode().id
  const placeholder = mode==='local'
    ? '描述要在本机项目里实现的需求，确认后交给本机执行…'
    : mode==='workflow'
      ? '描述需求，按专家流水线分步产出并留痕…'
      : usingExecutor
        ? `描述要交给 ${cwExecutor().name} 的目标，它会在所选项目目录里执行…`
        : can('work:view') && db.user.type!=='consumer' && !cwWorkIssueID()
          ? '例如：用 Orca 拆解需求，建个看板任务，评审通过后运行 dev 工作流'
          : '输入消息或描述要处理的任务…'
  return `<div class="cw-page">
    <div class="cw-shell">
      <button type="button" class="cw-scrim" data-action="chat-sidebar" aria-label="关闭历史会话" tabindex="-1"></button>
      <aside id="cw-history" class="cw-sessions" aria-label="历史会话" inert>
        <div class="cw-sessions-head"><h2>历史会话</h2><span class="count-badge">${conversationCount}</span><button type="button" class="cw-toolbar-btn" data-action="chat-sidebar-close" title="关闭历史会话" aria-label="关闭历史会话">${ico('x',16)}</button></div>
        <div class="cw-search"><span>⌕</span><input id="cw-session-search" type="search" placeholder="搜索会话" aria-label="搜索会话"></div>
        <div class="cw-session-list" id="cw-session-list">${cwSessionList()}</div>
        <div class="cw-sessions-foot"><i></i>${(chat.sessions||[]).length?'会话仅对当前工作空间可见':'尚无历史会话'}</div>
      </aside>
      <section class="cw-main">
        <div class="cw-tabbar">
          <div class="cw-tabs" role="tablist" aria-label="会话标签">${cwSessionTabs()}</div>
          <div class="cw-toolbar" role="group" aria-label="会话工具">
            ${chat.busy?'<span class="cw-live"><i></i>协作中</span>':''}
            <button type="button" class="cw-toolbar-btn" data-action="chat-new" title="新建会话" aria-label="新建会话">${ico('plus',18)}</button>
            <button type="button" class="cw-toolbar-btn" id="cw-history-toggle" data-action="chat-sidebar" aria-controls="cw-history" aria-expanded="false" title="历史会话" aria-label="历史会话">${ico('clock',18)}</button>
            ${can('agent:edit')?`<button type="button" class="cw-toolbar-btn" data-action="chat-settings" title="助手设置" aria-label="助手设置">${ico('settings',18)}</button>`:''}
          </div>
        </div>
        ${localReadyBanner()}
        <div id="chat-log" class="cw-log" aria-label="聊天和任务">${cwConversationContent()}</div>
        <form id="chat-form" class="cw-compose">
          ${chat.sendError?`<p class="callout error" role="alert">${escape(chat.sendError)}</p>`:''}
          ${cwWorkIssueID()?`<p class="muted">看板任务 ${escape(cwWorkIssueID())} · 派发和评审需要确认</p>`:''}
          <div class="cw-compose-box">
            ${cwImageStrip()}
            <textarea name="question" rows="${draftRows}" class="${draft.length>120?'cw-tall':''}" aria-label="输入消息或任务" placeholder="${placeholder}">${escape(draft)}</textarea>
            <input type="file" id="chat-image-input" accept="image/*" multiple hidden>
            <div class="cw-compose-bar">
              <div class="cw-compose-tools">
                <div class="cw-mode-wrap"><button type="button" class="cw-mode-chip ${chat.menu==='mode'?'open':''}" data-action="chat-menu-toggle" data-id="mode" aria-haspopup="menu" aria-expanded="${chat.menu==='mode'?'true':'false'}" title="工作模式"><span class="cw-mode-chip-icon">${ico(cwChatMode().icon,14)}</span><b>${cwChatMode().name}</b><i aria-hidden="true">▾</i></button>${chat.menu==='mode'?cwChatModeMenu():''}</div>
                <button type="button" class="cw-add-btn" data-action="chat-image-pick" aria-label="添加参考图" title="添加参考图，也可拖入或粘贴截图">${ico('paperclip',16)}</button>
                <div class="cw-quick-wrap"><button type="button" class="cw-add-btn" data-action="chat-menu-toggle" data-id="add" aria-expanded="${chat.menu==='add'?'true':'false'}" aria-label="更多操作" title="截图、常用问法和技能">${ico('plus',16)}</button>${chat.menu==='add'?cwAddMenu():''}${chat.menu==='quick'?cwQuickMenu():''}</div>
                ${cwExpertChip()}
                <div class="cw-foot-wrap"><button type="button" class="cw-mode-chip ${chat.menu==='group'?'open':''}" data-action="chat-menu-toggle" data-id="group" aria-expanded="${chat.menu==='group'?'true':'false'}" title="${chat.workspaceId?'助手可查看、写入该项目文件并执行脚本':'选择项目后，助手可以直接读写该项目'}">${ico('folder',14)}<b>${localWorkspaces().find((item)=>item.id===chat.workspaceId)?.name||'选择项目'}</b><i aria-hidden="true">▾</i></button>${chat.menu==='group'?cwGroupMenu():''}</div>
                <div class="cw-foot-wrap"><button type="button" class="cw-mode-chip ${chat.menu==='perm'?'open':''}" data-action="chat-menu-toggle" data-id="perm" aria-expanded="${chat.menu==='perm'?'true':'false'}" title="${chat.perm==='full'?'完整访问：可直接读写所选目录':'默认权限：越界操作会请求允许'}">${ico(chat.perm==='full'?'unlock':'shield',14)}<b>${chat.perm==='full'?'完整访问':'默认权限'}</b><i aria-hidden="true">▾</i></button>${chat.menu==='perm'?cwPermMenu():''}</div>
                ${cwWorkflowChip()}
              </div>
              <div class="cw-compose-actions" role="group" aria-label="输入区操作">
                ${running?`<span class="cw-compose-progress" role="status" aria-label="${runStatus}" title="${runStatus}"></span><span class="cw-compose-state" aria-hidden="true">${runStatus}</span>${(()=>{const ctx=cwContextText(execution?.progress);return ctx?`<span class="cw-compose-ctx" title="${escape(ctx)}">${escape(ctx)}</span>`:''})()}`:''}
                <div class="cw-run-wrap">
                  <button type="button" class="cw-run-chip ${chat.menu==='run'?'open':''}" data-action="chat-menu-toggle" data-id="run" aria-haspopup="dialog" aria-expanded="${chat.menu==='run'?'true':'false'}" title="执行器与模型"><span class="cw-run-dot ${usingExecutor?'local':''}" aria-hidden="true"></span><b>${escape(runSummary)}</b><i aria-hidden="true">▾</i></button>
                  ${chat.menu==='run'?cwRunSettingsMenu({usingExecutor,running}):''}
                </div>
                <div class="cw-skills-wrap"><button type="button" class="cw-icon-btn ${(chat.skills?.size||0)?'on':''}" data-action="chat-skills-toggle" aria-expanded="${chat.skillsOpen?'true':'false'}" aria-label="选择技能" title="Skills${(chat.skills?.size||0)?'（已选 '+chat.skills.size+'）':''}">✦${(chat.skills?.size||0)?`<sup>${chat.skills.size}</sup>`:''}</button>${chat.skillsOpen?cwSkillsMenu():''}</div>
                ${cwSubmitButton({ready,noAgents,execution,running})}
              </div>
            </div>
          </div>
          <div class="cw-compose-foot">
            <span class="cw-foot-hint">Enter 发送 · Shift + Enter 换行</span>
          </div>
        </form>
      </section>
    </div>
  </div>`
}

const aiEnabledPill = (on) => `<span class="pill ${on?'completed':'failed'}"><i></i>${on?'启用':'停用'}</span>`
const aiAvailablePill = (on) => `<span class="pill ${on?'completed':'failed'}"><i></i>${on?'可用':'不可用'}</span>`

function aiListToolbar(actions, placeholder, statuses) {
  return `<div class="record-toolbar"><div class="actions">${actions}</div><div class="actions"><input id="ai-list-search" type="search" placeholder="${placeholder}" aria-label="搜索">${statuses?`<select id="ai-list-status" aria-label="状态筛选">${statuses}</select>`:''}</div></div>`
}

function applyAiFilter() {
  const term=($('#ai-list-search')?.value||'').trim().toLowerCase()
  const status=$('#ai-list-status')?.value||''
  document.querySelectorAll('.ai-table-row').forEach((row)=>{ row.hidden=!(row.dataset.search.includes(term) && (!status || row.dataset.status===status)) })
}

function aiPage() {
  const editable = can('agent:edit')
  const state = ai.modelPool ? '模型池已就绪' : (ai.envFallback ? '使用环境变量兜底' : '尚未配置可用模型')
  const tabs = [['providers','账号接入'],['models','模型绑定'],['routes','路由组'],['tokens','调用令牌'],['usage','用量统计'],['assistant','助手设置']]
  const body = {providers:()=>aiProvidersPage(editable),models:()=>aiModelsPage(editable),routes:()=>aiRoutesPage(editable),tokens:()=>aiTokensPage(editable),usage:()=>aiUsagePage(),assistant:()=>aiAssistantPage(editable)}[aiTab] || (()=>aiProvidersPage(editable))
  // 模型配置的下游是 Agent 绑定与执行器：给出可点入口，避免「配完模型不知道谁在用」。
  const links=`${jump('agent',`${configList('agent').filter((agent)=>agent.model).length} 个 Agent 已绑模型`,'','bot')}${jump('executor',`${configList('executor').length} 个执行器`,'','terminal')}${jump('devices','研发机与项目','','monitor')}`
  return `${heading('AI 管理','账号接入 → 模型绑定 → 调用令牌 → 用量统计，一条链路管住「谁能调、调什么、花了多少」。',`${links}<span class="muted">${state}</span>`)}
  <div class="ai-tabs">${tabs.map(([id,name])=>`<button class="button ${aiTab===id?'primary':''}" data-action="ai-tab" data-id="${id}">${name}</button>`).join('')}</div>
  ${body()}`
}

function aiAccountsSubtable(provider) {
  const accounts=provider.accounts||[]
  const usage=new Map((ai.usage?.byAccount||[]).map((item)=>[item.key,item]))
  return `<div class="ai-subtable"><div class="subtitle">账号池 · ${accounts.length} 个账号（引用号用于模型绑定，用量按「${aiUsageRangeLabel()}」统计）</div>${accounts.length?`<div class="table-scroll"><table><thead><tr><th>序号</th><th>账号</th><th>密钥</th><th>状态</th><th>用量</th><th>引用</th></tr></thead><tbody>${accounts.map((account,i)=>{const stat=usage.get(account.ref);return `<tr><td>${i+1}</td><td>${label(account.label||'账号 '+(i+1))}${account.primary?' <span class="pill completed">主</span>':''}</td><td>${label(account.keyHint||'—')}</td><td>${aiEnabledPill(account.enabled!==false)}</td><td>${stat?`${stat.requests} 次 · ${aiTokenText(stat.tokens)}`:'<span class="muted">—</span>'}</td><td><code>${label(account.ref||'')}</code></td></tr>`}).join('')}</tbody></table></div>`:empty('暂无账号')}</div>`
}

function aiProvidersPage(editable) {
  const list=(ai.providers||[]).slice().sort(sortName)
  const actions=editable?button('＋ 新建接入','ai-provider-new','','primary')+button('批量导入','ai-accounts-import','','ghost')+button('批量检测','ai-provider-test-batch','','ghost'):''
  const statuses=option('','全部状态','')+option('enabled','启用','')+option('disabled','停用','')
  return `<div class="record-pane"><div class="record-head"><div><h2>账号接入</h2><p>维护上游端点与账号池；点接入名展开账号明细，保存后立即生效</p></div><span class="count-badge">${list.length}</span></div>
  ${aiListToolbar(actions,'搜索接入标识 / 名称 / 上游地址',statuses)}
  <div class="table-scroll"><table class="record-table"><thead><tr><th class="col-check"></th><th>接入</th><th>上游地址</th><th>协议</th><th>优先级</th><th>账号</th><th>状态</th><th class="col-actions">操作</th></tr></thead><tbody>
  ${list.length?list.map((provider)=>{
    const expanded=aiList.expanded.has(provider.code)
    const status=provider.enabled===false?'disabled':'enabled'
    const search=[provider.code,provider.name,provider.baseUrl,provider.protocol,provider.description].join(' ').toLowerCase()
    return `<tr class="ai-table-row" data-search="${escape(search)}" data-status="${status}"><td><input type="checkbox" class="ai-row-check" value="${escape(provider.code)}" aria-label="选择 ${label(provider.name)}"></td>
    <td><button class="text-button" data-action="ai-provider-expand" data-id="${escape(provider.code)}">${expanded?'▾':'▸'} ${label(provider.name)}</button><small>${label(provider.code)}${provider.description?' · '+label(provider.description):''}</small></td>
    <td>${label(provider.baseUrl)}</td><td>${label(provider.protocol||'openai-chat')}</td><td>${provider.priority??10}</td><td>${(provider.accounts||[]).length}</td><td>${aiEnabledPill(provider.enabled!==false)}</td>
    <td class="actions">${button('检测','ai-provider-test',`data-id="${escape(provider.code)}"`,'ghost')}${editable?button('编辑','ai-provider-edit',`data-id="${escape(provider.code)}"`,'ghost')+button('删除','ai-provider-delete',`data-id="${escape(provider.code)}"`,'danger'):''}</td></tr>
    ${expanded?`<tr class="ai-subrow ai-table-row" data-search="${escape(search)}" data-status="${status}"><td colspan="8">${aiAccountsSubtable(provider)}</td></tr>`:''}`
  }).join(''):`<tr><td colspan="8">${empty('暂无账号接入',editable?button('＋ 新建接入','ai-provider-new','','primary'):'')}</td></tr>`}
  </tbody></table></div><div class="record-foot">共 ${list.length} 条</div></div>`
}

function aiModelsPage(editable) {
  const list=(ai.models||[]).slice().sort(sortName)
  const actions=editable?button('＋ 新建模型','ai-model-new','','primary'):''
  const statuses=option('','全部状态','')+option('available','可用','')+option('unavailable','不可用','')
  return `<div class="record-pane"><div class="record-head"><div><h2>模型绑定</h2><p>对外模型名到上游账号的路由、权重与可用性</p></div><span class="count-badge">${list.length}</span></div>
  ${aiListToolbar(actions,'搜索模型名 / 供给账号',statuses)}
  <div class="table-scroll"><table class="record-table"><thead><tr><th>对外模型</th><th>供给账号</th><th>默认</th><th>状态</th><th class="col-actions">操作</th></tr></thead><tbody>
  ${list.length?list.map((model)=>{
    const status=model.available?'available':'unavailable'
    const search=[model.name,...(model.accounts||[]).map((a)=>(a.label||'')+' '+(a.upstream||''))].join(' ').toLowerCase()
    return `<tr class="ai-table-row" data-search="${escape(search)}" data-status="${status}"><td><b>${label(model.name)}</b><small>${(model.accounts||[]).length} 个供给账号</small></td>
    <td>${(model.accounts||[]).map((a)=>`<span class="perm-badge" style="display:inline-block;margin:2px 4px 2px 0">${label(a.label||a.ref)}</span>`).join('')||'—'}</td>
    <td>${model.default?'<span class="pill completed"><i></i>默认</span>':'—'}</td><td>${aiAvailablePill(model.available)}</td>
    <td class="actions">${button('测试','ai-model-test',`data-id="${escape(model.name)}" title="连通性测试"`,'ghost')}${editable?button('编辑','ai-model-edit',`data-id="${escape(model.name)}"`,'ghost')+button('删除','ai-model-delete',`data-id="${escape(model.name)}"`,'danger'):''}</td></tr>`
  }).join(''):`<tr><td colspan="5">${empty('暂无对外模型',editable?button('＋ 新建模型','ai-model-new','','primary'):'')}</td></tr>`}
  </tbody></table></div><div class="record-foot">共 ${list.length} 条</div></div>`
}

// 工具开关：管理员可按名字停用助手工具；停用后不再注册给模型，模型硬调也会被拒。
function assistantToolsField(cfg) {
  const tools = ai.assistantTools || []
  if (!tools.length) return ''
  const disabled = new Set(cfg.disabledTools || [])
  const enabledCount = tools.filter((tool)=>!disabled.has(tool.name)).length
  const groups = new Map()
  tools.forEach((tool)=>{
    const group = tool.group || '其他工具'
    if (!groups.has(group)) groups.set(group, [])
    groups.get(group).push(tool)
  })
  return `<div class="assistant-tools-heading"><h3>可用工具</h3><span>${enabledCount} / ${tools.length} 已启用</span></div>
  <div class="assistant-tool-groups">
    ${Array.from(groups,([group,items])=>`<section class="assistant-tool-group">
      <header><h4>${escape(group)}</h4><span>${items.filter((tool)=>!disabled.has(tool.name)).length} / ${items.length}</span></header>
      <div class="assistant-tools">${items.map((tool)=>`<label class="check assistant-tool">
        <input type="checkbox" name="tool-enabled" value="${escape(tool.name)}" ${disabled.has(tool.name)?'':'checked'}>
        <span class="assistant-tool-copy"><b>${escape(tool.name)}</b><small>${escape(tool.description||'')}${tool.permission?` · 需权限 <code>${escape(tool.permission)}</code>`:''}</small></span>
        ${tool.risk==='high'?'<span class="pill failed">写操作</span>':'<span class="pill">只读</span>'}
      </label>`).join('')}</div>
    </section>`).join('')}
  </div>
  <p class="muted">取消勾选后该工具不会出现在模型可调用清单里；即使模型凭历史记忆硬调，也会被直接拒绝。写操作工具另有审批闸门，两者互不替代。</p>`
}

function aiAssistantPage(editable) {
  const cfg = aiAssistantDraft || ai.assistant || {}
  return `<div class="record-pane"><div class="record-head"><div><h2>助手设置</h2><p>系统提示词、工具轮次与可复用技能片段</p></div></div><div class="padded" style="max-width:960px">${editable?`<form id="ai-assistant-form">
  ${field('systemPrompt','系统提示词（留空使用内置默认）',cfg.systemPrompt||'','textarea')}
  ${field('promptExtra','补充要求',cfg.promptExtra||'','textarea')}
  <div class="form-grid">${field('maxSteps','单次对话最大工具轮次',cfg.maxSteps||6,'number')}${select('approvalMode','写操作审批',option('manual','逐步审批（默认）',cfg.approvalMode||'manual')+option('full_access','全权执行',cfg.approvalMode||'manual'))}</div>
  ${assistantToolsField(cfg)}
  <h3>技能片段（${(cfg.skills||[]).length}）</h3>
  ${(cfg.skills||[]).length?cfg.skills.map((skill,i)=>`<div class="ai-binding"><div class="form-grid">${field('skill-name-'+i,'名称',skill.name)}${field('skill-group-'+i,'分组',skill.group||'自定义')}</div>${field('skill-desc-'+i,'说明',skill.description||'')}${field('skill-content-'+i,'内容',skill.content,'textarea')}<label class="check"><input type="checkbox" name="skill-enabled-${i}" ${skill.enabled?'checked':''}> 启用</label>${button('移除','ai-skill-remove',`data-id="${i}"`,'ghost')}</div>`).join(''):'<p class="muted">暂无技能片段</p>'}
  ${button('＋ 添加技能','ai-skill-add','','ghost')}
  <div class="actions"><button class="button primary">保存助手设置</button></div></form>`:`<p class="muted">仅管理员可修改 AI 配置。</p>`}</div></div>`
}

const aiProtocols = [['openai-chat','OpenAI Chat Completions']]

// ---------- 账号体系：调用令牌 ----------

const aiUsageRanges = [['1d','今日'],['7d','近 7 天'],['30d','近 30 天']]
const aiUsageRangeLabel = () => (aiUsageRanges.find(([id])=>id===aiUsageRange)||[,'近 7 天'])[1]
const aiTokenText = (value) => {
  const number = Number(value)||0
  if (number >= 1e8) return (number/1e8).toFixed(2)+' 亿'
  if (number >= 1e4) return (number/1e4).toFixed(2)+' 万'
  if (number >= 1e3) return (number/1e3).toFixed(1)+'k'
  return String(number)
}
const aiMoneyText = (value) => '¥'+(Number(value)||0).toFixed(4)

function aiTokenQuotaCell(token) {
  if (!token.quota) return '<span class="muted">不限</span>'
  const percent = Math.min(100,Math.round((token.used/token.quota)*100))
  const tone = percent>=100?'danger':percent>=80?'warn':''
  return `<div class="ai-quota ${tone}"><div><b>${aiMoneyText(token.used)}</b><span>/ ${aiMoneyText(token.quota)}</span></div><i><em style="width:${percent}%"></em></i><small>剩余 ${aiMoneyText(token.remaining)}</small></div>`
}

function aiTokensPage(editable) {
  // 令牌涉及密钥分发，后端按 agent:edit 校验；前端同口径，不按角色名硬编码。
  editable = editable && can('agent:edit')
  const list=(ai.tokens||[]).slice()
  const actions=editable?button('＋ 新建令牌','ai-token-new','','primary'):''
  const statuses=option('','全部状态','')+option('enabled','启用','')+option('disabled','停用','')
  return `<div class="record-pane"><div class="record-head"><div><h2>调用令牌</h2><p>对外系统用令牌调用 <code>POST /v1/chat/completions</code>；令牌决定可用模型与额度，调用自动记入用量</p></div><span class="count-badge">${list.length}</span></div>
  ${aiListToolbar(actions,'搜索令牌名称 / 密钥 / 模型',statuses)}
  <div class="table-scroll"><table class="record-table"><thead><tr><th>令牌</th><th>密钥</th><th>可用模型</th><th>额度</th><th>用量</th><th>过期</th><th>状态</th><th class="col-actions">操作</th></tr></thead><tbody>
  ${list.length?list.map((token)=>{
    const status=token.enabled?'enabled':'disabled'
    const expired=token.expiresAt && new Date(token.expiresAt).getTime()<Date.now()
    const search=[token.name,token.keyHint,...(token.models||[])].join(' ').toLowerCase()
    return `<tr class="ai-table-row" data-search="${escape(search)}" data-status="${status}"><td><b>${label(token.name)}</b><small>${label(token.id)}</small></td>
    <td><code>${label(token.keyHint||'—')}</code></td>
    <td>${(token.models||[]).length?(token.models||[]).map((name)=>`<span class="perm-badge" style="display:inline-block;margin:2px 4px 2px 0">${label(name)}</span>`).join(''):'<span class="muted">全部模型</span>'}</td>
    <td>${aiTokenQuotaCell(token)}</td>
    <td>${token.requests?`${token.requests} 次 · ${aiTokenText(token.tokens)} tokens`:'<span class="muted">—</span>'}</td>
    <td>${token.expiresAt?`<span class="${expired?'pill failed':''}">${label(token.expiresAt.slice(0,10))}</span>`:'<span class="muted">长期</span>'}</td>
    <td>${aiEnabledPill(token.enabled)}</td>
    <td class="actions">${editable?button('复制','ai-token-copy',`data-id="${escape(token.id)}"`,'ghost')+button('编辑','ai-token-edit',`data-id="${escape(token.id)}"`,'ghost')+button('删除','ai-token-delete',`data-id="${escape(token.id)}"`,'danger'):'—'}</td></tr>`
  }).join(''):`<tr><td colspan="8">${empty('暂无调用令牌',editable?button('＋ 新建令牌','ai-token-new','','primary'):'')}</td></tr>`}
  </tbody></table></div><div class="record-foot">共 ${list.length} 条 · 密钥仅管理员可见，请按需分发</div></div>`
}

function aiTokenForm(draft) {
  // 令牌可以按模型授权，也可以直接按路由组授权（组名本身就是一个 model）。
  const models=[...(ai.models||[]).map((model)=>model.name),...(ai.routeGroups||[]).filter((group)=>group.enabled).map((group)=>group.name)]
  const selected=new Set(draft.models||[])
  return `<form id="ai-token-form">
  ${field('name','令牌名称',draft.name||'','text',true)}
  <div class="form-grid">${field('quota','额度上限（元，0 表示不限）',draft.quota??0,'number')}${field('expiresAt','过期日期（留空长期有效）',(draft.expiresAt||'').slice(0,10),'date')}</div>
  <h3>可用模型（不勾选表示全部模型）</h3>
  <div class="ai-model-picks">${models.length?models.map((name)=>`<label class="check"><input type="checkbox" name="models" value="${escape(name)}" ${selected.has(name)?'checked':''}> ${label(name)}</label>`).join(''):'<p class="muted">请先在「模型绑定」添加对外模型</p>'}</div>
  <label class="check"><input type="checkbox" name="enabled" ${draft.enabled===false?'':'checked'}> 启用该令牌</label>
  <p class="muted">调用示例：<code>curl -H "Authorization: Bearer &lt;令牌&gt;" -d '{"model":"&lt;模型&gt;","messages":[{"role":"user","content":"hi"}]}' ${escape(location.origin)}/v1/chat/completions</code></p>
  <div class="actions"><button class="button primary">${draft.id?'保存令牌':'创建令牌'}</button>${button('取消','close','','ghost')}</div></form>`
}

function openAITokenDialog(draft,title) {
  aiTokenDraft=draft
  dialog(title||(draft.id?'编辑令牌':'新建调用令牌'),aiTokenForm(draft))
}

// ---------- 用量统计 ----------

function aiUsageMetric(title,value,hint='') {
  return `<div class="ai-metric"><span>${title}</span><b>${value}</b>${hint?`<small>${hint}</small>`:''}</div>`
}

// 趋势柱状图：每列固定「数值 / 轨道 / 日期」三段，
// 柱子高度由轨道（flex:1，高度确定）承担，百分比才能正确解析；
// 旧写法把 i 直接放在 align-items:flex-end 的列里，父高不确定导致百分比失效，
// 所有柱子都回落到 min-height 变成小横线。
function aiUsageChart(trend) {
  const max=Math.max(1,...trend.map((point)=>point.requests))
  // 柱高用百分比：轨道高度由 CSS 撑满（flex:1），父高确定后百分比才可靠。
  // 注意：内联样式依赖后端 CSP 放行 'unsafe-inline'（style-src），
  // 否则浏览器会丢弃 style 属性，柱子高度恒为 0。
  return `<div class="ai-usage-chart" role="img" aria-label="调用趋势">${trend.map((point)=>{
    const percent=point.requests?Math.max(4,Math.round(point.requests/max*100)):0
    return `<div class="ai-usage-col" title="${escape(point.date)} · ${point.requests} 次 · ${aiTokenText(point.tokens)} tokens · ${aiMoneyText(point.cost)}">
      <span class="ai-usage-count">${point.requests||''}</span>
      <div class="ai-usage-track"><i style="height:${percent}%"></i></div>
      <span class="ai-usage-date">${escape(point.date.slice(5))}</span>
    </div>`
  }).join('')}</div>`
}

// 分栏卡片：费用全为 0 时右侧金额没有信息量，改为展示 token 数，柱宽也按 token 归一。
function aiUsageBuckets(title,items,emptyText) {
  const showCost=items.some((item)=>(item.cost||0)>0)
  const weightOf=(item)=>showCost?(item.cost||0):(item.tokens||item.requests||0)
  const max=Math.max(1,...items.map(weightOf))
  return `<section class="ai-bucket"><h3>${title}</h3>${items.length?items.slice(0,5).map((item)=>`<div class="ai-bucket-row"><div><b>${label(item.label||item.key)}</b><small>${item.requests} 次 · ${aiTokenText(item.tokens)} tokens${item.failed?` · 失败 ${item.failed}`:''}</small></div><span>${showCost?aiMoneyText(item.cost):aiTokenText(item.tokens)}</span><i style="width:${Math.max(3,Math.round(weightOf(item)/max*100))}%"></i></div>`).join(''):`<p class="muted">${emptyText}</p>`}</section>`
}

function aiUsagePage() {
  const usage=ai.usage
  const ranges=`<div class="ai-usage-ranges">${aiUsageRanges.map(([id,name])=>`<button class="button ${aiUsageRange===id?'primary':'ghost'}" data-action="ai-usage-range" data-id="${id}">${name}</button>`).join('')}</div>`
  if (!usage) return `<div class="record-pane"><div class="record-head"><div><h2>用量统计</h2><p>按令牌 / 模型 / 账号统计调用量与成本</p></div>${ranges}</div>${empty('暂无用量数据')}</div>`
  const logs=usage.logs||[]
  return `<div class="record-pane"><div class="record-head"><div><h2>用量统计</h2><p>统计窗口：${label(aiUsageRangeLabel())} · 自 ${label((usage.since||'').slice(0,10)||'—')} 起</p></div>${ranges}</div>
  <div class="ai-metrics">
    ${aiUsageMetric('请求数',aiTokenText(usage.requests),'次')}
    ${aiUsageMetric('Token 总量',aiTokenText(usage.tokens),'输入 + 输出')}
    ${aiUsageMetric('费用',aiMoneyText(usage.cost),'按模型单价折算')}
    ${aiUsageMetric('成功率',(usage.successRate||0)+'%',`失败 ${usage.failed||0} 次`)}
    ${aiUsageMetric('平均耗时',(usage.avgLatencyMs||0)+' ms','端到端')}
  </div>
  <div class="ai-usage-body">
    <section class="ai-usage-trend"><h3>调用趋势</h3>${(usage.trend||[]).length?aiUsageChart(usage.trend):'<p class="muted">窗口内暂无调用</p>'}</section>
    <div class="ai-usage-buckets">
      ${aiUsageBuckets('按模型',usage.byModel||[],'暂无模型用量')}
      ${aiUsageBuckets('按令牌',usage.byToken||[],'暂无令牌用量')}
      ${aiUsageBuckets('按账号',usage.byAccount||[],'暂无账号用量')}
    </div>
  </div>
  <div class="ai-usage-logs"><h3>调用明细（最近 ${logs.length} 条）</h3>
  ${logs.length?`<div class="table-scroll"><table class="record-table"><thead><tr><th>时间</th><th>来源</th><th>令牌</th><th>模型</th><th>账号</th><th>Token</th><th>费用</th><th>耗时</th><th>状态</th></tr></thead><tbody>${listPageSlice('ai-usage-logs',logs).map((log)=>`<tr><td>${label(date(log.at))}</td><td>${label({api:'对外 API',chat:'助手对话',test:'连通测试'}[log.source]||log.source||'—')}</td><td>${label(log.tokenName||'—')}</td><td>${label(log.model||'—')}</td><td>${label(log.accountLabel||log.account||'—')}</td><td>${aiTokenText(log.totalTokens)}<small>（${log.promptTokens||0} / ${log.outputTokens||0}）</small></td><td>${aiMoneyText(log.cost)}</td><td>${log.latencyMs||0} ms</td><td>${log.status==='success'?'<span class="pill completed"><i></i>成功</span>':'<span class="pill failed"><i></i>失败</span>'}</td></tr>`).join('')}</tbody></table></div>${listPager('ai-usage-logs',logs.length)}`:empty('窗口内暂无调用明细')}
  </div></div>`
}

// ---------- 路由组 ----------

const aiRouteStrategies = [['smart','难度分档'],['cheap','便宜优先'],['failover','永不卡住'],['plan','计划优先'],['fast','最快优先'],['even','均匀分组']]
const aiRouteStrategyName = (id) => (aiRouteStrategies.find(([key])=>key===id)||[,'永不卡住'])[1]
const aiRouteStrategyHints = {
  smart:'长上下文（≥1200 字）先走强模型，短请求先走便宜模型，失败再互相兜底。',
  cheap:'先按单价从低到高尝试，全部失败后升级到更强（更贵）的模型。',
  failover:'严格按成员顺序互为后备：一家挂了，下一个顶上。',
  plan:'按供应商优先级从高到低尝试，付费密钥排在前面。',
  fast:'按最近实测平均延迟从低到高排序，慢的自动降级。',
  even:'按成员顺序尝试，模型内部账号按权重轮询，摊平额度。',
}

function aiRouteSegment(key,options,current) {
  return `<div class="route-segment">${options.map(([value,name])=>`<button type="button" class="route-seg ${String(current)===String(value)?'chosen':''}" data-action="ai-route-setting" data-id="${key}:${value}">${name}</button>`).join('')}</div>`
}

function aiRouteSettingRow(title,desc,control) {
  return `<div class="route-setting-row"><div class="route-setting-copy"><b>${title}</b><small>${desc}</small></div><div class="route-setting-control">${control}</div></div>`
}

function aiRoutesPage(editable) {
  const groups=ai.routeGroups||[]
  const settings=ai.routeSettings||{}
  const templates=ai.routeTemplates||[]
  const excluded=(settings.excludeProviders||[]).length
  return `<div class="record-pane route-pane">
  <div class="record-head"><div><h2>路由组</h2><p>把多个模型合成一条「可互相兜底」的候选链；组名可以直接当 model 调用，客户端不需要关心背后是谁</p></div><span class="count-badge">${groups.length}</span></div>
  ${groups.length?`<div class="table-scroll"><table class="record-table"><thead><tr><th>路由组</th><th>策略</th><th>成员（按兜底顺序）</th><th>状态</th><th class="col-actions">操作</th></tr></thead><tbody>${groups.map((group)=>`<tr><td><b>${label(group.name)}</b><small>${label((group.createdAt||'').slice(0,10)||group.id)}</small></td><td>${label(aiRouteStrategyName(group.strategy))}</td><td>${(group.models||[]).map((name,index)=>`<span class="perm-badge" style="display:inline-block;margin:2px 4px 2px 0">${index+1}. ${label(name)}</span>`).join('')||'—'}</td><td>${aiEnabledPill(group.enabled)}</td><td class="actions">${editable?button('编辑','ai-route-edit',`data-id="${escape(group.id)}"`,'ghost')+button('删除','ai-route-delete',`data-id="${escape(group.id)}"`,'danger'):'—'}</td></tr>`).join('')}</tbody></table></div>`:`<p class="route-empty-hint">还没有路由组，从下面的模板一键开始。</p>`}
  <div class="route-templates">
    <div class="route-templates-head"><h3>从模板开始</h3><span class="muted">用你自己的模型组成，一键添加</span><div class="actions">${editable?button('＋ 新建路由组','ai-route-new','','ghost'):''}</div></div>
    <div class="route-template-grid">${templates.map((template)=>`<article class="route-template">
      <header><h4>${label(template.name)}</h4><div class="route-badges">${(template.badges||[]).map((badge)=>`<span class="route-badge">${label(badge)}</span>`).join('')}</div></header>
      <p>${label(template.description)}</p>
      <div class="route-chips">${(template.suggested||[]).slice(0,4).map((name)=>`<span class="route-chip">${label(name)}</span>`).join('')||'<span class="muted">暂无模型</span>'}</div>
      <div class="actions">${editable?button('添加','ai-route-from-template',`data-id="${escape(template.id)}"`,'primary')+button('先编辑','ai-route-template-edit',`data-id="${escape(template.id)}"`,'ghost'):''}</div>
    </article>`).join('')}</div>
  </div>
  <div class="route-settings">
    <h3>设置</h3>
    ${aiRouteSettingRow('自动创建路由组','新建模型时自动生成同名路由组，省去手工建组',`${editable?`<button type="button" class="route-switch ${settings.autoCreate?'on':''}" data-action="ai-route-toggle" data-id="autoCreate" role="switch" aria-checked="${settings.autoCreate?'true':'false'}"><i></i></button>`:`<span class="muted">${settings.autoCreate?'已开启':'已关闭'}</span>`}${editable?button(excluded?`排除供应商（${excluded}）`:'排除供应商…','ai-route-exclude','','ghost'):''}`)}
    ${aiRouteSettingRow('Agent 列表里的名称','自定义名称不带上供应商前缀',aiRouteSegment('nameInAgent',[['off','关闭'],['custom','自定义'],['on','开启']],settings.nameInAgent||'on'))}
    ${settings.nameInAgent==='custom'?`<div class="route-setting-row route-custom-name"><div class="route-setting-copy"><b>自定义名称</b><small>自动成组时使用的名称前缀</small></div><div class="route-setting-control"><input id="route-custom-name" value="${escape(settings.customName||'')}" placeholder="例如 研发助手">${editable?button('保存','ai-route-custom-name','','ghost'):''}</div></div>`:''}
    ${aiRouteSettingRow('被限流时','账号被限流后的排序方式',aiRouteSegment('onRateLimit',[['keep','保持原位'],['last','排到最后']],settings.onRateLimit||'last'))}
    ${aiRouteSettingRow('迟迟不出字','模型连续多久没有输出就判定卡死，超时自动换下一个',aiRouteSegment('onSilent',[['60','1 分钟'],['120','2 分钟'],['300','5 分钟']],settings.onSilent||'120'))}
    ${aiRouteSettingRow('成员全都忙','全部账号冷却时的重试窗口',aiRouteSegment('allBusy',[['off','关闭'],['1','1 分钟'],['2','2 分钟'],['4','4 分钟']],settings.allBusy||'off'))}
  </div></div>`
}

function aiRouteForm(draft) {
  const chosen=draft.models||[]
  const rest=(ai.models||[]).map((model)=>model.name).filter((name)=>!chosen.includes(name))
  return `<form id="ai-route-form">
  ${field('name','路由组名称（可直接当 model 调用）',draft.name||'','text',true)}
  <div class="form-grid">${select('strategy','路由策略',aiRouteStrategies.map(([id,name])=>option(id,name,draft.strategy||'failover')).join(''))}</div>
  <p class="muted">${aiRouteStrategyHints[draft.strategy]||aiRouteStrategyHints.failover}</p>
  <h3>成员模型 · 按兜底顺序</h3>
  <div class="route-member-list">${chosen.length?chosen.map((name,index)=>`<div class="route-member"><b>${index+1}</b><span>${label(name)}</span><span class="route-member-actions">${button('↑','ai-route-up',`data-id="${index}"`,'ghost')}${button('↓','ai-route-down',`data-id="${index}"`,'ghost')}${button('移除','ai-route-remove',`data-id="${index}"`,'ghost')}</span></div>`).join(''):'<p class="muted">还没有成员，从下面添加模型</p>'}</div>
  <div class="route-member-add">${rest.map((name)=>`<button type="button" class="button ghost" data-action="ai-route-add" data-id="${escape(name)}">＋ ${label(name)}</button>`).join('')||'<span class="muted">所有模型都已加入</span>'}</div>
  <label class="check"><input type="checkbox" name="enabled" ${draft.enabled===false?'':'checked'}> 启用该路由组</label>
  <p class="muted">调用示例：<code>{"model":"${escape(draft.name||'<路由组名称>')}"}</code>，客户端不需要知道背后用了哪个模型。</p>
  <div class="actions"><button class="button primary">${draft.id?'保存路由组':'创建路由组'}</button>${button('取消','close','','ghost')}</div></form>`
}

function openAIRouteDialog(draft,title) {
  aiRouteDraft=draft
  dialog(title||(draft.id?'编辑路由组':'新建路由组'),aiRouteForm(draft))
}

async function saveRouteSettings(patch) {
  const result=await api('/ai/route-settings','PUT',{...(ai.routeSettings||{}),...patch})
  Object.assign(ai,result)
  refreshContent()
  toast('路由设置已保存')
}

function aiRouteTemplate(id) {
  return (ai.routeTemplates||[]).find((item)=>item.id===id)
}

function aiRouteUniqueName(name) {
  const names=(ai.routeGroups||[]).map((group)=>String(group.name||''))
  if (!names.includes(name)) return name
  for (let index=2;index<20;index++) {
    const candidate=`${name} ${index}`
    if (!names.includes(candidate)) return candidate
  }
  return `${name} ${Date.now().toString(36)}`
}

function aiProviderForm(draft) {
  const isNew=!(ai.providers||[]).some((item)=>item.code===draft.code)
  return `<form id="ai-provider-form"><div class="form-grid">${field('code','接入标识',draft.code,'text',true)}${field('name','显示名称',draft.name,'text',true)}</div>
  ${field('baseUrl','上游地址',draft.baseUrl,'text',true)}
  ${draft.protocol && draft.protocol!=='openai-chat'?`<p class="callout error">原协议 ${escape(draft.protocol)} 当前无法调用。请将上游地址改为 OpenAI Chat Completions 兼容地址后保存。</p>`:''}
  <div class="form-grid">${select('protocol','上游协议',aiProtocols.map(([v,n])=>option(v,n,'openai-chat')).join(''))}${field('priority','优先级',draft.priority??10,'number')}</div>
  ${field('description','说明',draft.description||'')}${field('apiKey','主 Key（留空沿用原值）','','password')}
  <h3>账号池（${(draft.accounts||[]).length}）</h3>
  ${(draft.accounts||[]).length?draft.accounts.map((account,i)=>`<div class="ai-binding"><div class="form-grid">${field('account-label-'+i,'账号标签',account.label||('账号 '+(i+1)))}${field('account-key-'+i,'API Key（留空沿用原值）','','text')}</div><label class="check"><input type="checkbox" name="account-enabled-${i}" ${account.enabled===false?'':'checked'}> 启用</label>${button('移除','ai-account-remove',`data-id="${i}"`,'ghost')}</div>`).join(''):'<p class="muted">尚未配置账号，可稍后添加</p>'}
  ${button('＋ 添加账号','ai-account-add','','ghost')}
  <label class="check"><input type="checkbox" name="enabled" ${draft.enabled===false?'':'checked'}> 启用该接入</label>
  <div class="actions"><button class="button primary">保存接入</button>${isNew?'':button('删除接入','ai-provider-delete',`data-id="${escape(draft.code)}"`,'danger')}${button('取消','close','','ghost')}</div></form>`
}

function openAIProviderDialog(draft,title) {
  aiProviderDraft=draft
  dialog(title||(draft.code?'编辑账号接入':'新建账号接入'),aiProviderForm(draft))
}

function syncAIProviderDraft() {
  const form=$('#ai-provider-form')
  if (!form || !aiProviderDraft) return
  const input=Object.fromEntries(new FormData(form))
  Object.assign(aiProviderDraft,{code:input.code,name:input.name,baseUrl:input.baseUrl,protocol:input.protocol,priority:Number(input.priority)||0,enabled:Boolean(input.enabled),description:input.description||''})
  ;(aiProviderDraft.accounts||[]).forEach((account,i)=>{
    account.label=input['account-label-'+i]||account.label
    if (input['account-key-'+i]) account.apiKey=input['account-key-'+i]
    account.enabled=Boolean(input['account-enabled-'+i])
  })
}

function aiModelForm(draft) {
  const accounts=(ai.providers||[]).flatMap((provider)=>(provider.accounts||[]).map((account)=>({ref:account.ref,label:provider.name+' · '+(account.label||'账号'),keyHint:account.keyHint})))
  const bindings=draft.accounts||[]
  return `<form id="ai-model-form">${field('name','对外模型名',draft.name,'text',true)}
  <div class="form-grid">${field('priceInput','输入单价（元 / 百万 token）',draft.priceInput||0,'number')}${field('priceOutput','输出单价（元 / 百万 token）',draft.priceOutput||0,'number')}</div>
  <p class="muted">单价用于把用量折算成费用；填 0 表示不计费，用量页仍统计 token。</p>
  <h3>供给账号</h3>
  ${accounts.length?accounts.map((account)=>{const binding=bindings.find((item)=>item.ref===account.ref);return `<div class="ai-binding"><label class="check"><input type="checkbox" data-ai-ref="${escape(account.ref)}" ${binding?'checked':''}> ${label(account.label)} <small>${label(account.keyHint)}</small></label><div class="form-grid">${field('upstream-'+account.ref,'上游模型名',binding?.upstream||'')}${field('weight-'+account.ref,'权重',binding?.weight||1,'number')}</div></div>`}).join(''):empty('请先在「账号接入」添加账号')}
  <label class="check"><input type="checkbox" name="setDefault" ${draft.default?'checked':''}> 设为默认模型</label>
  <div class="actions"><button class="button primary">保存模型</button>${button('取消','close','','ghost')}</div></form>`
}

function openAIModelDialog(draft,title) {
  aiModelDraft=draft
  dialog(title||(draft.name?'编辑模型':'新建模型'),aiModelForm(draft))
}

function aiCurrentProviderDraft() {
  if (!aiProviderDraft) {
    const found=(ai.providers||[]).find((item)=>item.code===selectedConfig)
    aiProviderDraft=found?structuredClone(found):{code:'',name:'',baseUrl:'',protocol:'openai-chat',priority:10,enabled:true,description:'',apiKey:'',accounts:[]}
    aiProviderDraft.accounts ||= []
  }
  return aiProviderDraft
}

function aiCurrentAssistantDraft() {
  if (!aiAssistantDraft) aiAssistantDraft=structuredClone(ai.assistant||{})
  aiAssistantDraft.skills ||= []
  return aiAssistantDraft
}

function scrollChatBottom(force=false) {
  const log=$('#chat-log')
  if (!log) return
  if (!force && log.scrollHeight-log.scrollTop-log.clientHeight>160) return
  log.scrollTop=log.scrollHeight
  const jump=$('#cw-jump')
  if (jump) jump.hidden=true
}

function appendChat(html) {
  const log=$('#chat-log')
  if (!log) return
  log.insertAdjacentHTML('beforeend',html)
  scrollChatBottom(false)
}

function replaceChatTyping(id,html) {
  const node=Array.from(document.querySelectorAll('.cw-typing')).find((item)=>item.dataset.agent===String(id))
  const holder=document.createElement('div')
  holder.innerHTML=html
  const next=holder.firstElementChild
  if (node && next) node.replaceWith(next)
  else if (next) appendChat(html)
  scrollChatBottom(false)
}

function cwTyping(agent) {
  return `<div class="cw-msg cw-typing" data-agent="${escape(agent.id)}">${cwAvatar(agent)}<div class="cw-msg-body"><div class="cw-msg-head"><b>${label(agent.name)}</b><span class="cw-role">正在输入</span></div><div class="cw-bubble cw-typing-bubble"><i></i><i></i><i></i></div></div></div>`
}


// ---------- 图片附件 ----------
// 与后端 service.SanitizeImages 同口径：单张 ≤5MB、最多 6 张、只收 data:image/。
const CHAT_IMAGE_MAX_BYTES = 5 * 1024 * 1024
const CHAT_IMAGE_MAX_COUNT = 6
let chatImageSeq = 0

// filesToImages 把 File 列表转成 dataURL 附件，超限的静默跳过并返回跳过数。
function filesToImages(files) {
  const list = Array.from(files||[]).filter((file)=>file && file.type && file.type.startsWith('image/'))
  return Promise.all(list.map((file)=>new Promise((resolve)=>{
    if (file.size > CHAT_IMAGE_MAX_BYTES) return resolve(null)
    const reader=new FileReader()
    reader.onload=()=>resolve({id:++chatImageSeq,name:file.name||'图片',dataUrl:String(reader.result||'')})
    reader.onerror=()=>resolve(null)
    reader.readAsDataURL(file)
  }))).then((items)=>items.filter(Boolean))
}

// addChatImages 追加图片附件：受总张数限制，超出部分提示用户。
async function addChatImages(files) {
  if (chat.imagesLoading) return 0
  const room=CHAT_IMAGE_MAX_COUNT-chat.images.length
  if (room<=0) { toast(`最多 ${CHAT_IMAGE_MAX_COUNT} 张图片`,true); return 0 }
  chat.imagesLoading=true
  refreshContent()
  let added=[]
  try {
    added=(await filesToImages(files)).slice(0,room)
  } finally {
    chat.imagesLoading=false
  }
  if (!added.length) {
    refreshContent()
    toast('图片读取失败或超过大小限制（单张 ≤5MB）',true)
    return 0
  }
  chat.images=[...chat.images,...added]
  refreshContent()
  return added.length
}

function removeChatImage(id) {
  chat.images=chat.images.filter((item)=>item.id!==id)
  refreshContent()
}

// 附件预览条：横向缩略图 + 单张移除。
function cwImageStrip() {
  if (!chat.images.length && !chat.imagesLoading) return ''
  const thumbs=chat.images.map((item)=>`<figure class="cw-img-thumb" title="${escape(item.name)}">
      <img src="${escape(item.dataUrl)}" alt="${escape(item.name)}">
      <button type="button" class="cw-img-del" data-action="chat-image-remove" data-id="${item.id}" aria-label="移除图片">×</button>
    </figure>`).join('')
  const loading=chat.imagesLoading?'<figure class="cw-img-thumb cw-img-loading"><span>读取中…</span></figure>':''
  return `<div class="cw-img-strip">${thumbs}${loading}</div>`
}

function patchChatNode(node,next) {
  if (node.isEqualNode(next)) return
  if (node.nodeName!==next.nodeName) {
    node.replaceWith(next)
    return
  }
  if (!(node instanceof Element)) {
    node.nodeValue=next.nodeValue
    return
  }
  if (node instanceof HTMLTextAreaElement && node===document.activeElement) return
  if (node.matches('details[data-stage]') && next.hasAttribute('data-stage-running') && !node.hasAttribute('data-stage-running')) node.open=true
  for (const attr of [...node.attributes]) {
    if (attr.name!=='open' && !next.hasAttribute(attr.name)) node.removeAttribute(attr.name)
  }
  for (const attr of next.attributes) {
    if (attr.name!=='open' && node.getAttribute(attr.name)!==attr.value) node.setAttribute(attr.name,attr.value)
  }
  const children=[...node.childNodes]
  const incoming=[...next.childNodes]
  for (let index=0;index<incoming.length;index++) {
    if (children[index]) patchChatNode(children[index],incoming[index])
    else node.append(incoming[index])
  }
  for (const child of children.slice(incoming.length)) child.remove()
}

function patchChatTimeline(log,html) {
  const template=document.createElement('template')
  template.innerHTML=html
  const children=[...log.children]
  const rows=new Map(children.map((row)=>[row.dataset.chatKey,row]))
  let position=log.firstElementChild
  for (const incoming of [...template.content.children]) {
    const row=rows.get(incoming.dataset.chatKey)
    if (!row || row.nodeName!==incoming.nodeName) {
      log.insertBefore(incoming,position)
      continue
    }
    if (row!==position) log.insertBefore(row,position)
    patchChatNode(row,incoming)
    rows.delete(incoming.dataset.chatKey)
    position=row.nextElementSibling
  }
  for (const row of rows.values()) row.remove()
}

function refreshChatTurn(timelineOnly=false) {
  if (page!=='chat') return
  const input=$('#chat-form textarea')
  if (!timelineOnly && input?.dataset.composing==='true') {
    input.dataset.refreshAfterComposition='true'
    timelineOnly=true
  }
  const selection=input && document.activeElement===input?[input.selectionStart,input.selectionEnd]:null
  const log=$('#chat-log')
  const scroll=log?.scrollTop||0
  const follow=!log || log.scrollHeight-scroll-log.clientHeight<120
  const detailsKey=(item)=>{
    if (item.matches('.cw-execution-steps')) return item.closest('[data-chat-key]')?.dataset.chatKey
    const task=item.closest('[data-task]')?.dataset.task
    return task?`task:${task}:${item.dataset.stage}`:null
  }
  const opened=new Set([...document.querySelectorAll('#chat-log details[open]')].map(detailsKey).filter(Boolean))
  if (timelineOnly && log) patchChatTimeline(log,cwConversationContent())
  else refreshContent(false)
  for (const item of document.querySelectorAll('#chat-log details')) {
    if (opened.has(detailsKey(item))) item.open=true
  }
  if (selection && !timelineOnly) {
    const next=$('#chat-form textarea')
    next.focus({preventScroll:true})
    next.setSelectionRange(...selection)
  }
  if (follow) scrollChatBottom(true)
  else $('#chat-log').scrollTop=scroll
  refreshTaskFlow()
}

async function readChatTurn(url, payload, signal, onEvent) {
  const response=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json','X-Demo-Role':role},body:JSON.stringify(payload),signal})
  if (!response.ok) throw new Error((await response.json().catch(()=>({}))).error||`请求失败（${response.status}）`)
  await readChatEvents(response,onEvent)
}

export async function readChatEvents(response,onEvent) {
  const reader=response.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer=''
  let failure=''
  let finished=false
  while (true) {
    const {done,value}=await reader.read()
    if (done) break
    buffer+=value
    let boundary
    while ((boundary=/\r?\n\r?\n/.exec(buffer))) {
      const block=buffer.slice(0,boundary.index)
      buffer=buffer.slice(boundary.index+boundary[0].length)
      const lines=block.split(/\r?\n/)
      const event=lines.find((line)=>line.startsWith('event:'))?.slice(6).trim()
      const json=lines.filter((line)=>line.startsWith('data:')).map((line)=>line.slice(5).trimStart()).join('\n')
      if (!json) continue
      const data=JSON.parse(json)
      if (event==='error') failure=data.detail||'发送失败，请重试。'
      if (event==='done') {
        finished=true
        if (data.error && !failure) failure='处理未完成，请查看任务详情。'
      }
      onEvent(event,data)
    }
  }
  if (failure || !finished) throw new Error(failure||'连接已中断，未收到处理结果。')
}

const chatExecutions = new Map()
let pendingChatExecution

function currentChatExecution() {
  return [...chatExecutions.values()].find((job)=>job.sessionId===chat.sessionId)
}

function refreshChatExecution() {
  if ($('#chat-log')) refreshChatTurn()
  refreshChatTabs()
}

// 只重画标签栏：执行开始/结束都要让加载圈立刻跟上，而重建整页会把输入框焦点和
// 草稿节点冲掉。用整体替换 tablist 内容的方式重绘，并同步保留横向滚动位置。
function refreshChatTabs() {
  const list=document.querySelector('.cw-tabs')
  if (!list) return
  const left=list.scrollLeft
  list.innerHTML=cwSessionTabs()
  list.scrollLeft=left
}

function refreshLiveExecution(execution) {
  if (page!=='chat' || chat.sessionId!==execution.sessionId) return
  const log=$('#chat-log')
  if (!log) return
  const key=`execution:${execution.id}`
  const row=[...log.children].find((item)=>item.dataset.chatKey===key)
  if (!row) {
    refreshChatTurn(true)
    return
  }
  const follow=log.scrollHeight-log.scrollTop-log.clientHeight<120
  const template=document.createElement('template')
  template.innerHTML=cwExecutionProgress(execution)
  const next=template.content.firstElementChild
  next.dataset.chatKey=key
  patchChatNode(row,next)
  if (follow) scrollChatBottom(true)
}

async function watchChatExecution(execution) {
  if (chatExecutions.has(execution.id)) return
  chatExecutions.set(execution.id, execution)
  if (chat.sessionId===execution.sessionId) refreshChatExecution()
  else refreshChatTabs()
  const user = db.user.name
  let frame=0
  const scheduleRefresh=()=>{
    if (frame || page!=='chat' || chat.sessionId!==execution.sessionId) return
    frame=requestAnimationFrame(()=>{
      frame=0
      if (db.user.name===user) refreshLiveExecution(execution)
    })
  }
  try {
    while (db.user.name===user) {
      let delay = 700
      try {
        const path=`/chat/executions/${encodeURIComponent(execution.id)}`
        let streamDone=false
        if (execution.status==='running') {
          try {
            const response=await fetch(`/api${path}/events`,{headers:{'X-Demo-Role':role}})
            if (!response.ok || !response.headers.get('Content-Type')?.includes('text/event-stream')) throw new Error('进展流暂不可用')
            await readChatEvents(response,(event,data)=>{
              if (db.user.name!==user) return
              if (event==='ready' && execution.reconnecting) {
                execution.reconnecting=false
                scheduleRefresh()
              }
              if (event==='progress' && data.version!==execution.progress?.version) {
                execution.progress=data
                scheduleRefresh()
                // 进度帧很密，每几帧才向后端要一次实时 diff，执行中也能像 git 一样看到改动在累积。
                execution.diffTick=(execution.diffTick||0)+1
                if (execution.diffTick%4===0 && !execution.diffBusy) {
                  execution.diffBusy=true
                  api(`/chat/executions/${encodeURIComponent(execution.id)}/diff`).then((live)=>{
                    // 只在仍在执行时覆盖，避免把收口后的最终 diff 冲掉。
                    if (live && execution.status==='running') {
                      execution.diff=live
                      scheduleRefresh()
                    }
                  }).catch(()=>{}).finally(()=>{execution.diffBusy=false})
                }
              }
              if (event==='done') {
                streamDone=true
                execution.status=data.status||execution.status
                execution.reconnecting=false
                scheduleRefresh()
              }
            })
          } catch {
            if (!streamDone && !execution.reconnecting) {
              execution.reconnecting=true
              scheduleRefresh()
            }
          }
        }
        const job=streamDone || execution.status!=='running'?execution:await api(path)
        if (db.user.name!==user) return
        if (streamDone || job.status!=='running') {
          execution.status=job.status
          execution.reconnecting=false
          scheduleRefresh()
          if (chat.sessionId===job.sessionId) {
            const messages = await api(`/chat/sessions/${encodeURIComponent(job.sessionId)}/messages`)
            if (chat.sessionId===job.sessionId && db.user.name===user) chat.messages=messages
          }
          return
        }
      } catch (error) {
        if ([401,403,404].includes(error.status)) return
        delay=4000
        if (!execution.reconnecting) {
          execution.reconnecting=true
          refreshChatExecution()
        }
      }
      await new Promise((resolve)=>setTimeout(resolve,delay))
    }
  } finally {
    if (frame) cancelAnimationFrame(frame)
    chatExecutions.delete(execution.id)
    refreshChatTabs()
    if (chat.sessionId===execution.sessionId && $('#chat-log')) {
      refreshChatTurn()
      const input=$('#chat-form textarea')
      if (input) cwResizeComposer(input)
    }
  }
}

async function submitChatExecution(question) {
  if (!can('work:create')) throw new Error('当前账号没有执行项目任务的权限')
  if (chat.talking || currentChatExecution()) return
  // 指纹只带附件 id（避免把大 dataURL 再序列化一遍），请求体里才带真正的图片数据。
  const attachments=chat.images
  const executorForModel=(chat.executors||[]).find((item)=>item.id===chat.executor)
  const filteredModel=typeof chat.model==='string'&&executorForModel?.models?.length&&!executorForModel.models.includes(chat.model)
  const modelForRun=typeof chat.model==='string'&&!filteredModel?chat.model:''
  if (filteredModel) toast(`模型「${chat.model}」不属于当前执行器，已按自动发送`,true)
  // 与平台通道一致：选中的业务线/小队/能力包作为上下文发给执行器，页面仍展示用户原话。
  const expertContext=cwExpertContext()
  const requestQuestion=expertContext?`${expertContext}\n\n${question}`:question
  const input={sessionId:chat.sessionId,question:requestQuestion,executor:chat.executor,model:modelForRun,workspaceId:chat.workspaceId,permission:chat.perm,approveTests:Boolean(chat.approveTests),workIssueId:cwWorkIssueID(),images:attachments.map((item)=>item.id)}
  const fingerprint=JSON.stringify(input)
  if (pendingChatExecution?.fingerprint!==fingerprint) {
    const random=Array.from(crypto.getRandomValues(new Uint8Array(16)),(byte)=>byte.toString(16).padStart(2,'0')).join('')
    pendingChatExecution={fingerprint,request:{...input,images:attachments.map((item)=>item.dataUrl),id:`exec-${random}`}}
  }
  chat.talking=true
  chat.sendError=''
  refreshChatExecution()
  try {
    const job=await api('/chat/executions','POST',pendingChatExecution.request)
    pendingChatExecution=undefined
    chat.approveTests=false
    if (!chat.sessions.some((session)=>session.id===job.sessionId)) {
      const linked=(work.issues||[]).find((item)=>item.id===input.workIssueId)
      const title=linked?.title||cwTitleFromQuestion(question)||Array.from(question||'图片任务').slice(0,24).join('')
      cwRememberSession({id:job.sessionId,title,workIssueId:input.workIssueId,created:job.started,updated:job.started})
    }
    chat.sessionId=job.sessionId
    cwSaveSessionConfig(chat.sessionId)
    if (chat.draft.trim()===question) chat.draft=''
    chat.images=[]
    if (job.status==='running') {
      chat.messages.push({role:'user',content:question,images:attachments.map((item)=>item.dataUrl),at:job.started})
      refreshChatTurn()
    }
    void watchChatExecution(job)
  } catch (error) {
    chat.sendError=error.status ? error.message : '暂时无法确认任务是否已受理。再次发送相同内容可查询或续交这次任务。'
  } finally {
    chat.talking=false
    refreshChatExecution()
  }
}

async function sendChatTurn(question, task, resume='') {
  if (chat.busy || chat.talking || currentChatExecution()) return
  if (!task && cwExecutorActive()) {
    await submitChatExecution(question)
    return
  }
  const attachments=resume?[]:chat.images
  const images=attachments.map((item)=>item.dataUrl)
  if (!resume && !question && !images.length) return
  const previous=chat.sessionId
  const controller=new AbortController()
  chat.controller=controller
  const message={role:'user',content:question,images,at:new Date().toISOString()}
  if (task) {
    chat.busy=true
    chat.activeTask=resume
  } else {
    chat.talking=true
    chat.messages.push(message)
  }
  chat.sendError=''
  chat.menu=''
  chat.quickOpen=chat.expertOpen=chat.skillsOpen=false
  if (!resume) {
    chat.draft=''
    chat.images=[]
  }
  refreshChatTurn()
  let accepted=false
  let taskSession
  let stageFailure=''
  // 增量渲染节流：模型逐字推送时不必每次都重排整棵会话树。
  let liveRenderFrame=0
  function refreshLiveStage() {
    if (liveRenderFrame) return
    liveRenderFrame=requestAnimationFrame(()=>{
      liveRenderFrame=0
      refreshChatTurn(true)
    })
  }
  try {
    const workIssueId=cwWorkIssueID()
    // 平台模型通道只发平台模型/路由组；本机执行器模型名走 submitChatExecution，不在这里透传，避免 404。
    // 选中的小队/能力包不能作为后端业务线 ID，剥离前缀后只作为问题上下文注入；
    // 页面上显示的消息仍是用户原话（message 已入列），只有发给后端的 question 带上下文。
    const expertContext=cwExpertContext()
    const requestQuestion=expertContext?`${expertContext}\n\n${question}`:question
    const expertGroup=cwExpertGroup()
    const base={question:requestQuestion,model:cwPlatformModel(chat.model),images}
    const payload=task
      ? {...base,sessionId:resume,inConversation:true,conversationId:previous,group:expertGroup,advance:Boolean(resume),skills:[...chat.skills],workspaceId:chat.workspaceId,permission:chat.perm}
      : {...base,sessionId:previous,conversationOnly:true,platformActions:can('work:view') && db.user.type!=='consumer',expertGroup,workspaceId:chat.workspaceId,workIssueId}
    await readChatTurn(task?'/api/chat/pipeline-stream':'/api/chat/stream',payload,controller.signal,(event,data)=>{
      if (event==='conversation' || (event==='session' && !task)) {
        chat.sessionId=data.id
        // 新会话生成后，把本轮用的设置落到它名下，下次切回来还是这一套。
        cwSaveSessionConfig(chat.sessionId)
        cwRememberSession(data)
        refreshChatTurn()
      } else if (event==='expert_session' && !task) {
        accepted=true
        cwRememberSession(data)
        refreshChatTurn(true)
      } else if (event==='session' && task) {
        taskSession=data
        accepted=true
        chat.activeTask=data.id
        chat.teamTask=data.id
        chat.teamStarting=false
        cwRememberSession(data)
        refreshChatTurn()
      } else if (event==='pipeline' && taskSession) {
        taskSession={...taskSession,pipeline:data}
        cwRememberSession(taskSession)
        refreshChatTurn(true)
      } else if ((event==='stage_delta' || event==='stage_wait') && taskSession) {
        const live=chat.liveStage
        const previous=live?.taskId===taskSession.id && live.id===data.id?live.text:''
        if (event==='stage_wait' && previous) return
        chat.liveStage={taskId:taskSession.id,id:data.id,text:previous+(data.delta||''),wait:Number(data.seconds)||0}
        refreshLiveStage()
      } else if (event==='answer' && !task) {
        accepted=true
        chat.messages.push({role:'assistant',name:data.executor||'AI 助手',content:data.content,at:new Date().toISOString()})
      } else if (event==='tool_start' && !task) {
        accepted=true
        chat.messages.push({role:'tool',tool:data.name,args:data.args,step:data.step,risk:data.risk,content:'执行中…',at:new Date().toISOString()})
        refreshChatTurn(true)
      } else if (event==='tool_progress' && !task) {
        const index=cwLastToolIndex(data.name)
        if (index>=0) {
          const item=chat.messages[index]
          if (data.stage && item.progressStage!==data.stage) item.progressText=''
          if (data.stage) item.progressStage=data.stage
          if (data.status) item.progressStatus=data.status==='running'?'进行中':data.status
          if (data.delta) item.progressText=(item.progressText||'')+data.delta
          if (data.event==='stage_wait') item.progressStatus=`等待模型响应 ${data.seconds||0}s`
          refreshChatTurn(true)
        }
      } else if (event==='tool_end' && !task) {
        const index=cwLastToolIndex(data.name,data.step)
        if (index>=0) chat.messages[index]={...chat.messages[index],content:data.result||'',cancelled:Boolean(data.cancelled),failed:Boolean(data.failed),workIssueId:data.workIssueId,runId:data.runId,visualStatus:data.visualStatus,visualImage:data.visualImage}
        if (data.workIssueId) work.loaded=false
        if (data.runId) {
          const owner=db.user.name
          void api(`/runs/${encodeURIComponent(data.runId)}`).then((run)=>{
            if (db.user.name===owner) {
              db.runs[run.id]=run
              if (page==='home') refreshContent(false)
            }
          }).catch(()=>{})
        }
        refreshChatTurn(true)
      } else if (event==='approval_request' && !task) {
        accepted=true
        chat.messages.push({role:'approval',approvalId:data.id,tool:data.tool,args:data.args,reason:data.reason,hint:data.hint,status:'pending',at:new Date().toISOString()})
        refreshChatTurn(true)
      } else if (event==='agent_error') {
        stageFailure=`${data.name||'当前步骤'}：${data.detail||'执行失败'}`
      } else if (event==='model') {
        chat.modelName=data.name
      }
      if (event==='scope' && task && data.requested==='full' && data.approvalMode!=='full_access') {
        chat.messages.push({role:'notice',content:'这次任务按默认权限执行。',at:new Date().toISOString()})
      }
    })
  } catch(error) {
    if (!accepted && !resume) {
      chat.messages=chat.messages.filter((item)=>item!==message)
      if (!chat.draft && !chat.images.length) {
        chat.draft=question
        chat.images=attachments
      }
    }
    if (error.name!=='AbortError') chat.sendError=stageFailure||error.message
  } finally {
    chat.controller=null
    if (task) {
      chat.busy=false
      chat.activeTask=''
    } else chat.talking=false
    cancelAnimationFrame(liveRenderFrame)
    chat.liveStage=null
    refreshChatTurn()
  }
}

// 左上角不再是笼统的「工作空间」，而是当前组织（租户）：平台管理者显示全域，其他人显示所属客户。
function workspaceCard() {
  const user = db.user||{}
  const cross = user.type==='platform_admin'
  const counts = db.tenants?.counts || {}
  const title = cross ? t('平台全域') : (user.orgId ? orgName(user.orgId) : (user.space || t('研发空间')))
  const sub = cross
    ? t('平台管理者 · {n} 家客户 · {m} 位 C 端', {n:counts.enterprise||0, m:counts.personal||0})
    : `${t(identities[user.type]||roleLabel(user.role))} · ${user.type==='consumer'?t('个人空间'):t('本客户')}`
  const inner = `<span class="workspace-icon">${ico('building',16)}</span><span class="workspace-text"><b>${label(title)}</b><small>${escape(sub)}</small></span><span class="workspace-dot"></span>`
  if (!can('org:view')) return `<div class="workspace">${inner}</div>`
  return `<button type="button" class="workspace workspace-link" data-action="navigate" data-id="orgs" title="打开组织与成员">${inner}</button>`
}

// navBadgeCount 侧边栏角标数据源：优先用后端实时摘要（pulse），
// 它是唯一权威口径且会被 SSE 主动推送；接口不可用时回落到本地 runs 快照，
// 保证离线/旧后端也不会出现「角标恒为 0」。
function navBadgeCount(id) {
  const live = pulse.loaded
  // 回落也要和页面口径一致：待审批 + 未读提醒，否则 SSE 没连上时角标偏小。
  if (id==='inbox') return live ? (pulse.data.pendingApprovals||0)+(pulse.data.inboxUnread||0) : pendingApprovals().length+(work.inbox||[]).filter((item)=>!item.read).length
  // 审批页仍是独立页（收件箱的一个 tab 与它同源），角标取审批数。
  if (id==='approvals') return live ? (pulse.data.pendingApprovals||0) : pendingApprovals().length
  if (id==='work') return live ? (pulse.data.issues?.review||0)+(pulse.data.failedIssues||0) : 0
  return 0
}

function shell() {
  const active = pages[page] || {}
  const hub = hubOf(page)?.[1]
  const currentKey = hub?.base || page
  const group = hub?.label || navGroupFor(page)
  const activeLabel = hub?.tabs.find(([id])=>id===page)?.[1] || active.label || ''
  const initial = (db.user.name || roleLabel(db.user.role) || '访').slice(0,1)
  const consumer = db.user.type==='consumer'
  const landingPage = consumer?'chat':'home'
  const navToggleLabel = t(navCollapsed?'展开侧栏':'收起侧栏')
  return `<div class="shell ${navCollapsed?'nav-collapsed':''}"><aside class="sidebar">
  <div class="sidebar-head">
    <button type="button" class="brand" data-action="navigate" data-id="${landingPage}" aria-label="打开${pages[landingPage].label}"><span class="logo">${ico('sparkle',20)}</span><span class="brand-text"><b>OpenIter</b><small>Agentic Delivery OS</small></span></button>
    <button type="button" class="nav-toggle" data-action="nav-toggle" title="${navToggleLabel}" aria-label="${navToggleLabel}" aria-controls="side-nav" aria-expanded="${!navCollapsed}">${ico('panel-left',17)}</button>
  </div>
  ${workspaceCard()}
  <nav class="side-nav" id="side-nav" aria-label="主导航">${nav.map(([title,items])=>{
    const visible=items.filter(([id])=>(consumer?id==='chat':true) && canNavigateItem(id))
    if (!visible.length) return ''
    return `<section class="nav-group">${consumer?'':`<p class="nav-group-label">${t(title)}</p>`}${visible.map(([id,description])=>{
      const meta=pages[id]
      // 收件箱与任务工作台共用实时摘要做角标，点进去就是这些待办。
      const count=navBadgeCount(id)
      const navLabel=t(meta.label)
      return `<button type="button" class="nav-item ${id===currentKey?'active':''}" data-action="navigate" data-id="${id}" ${id===currentKey?'aria-current="page"':''} aria-label="${escape(navLabel)}" title="${escape(navLabel)}${description?` · ${escape(t(description))}`:''}"><span class="nav-icon">${ico(meta.icon,18)}</span><span class="nav-label">${navLabel}</span>${count?`<i class="nav-badge" aria-label="${count} ${t('项待办')}">${count>99?'99+':count}</i>`:''}${id===currentKey?'<i class="nav-active-dot"></i>':''}</button>`
    }).join('')}</section>`
  }).join('')}  </nav>
  <div class="sidebar-foot"><div class="side-status"><span class="connection"></span><span>${db.demo?'本地演示模式':'协作空间已连接'}</span></div><div class="side-meta"><span>${Array.isArray(db.effectiveCodes)?db.effectiveCodes.length:'—'} 项权限 · ${escape(identityLabel())}</span><span>v2.0</span></div></div>
</aside><div class="main">
  <header class="topbar"><div class="breadcrumb"><span>${escape(group)}</span>${ico('chevron-right',13)}<b>${escape(activeLabel)}</b></div><div class="topbar-tools"><form class="search-trigger" id="global-search-bar" role="search"><input id="global-search-input" name="query" type="search" value="${escape(globalSearchValue)}" placeholder="搜索需求、运行、报告…（回车搜索）" aria-label="全局搜索">${ico('search',16)}<kbd>⌘K</kbd></form><div class="theme-wrap"><button type="button" class="theme-btn" data-action="theme-toggle" aria-expanded="false" aria-label="切换配色与明暗" title="切换配色与明暗">${ico('palette',15)}<span class="theme-dot ${theme}" id="theme-dot"></span></button>${themeMenu()}</div>${db.demo?`<select id="role" class="role-select" aria-label="切换演示身份">${identityGroups.map((group)=>`<optgroup label="${group.label}">${group.ids.map((id)=>option(id,identities[id],role)).join('')}</optgroup>`).join('')}</select>`:''}
  <div class="user-wrap">
    <button type="button" class="user-trigger" data-action="user-menu" aria-expanded="false" aria-haspopup="menu" title="${escape(db.user.name)} · ${label(identityLabel())}">
      <span class="avatar top-avatar">${label(initial)}</span>${ico('chevron-down',12)}
    </button>
    <div class="user-menu" id="user-menu" role="menu" hidden>
      <div class="user-menu-head"><span class="avatar">${label(initial)}</span><div class="user-menu-copy"><b>${escape(db.user.name)}</b><small>${label(identityLabel())}</small></div></div>
      ${db.demo?'':`<button type="button" class="user-menu-item" role="menuitem" data-action="profile-settings">${ico('user',14)} 个人设置</button>
      <button type="button" class="user-menu-item" role="menuitem" data-action="change-password">${ico('key',14)} 修改密码</button>
      <button type="button" class="user-menu-item" role="menuitem" data-action="logout">${ico('arrow-up-right',14)} 退出登录</button>`}
    </div>
  </div></div></header>
  <main id="content">${currentPage()}</main>
</div><div id="global-search-panel-host">${globalSearchResults()}</div></div>`
}

const graphObserver = new ResizeObserver(()=>{
  const graph=$('.dag')
  if (graph) {
    sizeGraph(graph)
    drawEdges()
  }
})
let graphScroll = [0,0]
let graphZoom = 1
let linkFrom = ''
let graphGesture
let ignoreGraphClick = false
// 右侧属性面板默认收起：进入编排页先看全图，点节点或底部「节点属性」再展开。
let inspectorOpen = false
// 必须与 style.css 里 .graph-item 的实际尺寸保持一致，
// 否则连线终点、自动排版间距、画布范围都会算偏。
const graphCard = {width:200,height:62}
const graphLimit = 6000
const canEditFlow = () => can('template:edit')

function render() { $('#app').innerHTML = shell(); mountGraph(); applyDOM(); if (page==='chat') requestAnimationFrame(()=>scrollChatBottom(true)) }

// ---------- 顶栏全局搜索 ----------
// 输入框里回车即搜，结果直接铺在页面下方的结果面板里，不再弹窗。
const globalSearchIndex = () => {
  const items=[]
  for (const run of runs()) items.push({type:'任务',title:run.intent?.title||run.id,key:run.id,search:[run.id,run.intent?.title,run.intent?.description].filter(Boolean).join(' '),attrs:jumpAttrs({target:'runs',run:run.id})})
  for (const issue of work.issues||[]) items.push({type:'看板',title:issue.title||issue.id,key:issue.id,search:[issue.id,issue.title,issue.description,issue.assignee].filter(Boolean).join(' '),attrs:jumpAttrs({target:'work',issue:issue.id})})
  for (const config of Object.values(db.configs||{})) items.push({type:'智能体',title:config.name||config.id,key:config.id,search:[config.id,config.name,config.role,config.prompt].filter(Boolean).join(' '),attrs:jumpAttrs({target:'agent',agent:config.id})})
  for (const template of Object.values(db.templates||{})) items.push({type:'执行蓝图',title:template.name||template.id,key:template.id,search:[template.id,template.name,template.description].filter(Boolean).join(' '),attrs:jumpAttrs({target:'canvas',flow:template.id})})
  for (const flow of Object.values(db.workflows||{})) items.push({type:'工作流',title:flow.name||flow.id,key:flow.id,search:[flow.id,flow.name,flow.description].filter(Boolean).join(' '),attrs:jumpAttrs({target:'canvas',flow:flow.id})})
  for (const server of db.mcpServers||[]) items.push({type:'MCP',title:server.name||server.id,key:server.id,search:[server.id,server.name,server.urlRef,(server.tools||[]).join(' ')].filter(Boolean).join(' '),attrs:jumpAttrs({target:'mcp-server',mcp:server.id})})
  return items
}
const jumpAttrs = (map) => Object.entries(map).filter(([,value])=>value).map(([name,value])=>`data-${name}="${escape(value)}"`).join(' ')
function globalSearchResults() {
  const term=globalSearchTerm.trim().toLowerCase()
  if (!term) return ''
  const matches=globalSearchIndex().filter((item)=>item.search.toLowerCase().includes(term))
  return `<section class="global-search-panel" aria-label="搜索结果">
    <header><b>搜索「${escape(globalSearchTerm.trim())}」</b><span>${matches.length} 个结果</span><button type="button" class="button" data-action="global-search-clear">关闭</button></header>
    ${matches.length?`<ol class="plain-list">${matches.slice(0,50).map((item)=>`<li><span class="pill waiting">${escape(t(item.type))}</span><button type="button" class="jump-link" data-action="jump" ${item.attrs}>${escape(item.title)}</button> <small>${escape(item.key)}</small></li>`).join('')}</ol>`:empty('没有匹配结果')}
  </section>`
}
function refreshGlobalSearchPanel() {
  const host=$('#app')
  if (!host) return
  let panel=$('#global-search-panel-host')
  if (!panel) {
    panel=document.createElement('div')
    panel.id='global-search-panel-host'
    host.append(panel)
  }
  panel.innerHTML=globalSearchResults()
}
function runGlobalSearch(term) {
  globalSearchTerm=String(term||'').trim()
  globalSearchValue=String(term||'')
  refreshGlobalSearchPanel()
  applyDOM()
}
function focusGlobalSearch() {
  const input=$('#global-search-input')
  if (input) { input.focus(); input.select?.() }
}
function clearGlobalSearch() {
  globalSearchTerm=''
  globalSearchValue=''
  const input=$('#global-search-input')
  if (input) input.value=''
  refreshGlobalSearchPanel()
}
function refreshContent(followChat=true) { $('#content').innerHTML = currentPage(); refreshGlobalSearchPanel(); mountGraph(); applyDOM(); if (followChat && page==='chat') requestAnimationFrame(()=>scrollChatBottom(true)) }

function mountGraph() {
  graphObserver.disconnect()
  const graph = $('.dag')
  if (!graph) return
  graph.style.zoom = graphZoom
  const viewport = graph.parentElement
  graph.querySelectorAll('.graph-item').forEach((item)=>placeGraphItem(item,Number(item.dataset.x),Number(item.dataset.y)))
  centerAutoGraph(graph)
  sizeGraph(graph)
  viewport.scrollTo(...graphScroll)
  viewport.addEventListener('scroll', () => { graphScroll = [viewport.scrollLeft,viewport.scrollTop]; renderMinimap() })
  graphObserver.observe(viewport)
  drawEdges()
  renderMinimap()
  if (page==='canvas') updateTrialGraph()
}

// 画布小地图：节点多了以后用来快速定位与跳转（参考 Dify / Figma 的 minimap）。
// 坐标系说明：.dag 上应用了 CSS zoom，所以滚动量是「屏幕像素」，
// 而节点坐标是「图坐标」，两者换算需要除以 graphZoom（与 graphPoint 一致）。
const MINIMAP = {width:168, height:112, pad:6}

function renderMinimap() {
  const map = $('#cf-minimap')
  if (!map) return
  const graph = $('.dag')
  const viewport = graph?.parentElement
  if (!graph || !viewport) return
  const items = [...graph.querySelectorAll('.graph-item')]
  if (!items.length) { map.hidden = true; return }
  // 内容能完整落在视口里时不显示小地图：此时它只是遮挡画布的装饰。
  // 只有需要滚动/定位时才出现（与 Figma / n8n 的行为一致）。
  const {width:contentW, height:contentH} = graphExtent(graph)
  const visibleW = viewport.clientWidth / graphZoom
  const visibleH = viewport.clientHeight / graphZoom
  if (contentW <= visibleW + 8 && contentH <= visibleH + 8) { map.hidden = true; return }
  map.hidden = false
  const scale = Math.min(
    (MINIMAP.width - MINIMAP.pad*2) / contentW,
    (MINIMAP.height - MINIMAP.pad*2) / contentH,
  )
  // 节点：用实际渲染尺寸（CSS 里的 .graph-item 是 200x62，不是 graphCard 常量）。
  const first = items[0]
  const nodeW = first.offsetWidth || graphCard.width
  const nodeH = first.offsetHeight || graphCard.height
  // 节点类型直接从 flowDraft 查，比从 classList 反推更可靠（class 里还混着 chosen）。
  const kindOf = new Map((flowDraft?.nodes||[]).map((n)=>[n.id,n.kind]))
  const dots = items.map((item)=>{
    const x = Number(item.dataset.x) * scale + MINIMAP.pad
    const y = Number(item.dataset.y) * scale + MINIMAP.pad
    const kind = kindOf.get(item.dataset.id) || 'agent'
    const chosen = item.querySelector('.graph-node.chosen') ? ' chosen' : ''
    return `<i class="cf-mini-node ${escape(kind)}${chosen}" style="left:${x.toFixed(1)}px;top:${y.toFixed(1)}px;width:${Math.max(3,(nodeW*scale)).toFixed(1)}px;height:${Math.max(2,(nodeH*scale)).toFixed(1)}px"></i>`
  }).join('')

  // 视口框：scrollLeft 是屏幕像素，除 zoom 回到图坐标，再乘 minimap 比例。
  const vx = (viewport.scrollLeft / graphZoom) * scale + MINIMAP.pad
  const vy = (viewport.scrollTop / graphZoom) * scale + MINIMAP.pad
  const vw = Math.min(MINIMAP.width - MINIMAP.pad*2, (viewport.clientWidth / graphZoom) * scale)
  const vh = Math.min(MINIMAP.height - MINIMAP.pad*2, (viewport.clientHeight / graphZoom) * scale)
  const view = `<span class="cf-mini-view" style="left:${vx.toFixed(1)}px;top:${vy.toFixed(1)}px;width:${Math.max(8,vw).toFixed(1)}px;height:${Math.max(8,vh).toFixed(1)}px"></span>`
  map.innerHTML = `<div class="cf-mini-map" data-scale="${scale}">${dots}${view}</div>`
}

// 点击小地图跳转到对应位置：把点击点作为新的视口中心。
function minimapJump(event) {
  const surface = event.target.closest('.cf-mini-map')
  const graph = $('.dag')
  const viewport = graph?.parentElement
  if (!surface || !graph || !viewport) return
  const rect = surface.getBoundingClientRect()
  const scale = Number(surface.dataset.scale) || 1
  // 点击位置 → 图坐标 → 居中该点所需的滚动量。
  const graphX = (event.clientX - rect.left - MINIMAP.pad) / scale
  const graphY = (event.clientY - rect.top - MINIMAP.pad) / scale
  viewport.scrollTo({
    left: Math.max(0, graphX * graphZoom - viewport.clientWidth / 2),
    top: Math.max(0, graphY * graphZoom - viewport.clientHeight / 2),
    behavior: 'smooth',
  })
}

function layoutGraph(mode) {
  const graph = $('.dag')
  const viewport = graph.parentElement
  const size=graphExtent(graph)
  const scale = mode==='fit' ? Math.min(1, (viewport.clientWidth-2)/size.width, (viewport.clientHeight-2)/size.height) : graphZoom+mode
  graphZoom = Math.min(1.5,Math.max(mode==='fit'?0.03:0.25,scale))
  if (mode==='fit') graphScroll = [0,0]
  refreshContent()
}

function drawEdges() {
  const graph = $('.dag')
  const canvas = graph?.querySelector('canvas')
  if (!canvas) return
  const {offsetWidth:width,offsetHeight:height}=graph
  if (!width || !height) return
  const scale=Math.min(window.devicePixelRatio || 1,4096/Math.max(width,height),Math.sqrt(4_000_000/(width*height)))
  const pixelWidth=Math.ceil(width*scale), pixelHeight=Math.ceil(height*scale)
  if (canvas.width!==pixelWidth) canvas.width=pixelWidth
  if (canvas.height!==pixelHeight) canvas.height=pixelHeight
  const ctx = canvas.getContext('2d')
  ctx.resetTransform()
  ctx.clearRect(0,0,pixelWidth,pixelHeight)
  ctx.setLineDash([])
  ctx.scale(scale, scale)
  const cards = new Map([...graph.querySelectorAll('.graph-item')].map((card)=>[card.dataset.id,card]))
  const centerY = (card)=>Number(card.dataset.y)+graphCard.height/2
  const rightX = (card)=>Number(card.dataset.x)+graphCard.width
  for (const node of flowDraft.nodes) {
    const card = cards.get(node.id)
    for (const dependency of node.needs || []) {
      const source = cards.get(dependency)
      if (!source) continue
      const start=rightX(source)+5, end=Number(card.dataset.x)-7
      const y1=centerY(source), y2=centerY(card)
      const highlighted = [dependency,node.id].includes(graph.dataset.selected)
      ctx.strokeStyle = ctx.fillStyle = highlighted ? '#465dd7' : '#8595b2'
      ctx.lineWidth = highlighted ? 2 : 1.5
      ctx.beginPath()
      ctx.moveTo(start,y1)
      if (end-start >= 30 && end-start < 110) {
        const middle=(start+end)/2
        ctx.bezierCurveTo(middle,y1,middle,y2,end,y2)
      } else {
        const lane=Math.abs(y1-y2)>graphCard.height ? (y1+y2)/2 : Math.min(y1,y2)-graphCard.height/2-16
        ctx.lineTo(start+13,y1)
        ctx.lineTo(start+13,lane)
        ctx.lineTo(end-13,lane)
        ctx.lineTo(end-13,y2)
        ctx.lineTo(end,y2)
      }
      ctx.stroke()
      ctx.beginPath()
      ctx.moveTo(end,y2)
      ctx.lineTo(end-7,y2-4)
      ctx.lineTo(end-7,y2+4)
      ctx.fill()
    }
  }
  const gesture=graphGesture
  const source=gesture?.type==='link' && cards.get(gesture.id)
  if (source && gesture.point) {
    ctx.strokeStyle='#465dd7'
    ctx.lineWidth=2
    ctx.setLineDash([5,4])
    ctx.beginPath()
    ctx.moveTo(rightX(source),centerY(source))
    ctx.lineTo(gesture.point.x,gesture.point.y)
    ctx.stroke()
  }
}

function placeGraphItem(item,x,y) {
  item.dataset.x=x
  item.dataset.y=y
  item.style.left=`${x}px`
  item.style.top=`${y}px`
}

function graphExtent(graph) {
  const cards=[...graph.querySelectorAll('.graph-item')]
  return {
    width:Math.max(160,...cards.map((card)=>Number(card.dataset.x)+graphCard.width+36)),
    height:Math.max(120,...cards.map((card)=>Number(card.dataset.y)+graphCard.height+36)),
  }
}

function sizeGraph(graph) {
  const viewport=graph.parentElement
  const {width,height}=graphExtent(graph)
  graph.style.width=`${Math.ceil(Math.max(width,viewport.clientWidth/graphZoom))}px`
  graph.style.height=`${Math.ceil(Math.max(height,viewport.clientHeight/graphZoom))}px`
}

function centerAutoGraph(graph) {
  if (graph.dataset.auto!=='true') return
  const items=[...graph.querySelectorAll('.graph-item')]
  if (!items.length) return
  const viewport=graph.parentElement
  const xs=items.map((item)=>Number(item.dataset.x))
  const ys=items.map((item)=>Number(item.dataset.y))
  const minX=Math.min(...xs), minY=Math.min(...ys)
  const contentWidth=Math.max(...xs)+graphCard.width-minX
  const contentHeight=Math.max(...ys)+graphCard.height-minY
  // 水平居中；垂直方向在内容比视口矮时靠上留白，而不是浮在正中。
  // 节点少的时候垂直居中会让整张图悬空，看起来像「画布坏了」。
  const offsetX=Math.max(24,Math.round((viewport.clientWidth/graphZoom-contentWidth)/2-minX))
  const spareY=viewport.clientHeight/graphZoom-contentHeight
  const offsetY=Math.max(24,spareY>0?Math.min(64,Math.round(spareY/2))-minY:Math.round(spareY/2)-minY)
  for (const item of items) placeGraphItem(item,Number(item.dataset.x)+offsetX,Number(item.dataset.y)+offsetY)
}

const nodeIcons = {agent:'✦',approval:'✓',gate:'◇',deploy:'↗','post-test':'≡',archive:'▤'}

function graphLayers(nodes) {
  let pending = [...nodes]
  const positions = new Map()
  const layers = []
  const center = (node) => {
    const parents = node.needs || []
    return parents.length ? parents.reduce((sum,id)=>sum+(positions.get(id) ?? 0.5),0)/parents.length : 0.5
  }
  while (pending.length) {
    const ready = pending.filter((node)=>(node.needs || []).every((id)=>positions.has(id)))
    if (!ready.length) return []
    ready.sort((a,b)=>center(a)-center(b))
    layers.push(ready)
    ready.forEach((node,index)=>positions.set(node.id,(index+0.5)/ready.length))
    pending = pending.filter((node)=>!positions.has(node.id))
  }
  return layers
}

function automaticPositions(nodes) {
  const layers=graphLayers(nodes)
  const positions=new Map()
  // 列间距按节点实际宽度 + 留白算，避免长节点名和连线挤在一起。
  const colGap=graphCard.width+64
  const rowGap=graphCard.height+34
  let top=42
  for (let i=0;i<layers.length;i+=3) {
    const row=layers.slice(i,i+3)
    const depth=Math.max(...row.map((layer)=>layer.length))
    row.forEach((layer,column)=>layer.forEach((node,index)=>positions.set(node.id,{
      x:32+column*colGap, y:top+(index+(depth-layer.length)/2)*rowGap,
    })))
    top+=depth*rowGap+30
  }
  return positions
}

function graphMarkup(nodes,current,editable) {
  const positions=automaticPositions(nodes)
  const cards=nodes.map((node)=>{
    const position=node.position || positions.get(node.id) || {x:32,y:42}
    const attrs=`data-id="${escape(node.id)}"`
    const port=(direction,title)=>`<button type="button" class="graph-port ${direction} ${direction==='out' && linkFrom===node.id?'armed':''}" data-action="graph-${direction}" ${attrs} title="${escape(title)}" aria-label="${escape(title)}"></button>`
    const capability=nodeCapabilityName(node)
    return `<div class="graph-item" ${attrs} data-x="${position.x}" data-y="${position.y}"><button type="button" class="graph-node ${node.id===current?'chosen':''} ${escape(node.kind)}" data-action="node" ${attrs} aria-pressed="${node.id===current}" title="${escape(node.name)}"><span class="node-icon" aria-hidden="true">${nodeIcons[node.kind]}</span><span class="node-copy"><small><span class="trial-node-status"></span>${label(kinds[node.kind])}${capability?` · ${label(capability)}`:''}${node.optional?' · 可选':''}</small><b>${label(node.name)}</b></span>${editable?'<span class="graph-grip" aria-hidden="true">⠿</span>':''}</button>${editable?port('in',`连接到 ${node.name}`)+port('out',`从 ${node.name} 连出`):''}</div>`
  }).join('')
  const auto=nodes.every((node)=>!node.position)
  return `<div class="dag-scroll" tabindex="0" aria-label="工作流节点图"><div class="dag" data-editable="${editable}" data-auto="${auto}" data-selected="${escape(current)}"><canvas aria-hidden="true"></canvas>${cards || '<p class="graph-empty">从节点库拖入或点击添加第一个节点</p>'}</div></div>`
}

// 工作项类型的展示名跟随业务线：研发叫「需求 / 缺陷」，
// 创作与运营类叫「交付 / 问题处理」，避免短剧流程挂着「缺陷」标签。
function flowTypeLabel(flow) {
  const bug = flow?.type === 'bug'
  if (flow?.type === 'test') return '测试'
  if (flowTeamId(flow) === 'delivery') return bug ? '缺陷' : '需求'
  return bug ? '问题处理' : '交付'
}
// 内置测试蓝图没有 framework，展示时不要留下「/ 自动化测试」这种空前缀。
function flowOptionLabel(flow) {
  const framework=db.configs?.[flow?.framework]?.name || flow?.framework || ''
  return framework?`${framework} / ${flow.name}`:flow.name
}

// 工作流归属的业务线：优先看节点上的 group（多数票），没有则回落到研发交付。
// 为什么按节点投票而不是按框架：同一个框架（openspec）也可能被别的业务线复用。
export function flowTeamId(flow) {
  const counts = new Map()
  for (const node of flow?.nodes || []) {
    if (node.group) counts.set(node.group, (counts.get(node.group) || 0) + 1)
  }
  let best = '', max = 0
  for (const [group, count] of counts) if (count > max) { best = group; max = count }
  return best || 'delivery'
}

// 节点库展示的业务线：显式选择优先（跨业务线拼流程时用），否则跟随当前工作流。
function paletteTeamId() {
  if (paletteTeam && allAgentTeams().some((team)=>team.id===paletteTeam)) return paletteTeam
  return flowTeamId(flowDraft)
}
// 业务线是框架的前置归属：只返回明确归属该业务线的框架。
// 存量未填 group 的框架按研发交付兜底，避免研发框架串到其它业务线。
function frameworkTeamOf(item) {
  return item.group || 'delivery'
}
function frameworksForTeam(team) {
  return configList('framework').filter((item)=>frameworkTeamOf(item)===team)
}
// 画布顶部框架下拉：与节点库业务线（#palette-team）联动，只列当前业务线可用的阶段框架。
// 可用 = 通用框架（未填 group）+ 明确归属该业务线的框架，与 frameworksForTeam 同口径。
// 只列有阶段的框架（排除 CLI 能力模板）——该下拉选框架是为了加载/生成工作流，
// CLI 能力模板没有阶段、生成不了节点，它只在任务执行时下发能力。
function frameworkGroupedOptions(current) {
  const team=paletteTeamId()
  const frameworks=frameworksForTeam(team).filter((item)=>!item.cliProfile && (item.stages||[]).length)
  if (!frameworks.length) return option('','该业务线暂无可用框架','')
  return `<optgroup label="${escape(agentTeamInfo(team).name)}">${frameworks.map((c)=>option(c.id,c.name,current)).join('')}</optgroup>`
}

// 节点库按业务线派生，不再写死研发交付那一套。
// 执行阶段直接来自业务线的子能力目录。
// 评审与交付段也按业务线分叉：只有研发交付有 G1/G2/CR 与发布链路，
// 创作与运营类业务线用通用评审 + 交付预检 + 归档，避免「写剧本还要过 CR 代码评审」这种错位。
function paletteSections(team) {
  // general 是群聊兜底能力，release 已由「交付」段的发布节点覆盖，都不进执行段。
  const caps = agentCapabilitiesForTeam(team).filter((cap)=>cap.id!=='general' && cap.id!=='release')
  const exec = [['agent','Agent 节点','agent',''],...caps.map((cap)=>[cap.id,cap.name,'agent',cap.id])]
  const review = team==='delivery'
    ? [['approval','人工审批','approval',''],['g1','G1 方案评审','approval',''],['g2','G2 功能验收','approval',''],['cr','CR 代码评审','approval','']]
    : [['approval','人工评审','approval',''],['g1','方案评审','approval','']]
  const deliver = team==='delivery'
    ? [['precheck','预检门禁','gate',''],['deploy','发布','deploy',''],['post-test','发布后验证','post-test',''],['archive','报告归档','archive','']]
    : [['precheck','交付预检','gate',''],['archive','报告归档','archive','']]
  return [['执行',exec],['评审',review],['交付',deliver]]
}

// 按业务线生成一条草稿流程：执行段取该业务线子能力（顺序串联），
// 再接评审与交付段。研发交付仍走「从框架生成」（openspec / spec-kit 有固定阶段），
// 创作、运营、检索类业务线没有框架，只能按子能力目录生成。
function buildTeamFlowDraft(team, framework, type) {
  const [, exec] = paletteSections(team).find(([name])=>name==='执行')
  const nodes = []
  const push = (id, name, kind, category) => {
    nodes.push({id, name, kind, group: category?team:'', category:category||'', needs:nodes.length?[nodes[nodes.length-1].id]:[]})
  }
  // 跳过「Agent 节点」这条通用项：按业务线生成时每个子能力本身就是 Agent 节点。
  for (const [key, name, kind, category] of exec) {
    if (kind==='agent' && !category) continue
    push(category || key, name, kind, category)
  }
  push('g1','方案评审','approval','')
  push('precheck','交付预检','gate','')
  push('archive','报告归档','archive','')
  return {
    id: `team-${team}`,
    name: `${agentTeamInfo(team).name} · ${type==='bug'?'问题处理':'交付'}流程`,
    framework, type, enabled: true, nodes,
  }
}

// 节点库：收成画布左上角的浮层，可折叠；窄屏默认收起，避免一进编排页就压住左侧节点。
function paletteCollapsed() {
  const saved = localStorage.getItem('openiter-palette-collapsed')
  return saved===null ? window.innerWidth < 1440 : saved==='1'
}

function nodePalette() {
  const team = paletteTeamId()
  const teamName = agentTeamInfo(team).name
  const sections = paletteSections(team)
  const collapsed = paletteCollapsed()
  // 默认项标出生效的业务线，切换工作流时能直接看到节点库跟着联动。
  const teamOptions = option('',`跟随当前工作流（${teamName}）`,paletteTeam)+allAgentTeams().map((item)=>option(item.id,item.name,paletteTeam)).join('')
  return `<aside class="cf-palette ${collapsed?'collapsed':''}">
    <button type="button" class="cf-palette-head" data-action="palette-toggle" aria-expanded="${collapsed?'false':'true'}" title="${collapsed?'展开节点库':'收起节点库'}">
      <b>节点库</b><span class="cf-palette-caret" aria-hidden="true">${collapsed?'＋':'−'}</span>
    </button>
    <div class="palette-body">
      <label class="cf-palette-team" title="节点库按业务线提供不同节点"><span>业务线</span><select id="palette-team" aria-label="节点库业务线">${teamOptions}</select></label>
      <p class="cf-palette-scope">当前：${label(teamName)}</p>
      ${sections.map(([group,entries])=>`<section><h3>${group}</h3>${entries.map(([key,name,kind,category])=>`<button type="button" class="palette-node ${kind}" data-action="palette-add" data-id="${key}" data-name="${name}" data-kind="${kind}"${category?` data-group="${escape(team)}" data-category="${escape(category)}"`:''} aria-label="添加${name}"><span class="node-icon" aria-hidden="true">${nodeIcons[kind]}</span><b>${name}</b><span class="palette-add" aria-hidden="true">＋</span></button>`).join('')}</section>`).join('')}
    </div>
  </aside>`
}

function graphPoint(event,graph) {
  const rect=graph.getBoundingClientRect()
  return {x:(event.clientX-rect.left)/graphZoom,y:(event.clientY-rect.top)/graphZoom}
}

function graphPosition(x,y) {
  const clamp=(value)=>Math.max(24,Math.min(graphLimit,Math.round(value)))
  return {x:clamp(x),y:clamp(y)}
}

function retainGraphPositions() {
  const positions=automaticPositions(flowDraft.nodes)
  for (const node of flowDraft.nodes) node.position ||= positions.get(node.id)
}

function addGraphNode({name,kind,agent,group,category,parent,position,key}) {
  if (flowDraft.nodes.length>=40) throw new Error('每个工作流最多 40 个节点')
  const used=new Set(flowDraft.nodes.map((node)=>node.id))
  // 这几个是流程里的唯一关卡：重复添加没有意义，直接拦掉。
  // 文案不写死「发布关卡」——非研发业务线也用 g1/precheck，只是名字不同。
  const reserved=['precheck','g1','g2','cr']
  if (reserved.includes(key) && used.has(key)) throw new Error(`「${name}」已在画布上，无需重复添加`)
  const prefix=reserved.includes(key)?key:`node-${Date.now().toString(36)}`
  let id=prefix
  for (let i=2;used.has(id);i++) id=`${prefix}-${i}`
  if (position || flowDraft.nodes.some((node)=>node.position)) {
    retainGraphPositions()
    position ||= graphPosition(32,graphExtent($('.dag')).height+6)
  }
  flowDraft.nodes.push({id,name,kind,agent,group:group||'',category:category||'',needs:parent?[parent]:[],position})
  selectedStep=id
  inspectorOpen=true
  linkFrom=''
}

function addPaletteNode(dataset,position) {
  applyNode($('#node-form'))
  const fallback=dataset.kind==='agent'&&!dataset.category&&dataset.id==='verify'?db.configs.tester:null
  const group=dataset.group||(fallback?agentTeamOf(fallback):'')
  const category=dataset.category||(fallback?agentCapabilityOf(fallback):'')
  addGraphNode({name:dataset.name,kind:dataset.kind,group,category,position,key:dataset.id})
  refreshContent()
  if (!position) $('.graph-node.chosen')?.scrollIntoView({block:'nearest',inline:'nearest'})
}

function connectGraphNodes(from,to) {
  applyNode($('#node-form'))
  if (from===to) throw new Error('节点不能连接到自身')
  const target=flowDraft.nodes.find((node)=>node.id===to)
  if (target.needs?.includes(from)) throw new Error('这两个节点已经连线')
  const updated={...target,needs:[...(target.needs || []),from]}
  const nodes=flowDraft.nodes.map((node)=>node.id===to?updated:node)
  if (!graphLayers(nodes).length) throw new Error('这条连线会形成循环依赖')
  retainGraphPositions()
  target.needs=updated.needs
  selectedStep=to
  inspectorOpen=true
  linkFrom=''
  refreshContent()
}

function beginGraphGesture(event) {
  const handle=event.target.closest('[data-action="palette-add"], .graph-item [data-action="node"], [data-action="graph-out"]')
  const graph=$('.dag[data-editable="true"]')
  if (!handle || !graph || !event.isPrimary || event.button!==0 || graphGesture) return
  const {action,id}=handle.dataset
  const item=handle.closest('.graph-item')
  const type=action==='palette-add'?'add':action==='graph-out'?'link':'move'
  const start=graphPoint(event,graph)
  const offset=item ? {x:start.x-Number(item.dataset.x),y:start.y-Number(item.dataset.y)} : {x:graphCard.width/2,y:graphCard.height/2}
  graphGesture={handle,graph,id,item,type,offset,pointerId:event.pointerId,startX:event.clientX,startY:event.clientY}
  handle.setPointerCapture(event.pointerId)
}

function moveGraphGesture(event) {
  const gesture=graphGesture
  if (!gesture || event.pointerId!==gesture.pointerId) return
  if (!gesture.moved && Math.hypot(event.clientX-gesture.startX,event.clientY-gesture.startY)<5) return
  gesture.moved=true
  gesture.point=graphPoint(event,gesture.graph)
  if (gesture.type==='move') {
    const {x,y}=graphPosition(gesture.point.x-gesture.offset.x,gesture.point.y-gesture.offset.y)
    placeGraphItem(gesture.item,x,y)
    gesture.item.classList.add('dragging')
    drawEdges()
  } else if (gesture.type==='add') {
    if (!gesture.ghost) {
      gesture.ghost=document.createElement('div')
      gesture.ghost.className='graph-drag-preview'
      gesture.ghost.textContent=gesture.handle.dataset.name
      document.body.append(gesture.ghost)
    }
    gesture.ghost.style.transform=`translate(${event.clientX+12}px,${event.clientY+12}px)`
    gesture.graph.parentElement.classList.toggle('drop-ready',Boolean(document.elementFromPoint(event.clientX,event.clientY)?.closest('.dag-scroll')))
  } else {
    drawEdges()
  }
}

function endGraphGesture(event) {
  const gesture=graphGesture
  if (!gesture || event.pointerId!==gesture.pointerId) return
  graphGesture=undefined
  if (!gesture.moved) return
  ignoreGraphClick=true
  setTimeout(()=>{ignoreGraphClick=false},0)
  gesture.ghost?.remove()
  gesture.graph.parentElement.classList.remove('drop-ready')
  const target=event.type==='pointerup' && document.elementFromPoint(event.clientX,event.clientY)
  try {
    if (gesture.type==='link' && target?.closest?.('.graph-port.in')) {
      connectGraphNodes(gesture.id,target.closest('.graph-port.in').dataset.id)
      return
    }
    if (target?.closest?.('.dag-scroll')===gesture.graph.parentElement && ['move','add'].includes(gesture.type)) {
      const point=graphPoint(event,gesture.graph)
      const position=graphPosition(point.x-gesture.offset.x,point.y-gesture.offset.y)
      if (gesture.type==='add') {
        addPaletteNode(gesture.handle.dataset,position)
      } else {
        applyNode($('#node-form'))
        retainGraphPositions()
        flowDraft.nodes.find((node)=>node.id===gesture.id).position=position
        selectedStep=gesture.id
        refreshContent()
      }
      return
    }
  } catch (error) {
    toast(error.message,true)
  }
  if (gesture.type==='move') {
    const point=graphPoint({clientX:gesture.startX,clientY:gesture.startY},gesture.graph)
    placeGraphItem(gesture.item,point.x-gesture.offset.x,point.y-gesture.offset.y)
    gesture.item.classList.remove('dragging')
  }
  drawEdges()
  // 拖动结束后节点坐标变了，小地图要跟着重算。
  renderMinimap()
}

function currentPage() {
  let body
  switch(page) {
    case 'home': body=home(); break
    case 'chat': body=chatPage(); break
    case 'work': body=workPage()+(work.tab==='inbox'?approvalDrawer():''); break
    case 'orca': body=orcaPage(); break
    case 'ai': body=aiPage(); break
    case 'templates': body=templates(); break
    case 'canvas': body=canvas(); break
    case 'inbox': body=inboxPage(); break
    case 'approvals': body=approvalDesk(); break
    case 'drafts': body=drafts(); break
    case 'gates': body=gates(); break
    case 'mcp-server': body=mcpServersPage(); break
    case 'skills': body=skillsPage(); break
    case 'plugins': body=pluginsPage(); break
    case 'export': body=exportPage(); break
    case 'devices': body=devicesPage(); break
    case 'orgs': body=organizationsPage(); break
    case 'permission': body=permissionPage(); break
    case 'policy': body=policyPage(); break
    case 'audit': body=auditPage(); break
    case 'reports': body=reports(); break
    case 'releases': body=releases(); break
    case 'metrics': body=metrics(); break
    default: body=configPage()
  }
  const tabs=hubTabs()
  return tabs?`${tabs}${body}`:body
}

function home() {
  const all = runs()
  const userRole = db.user.role
  const personal = db.user.type==='enterprise_member'
  const scoped = personal ? all.filter((run)=>run.owner===db.user.name && (userRole!=='product' || run.intent.type==='requirement')) : all
  const waiting = scoped.filter((run)=>run.status==='waiting')
  const pendingApprovals = can('work:approve') ? waiting.filter((run)=>{
    const step = run.steps.find((item)=>item.status==='waiting')
    if (!step || run.owner===db.user.name || !can('work:approve')) return false
    return !step.id.startsWith('prod-') || (can('work:release') && !run.decisions.some((decision)=>decision.approved && decision.actor===db.user.name))
  }) : []
  // 数据口径：创建/启动按 created；结束按 run.updated；负荷按任务当前状态；效率只统计已结束执行。
  const todayStart = new Date(); todayStart.setHours(0,0,0,0)
  const tomorrowStart = new Date(todayStart); tomorrowStart.setDate(tomorrowStart.getDate()+1)
  const isToday = (value)=>{ const at=new Date(value||''); return !Number.isNaN(at.getTime()) && at>=todayStart && at<tomorrowStart }
  const issues = work.issues || []
  const todayIssues = issues.filter((issue)=>isToday(issue.created))
  const runEndAt = (run)=>run.steps.map((step)=>step.finished).filter(Boolean).sort().at(-1)||run.updated
  const doneToday = scoped.filter((run)=>run.status==='completed' && isToday(runEndAt(run)))
  const failedTodayRuns = scoped.filter((run)=>['failed','rejected'].includes(run.status) && isToday(runEndAt(run)))
  const usageRuns = (work.usage||[]).reduce((sum,item)=>sum+(item.runs||0),0)
  const usageDone = (work.usage||[]).reduce((sum,item)=>sum+(item.completed||0),0)
  const usageFailed = (work.usage||[]).reduce((sum,item)=>sum+(item.failed||0),0)
  const terminalRuns = usageDone+usageFailed
  const successRate = terminalRuns ? Math.round(usageDone/terminalRuns*100) : null
  const tokenData=work.tokens||{}
  const recentTokens=tokenData.recent24h||{}
  const formatTokens=(value)=>new Intl.NumberFormat('zh-CN',{notation:'compact',maximumFractionDigits:1}).format(Number(value)||0)
  // 费用没有折算结果时用「—」与其它卡的无数据口径一致，并在脚注说明是缺单价还是没用量。
  const costValue=(value)=>Number(value)||0
  const costText=(value)=>costValue(value)>0?`¥${costValue(value).toFixed(2)}`:'—'
  const costHint=(value,tokens)=>costValue(value)>0?'按模型单价折算':(Number(tokens)>0?'模型单价未配置，无法折算':'暂无费用数据')
  const recentTotal=(Number(recentTokens.prompt)||0)+(Number(recentTokens.output)||0)
  const tokenTotal=(Number(tokenData.prompt)||0)+(Number(tokenData.output)||0)
  const todayRuns = scoped.filter((run)=>isToday(run.created))
  const activeStates = new Set(['todo','running','review'])
  const activeIssues = issues.filter((issue)=>activeStates.has(issue.state))
  const assigneeLabel = (id)=>id ? (work.executors.find((item)=>item.id===id)?.name||id) : '平台助手'
  const loadByAssignee = [...new Set(activeIssues.map((issue)=>issue.assignee||''))].map((assignee)=>{
    const assigned=activeIssues.filter((issue)=>(issue.assignee||'')===assignee)
    return {assignee,name:assigneeLabel(assignee),total:assigned.length,running:assigned.filter((issue)=>issue.state==='running').length,queued:assigned.filter((issue)=>issue.state==='todo').length,review:assigned.filter((issue)=>issue.state==='review').length}
  }).sort((a,b)=>b.running-a.running||b.total-a.total).slice(0,5)
  const maxLoad=Math.max(1,...loadByAssignee.map((item)=>item.total))
  const usageRows=(work.usage||[]).slice().sort((a,b)=>(b.runs||0)-(a.runs||0)).slice(0,5)
  const maxUsage=Math.max(1,...usageRows.map((item)=>item.runs||0))
  const usageBars=usageRows.map((item)=>`<div class="dist-row" title="${escape(assigneeLabel(item.assignee))}：${item.runs||0} 次运行，占累计运行量 ${usageRuns?Math.round((item.runs||0)/usageRuns*100):0}%"><span>${escape(assigneeLabel(item.assignee))}</span><i><b style="width:${Math.max(2,Math.round((item.runs||0)/maxUsage*100))}%"></b></i><em>${item.runs||0} 次</em></div>`).join('')
  const loadBars=loadByAssignee.map((item)=>`<div class="dist-row load-dist-row" title="${escape(item.name)}：${item.running} 执行中、${item.queued} 待领取、${item.review} 待评审，共 ${item.total} 项"><span>${escape(item.name)}</span><i class="load-stack"><b class="running" style="width:${item.running/maxLoad*100}%"></b><b class="queued" style="width:${item.queued/maxLoad*100}%"></b><b class="review" style="width:${item.review/maxLoad*100}%"></b></i><em>${item.total} 项</em></div>`).join('')
  // 关键指标图表：环形图（运行状态构成）、仪表盘（完成率）、面积折线（7 天 token 趋势）。
  const donutData = [
    {label:'已完成', value:usageDone, color:'var(--good)'},
    {label:'失败', value:usageFailed, color:'var(--danger)'},
    {label:'进行中', value:Math.max(0,usageRuns-usageDone-usageFailed), color:'var(--info)'},
  ].filter((item)=>item.value>0)
  const donutTotal = donutData.reduce((sum,item)=>sum+item.value,0)
  const donut = (()=>{
    const r=54,circumference=2*Math.PI*r
    let offset=0
    const rings=donutData.map((item)=>{
      const length=donutTotal?item.value/donutTotal*circumference:0
      const seg=`<circle cx="70" cy="70" r="${r}" fill="none" stroke="${item.color}" stroke-width="16" stroke-dasharray="${length} ${circumference-length}" stroke-dashoffset="${-offset}" transform="rotate(-90 70 70)" stroke-linecap="butt"/>`
      offset+=length
      return seg
    }).join('')
    return `<svg class="donut" viewBox="0 0 140 140" aria-hidden="true"><circle cx="70" cy="70" r="${r}" fill="none" stroke="var(--border)" stroke-width="16"/>${rings}</svg>`
  })()
  const donutLegend = donutData.length ? donutData.map((item)=>`<div class="donut-legend-row"><i style="background:${item.color}"></i><span>${item.label}</span><b>${item.value}</b><small>${Math.round(item.value/donutTotal*100)}%</small></div>`).join('') : '<p class="dash-empty">暂无运行记录</p>'
  const gaugeTone = successRate===null?'var(--muted)':(successRate>=80?'var(--good)':(successRate>=50?'var(--warn)':'var(--danger)'))
  const gaugePath = 'M22 90 A68 68 0 0 1 158 90'
  const gaugeProgress = successRate>0 ? `<path d="${gaugePath}" pathLength="100" stroke="${gaugeTone}" stroke-dasharray="${successRate} 100"/>` : ''
  const gaugeArc = `<svg class="gauge" viewBox="0 0 180 104" fill="none" stroke-width="13" stroke-linecap="round" aria-hidden="true"><path d="${gaugePath}" stroke="var(--border)"/>${gaugeProgress}</svg>`
  // 7 天趋势：面积折线，带网格基线。
  const trendPoints=(tokenData.trend||[]).map((point)=>Number(point.tokens)||0)
  const trendMax=Math.max(1,...trendPoints)
  const trendChart=(()=>{
    if (trendPoints.length<2) return '<div class="dash-empty trend-empty">暂无用量数据</div>'
    const w=100,h=46
    const step=w/(trendPoints.length-1)
    const coords=trendPoints.map((value,index)=>[index*step,h-2-(value/trendMax)*(h-8)])
    const line=coords.map(([x,y],index)=>`${index?'L':'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join(' ')
    const area=`${line} L${w} ${h} L0 ${h} Z`
    const dots=coords.map(([x,y],index)=>{const point=tokenData.trend[index]||{};return `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="1.8" style="fill:var(--brand)"><title>${escape(point.date||'')} · ${formatTokens(point.tokens)} tokens</title></circle>`}).join('')
    return `<svg class="trend-svg" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" aria-hidden="true"><path d="${area}" style="fill:color-mix(in srgb,var(--brand) 12%,transparent)"/><path d="M0 15H100 M0 30H100 M0 45H100" stroke="var(--border)" stroke-width=".5" vector-effect="non-scaling-stroke"/><path d="${line}" fill="none" style="stroke:var(--brand)" stroke-width="1.8" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>${dots}</svg>`
  })()
  const trendLabels=(tokenData.trend||[]).map((point)=>`<span title="${escape(point.date||'')}: ${formatTokens(point.tokens)} tokens">${(point.date||'').slice(5).replace('-','/')}</span>`).join('')
  // 时段消费：按小时定位峰值与请求密度，环比取上一 24 小时口径。
  const hourly = tokenData.hourly||[]
  const compare = tokenData.compare||{}
  const hourMax = Math.max(1,...hourly.map((point)=>Number(point.tokens)||0))
  const hourPeak = hourly.reduce((best,point)=>(Number(point.tokens)||0)>(Number(best?.tokens)||0)?point:best,null)
  const hourRequests = hourly.reduce((sum,point)=>sum+(Number(point.requests)||0),0)
  const hourTokens = hourly.reduce((sum,point)=>sum+(Number(point.tokens)||0),0)
  const prevTokens = Number(compare.previous?.tokens)||0
  const hourDelta = prevTokens?Math.round((hourTokens-prevTokens)/prevTokens*100):null
  const hourLabel = (value)=>String(value||'').slice(11,13)+':00'
  const hourChart = hourly.length
    ? `<div class="hour-bars">${hourly.map((point)=>{
        const tokens=Number(point.tokens)||0
        const height=tokens?Math.max(4,Math.round(tokens/hourMax*100)):0
        return `<div class="hour-bar${point===hourPeak&&tokens>0?' peak':''}" style="height:${height}%" title="${escape(hourLabel(point.hour))} · ${formatTokens(tokens)} tokens · ${point.requests||0} 次请求 · ¥${Number(point.cost||0).toFixed(2)}"><i></i></div>`
      }).join('')}</div><div class="hour-axis"><span>${hourLabel(hourly[0].hour)}</span><span>${hourLabel(hourly[Math.floor(hourly.length/2)].hour)}</span><span>${hourLabel(hourly[hourly.length-1].hour)}</span></div>`
    : '<div class="dash-empty trend-empty">暂无时段用量</div>'
  const hourFoot = `<div><small>峰值时段</small><b>${hourPeak&&Number(hourPeak.tokens)>0?`${hourLabel(hourPeak.hour)} · ${formatTokens(hourPeak.tokens)}`:'—'}</b></div><div><small>请求 / 均耗</small><b>${hourRequests} 次 · ${hourRequests?formatTokens(Math.round(hourTokens/hourRequests)):'—'}</b></div><div><small>较前 24h</small><b>${hourDelta===null?'—':`${hourDelta>=0?'+':''}${hourDelta}%`}</b></div>`
  const approvalIDs = new Set(pendingApprovals.map((run)=>run.id))
  const activity = [
    ...scoped.map((run)=>({
      id:run.id, title:runLabel(run), action:'run', at:run.updated||run.created,
      state:run.status, priority:approvalIDs.has(run.id)?2:Number(run.status==='running'),
      status:approvalIDs.has(run.id)?'待你审批':(statuses[run.status]||run.status),
    })),
    ...issues.filter((issue)=>isToday(issue.created)||
      (isToday(issue.updated)&&(issue.error||issue.review==='rejected'||issue.attempts>1))).map((issue)=>({
      id:issue.id, title:label(issue.title), action:'work-open', at:issue.updated||issue.created,
      state:issue.error||issue.review==='rejected'?'failed':issue.state==='done'?'completed':issue.state,
      priority:0, status:issue.review==='rejected'?'评审打回':issue.error?'任务异常':issue.attempts>1?'已重试':'新建任务',
    })),
  ].sort((a,b)=>b.priority-a.priority||new Date(b.at)-new Date(a.at)).slice(0,4)
  const activityRows = activity.map((item)=>`<button type="button" class="dash-activity-row" data-action="${item.action}" data-id="${escape(item.id)}"><i class="tl-dot ${escape(item.state)}" aria-hidden="true"></i><b>${item.title}</b><span>${label(item.status)}</span><time datetime="${escape(item.at)}">${label(cwSessionTime(item.at))}</time></button>`).join('')
  const dashTiles = [
    ['今日新建', todayIssues.length, '个新建任务', 'info', 'work', `data-work="today"`],
    ['今日运行', todayRuns.length, `${doneToday.length} 次完成 · ${failedTodayRuns.length} 次失败`, 'brand', 'runs', `data-view="all"`],
    ['完成率', successRate===null?'—':`${successRate}%`, terminalRuns?`${usageDone} 次完成 · ${terminalRuns} 次已结束`:'暂无已结束运行', 'good', 'work', `data-work="usage"`],
    ['Token · 24h', formatTokens(recentTotal), `输入 ${formatTokens(recentTokens.prompt)} · 输出 ${formatTokens(recentTokens.output)}`, 'brand', 'metrics', ''],
    ['费用 · 24h', costText(recentTokens.cost), costHint(recentTokens.cost,recentTotal), 'warn', 'metrics', `title="${escape(costHint(recentTokens.cost,recentTotal))} · 点击查看用量"`],
    ['待处理', pendingApprovals.length, pendingApprovals.length?'等待你审批':'当前无待审批', 'danger', 'inbox', ''],
  ].map(([name,value,foot,tone,to,attrs])=>`<button type="button" class="dash-tile tone-${tone}" data-action="home-stat" data-id="${to}" ${attrs||''}><span class="dash-tile-label">${name}</span><strong class="dash-tile-value">${value}</strong><span class="dash-tile-foot">${foot}</span></button>`).join('')
  // 全新/安静平台没有数据时，铺满 0 的指标条和空图表看起来像坏了，这里收成引导式空态。
  const hasData = usageRuns>0 || activeIssues.length>0 || tokenTotal>0 || issues.length>0 || scoped.length>0
  const emptyState = `<section class="dash-empty-state">
      <div class="dash-empty-art">${ico('sparkles',24)}</div>
      <h2>概览还没有数据</h2>
      <p>创建工作项、启动运行或接入执行器后，这里会自动汇总任务进度、运行状态、Token 用量与费用。</p>
      <div class="dash-empty-actions">
        ${button('浏览执行蓝图','navigate','data-id="templates"','ghost')}
        ${button('连接执行器','navigate','data-id="executor"','ghost')}
      </div>
    </section>`
  return `<div class="home-page home-dash">
    ${heading('平台概览',hasData?'关键指标与运行动态':'接入后自动汇总数据',button('刷新','refresh','','ghost'))}
    ${hasData?`<div class="dash-tiles">${dashTiles}</div>
    <div class="dash-grid">
      <section class="dash-panel"><div class="dash-panel-head"><h2>运行状态构成</h2><span>累计</span></div><div class="donut-wrap"><div class="donut-box">${donut}<div class="donut-center"><b>${donutTotal}</b><small>总运行</small></div></div><div class="donut-legend">${donutLegend}</div></div></section>
      <section class="dash-panel"><div class="dash-panel-head"><h2>综合完成率</h2><span>${successRate!==null&&successRate>=80?'状态良好':(successRate===null?'暂无数据':'需关注')}</span></div><div class="gauge-wrap">${gaugeArc}<div class="gauge-center"><b style="color:${gaugeTone}">${successRate===null?'—':successRate}</b><small>${successRate===null?'暂无已结束运行':'完成率 %'}</small></div></div><div class="gauge-stats"><div><b>${usageDone}</b><small>完成</small></div><div><b>${usageFailed}</b><small>失败</small></div><div><b>${usageRuns}</b><small>总运行</small></div></div></section>
      <section class="dash-panel"><div class="dash-panel-head"><h2>Token 趋势 · 7 天</h2><span>${formatTokens(tokenTotal)} 累计</span></div><div class="trend-box">${trendChart}</div><div class="trend-labels">${trendLabels}</div><div class="trend-foot"><div><small>近 24 小时</small><b>${formatTokens(recentTotal)}</b></div><div><small>累计费用</small><b>${costText(tokenData.cost)}</b></div></div></section>
    </div>
    <div class="dash-grid dash-grid-hourly"><section class="dash-panel"><div class="dash-panel-head"><h2>时段消费 · 近 24 小时</h2><span>按小时聚合 · ${hourRequests} 次调用</span></div><div class="hour-chart">${hourChart}</div><div class="trend-foot hour-foot">${hourFoot}</div></section></div>
    ${usageBars||loadBars||activityRows?`<div class="dash-grid dash-grid-lower">
      ${usageBars?`<section class="dash-panel"><div class="dash-panel-head"><h2>执行器运行分布</h2><span>累计运行</span></div><div class="dist-chart">${usageBars}</div></section>`:''}
      ${loadBars?`<section class="dash-panel"><div class="dash-panel-head"><h2>执行器负荷</h2><span>在办任务</span></div><div class="dash-state-legend"><span><i class="running"></i>执行中</span><span><i class="queued"></i>待领取</span><span><i class="review"></i>待评审</span></div><div class="dist-chart">${loadBars}</div></section>`:''}
      ${activityRows?`<section class="dash-panel dash-activity"><div class="dash-panel-head"><h2>近期动态</h2>${pendingApprovals.length?button(`待审批 ${pendingApprovals.length}`,'navigate','data-id="inbox"','ghost'):button('任务工作台','navigate','data-id="work"','ghost')}</div><div class="dash-activity-list">${activityRows}</div></section>`:''}
    </div>`:''}`:emptyState}
  </div>`
}

function runTable(items) {
  // 「任务」列把运行对回工作台任务：没有它，这里只能看到运行标题，看不出是哪个任务卡住了。
  const taskCell=(run)=>{
    const issue=issueOfRun(run)
    if (issue) return `<button type="button" class="jump-chip" data-action="assistant-open-issue" data-id="${escape(issue.id)}" title="打开工作台任务">${ico('layout-dashboard',12)}${escape(issue.title)}</button>`
    return run.workIssueId
      ? `<span class="report-orphan" title="关联任务 ${escape(run.workIssueId)} 已不可见">${ico('circle-alert',12)}不可见</span>`
      : '<span class="muted">—</span>'
  }
  return `<div class="table-scroll"><table><thead><tr><th>工作项</th><th>任务</th><th>环境</th><th>状态</th><th>最近更新</th></tr></thead><tbody>${items.map((r)=>`<tr><td>${runLink(r)}<small>${escape(r.id)}</small></td><td>${taskCell(r)}</td><td>${label(r.environment)}</td><td>${pill(r.status)}</td><td>${date(r.updated)}</td></tr>`).join('')}</tbody></table></div>`
}

let templateQuery = ''
const templateState = {rows:[]}

function templatesListHtml() {
  const term=templateQuery.trim().toLowerCase()
  const matched=templateState.rows.filter((row)=>!term||row.search.includes(term))
  const shown=listPageSlice('templates',matched)
  if (!shown.length) return `${empty(templateState.rows.length?'没有匹配的执行蓝图':'暂无执行蓝图')}${listPager('templates',matched.length)}`
  // 按业务线分组：同一业务线的蓝图排在一起，组标题带数量，避免长列表里靠名字猜归属。
  const groups=[]
  for (const row of shown) {
    const last=groups[groups.length-1]
    if (last && last.team===row.team) last.rows.push(row)
    else groups.push({team:row.team,name:row.teamName,rows:[row]})
  }
  const list=groups.map((group)=>`<section class="blueprint-group"><h3 class="blueprint-group-head">${ico('users',12)}<span>${escape(group.name)}</span><em>${group.rows.length}</em></h3>${group.rows.map((row)=>row.html).join('')}</section>`).join('')
  return `<div class="blueprint-list">${list}</div>${listPager('templates',matched.length)}`
}

function templates() {
  const flows = Object.values(db.workflows || {}).slice().sort(sortName)
  const savedTemplates = Object.values(db.templates || {})
  const canCreate = can('work:create')
  const rows = flows.map((flow)=>{
    const nodes = flow.nodes || []
    const framework = db.configs[flow.framework]?.name || flow.framework || '工作流'
    const contributors = nodes.filter((node)=>node.kind==='agent')
    const saved = savedTemplates.filter((item)=>item.workflowId===flow.id)
    const team = flowTeamId(flow)
    const search = [flow.name,flow.type,flowTypeLabel(flow),framework,flow.framework,agentTeamInfo(team).name,
      ...contributors.flatMap((node)=>[db.configs[node.agent]?.name,node.name,node.agent,...(db.configs[node.agent]?.tools||[])]),
      ...saved.flatMap((item)=>[item.name,item.category,item.description])].join(' ').toLowerCase()
    const id = `data-id="${escape(flow.id)}"`
    const html=`<article class="blueprint-row" data-template-card data-search="${escape(search)}">
      <button type="button" class="blueprint-name" data-action="template-open" ${id}>
        <span class="blueprint-icon">${ico('git-fork',17)}</span>
        <span class="blueprint-copy"><b>${label(flow.name)}</b><small>${label(framework)}</small></span>
      </button>
      <div class="blueprint-meta"><span class="pill">${flowTypeLabel(flow)}</span><span>${nodes.length} 个节点</span></div>
      <div class="actions blueprint-actions">${button('流程编排','open-flow',id,'ghost')}${canCreate?button('创建任务','work-blueprint-select',id):''}</div>
    </article>`
    return {search,html,team,teamName:agentTeamInfo(team).name}
  })
  // 列表按业务线聚拢，分组渲染时同一业务线的蓝图才会连续。
  const teamRank=(team)=>{ const index=allAgentTeams().findIndex((item)=>item.id===team); return index<0?99:index }
  rows.sort((a,b)=>teamRank(a.team)-teamRank(b.team))
  templateState.rows=rows
  listRenderers.templates=templatesListHtml

  return `<div class="deliver-workbench">
    ${heading('执行蓝图','选择蓝图创建任务，或打开画布调整执行流程。',button('新建蓝图','blank-flow','','primary'))}
    <section class="panel deliver-templates" aria-label="执行蓝图列表">
      <div class="panel-head"><h2>${flows.length} 个蓝图</h2>
        <div class="library-search">${ico('search',15)}<input id="template-search" type="search" value="${escape(templateQuery)}" placeholder="搜索蓝图、模板或执行角色" aria-label="搜索执行蓝图"></div>
      </div>
      ${listRegion('templates',templatesListHtml())}
    </section>
  </div>`
}

// 工作流阶段详情弹窗
function openTemplateDialog(key) {
  const saved = Object.values(db.templates || {}).filter((entry)=>db.workflows[entry.workflowId]).map((entry)=>({...entry,key:`template:${entry.id}`,framework:db.workflows[entry.workflowId].framework}))
  const flows = Object.values(db.workflows).map((flow)=>({...flow,key:flow.id,workflowId:flow.id}))
  const item = [...saved,...flows].find((entry)=>entry.key===key)
  if (!item) return
  const relatedTemplates = key === item.workflowId ? saved.filter((entry)=>entry.workflowId===item.workflowId).sort(sortName) : []
  dialog(label(item.name), `<div class="template-dialog">
    <div class="workflow-detail-head"><span class="workflow-detail-icon">${ico('workflow',22)}</span><div><span class="page-eyebrow"><i></i>${flowTypeLabel(db.workflows[item.workflowId])}</span><p>${label(item.description || db.configs[item.framework]?.name || item.framework)}</p></div></div>
    <div class="workflow-detail-meta"><span>${ico('layers',14)} ${label(db.configs[item.framework]?.name || item.framework)}</span><span>${ico('git-fork',14)} ${item.nodes.length} 个节点</span><span>${ico('users',14)} 多 Agent 协作</span></div>
    <div class="workflow-steps">${item.nodes.map((n,i)=>`<div class="workflow-step"><span class="workflow-step-index">${String(i+1).padStart(2,'0')}</span><div><b>${label(n.name)}</b><small>${label(kinds[n.kind]||n.kind)}${n.agent?` · ${label(db.configs[n.agent]?.name||n.agent)}`:''}</small></div>${n.optional?'<span class="pill">可选</span>':''}</div>`).join('')}</div>
    ${relatedTemplates.length?`<div class="blueprint-template-links"><strong>团队模板</strong>${relatedTemplates.map((entry)=>button(label(entry.name),'template-open',`data-id="${escape(entry.key)}"`,'ghost')).join('')}</div>`:''}
    <div class="actions workflow-detail-actions">${can('work:create')?button('创建任务','work-blueprint-select',`data-id="${escape(item.workflowId)}"`,'primary'):''}${button('流程编排','open-flow',`data-id="${escape(item.workflowId)}"`)}${can('template:edit')?`${button('另存为模板','save-template',`data-id="${escape(item.workflowId)}"`,'ghost')}${button(key===item.workflowId?'删除蓝图':'删除模板','template-remove',`data-id="${escape(item.key)}"`,'danger')}`:''}</div>
  </div>`)
}

// 编排画布：沉浸式布局（参考 Dify）——极简顶栏 + 全屏画布 + 浮动工具条 + 可收起侧栏。
// 与旧版差异：不再用 page-heading 大标题与 flow-header 卡片，画布不再被固定高度裁切，
// 缩放/添加/运行集中到底部浮动工具条，试运行从「下方独立面板」改为「右侧并排面板」。
function canvas() {
  flowDraft ||= structuredClone(db.workflows['openspec-requirement'] || Object.values(db.workflows)[0])
  if (!flowDraft) return empty('暂无工作流')
  const editable = canEditFlow()
  const node = flowDraft.nodes.find((n)=>n.id===selectedStep)
  const dirty = isFlowDraft()
  const framework = db.configs[flowDraft.framework]?.name || flowDraft.framework || '内置'
  const links = flowDraft.nodes.reduce((total,n)=>total+(n.needs?.length || 0),0)
  // 右栏默认收起：只有显式点节点/属性按钮才展开，避免一进画布就挤占中间区域。
  const asideMode = trial.open ? 'trial' : (inspectorOpen && node ? 'inspector' : '')
  const aside = asideMode==='trial'
    ? trialPanel()
    : asideMode==='inspector'
      ? `<section class="cf-aside-panel"><div class="cf-aside-head"><h2>节点属性</h2><div class="trial-head-actions">${editable?'':'<small>只读</small>'}${button('收起','inspector-toggle','','ghost')}</div></div><div class="cf-aside-body">${nodeInspector(node,editable)}</div></section>`
      : ''
  return `<div class="cf-page ${aside?'has-aside':''} ${editable?'is-editable':''}">
    <header class="cf-topbar">
      <div class="cf-title">
        <span class="cf-title-icon" aria-hidden="true">◇</span>
        <div class="cf-title-copy">
          <b>${label(flowDraft.name)}</b>
          <small>${label(framework)} · ${flowTypeLabel(flowDraft)} · ${flowDraft.nodes.length} 节点 · ${links} 依赖
            <span class="cf-state ${dirty?'unsaved':''}">${dirty?'未保存':'已保存'}</span></small>
        </div>
      </div>
      <div class="cf-topbar-actions">
        <label class="cf-flow-pick" title="按业务线选择框架，打开对应工作流"><select name="framework-pick">${option('','选择框架…','')}${frameworkGroupedOptions(flowDraft.framework)}</select></label>
        ${editable?button('AI 生成工作流','generate-ai-flow','','ghost'):''}
        ${editable?button(flowTeamId(flowDraft)==='delivery'?'从框架生成':'从业务线生成','generate-flow','','ghost'):''}
        ${editable?button('保存副本','save-flow','','ghost'):''}
        ${can('work:create')?button(trial.open?'关闭试运行':'试运行','trial-toggle','','ghost'):''}
        ${button(dirty?'保存并运行':'运行工作流','new',`data-id="${escape(flowDraft.id)}"`,'primary')}
      </div>
    </header>
    <div class="cf-stage">
      <div class="cf-canvas-wrap">
        ${graphMarkup(flowDraft.nodes,node?.id,editable)}
        <div class="cf-dock" role="toolbar" aria-label="画布工具">
          <div class="cf-dock-zoom">
            ${button('−','graph-zoom-out','aria-label="缩小画布"','ghost')}
            <output aria-label="画布缩放">${Math.round(graphZoom*100)}%</output>
            ${button('+','graph-zoom-in','aria-label="放大画布"','ghost')}
            ${flowDraft.nodes.length?button('适应','graph-fit','title="适应画布"','ghost'):''}
          </div>
          <span class="cf-dock-sep"></span>
          ${editable?button(paletteCollapsed()?'节点库':'收起节点库','palette-toggle','title="展开/收起节点库"','ghost cf-panel-toggle'):''}
          ${button(inspectorOpen?'收起属性':'节点属性','inspector-toggle','title="展开/收起节点属性"','ghost cf-panel-toggle')}
          <span class="cf-dock-sep"></span>
          ${editable?button('自动排版','graph-layout','','ghost'):''}
          ${editable?button('＋ 添加节点','add-node','','ghost'):''}
          <span class="cf-dock-sep"></span>
          <span class="cf-dock-hint" id="flow-hint" aria-live="polite">${linkFrom?'请选择目标节点的左侧连接点':editable?'拖动节点摆放，从右侧连接点连到左侧':'按节点依赖执行'}</span>
        </div>
        <div class="cf-minimap" id="cf-minimap" hidden aria-label="画布小地图" role="navigation"></div>
        ${editable?nodePalette():''}
      </div>
      ${aside?`<aside class="cf-aside">${aside}</aside>`:''}
    </div>
  </div>`
}

// 试运行面板：左侧输入 + 运行按钮，右侧按节点展示模型输出。
function trialPanel() {
  const models = (ai.models||[]).map((item)=>item.name)
  const result = trial.result
  const running = trial.busy
  const nodeCount = flowDraft?.nodes?.length || 0
  const agentNodes = (flowDraft?.nodes || []).filter((node)=>node.kind==='agent')
  const setOptions = trial.sets.filter((item)=>!item.workflow || item.workflow===flowDraft?.id)
  // 试运行改为右侧竖排面板：与画布并排，输入在上、结果在下，不再需要滚动到页面底部。
  return `<section class="cf-aside-panel cf-trial">
    <div class="cf-aside-head">
      <h2>${ico('play',14)} 试运行</h2>
      <div class="trial-head-actions">${button('关闭','trial-toggle','','ghost')}</div>
    </div>
    <p class="cf-trial-note">只执行 Agent 节点，审批、门禁、发布与归档自动跳过；不产生正式运行记录。</p>
    <div class="trial-body">
      <div class="trial-form">
        <form id="trial-form">
          <label>输入内容
            <textarea name="input" rows="5" placeholder="填写一段要交给这条编排跑的内容，例如：给订单列表加按状态筛选并支持多选记忆" required>${escape(trial.input)}</textarea>
          </label>
          <div class="form-grid">
            <label class="trial-model">模型<select name="trialModel">${option('','跟随 Agent 绑定',trial.model)}${models.map((name)=>option(name,name,trial.model)).join('')}</select></label>
            ${setOptions.length?`<label>测试集<select name="setId">${option('','不使用测试集',trial.setId)}${setOptions.map((item)=>option(item.id,item.name,trial.setId)).join('')}</select></label>`:''}
          </div>
          <div class="trial-form-meta">
            <span>${ico('workflow',12)} ${nodeCount} 个节点</span>
            <span>${ico('bot',12)} ${agentNodes.length} 个 Agent 节点</span>
          </div>
          <details class="trial-vars">
            <summary>变量（可选）</summary>
            <p class="muted">每行一个 <code>键=值</code>，会追加到每个 Agent 节点的输入里。</p>
            <textarea name="variables" rows="4" placeholder="branch=main&#10;env=staging" aria-label="试运行变量">${escape(trialVariablesText())}</textarea>
          </details>
          ${trial.error?`<p class="callout error">${label(trial.error)}</p>`:''}
          <div class="actions">
            <button class="button primary" ${running?'disabled':''}>${running?'执行中…':'开始试运行'}</button>
            ${trial.input.trim()?button('存为测试集','trial-save-set','','ghost'):''}
            ${result&&!running?button('清空结果','trial-reset','','ghost'):''}
          </div>
        </form>
      </div>
      <div class="trial-result">${trialResultMarkup()}</div>
    </div>
  </section>`
}

const trialStatus = {pending:'等待执行',running:'执行中',completed:'完成',failed:'失败',skipped:'跳过',blocked:'未执行',interrupted:'已中断'}

function trialResultMarkup() {
  const result = trial.result
  if (!result) return '<div class="trial-empty"><p>还没有试运行结果</p><small>开始试运行后，可在这里查看每个节点的状态和输出。</small></div>'
  const steps = result.steps
  const finished = steps.filter(({status})=>['completed','skipped','failed'].includes(status)).length
  const current = steps.find(({status})=>status==='running')
  const headline = {running:'试运行中',completed:'试运行完成',failed:'试运行失败',interrupted:'连接已中断'}[result.status]
  return `<div class="trial-summary" role="status">
    <span class="pill ${escape(result.status)}">${headline}</span>
    <small>已处理 ${finished} / ${steps.length} 个节点${current?` · ${label(current.name)}`:''}${result.durationMs!==undefined?` · ${(result.durationMs/1000).toFixed(1)}s`:''}</small>
  </div>
  ${result.error?`<p class="callout error">${label(result.error)}</p>`:''}
  <div class="trial-steps">${steps.map((step,index)=>trialStepCard(step,index)).join('')}</div>
  ${result.output?`<details class="trial-output"><summary>完整结果</summary><div class="run-output">${cwRich(result.output)}</div></details>`:''}`
}

function trialStepCard(step,index) {
  const statusName = trialStatus[step.status] || step.status
  const icon = nodeIcons[step.kind] || '◇'
  const body = step.error
    ? `<p class="callout error">${label(step.error)}</p>`
    : step.output
      ? `<div class="run-output">${cwRich(step.output)}</div>`
      : `<p class="muted">${step.status==='completed'?'无输出':statusName}</p>`
  return `<details class="trial-step ${escape(step.status)}" data-id="${escape(step.id)}" ${['failed','running'].includes(step.status)||index===0?'open':''}>
    <summary>
      <span class="trial-step-index">${String(index+1).padStart(2,'0')}</span>
      <span class="trial-step-icon" aria-hidden="true">${icon}</span>
      <span class="trial-step-copy"><b>${label(step.name)}</b><small>${label(kinds[step.kind]||step.kind)}${step.agent?` · ${label(db.configs[step.agent]?.name||step.agent)}`:''}</small></span>
      <span class="pill ${escape(step.status)}">${statusName}</span>
      ${step.durationMs?`<span class="trial-step-time">${(step.durationMs/1000).toFixed(1)}s</span>`:''}
    </summary>
    <div class="trial-step-body">${body}</div>
  </details>`
}

function trialVariablesText() {
  const vars = trial.variables || {}
  return Object.entries(vars).map(([key,value])=>`${key}=${value}`).join('\n')
}

function parseTrialVariables(text) {
  const result = {}
  String(text||'').split('\n').forEach((line)=>{
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) return
    const index = trimmed.indexOf('=')
    if (index <= 0) return
    const key = trimmed.slice(0,index).trim()
    const value = trimmed.slice(index+1).trim()
    if (key) result[key] = value
  })
  return result
}

async function loadTrialSets() {
  if (trial.loaded) return
  try {
    trial.sets = await api('/workflow-trial-sets') || []
  } catch {
    trial.sets = []
  }
  trial.loaded = true
}

function updateTrialGraph(steps = page==='canvas' ? trial.result?.steps : undefined) {
  const states = new Map((steps || []).map(({id,status})=>[id,status]))
  document.querySelectorAll('.dag .graph-node').forEach((node)=>{
    const status = states.get(node.dataset.id)
    node.dataset.trialStatus = status || ''
    const badge = node.querySelector('.trial-node-status')
    if (badge) badge.textContent = trialStatus[status] || ''
  })
}

function updateTrialProgress() {
  if (page!=='canvas') return
  updateTrialGraph()
  const panel = $('.trial-result')
  if (!panel) return
  const opened = new Map([...panel.querySelectorAll('.trial-step')].map((item)=>[item.dataset.id,item.open]))
  panel.innerHTML = trialResultMarkup()
  panel.querySelectorAll('.trial-step').forEach((item)=>{
    if (opened.has(item.dataset.id) && !item.matches('.running,.failed')) item.open = opened.get(item.dataset.id)
  })
}

async function runTrial() {
  if (trial.busy) return
  if (!flowDraft?.nodes?.length) { toast('请先在工作流里添加节点',true); return }
  const controller = new AbortController()
  trial.controller = controller
  trial.busy = true
  trial.error = ''
  const steps = new Map(flowDraft.nodes.map(({id,name,kind,agent})=>[id,{id,name,kind,agent,status:'pending'}]))
  trial.result = {status:'running',steps:[...steps.values()]}
  refreshContent()
  try {
    const response = await fetch('/api/workflow-trial',{
      method:'POST',signal:controller.signal,
      headers:{'Accept':'application/x-ndjson','Content-Type':'application/json','X-Demo-Role':role},
      body:JSON.stringify({workflow:db.workflows[flowDraft.id]?flowDraft.id:'',nodes:flowDraft.nodes,model:trial.model,input:trial.input,variables:trial.variables}),
    })
    if (!response.ok) throw new Error((await response.json().catch(()=>({}))).error || `请求失败（${response.status}）`)
    const finish = (result)=>{
      result.steps.forEach((step)=>steps.set(step.id,step))
      trial.result = {...result,steps:[...steps.values()].map((step)=>step.status==='pending'?{...step,status:'blocked'}:step)}
    }
    if (!response.headers.get('Content-Type')?.includes('application/x-ndjson')) {
      const result = await response.json()
      if (!controller.signal.aborted) finish(result)
      return
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
    let buffer = ''
    while (!controller.signal.aborted) {
      const {done,value} = await reader.read()
      if (done) break
      buffer += value
      const lines = buffer.split('\n')
      buffer = lines.pop()
      for (const line of lines) {
        if (!line.trim() || controller.signal.aborted) continue
        const {event,data} = JSON.parse(line)
        if (event==='error') throw new Error(data)
        if (event==='result') finish(data)
        if (event==='step') {
          steps.set(data.id,data)
          trial.result.steps = [...steps.values()]
        }
      }
      updateTrialProgress()
    }
    if (!controller.signal.aborted && trial.result.status==='running') throw new Error('连接已断开，未收到最终结果。')
  } catch (error) {
    if (controller.signal.aborted) return
    trial.result.status = 'interrupted'
    trial.result.error = error.message
    trial.result.steps = [...steps.values()].map((step)=>step.status==='running'?{...step,status:'interrupted'}:step.status==='pending'?{...step,status:'blocked'}:step)
  } finally {
    if (trial.controller===controller) {
      trial.controller = null
      trial.busy = false
      if (page==='canvas') refreshContent()
    }
  }
}

function isFlowDraft() {
  return flowIsPreview || JSON.stringify(flowDraft)!==JSON.stringify(db.workflows[flowDraft.id])
}

function nodeBindingValue(node) {
  if (node.agent) return `agent|${node.agent}`
  if (node.category) return `cap|${node.group || 'delivery'}|${node.category}`
  return ''
}

function nodeCapabilityName(node) {
  if (node.category) return agentCapabilityInfo(node.category, node.group).name
  if (node.agent && db.configs[node.agent]) {
    const agent=db.configs[node.agent]
    return agentCapabilityInfo(agentCapabilityOf(agent), agentTeamOf(agent)).name
  }
  return ''
}

function nodeAgentBindingOptions(node) {
  const agents=configList('agent')
  const teams=allAgentTeams(agents)
  const teamRank=new Map(teams.map((team,index)=>[team.id,index]))
  const groups=new Map()
  for (const agent of agents) {
    const group=agentTeamOf(agent)
    const capability=agentCapabilityOf(agent)
    const key=`${group}|${capability}`
    if (!groups.has(key)) groups.set(key,{group,capability,agents:[]})
    groups.get(key).agents.push(agent)
  }
  if (node.group && node.category && !groups.has(`${node.group}|${node.category}`)) {
    groups.set(`${node.group}|${node.category}`,{group:node.group,capability:node.category,agents:[]})
  }
  const selected=nodeBindingValue(node)
  const rows=[...groups.values()].sort((a,b)=>{
    const byTeam=(teamRank.get(a.group) ?? 99)-(teamRank.get(b.group) ?? 99)
    if (byTeam) return byTeam
    const caps=agentCapabilitiesForTeam(a.group, agents).map((cap)=>cap.id)
    return caps.indexOf(a.capability)-caps.indexOf(b.capability)
  })
  return `<option value="">选择执行方式</option>`+rows.map((row)=>{
    const teamName=agentTeamInfo(row.group).name
    const capabilityName=agentCapabilityInfo(row.capability,row.group).name
    const autoValue=`cap|${row.group}|${row.capability}`
    const auto=`<option value="${escape(autoValue)}" ${selected===autoValue?'selected':''}>自动选择该子能力下的 Agent</option>`
    const members=row.agents.map((agent)=>option(`agent|${agent.id}`,`${agent.name||agent.id} · ${agent.id}`,selected)).join('')
    return `<optgroup label="${escape(`${teamName} / ${capabilityName}`)}">${auto}${members}</optgroup>`
  }).join('')
}

function nodeInspector(node,editable) {
  const deps = flowDraft.nodes.filter((other)=>other.id!==node.id)
  const mcpFields=node.kind==='mcp'?`${select('integration','MCP 连接',Object.values(db.mcpServers||{}).filter((server)=>server.enabled).map((server)=>option(server.id,server.name,node.integration)).join(''))}${field('tool','MCP 工具名',node.tool,'text',true)}${field('arguments','工具参数 JSON',JSON.stringify(node.arguments||{},null,2),'textarea')}`:''
  return `<form id="node-form" data-id="${escape(node.id)}" class="padded"><fieldset ${editable?'':'disabled'}>
    ${field('name','节点名称',node.name,'text',true)}
    ${select('kind','节点类型',Object.entries(kinds).map(([id,name])=>option(id,name,node.kind)).join(''))}
    ${node.kind==='mcp'?mcpFields:node.kind==='agent'?`${field('agentVariable','Agent 变量（可选）',node.agentVariable)}${select('agentBinding','预设 Agent 或子能力',nodeAgentBindingOptions(node))}<p class="muted">启动时可给变量分配 Agent。变量留空时按预设分工，无预设时由主 Agent 执行。</p>`:''}
    <details class="flow-deps"><summary>上游依赖 <small>${node.needs?.length || 0} 个</small></summary><div class="flow-dep-list">${deps.length?deps.map((other)=>`<label class="check"><input type="checkbox" name="needs" value="${escape(other.id)}" ${node.needs?.includes(other.id)?'checked':''}> ${label(other.name)} <small>${label(other.id)}</small></label>`).join(''):'<p class="muted">没有可选节点</p>'}</div></details>
    ${node.kind==='mcp'?'':field('command','阶段命令',node.command)}<label class="check"><input type="checkbox" name="optional" ${node.optional?'checked':''}>作为可选阶段</label></fieldset>
    <small class="muted">节点 ID ${label(node.id)}</small><div class="actions">${editable?`<button class="button primary">应用修改</button>${button('移除','remove-node',`data-id="${escape(node.id)}"`,'danger')}`:''}${node.agent?button('Agent 配置','open-agent',`data-id="${escape(node.agent)}"`,'ghost'):node.category?'<small class="muted">按子能力自动选择，不绑定具体 Agent</small>':''}</div></form>`
}

function applyNode(form) {
  if (!form || form.querySelector('fieldset').disabled || !form.dataset.edited) return
  const fields = new FormData(form)
  const binding=String(fields.get('agentBinding')||'')
  const nodeKind=String(fields.get('kind')||'')
  let argumentsValue={}
  if (nodeKind==='mcp') {
    try { argumentsValue=JSON.parse(String(fields.get('arguments')||'{}')) } catch { throw new Error('MCP 工具参数必须是有效 JSON') }
    if (!argumentsValue || Array.isArray(argumentsValue) || typeof argumentsValue!=='object') throw new Error('MCP 工具参数必须是 JSON 对象')
  }
  let agent='', group='', category=''
  if (binding.startsWith('agent|')) {
    agent=binding.slice('agent|'.length)
    const config=db.configs[agent]
    if (config) {
      group=agentTeamOf(config)
      category=agentCapabilityOf(config)
    }
  } else if (binding.startsWith('cap|')) {
    const [,nextGroup,nextCategory]=binding.split('|')
    group=nextGroup||''
    category=nextCategory||''
  }
  const agentVariable=nodeKind==='agent'?String(fields.get('agentVariable')||'').trim():''
  const nodes = flowDraft.nodes.map((node)=>node.id!==form.dataset.id?node:{...node,
    name:fields.get('name').trim(),kind:nodeKind,agent,group,category,agentVariable,
    command:fields.get('command'),needs:fields.getAll('needs'),optional:fields.has('optional'),
  })
  const node = nodes.find((item)=>item.id===form.dataset.id)
  if (!node.name) throw new Error('请填写节点名称')
  if (node.kind==='agent' && !node.agent && !node.category && !node.agentVariable) throw new Error('请填写 Agent 变量、选择执行 Agent 或子能力')
  if (node.kind==='mcp' && (!node.integration || !node.tool)) throw new Error('请选择 MCP 连接并填写工具名')
  if (node.kind==='mcp' && !node.needs.some((parent)=>flowDraft.nodes.find((item)=>item.id===parent)?.kind==='approval')) throw new Error('MCP 节点前必须连接人工审批节点')
  if (!graphLayers(nodes).length) throw new Error('上游依赖形成了循环，请调整勾选项')
  flowDraft.nodes = nodes
  delete form.dataset.edited
}

function configPage() {
  const items = configList(page)
  const c = db.configs[selectedConfig]?.kind===page ? db.configs[selectedConfig] : (selectedConfig==='new'?{kind:page}:items[0])
  // 客户管理员同样可以编辑本客户配置，最终边界由后端按组织和用户类型复核。
  const editable = can('agent:edit')
  if (page==='agent') return agentConfigPage(items, c, editable)
  if (['framework','executor','integration','environment'].includes(page)) return configCatalogPage(page, items, editable)
  if (page==='channel' || page==='event-rule') return integrationPage(editable || (page==='event-rule' && db.user.role==='lead'))
  const descriptions = {agent:'管理模型、执行器、上下文和工具绑定。',framework:'管理框架阶段、产物结构与命令。',executor:'登记容器或本机执行端，由 HTTP 适配器接收节点任务。',integration:'登记 MCP、Webhook 或 Jenkins 适配器及凭证引用。',environment:'管理环境基线、发布任务和回滚任务。'}
  return `${heading(pages[page].label,descriptions[page],editable?button('＋ 新建配置','config','data-id="new"','primary'):'')}<div class="split config-split"><section class="panel"><div class="panel-head"><h2>配置列表</h2></div>${items.length?items.map((item)=>`<button class="list-row ${item.id===c?.id?'chosen':''}" data-action="config" data-id="${escape(item.id)}"><b>${label(item.name)}</b><small>${label(item.id)}</small></button>`).join(''):empty('暂无配置')}</section>
  <section class="panel padded"><h2>${label(c?.name || '新建配置')}</h2>${c?`<form id="config-form" data-kind="${page}"><fieldset ${editable?'':'disabled'}><div class="form-grid">${c.id?`<label>配置 ID<input name="id" value="${escape(c.id)}" readonly></label>`:field('id','配置 ID','','text',true)}${field('name','名称',c.name,'text',true)}</div>${configFields(c)}</fieldset><div class="actions">${editable?'<button class="button primary">保存配置</button>':''}${editable && !db.demo && c.id && ['executor','integration'].includes(page)?button('测试连通','check-config',`data-id="${escape(c.id)}"`):''}</div></form>`:empty('请选择配置')}</section></div>`
}

// ---------- 设置：配置目录（卡片式模块，参考 magpie 的「发现」） ----------

const configCatalogMeta = {
  framework:{icon:'layers',desc:'维护阶段工作流框架，或创建 Go / PHP / 自动化测试等 CLI 能力模板，按模板选择 Skills 与 MCP 并随任务下发到 CLI。',noun:'框架',guide:'配置阶段并生成工作流，或创建 CLI 能力模板'},
  executor:{icon:'terminal',desc:'登记容器或本机执行端，由 HTTP 适配器接收节点任务。',noun:'执行器',guide:'登记容器或本机执行端，接收节点任务与产物'},
  integration:{icon:'plug',desc:'登记 MCP、Webhook 或 Jenkins 适配器及凭证引用。',noun:'集成',guide:'登记 MCP / Webhook / Jenkins 适配器，密钥只存环境变量名'},
  environment:{icon:'globe',desc:'管理环境基线、发布任务和回滚任务。',noun:'环境',guide:'登记发布与回滚任务，运行中心会按环境执行'},
}
const catalogChips = [['all','全部'],['shared','平台共享'],['org','企业专属']]
let catalogFilter = 'all'
let catalogSort = 'usage'
let catalogTeam = ''   // 框架注册页的业务线筛选：空=全部，框架 group 为空表示通用业务线

function configUsageCount(kind, item) {
  if (kind==='framework') return Object.values(db.workflows||{}).filter((flow)=>flow.framework===item.id).length
  if (kind==='executor') return configList('agent').filter((agent)=>agent.executor===item.id).length
  if (kind==='integration') return configList('agent').filter((agent)=>(agent.bindings||[]).includes(item.id)).length
  return runs().filter((run)=>run.environment===item.id).length
}

function configWeight(kind, item) {
  if (kind==='framework') return item.cliProfile ? (item.skillIds||[]).length+(item.mcpServerIds||[]).length : (item.stages||[]).length+(item.artifacts||[]).length
  if (kind==='environment') return 1 + (item.job?1:0) + (item.rollbackJob?1:0)
  return 1 + (item.endpoint?1:0) + (item.authRef?1:0)
}

// isBuiltinExecutor 判断执行器是否由平台内置插件在本机运行（目前只有 Playwright）。
// 这类执行器不需要端点与凭证，界面上不能提示「缺端点」，也不展示端点字段。
const isBuiltinExecutor = (item) => item?.kind==='executor' && item?.role==='builtin'
// isCLIExecutor 判断执行器是否为本机编码 Agent 命令行（Codex / OpenCode / CodeBuddy …）。
// 它们同样没有 HTTP 端点，按 PATH 探测可执行文件，未安装时可在对话输入框一键安装。
const isCLIExecutor = (item) => item?.kind==='executor' && item?.role==='cli'
const isLocalExecutor = (item) => isBuiltinExecutor(item) || isCLIExecutor(item)

const integrationGuides = {
  git:'连接 Git 仓库并创建 / 更新 Merge Request，让代码变更进入评审流程。',
  jenkins:'触发 Jenkins 构建、测试与部署任务，并将运行结果回传到平台。',
  tb:'接收 TB 工单或缺陷事件，按事件规则自动创建看板任务并启动处理流程。',
}

function configSummary(kind, item) {
  if (kind==='framework') {
    if (item.cliProfile) return `${item.category||'CLI'} · ${(item.skillIds||[]).length} 个 Skills · ${(item.mcpServerIds||[]).length} 个 MCP`
    const stages=(item.stages||[]).map((stage)=>stage.name||stage.id).filter(Boolean)
    return stages.length?stages.join(' → '):'还没有阶段'
  }
  if (kind==='executor') {
    if (isBuiltinExecutor(item)) return '平台内置 · 在本机项目里运行，无需端点'
    if (isCLIExecutor(item)) return '本机 CLI · 在所选项目目录执行，按 PATH 探测'
    return `${item.role==='local-direct'?'本机执行':'容器执行'} · ${item.endpoint||'未配置端点'}`
  }
  if (kind==='integration') return integrationGuides[item.id]||item.description||'连接外部研发系统，供 Agent、工作流和事件规则调用。'
  return `${item.target||'未配置目标'} · ${item.job||'未配置发布任务'}`
}

function configMetrics(kind, item) {
  if (kind==='framework') return item.cliProfile
    ? [`${(item.skillIds||[]).length} 个 Skills`,`${(item.mcpServerIds||[]).length} 个 MCP`,'CLI 下发模板']
    : [`${(item.stages||[]).length} 个阶段`,`${(item.artifacts||[]).length} 个产物`,`${configUsageCount(kind,item)} 条工作流`]
  if (kind==='executor') {
    if (isBuiltinExecutor(item)) return [`${configUsageCount(kind,item)} 个 Agent`,'平台内置','无需端点']
    if (isCLIExecutor(item)) return [`${configUsageCount(kind,item)} 个 Agent`,'本机 CLI','无需端点']
    return [`${configUsageCount(kind,item)} 个 Agent`,`${item.endpoint||'无端点'}`]
  }
  if (kind==='integration') return [
    item.endpoint?'端点已填写':'缺少端点',
    item.authRef?'密钥引用已填写':'未填写密钥引用',
    `${configUsageCount(kind,item)} 个 Agent 引用`,
  ]
  return [`${configUsageCount(kind,item)} 次运行`,`${item.rollbackJob?'已配回滚':'未配回滚'}`]
}

function configCard(kind, item, editable) {
  const meta=configCatalogMeta[kind]||{icon:'sliders'}
  const search=[item.name,item.id,item.description||'',configSummary(kind,item)].join(' ').toLowerCase()
  // 关键字段缺失时直接标出来，避免「看起来配好了其实调不通」。
  // 内置执行器（Playwright）与本机 CLI 执行器本来就没有端点，不能误报缺端点。
  const builtin = isLocalExecutor(item)
  const missing = builtin ? false : kind==='executor'||kind==='integration' ? !item.endpoint : kind==='environment' ? !item.target : false
  return `<article class="catalog-card is-clickable" data-scope="${item.orgId?'org':'shared'}" data-search="${escape(search)}" data-action="config-edit" data-id="${escape(item.id)}" data-kind="${kind}" role="button" tabindex="0" aria-label="编辑 ${escape(item.name||item.id)}">
    <header><span class="catalog-icon">${ico(meta.icon,18)}</span><div class="catalog-title"><b>${label(item.name)}</b><small>${label(item.id)} · ${escape(item.orgId?orgName(item.orgId):'平台共享')}${kind==='framework'?` · ${escape(agentTeamInfo(frameworkTeamOf(item)).name)}`:''}</small></div></header>
    <p class="catalog-desc">${label(configSummary(kind,item))}</p>
    <div class="catalog-meta">${configMetrics(kind,item).map((text)=>`<span>${label(text)}</span>`).join('')}${missing?'<span class="catalog-warn">⚠ 缺端点</span>':''}</div>
    ${catalogLinks(kind,item)}
    <footer class="catalog-actions">${['executor','integration'].includes(kind)&&!db.demo?button(isBuiltinExecutor(item)?'检查本机依赖':'测试连通','check-config',`data-id="${escape(item.id)}"`,'ghost'):''}${isCLIExecutor(item)?button('安装到本机','chat-executor-install',`data-id="${escape(item.id)}"`,'ghost'):''}${editable?button('编辑','config-edit',`data-id="${escape(item.id)}" data-kind="${kind}"`,'primary'):''}</footer>
  </article>`
}

// catalogLinks 配置卡片上的关联跳转：把「框架 ↔ 执行蓝图 / 画布」「执行器 ↔ Agent」
// 「集成 ↔ Agent」「环境 ↔ 运行记录」接成可点的链条，避免用户在设置里配完找不到下游。
function catalogLinks(kind, item) {
  const links=[]
  if (kind==='framework') {
    const flows=Object.values(db.workflows||{}).filter((flow)=>flow.framework===item.id)
    if (flows.length) {
      links.push(jump('templates',`${flows.length} 条执行蓝图`,'','git-fork'))
      links.push(jump('canvas','打开画布',`data-flow="${escape(flows[0].id)}"`,'workflow'))
    } else {
      links.push(jump('templates','去生成执行蓝图','','git-fork'))
    }
  }
  if (kind==='executor') {
    const agents=configList('agent').filter((agent)=>agent.executor===item.id)
    links.push(agents.length?jump('agent',`${agents.length} 个 Agent 在用`,'','bot'):jump('agent','尚未绑定 Agent','','bot'))
  }
  if (kind==='integration') {
    const agents=configList('agent').filter((agent)=>(agent.bindings||[]).includes(item.id))
    links.push(agents.length
      ? jump('agent',`${agents.length} 个 Agent 正在引用`,'','bot')
      : jump('agent','下一步：绑定到 Agent','','bot'))
  }
  if (kind==='environment') {
    const envRuns=runs().filter((run)=>run.environment===item.id)
    // 带最近一条运行 id，点进去直接展开该运行详情，而不是只到列表页。
    links.push(envRuns.length
      ? jump('run',`${envRuns.length} 条运行记录`,`data-run="${escape(envRuns[0].id)}"`,'activity')
      : jump('work','暂无运行记录','','activity'))
    // 环境是发布链路的终点：往下接闸门与发布记录，形成「环境 → 闸门 → 发布」的可追溯链。
    links.push(jump('gates','闸门策略','','shield'))
    if (envRuns.length) links.push(jump('releases','发布与测试','','rocket'))
  }
  return links.length?`<div class="catalog-links">${links.join('')}</div>`:''
}

function catalogFeatured(kind, items, usage, editable) {
  // 条目太少时推荐区只会和下面的卡片重复，直接不渲染。
  if (items.length<4) return ''
  const rank=[...items].sort((a,b)=>(usage.get(b.id)||0)-(usage.get(a.id)||0)||a.name.localeCompare(b.name,'zh'))
  const richest=[...items].sort((a,b)=>configWeight(kind,b)-configWeight(kind,a))[0]
  const idle=rank.find((item)=>(usage.get(item.id)||0)===0)
  const seen=new Set()
  const cards=[['最常用',rank[0]],['配置最全',richest],['待完善',idle]]
    .filter(([,item])=>item && !seen.has(item.id) && seen.add(item.id))
  return `<section class="catalog-featured">${cards.map(([title,item])=>`<article class="catalog-feature">
    <span class="catalog-feature-tag">${title}</span>
    <b>${label(item.name)}</b>
    <small>${label(configSummary(kind,item))}</small>
    ${editable?button('打开','config-edit',`data-id="${escape(item.id)}" data-kind="${kind}"`):''}
  </article>`).join('')}</section>`
}

let catalogQuery = ''
const catalogState = {kind:'executor',items:[],sorted:[],editable:false}

// catalogListHtml 先按范围 / 搜索词过滤，再分页切片；翻页与搜索只重绘这个容器。
function catalogListHtml() {
  const {kind,items,sorted,editable}=catalogState
  const term=catalogQuery.trim().toLowerCase()
  const matched=sorted.filter((item)=>{
    if (catalogFilter!=='all' && (item.orgId?'org':'shared')!==catalogFilter) return false
    if (kind==='framework' && catalogTeam && frameworkTeamOf(item)!==catalogTeam) return false
    if (!term) return true
    return [item.name,item.id,item.description||'',configSummary(kind,item),agentTeamInfo(frameworkTeamOf(item)).name].join(' ').toLowerCase().includes(term)
  })
  const shown=listPageSlice('catalog',matched)
  const meta=configCatalogMeta[kind]||{}
  const firstPage=listPagingOf('catalog',matched.length).page===1
  const guide=editable&&items.length<4&&firstPage&&!term&&catalogFilter==='all'
    ?`<button type="button" class="catalog-guide" data-action="config-new"><span>＋</span><b>新建${meta.noun||'配置'}</b><small>${label(meta.guide||'')}</small></button>`:''
  const grid=shown.length
    ?`<div class="catalog-grid">${shown.map((item)=>configCard(kind,item,editable)).join('')}${guide}</div>`
    :'<p class="catalog-empty">没有匹配的配置</p>'
  return `${grid}${listPager('catalog',matched.length)}`
}

function configCatalogPage(kind, items, editable) {
  const meta=configCatalogMeta[kind]||{icon:'sliders',desc:'',noun:'配置'}
  const usage=new Map(items.map((item)=>[item.id,configUsageCount(kind,item)]))
  const sorted=[...items].sort((a,b)=>{
    if (catalogSort==='name') return a.name.localeCompare(b.name,'zh')
    if (catalogSort==='weight') return configWeight(kind,b)-configWeight(kind,a)
    return (usage.get(b.id)||0)-(usage.get(a.id)||0) || a.name.localeCompare(b.name,'zh')
  })
  Object.assign(catalogState,{kind,items,sorted,editable})
  listRenderers.catalog=catalogListHtml
  const counts={all:items.length,shared:items.filter((item)=>!item.orgId).length,org:items.filter((item)=>item.orgId).length}
  const localInstall = kind==='integration' && can('integration:view')
    ? (can('integration:edit') && typeof window.showDirectoryPicker==='function'
      ? button('安装到本机项目','integration-local-install','','ghost')
      : button('能力下沉','navigate','data-id="export"','ghost'))
    : ''
  const createProfile=kind==='framework'&&editable?button('＋ CLI 能力模板','config-new-cli-profile','','ghost'):''
  const header=heading(pages[page].label,meta.desc,localInstall+createProfile+(editable?button('＋ 新建'+meta.noun,'config-new','','primary'):''))
  // 目录为空时直接给引导块，不显示空的筛选栏与网格。
  if (!items.length) return `${header}<div class="catalog-empty-block">${empty(`还没有${meta.noun}`,editable?button('＋ CLI 能力模板','config-new-cli-profile','','ghost')+button('＋ 新建'+meta.noun,'config-new','','primary'):'')}</div>`
  return `${header}
  <div class="catalog-bar">
    ${chipTabs({items:catalogChips.map(([id,name])=>({id,name,count:counts[id]})),active:catalogFilter,action:'catalog-filter',variant:'segmented'})}
    <div class="catalog-tools">
      ${kind==='framework'?`<select id="catalog-team" aria-label="按业务线筛选框架">${option('','全部业务线',catalogTeam)}${allAgentTeams().map((team)=>option(team.id,team.name,catalogTeam)).join('')}</select>`:''}
      <label class="catalog-search">${ico('search',14)}<input id="catalog-search" type="search" value="${escape(catalogQuery)}" placeholder="搜索名称 / ID / 说明" aria-label="搜索配置"></label>
      <select id="catalog-sort" aria-label="排序">${[['usage','最常用'],['weight','配置最全'],['name','名称']].map(([id,name])=>option(id,name,catalogSort)).join('')}</select>
    </div>
  </div>
  ${kind==='framework'?'':catalogFeatured(kind,items,usage,editable)}
  ${listRegion('catalog',catalogListHtml())}`
}

function applyCatalogFilter() {
  catalogQuery=$('#catalog-search')?.value||''
  const state=listPaging.catalog ||= {page:1,size:10}
  state.page=1
  renderListRegion('catalog')
}

function openConfigDialog(kind, c) {
  const editable = can('agent:edit')
  const title = `${c.id?'编辑':'新建'}${configCatalogMeta[kind]?.noun||'配置'}${c.name?' · '+label(c.name):''}`
  if (kind==='framework') {
    frameworkDraft = null
    dialog(title, frameworkEditorHtml(c, editable), true)
    return
  }
  dialog(title, `<form id="config-form" data-kind="${kind}"><fieldset ${editable?'':'disabled'}>
    <div class="form-grid">${c.id?`<label>配置 ID<input name="id" value="${escape(c.id)}" readonly></label>`:field('id','配置 ID','','text',true)}${field('name','名称',c.name,'text',true)}</div>
    ${configFields(c)}
  </fieldset><div class="actions">${editable?'<button class="button primary">保存配置</button>':''}${editable && !db.demo && c.id && ['executor','integration'].includes(kind)?button('测试连通','check-config',`data-id="${escape(c.id)}"`,'ghost'):''}</div></form>`, true)
}

// 框架编辑弹窗就地刷新：保留草稿、已输入的表单值与滚动位置，避免整窗关闭后改动丢失。
function renderFrameworkDialog() {
  if (!frameworkDraft) return
  const id = frameworkDraft.id || ''
  const form = modal.querySelector('#framework-form')
  // 打开阶段子弹窗时框架表单会被替换掉，这里用打开前快照兜住未保存的输入。
  const current = form ? Object.fromEntries(new FormData(form)) : {...(frameworkDraft.form||{})}
  if (form) {
    current.cliProfile=form.dataset.cliProfile==='1'
    current.skillIds=[...form.querySelectorAll('input[name="skillIds"]:checked')].map((node)=>node.value)
    current.mcpServerIds=[...form.querySelectorAll('input[name="mcpServerIds"]:checked')].map((node)=>node.value)
  }
  const base = db.configs[id] || {id, kind:'framework', cliProfile:current.cliProfile||false}
  const merged = {...base, kind:'framework'}
  if (current.name !== undefined) merged.name = current.name
  if (current.group !== undefined) merged.group = current.group
  if (current.category !== undefined) merged.category = current.category
  if (current.instruction !== undefined) merged.instruction = current.instruction
  if (current.cliProfile !== undefined) merged.cliProfile = current.cliProfile
  if (current.skillIds !== undefined) merged.skillIds = current.skillIds
  if (current.mcpServerIds !== undefined) merged.mcpServerIds = current.mcpServerIds
  if (current.image !== undefined) merged.image = current.image
  if (current.artifacts !== undefined) merged.artifacts = items(current.artifacts)
  // 新建场景下配置 ID 还没入库，草稿 id 为空，需要沿用用户刚填的值。
  if (!base.id && current.id !== undefined) merged.id = String(current.id).trim()
  // 同步草稿 id，否则 frameworkDraftOf 会把新建时的阶段列表重置掉。
  frameworkDraft.id = merged.id || ''
  const editable = can('agent:edit')
  const title = `${base.id?'编辑':'新建'}${configCatalogMeta.framework?.noun||'框架'}${merged.name?' · '+label(merged.name):''}`
  const body = modal.querySelector('.dialog-body')
  const scroll = body ? body.scrollTop : 0
  dialog(title, frameworkEditorHtml(merged, editable), true)
  const next = modal.querySelector('.dialog-body')
  if (next) next.scrollTop = scroll
}

// ---------- 框架注册：阶段编辑 + JSON 编辑器 + 工作流联动 ----------

function frameworkDraftOf(c) {
  const id = c?.id || ''
  if (!frameworkDraft || frameworkDraft.id !== id) {
    const stages = Array.isArray(c?.stages) ? c.stages : []
    frameworkDraft = {id, stages:structuredClone(stages), text:JSON.stringify(stages,null,2), error:''}
  }
  return frameworkDraft
}

// 阶段列表与 JSON 文本互相同步：以文本框为准，解析失败时保留原阶段并给出错误。
function frameworkSyncFromText() {
  const node = $('#framework-json')
  if (!node || !frameworkDraft) return true
  try {
    const parsed = JSON.parse(node.value || '[]')
    if (!Array.isArray(parsed)) throw new Error('阶段定义必须是 JSON 数组')
    frameworkDraft.stages = parsed
    frameworkDraft.text = JSON.stringify(parsed,null,2)
    frameworkDraft.error = ''
    return true
  } catch (error) {
    frameworkDraft.text = node.value
    frameworkDraft.error = 'JSON 解析失败：'+error.message
    return false
  }
}

function frameworkFlows(id) {
  return Object.values(db.workflows||{}).filter((flow)=>flow.framework===id)
}

function frameworkFlowCard(c, kind, flows, editable) {
  const flow = flows.find((item)=>item.type===kind)
  const chain = flow ? flow.nodes.slice(0,10) : []
  // 框架阶段 ID 没有出现在工作流里，说明改了阶段还没同步。
  const drift = flow ? (c.stages||[]).some((stage)=>stage.id && !flow.nodes.some((node)=>node.id===stage.id)) : false
  return `<article class="fw-flow">
    <header><b>${kind==='bug'?'缺陷流程':'需求流程'}</b><span class="fw-flow-tags">${drift?'<span class="pill waiting"><i></i>待同步</span>':''}${flow?`<span class="pill completed"><i></i>${flow.nodes.length} 个节点</span>`:'<span class="pill waiting"><i></i>未生成</span>'}</span></header>
    <small>${flow?label(flow.name+' · '+flow.id):'还没有从该框架生成工作流'}</small>
    <div class="fw-flow-chain">${chain.map((node)=>`<span class="route-chip">${label(node.name)}</span>`).join('')}${flow && flow.nodes.length>10?`<span class="route-chip">+${flow.nodes.length-10}</span>`:''}</div>
    <div class="actions">${flow?button('在画布打开','fw-flow-open',`data-id="${escape(flow.id)}"`,'ghost'):''}${flow?jump('templates','蓝图列表','','git-fork'):''}${c.id?button('预览生成','fw-flow-preview',`data-id="${kind}"`,'ghost'):''}${editable && c.id?button(flow?'重新生成':'生成工作流','fw-flow-sync',`data-id="${kind}"`,'primary'):''}</div>
  </article>`
}

function frameworkCapabilityEditor(c, editable) {
  const selectedSkills=new Set(c.skillIds||[])
  const selectedMCP=new Set(c.mcpServerIds||[])
  const skills=assistantSkillList().filter((item)=>item.enabled&&item.content)
  const servers=Object.values(db.mcpServers||{}).filter((item)=>item.enabled)
  const skillChecks=skills.map((item)=>`<label class="fw-capability-item"><input type="checkbox" name="skillIds" value="${escape(item.id)}" ${selectedSkills.has(item.id)?'checked':''} ${editable?'':'disabled'}><span><b>${label(item.name)}</b><small>${label(item.group||item.description||'')}</small></span></label>`).join('')
  const mcpChecks=servers.map((item)=>`<label class="fw-capability-item"><input type="checkbox" name="mcpServerIds" value="${escape(item.id)}" ${selectedMCP.has(item.id)?'checked':''} ${editable?'':'disabled'}><span><b>${label(item.name)}</b><small>${label(item.group||item.transport||'')}</small></span></label>`).join('')
  return `<div class="form-grid">${field('category','适用语言 / 任务',c.category||'','text',true)}</div>
    <label>CLI 执行规则<textarea name="instruction" rows="5" ${editable?'':'disabled'}>${escape(c.instruction||'')}</textarea></label>
    <p class="muted">选择后，创建任务时选用此模板；CLI 开始执行前，平台会把这段规则注入任务，并按所选 CLI 格式将 Skills 文件和 MCP 配置合并到项目目录。</p>
    <h3>Skills（已启用 ${skills.length}）</h3><div class="fw-capability-list">${skillChecks||'<span class="muted">暂无已启用 Skills，请先到能力中心启用。</span>'}</div>
    <h3>MCP（已启用 ${servers.length}）</h3><div class="fw-capability-list">${mcpChecks||'<span class="muted">暂无已启用 MCP，请先配置端点并启用连接。</span>'}</div>`
}

// 框架编辑器（弹窗内使用）：阶段工作流与 CLI 能力模板使用各自清晰的编辑方式。
function frameworkEditorHtml(c, editable) {
  const draft = frameworkDraftOf(c)
  const id = c?.id || ''
  const isCLIProfile = Boolean(c.cliProfile)
  const flows = frameworkFlows(id)
  const templates = Object.values(db.templates||{}).filter((item)=>flows.some((flow)=>flow.id===item.workflowId))
  const rules = Object.values(db.eventRules||{}).filter((rule)=>flows.some((flow)=>flow.id===rule.workflowId))
  const lines = draft.text ? draft.text.split('\n').length : 0
  // 只有库里已存在的框架才锁定配置 ID；新建时即使已输入 ID 也保持可编辑。
  const isExisting = Boolean(id && db.configs[id])
  const stageEditor=`<div class="form-grid">${field('image','Runner 镜像引用',c.image||'')}${field('artifacts','产物路径（逗号分隔）',(c.artifacts||[]).join(', '))}</div>
      <h3>阶段（${draft.stages.length}）</h3>
      <div class="fw-stages">${draft.stages.length?draft.stages.map((stage,index)=>`<div class="fw-stage"><span class="fw-stage-index">${String(index+1).padStart(2,'0')}</span><div class="fw-stage-main"><b>${label(stage.name||'未命名阶段')}${stage.optional?'<span class="pill">可选</span>':''}</b><small><code>${label(stage.id||'')}</code>${stage.agent?' · '+label(db.configs[stage.agent]?.name||stage.agent):''}${stage.command?' · '+label(stage.command):''}</small></div><div class="fw-stage-actions">${editable?button('↑','fw-stage-up',`data-id="${index}"`,'ghost')+button('↓','fw-stage-down',`data-id="${index}"`,'ghost')+button('编辑','fw-stage-edit',`data-id="${index}"`,'ghost')+button('删除','fw-stage-del',`data-id="${index}"`,'danger'):''}</div></div>`).join(''):'<p class="muted">还没有阶段，先添加一个。</p>'}</div>
      ${editable?`<div class="fw-stage-add-row">${button('＋ 添加阶段','fw-stage-add','','ghost')}</div>`:''}`
  const jsonEditor=`<div class="fw-editor-json"><div class="fw-json"><div class="fw-json-head"><span>阶段定义（JSON）</span><small>${lines} 行 · ${draft.text.length} 字符</small><div class="actions">${editable?button('格式化','fw-json-format','','ghost')+button('校验','fw-json-validate','','ghost'):''}</div></div><textarea id="framework-json" name="stages" class="json-editor" spellcheck="false" ${editable?'':'readonly'}>${escape(draft.text)}</textarea>${draft.error?`<p class="callout error">${escape(draft.error)}</p>`:'<p class="muted">JSON 与左侧阶段列表互相同步：点「校验」或保存时会先解析，格式错误会直接提示。</p>'}</div></div>`
  const flowSection=`<section class="fw-flows"><div class="fw-flows-head"><div><h3>流程联动</h3><small>${flows.length} 条工作流引用该框架 · 模板 ${templates.length} 个 · 事件规则 ${rules.length} 条</small></div><div class="catalog-links">${jump('templates','执行蓝图','','git-fork')}${rules.length?jump('event-rule',`${rules.length} 条事件规则`,'','bolt'):jump('event-rule','事件规则','','bolt')}${jump('channel','通知渠道','','bell')}</div></div><div class="fw-flow-grid">${frameworkFlowCard(c,'requirement',flows,editable)}${frameworkFlowCard(c,'bug',flows,editable)}</div><p class="muted">重新生成会用当前阶段覆盖同名工作流的节点与依赖（保留自定义副本不受影响，请另存 ID）。</p></section>`
  return `${c?`<form id="framework-form" class="fw-editor" data-id="${escape(id)}" data-cli-profile="${isCLIProfile?'1':'0'}">
    <div class="fw-editor-main"><div class="form-grid">${isExisting?`<label>配置 ID<input name="id" value="${escape(id)}" readonly></label>`:field('id','配置 ID',id,'text',true)}${field('name','名称',c.name,'text',true)}<label>业务线<select name="group">${allAgentTeams().map((team)=>option(team.id,team.name,frameworkTeamOf(c))).join('')}</select></label></div>
      ${isCLIProfile?frameworkCapabilityEditor(c,editable):stageEditor}
    </div>
    ${isCLIProfile?'':jsonEditor}
    <div class="fw-editor-actions">${editable && c.id&&!isCLIProfile?button('保存并同步工作流','fw-save-sync','','ghost'):''}${editable?`<button class="button primary">保存${isCLIProfile?'模板':'框架'}</button>`:'<span class="muted">当前账号只读</span>'}</div>
  </form>${isCLIProfile?'<p class="muted">选择该模板创建任务后，任务执行器运行前会将选中的能力配置下发到项目；更改仅影响之后启动的执行。</p>':flowSection}`:empty('请选择框架')}`
}

function frameworkStageDialog(index) {
  const draft=frameworkDraft
  if (!draft) return
  // 先以文本框为准同步一次，避免用户在 JSON 里改过内容后点「添加/编辑阶段」被回滚。
  frameworkSyncFromText()
  const stage = index>=0 ? (draft.stages[index]||{}) : {}
  const agents = configList('agent')
  // 阶段子弹窗会替换框架表单，先把当前输入存进草稿，取消/保存后能原样恢复。
  const form = modal.querySelector('#framework-form')
  if (form) draft.form = Object.fromEntries(new FormData(form))
  dialog(index>=0?'编辑阶段':'新增阶段',`<form id="fw-stage-form" data-index="${index}">
  <div class="form-grid">${field('id','阶段 ID',stage.id||'','text',true)}${field('name','阶段名称',stage.name||'','text',true)}</div>
  <div class="form-grid">${select('kind','节点类型',Object.entries(kinds).map(([key,name])=>option(key,name,stage.kind||'agent')).join(''))}${select('agent','执行 Agent',option('','未绑定',stage.agent||'')+agents.map((agent)=>option(agent.id,agent.name,stage.agent)).join(''))}</div>
  ${field('command','阶段命令',stage.command||'')}
  <label class="check"><input type="checkbox" name="optional" ${stage.optional?'checked':''}> 可选阶段（失败不阻断）</label>
  <p class="muted">阶段 ID 会作为工作流节点 ID，尽量用英文短横线命名。</p>
  <div class="actions"><button class="button primary">保存阶段</button>${button('取消','fw-stage-cancel','','ghost')}</div></form>`)
}

async function saveFrameworkForm(form) {
  const input = Object.fromEntries(new FormData(form))
  if (!String(input.id||'').trim() || !String(input.name||'').trim()) throw new Error('请填写配置 ID 与名称')
  const cliProfile=form.dataset.cliProfile==='1'
  let stages=[]
  if (!cliProfile) {
    try {
      stages = JSON.parse(input.stages||'[]')
    } catch (error) {
      throw new Error('阶段定义不是合法 JSON：'+error.message)
    }
    if (!Array.isArray(stages)) throw new Error('阶段定义必须是 JSON 数组')
  } else if (!String(input.category||'').trim()) {
    throw new Error('请填写 CLI 模板适用场景')
  }
  const value={id:String(input.id).trim(),name:String(input.name).trim(),kind:'framework',group:String(input.group||'').trim(),cliProfile,category:String(input.category||'').trim(),instruction:String(input.instruction||'').trim(),skillIds:[...form.querySelectorAll('input[name="skillIds"]:checked')].map((node)=>node.value),mcpServerIds:[...form.querySelectorAll('input[name="mcpServerIds"]:checked')].map((node)=>node.value),image:String(input.image||'').trim(),artifacts:items(input.artifacts),stages}
  const saved = await api(`/configs/${encodeURIComponent(value.id)}`,'PUT',value)
  db.configs[saved.id]=saved
  selectedConfig=saved.id
  return saved
}

async function syncFrameworkFlows(frameworkId,kind) {
  const result = await api(`/frameworks/${encodeURIComponent(frameworkId)}/workflows`,'POST',kind?{kind,overwrite:true}:{overwrite:true})
  for (const flow of result.workflows||[]) db.workflows[flow.id]=flow
  return result
}

const agentCategoryNames = {general:'通用对话',service:'智能客服',document:'文档检索',report:'报告生成',ops:'运维助手'}
const agentVisibilityNames = {private:'仅授权客户',org:'登录用户',public:'公开'}
const agentRuntimeNames = {eino_v2:'Eino ADK V2（原生工具调用）',legacy:'兼容运行时'}
const agentTabNames = {basic:'基础配置',model:'模型与执行',workflows:'工作流协作',versions:'版本'}

function agentProfileCard(c) {
  if (!c?.id) return ''
  const avatar = c.avatar ? (/^https?:\/\//.test(c.avatar) ? `<img src="${escape(c.avatar)}" alt="">` : escape(c.avatar)) : '✧'
  const capability=agentCapabilityInfo(agentCapabilityOf(c), agentTeamOf(c))
  const badges = [`<span class="pill ${c.version?'completed':'pending'}">${c.version?'已发布':'未发布'}</span>`,
    `<span class="pill">${label(agentTeamInfo(agentTeamOf(c)).name)}</span>`,
    `<span class="pill">${label(capability.name)}</span>`,
    `<span class="pill">${label(c.slug||c.id)}</span>`,
    `<span class="pill">线上 v${c.version||0}</span>`]
  return `<div class="agent-profile-head"><span class="agent-avatar">${avatar}</span><div class="agent-profile-meta"><h2>${label(c.name)}</h2><p>${label(c.description||'暂无描述')}</p><div class="agent-badges">${badges.join('')}</div></div><div class="actions">${agentTeamOf(c)==='delivery'?localDevelopmentButton():''}${button('进入工作台','agent-workbench','','ghost')}</div></div>`
}

function agentSkillChecks(selected) {
  const skills = assistantSkillList()
  const missing = selected.filter((id)=>!skills.some((skill)=>skill.id===id))
  const choices = skills.map((skill)=>({id:skill.id,name:skill.name+(skill.enabled?'':'（已停用）')}))
  choices.push(...missing.map((id)=>({id,name:id+'（技能库中已移除）'})))
  return choices.map((skill)=>`<label class="check"><input type="checkbox" name="skillId" value="${escape(skill.id)}" ${selected.includes(skill.id)?'checked':''}>${label(skill.name)}</label>`).join('') || '<p class="muted">技能库为空，可在「能力中心 → Skills 技能」添加。</p>'
}

function agentBlueprintUsage(agent) {
  if (!agent.id) return '<p class="muted">保存 Agent 后，可以在工作流画布中绑定节点。</p>'
  const group=agentTeamOf(agent), category=agentCapabilityOf(agent)
  const canOpen=can('work:create')
  const rows=Object.values(db.workflows||{}).sort(sortName).flatMap((flow)=>(flow.nodes||[]).flatMap((node)=>{
    if (node.kind!=='agent') return []
    const fixed=node.agent===agent.id
    const hasExplicitAgent=db.configs?.[node.agent]?.kind==='agent'
    const eligible=!hasExplicitAgent&&(node.group||node.category)&&(!node.group||node.group===group)&&(!node.category||node.category===category)
    if (!fixed&&!eligible) return []
    const name=`${flow.name||flow.id} · ${node.name||node.id}`
    const link=canOpen?jump('canvas',escape(name),`data-flow="${escape(flow.id)}" data-node="${escape(node.id)}"`,'workflow'):label(name)
    return [`<li>${link}<span class="pill">${fixed?'固定绑定':'能力候选'}</span>${flow.enabled?'':'<span class="pill">已停用</span>'}</li>`]
  }))
  return `<h3>工作流节点</h3><p class="muted">固定绑定由节点指定。能力候选来自本 Agent 的业务线和子能力，启动时确定执行 Agent。</p>
    ${rows.length?`<ul class="agent-blueprint-usage">${rows.join('')}</ul>`:'<p class="muted">暂无固定绑定或匹配的工作流节点。</p>'}
    ${canOpen?`<div class="actions">${jump('canvas','打开工作流画布','','workflow')}</div>`:''}`
}

function agentExecutorOptions(current) {
  const items=configList('executor')
  const groups=[['本机 CLI',items.filter(isCLIExecutor)],['平台内置',items.filter(isBuiltinExecutor)],['HTTP 执行端',items.filter((item)=>!isLocalExecutor(item))]]
  return option('model','平台模型调用',current)+groups.filter(([,items])=>items.length).map(([name,items])=>`<optgroup label="${escape(t(name))}">${items.map((item)=>option(item.id,item.name||item.id,current)).join('')}</optgroup>`).join('')
}

function agentTabPane(name,c) {
  const pane = (body) => `<div class="agent-tab-pane" data-tab="${name}" ${agentTab===name?'':'hidden'}>${body}</div>`
  if (name==='basic') {
    const groupValue=c.group||(agentTeam==='all'?'delivery':agentTeam)
    const groupList=allAgentTeams().concat(c.group && !allAgentTeams().some((team)=>team.id===c.group) ? [{id:c.group,name:c.group}] : [])
    const capabilityValue=agentCapabilityOf({...c,group:groupValue})
    const capabilities=agentCapabilitiesForTeam(groupValue)
    const capabilityHint=agentCapabilityInfo(capabilityValue,groupValue).description
    return pane(`<h3>基础信息</h3><div class="form-grid">${c.id?`<label>配置 ID<input name="id" value="${escape(c.id)}" readonly></label>`:field('id','配置 ID','','text',true)}${field('name','名称',c.name,'text',true)}${field('avatar','头像（emoji 或图片 URL）',c.avatar)}</div>
    ${field('description','描述',c.description,'textarea')}
    <div class="form-grid">${select('group','所属业务线',groupList.map((team)=>option(team.id,team.name,groupValue)).join(''))}${select('category','子能力',capabilities.map((cap)=>option(cap.id,cap.name,capabilityValue)).join(''))}</div>
    <p class="muted" id="agent-capability-hint">${label(capabilityHint)}</p>
    ${field('tags','标签（逗号分隔）',(c.tags||[]).join(', '))}
    <div class="form-grid"><label>对外路径<input name="slug" value="${escape(c.slug||c.id||'')}" readonly></label>${select('visibility','可见性',Object.entries(agentVisibilityNames).map(([id,text])=>option(id,text,c.visibility||'private')).join(''))}</div>
    <div class="form-grid">${select('runtime','运行时',Object.entries(agentRuntimeNames).map(([id,text])=>option(id,text,c.runtime||'eino_v2')).join(''))}${field('maxSteps','最大步骤',c.maxSteps||8,'number')}</div>
    <p class="muted">业务线决定场景归属，子能力决定这个 Agent 在业务线里承担哪一段工作；对外路径在首次保存时自动生成。</p>`)
  }
  if (name==='workflows') return pane(agentBlueprintUsage(c))
  if (name==='model') return pane(`<h3>模型与执行</h3><div class="form-grid">${field('role','运行时角色（内部键）',c.role)}${field('model','模型名称',c.model)}${select('executor','执行器',agentExecutorOptions(c.executor||'model'))}${field('timeout','超时（秒）',c.timeout||120,'number')}${field('retry','自动重试',c.retry||0,'number')}</div>
    <p class="muted">普通节点使用 Agent 的执行器。配置了阶段命令的节点按工作流运行该阶段。看板直接派发使用本机 CLI。</p>
    ${can('framework:edit')?`<a class="jump-chip" href="#executor" target="_blank" rel="noopener">${ico('terminal',12)}${t('查看执行器目录')}</a>`:''}
    ${field('prompt','系统提示词',c.prompt,'textarea')}
    <h4>绑定技能</h4>
    <input type="hidden" name="skillSelection" value="1">
    ${agentSkillChecks(c.skillIds || [])}
    <p class="muted">已启用的绑定技能会随工作流的 Agent 节点传入执行端。需在电脑上的编码工具使用时，保存后从智能体卡片下发。</p>
    <h4>上下文分层</h4><div class="form-grid">${Object.entries({always:'常驻规则',on_path:'路径规则',ctxSkills:'Skills',memo:'项目记忆'}).map(([key,title])=>field(key,title,c.context?.[key==='ctxSkills'?'skills':key],'textarea')).join('')}</div>
    <h4>会话记忆</h4><label class="check"><input type="checkbox" name="memoryEnabled" ${c.memory?.enabled?'checked':''}>启用会话记忆</label>
    <div class="form-grid">${field('summaryAfter','摘要触发条数',c.memory?.summaryAfter||6,'number')}${field('keepRecent','保留最近条数',c.memory?.keepRecent||4,'number')}${field('injectHistory','注入历史条数',c.memory?.injectHistory||12,'number')}</div>
    <label class="check"><input type="checkbox" name="memoryLongTerm" ${c.memory?.longTerm?'checked':''}>开启长期记忆抽取</label>
    <h4>工具、集成与 Schema</h4>${field('tools','工具白名单（逗号分隔）',(c.tools||[]).join(', '))}${field('bindings','集成 ID（逗号分隔）',(c.bindings||[]).join(', '))}
    ${agentResourceLinks(c)}
    <div class="form-grid">${field('before','执行前 Hook 标识',c.hooks?.on_before)}${field('after','执行后 Hook 标识',c.hooks?.on_after)}${field('inputSchema','输入 Schema',c.inputSchema)}${field('outputSchema','输出 Schema',c.outputSchema)}</div>`)
  if (name==='versions') return pane(`<h3>版本</h3><div class="agent-version-info"><p>当前版本 <b>v${c.version||0}</b></p><p>发布时间 <b>${date(c.publishedAt)}</b></p></div><input type="hidden" name="version" value="${c.version||0}"><input type="hidden" name="publishedAt" value="${escape(c.publishedAt||'')}"><p class="muted">发布会保存当前配置的快照与版本号，便于追溯。未发布的修改不会体现在版本号中。</p>`)
}

function agentConfigPage(items,c,editable) {
  const teams=allAgentTeams(items)
  const scoped=agentTeam==='all'?items:items.filter((item)=>agentTeamOf(item)===agentTeam)
  // 业务线任务统计：把智能体配置与看板任务串起来。同一业务线下的任务数/完成数，
  // 让「这个业务线有多少 Agent」升级为「这个业务线跑了多少任务、成效如何」。
  const lineIssues=(group)=>Object.values(db.workIssues||{}).filter((issue)=>workGroupOfIssue(issue)===group)
  const lineDone=(group)=>lineIssues(group).filter((issue)=>issue.state==='done').length
  const avatarFor=(item)=>{
    if (item.avatar) return /^https?:\/\//.test(item.avatar)?`<img src="${escape(item.avatar)}" alt="">`:escape(item.avatar)
    return label((item.name||item.id||'?').slice(0,1))
  }
  const tone=(id)=>[...String(id||'')].reduce((sum,char)=>sum+char.charCodeAt(0),0)%4
  // 业务线切换：单行胶囊 + 数量徽标；空业务线默认收起，避免一排「0 位 Agent」把真正在用的挤掉。
  const teamCount=(id)=>items.filter((item)=>agentTeamOf(item)===id).length
  const activeTeams=teams.filter((team)=>teamCount(team.id)>0)
  const emptyTeams=teams.filter((team)=>teamCount(team.id)===0)
  const shownEmpty=emptyTeams.filter((team)=>showEmptyTeams||team.id===agentTeam)
  const teamChips=[
    {id:'all',name:'全部业务线',count:items.length},
    ...activeTeams.map((team)=>({id:team.id,name:team.name,count:teamCount(team.id)})),
    ...shownEmpty.map((team)=>({id:team.id,name:team.name,count:0,empty:true})),
  ]
  const teamExtras=[
    ...(emptyTeams.length?[chipTabAction(showEmptyTeams?'收起空业务线':`更多 ${emptyTeams.length} 条`,'agent-team-more')]:[]),
    ...(editable?[chipTabAction('＋ 新建业务线','team-new','','new')]:[]),
  ]
  const cards=scoped.map((item)=>{
    const capability=agentCapabilityInfo(agentCapabilityOf(item), agentTeamOf(item))
    return `<article class="integ-card">
      <div class="integ-card-head">
        <span class="integ-card-icon tone-${tone(item.id)}">${avatarFor(item)}</span>
        <div class="integ-card-copy"><b>${label(item.name||item.id)}</b><small>${label(capability.name)} · ${label(item.slug||item.id)}</small></div>
        <span class="pill ${item.version?'completed':'pending'}">${item.version?'v'+item.version:'草稿'}</span>
      </div>
      <dl class="integ-card-meta">
        <div><dt>业务线</dt><dd>${label(agentTeamInfo(agentTeamOf(item)).name)}</dd></div>
        <div><dt>模型</dt><dd>${label(item.model||'未绑定')}</dd></div>
        <div><dt>工具</dt><dd>${(item.tools||[]).length} 项</dd></div>
      </dl>
      <div class="integ-card-foot">${item.skillIds?.length && can('integration:view')?button('下发技能','agent-export',`data-id="${escape(item.id)}"`,'ghost'):''}${button(editable?'编辑':'查看','agent-open',`data-id="${escape(item.id)}"`,'ghost')}</div>
    </article>`
  }).join('')
  const published=scoped.filter((item)=>item.version).length
  const toolCount=scoped.reduce((sum,item)=>sum+(item.tools||[]).length,0)
  const lineOverview=(activeTeams.length?`<div class="agent-line-overview">${activeTeams.map((team)=>{
    const issues=lineIssues(team.id)
    if (!issues.length) return ''
    return `<button type="button" class="agent-line-stat" data-action="jump" data-target="metrics" data-group="${escape(team.id)}" title="查看该业务线效能">
      <b>${escape(team.name)}</b><span>任务 ${issues.length} · 完成 ${lineDone(team.id)}</span>${ico('arrow-up-right',12)}</button>`
  }).filter(Boolean).join('')}</div>`:'')
  return `${heading('智能体',`按业务线组织 Agent；点业务线看对应任务与效能。当前身份 ${escape(identityLabel())}。`,editable?button('＋ 新建 Agent','agent-new','','primary'):'')}
  <section class="library-stats"><div class="library-stat"><span>${ico('bot',18)}</span><div><small>业务线 Agent</small><strong>${scoped.length}</strong></div></div><div class="library-stat"><span>${ico('rocket',18)}</span><div><small>已发布</small><strong>${published}</strong></div></div><div class="library-stat"><span>${ico('plug',18)}</span><div><small>绑定工具</small><strong>${toolCount}</strong></div></div><div class="library-stat"><span>${ico('sliders',18)}</span><div><small>模型绑定</small><strong>${scoped.filter((item)=>item.model).length}</strong></div></div></section>
  ${lineOverview}
  ${chipTabs({items:teamChips,active:agentTeam,action:'agent-team',extras:teamExtras})}
  ${scoped.length?`<div class="integ-grid">${cards}</div>`:empty('该业务线还没有 Agent',editable?button('创建 Agent','agent-new','','primary'):'')}`
}

// Agent 配置弹窗：业务线、模型、技能、发布一次配好
function openAgentDialog(id) {
  const items=Object.values(db.configs||{}).filter((item)=>item.kind==='agent')
  const editable=can('agent:edit')
  const isNew=id==='new'
  const current=isNew?{kind:'agent',group:agentTeam==='all'?'delivery':agentTeam}:(items.find((item)=>item.id===id)||null)
  if (!current) return
  if (!agentTabNames[agentTab]) agentTab='basic'
  const tabs=`<nav class="agent-tabs" aria-label="Agent 配置">${Object.entries(agentTabNames).map(([tabId,text])=>`<button type="button" class="agent-tab ${agentTab===tabId?'chosen':''}" data-action="agent-tab" data-id="${tabId}">${text}</button>`).join('')}</nav>`
  const fields=Object.keys(agentTabNames).filter((name)=>name!=='workflows').map((name)=>agentTabPane(name,current)).join('')
  dialog(isNew?'新建 Agent':label(current.name||current.id),`<form id="config-form" data-kind="agent">${tabs}<fieldset ${editable?'':'disabled'}>${fields}</fieldset>${agentTabPane('workflows',current)}<div class="actions">${editable?'<button class="button primary">保存配置</button>':''}${editable&&current.id?button('发布新版本','agent-publish','','ghost'):''}${button('取消','close')}</div></form>`)
}

function capabilityEditorRow(capability={}, existing=false) {
  return `<div class="capability-row" data-capability>
    <input name="capId" class="capability-id" value="${escape(capability.id||'')}" placeholder="ID（如 coding）" ${existing?'readonly':''}>
    <input name="capName" value="${escape(capability.name||'')}" placeholder="子能力名称">
    <input name="capDescription" value="${escape(capability.description||'')}" placeholder="说明（可选）">
    <button type="button" class="text-button" data-action="capability-remove">移除</button>
  </div>`
}

function openTeamCapabilities(teamId) {
  const team=agentTeamInfo(teamId)
  const capabilities=agentCapabilitiesForTeam(teamId)
  const rows=(capabilities.length?capabilities:[fallbackAgentCapability]).map((capability)=>capabilityEditorRow(capability,true)).join('')
  dialog(`管理子能力 · ${team.name}`,`<form id="team-capabilities-form" data-id="${escape(teamId)}">
    <p class="muted">子能力 ID 是 Agent 和工作流节点的稳定引用，保存后不可修改；删除前需要先调整仍在使用的 Agent。</p>
    <div class="capability-editor" id="team-capability-rows">${rows}</div>
    <button type="button" class="button ghost" data-action="capability-add">＋ 添加子能力</button>
    <div class="actions"><button class="button primary">保存子能力</button>${button('取消','close')}</div>
  </form>`)
}

function switchAgentTab(name) {
  if (!agentTabNames[name]) return
  agentTab=name
  document.querySelectorAll('.agent-tab').forEach((node)=>node.classList.toggle('chosen',node.dataset.id===name))
  document.querySelectorAll('.agent-tab-pane').forEach((node)=>{node.hidden=node.dataset.tab!==name})
}

function syncAgentCapability(groupSelect) {
  const form=groupSelect.closest('#config-form')
  const capabilitySelect=form?.querySelector('select[name="category"]')
  if (!capabilitySelect) return
  const team=groupSelect.value
  const capabilities=agentCapabilitiesForTeam(team)
  const previous=capabilitySelect.value
  capabilitySelect.innerHTML=capabilities.map((cap)=>option(cap.id,cap.name,cap.id===previous?cap.id:'')).join('')
  const chosen=capabilities.some((cap)=>cap.id===previous)?previous:(capabilities[0]?.id||'general')
  capabilitySelect.value=chosen
  const hint=form.querySelector('#agent-capability-hint')
  if (hint) hint.textContent=agentCapabilityInfo(chosen,team).description
}

function agentPayload(form) {
  const fields = new FormData(form)
  const input = Object.fromEntries(fields)
  const current = db.configs?.[input.id]
  const c={...input,kind:'agent'}
  if (fields.has('skillSelection')) c.skillIds=fields.getAll('skillId')
  delete c.skillSelection
  delete c.skillId
  for (const key of ['skills','presets','resourceIds']) {
    if (input[key]===undefined && current?.[key]!==undefined) c[key]=current[key]
  }
  c.context={always:input.always,on_path:input.on_path,skills:input.ctxSkills,memo:input.memo}
  c.hooks={on_before:input.before,on_after:input.after}
  for (const key of ['always','on_path','ctxSkills','memo','before','after','memoryEnabled','summaryAfter','keepRecent','injectHistory','memoryLongTerm']) delete c[key]
  c.timeout=Number(input.timeout)||0
  c.retry=Number(input.retry)||0
  c.maxSteps=Number(input.maxSteps)||8
  c.tags=items(input.tags)
  c.tools=items(input.tools)
  c.bindings=items(input.bindings)
  if (input.resourceIds!==undefined) c.resourceIds=items(input.resourceIds)
  if (input.skills!==undefined) c.skills=JSON.parse(input.skills||'[]')
  if (input.presets!==undefined) c.presets=JSON.parse(input.presets||'[]')
  c.memory={enabled:Boolean(input.memoryEnabled),summaryAfter:Number(input.summaryAfter)||0,keepRecent:Number(input.keepRecent)||0,injectHistory:Number(input.injectHistory)||0,longTerm:Boolean(input.memoryLongTerm)}
  c.version=Number(input.version)||0
  c.publishedAt=input.publishedAt||''
  return c
}

// channelInboundTriggers 找出该通知渠道对应的入站建单来源。
// 与 work.js 的 workTriggerNotifyChannels 互为反向：那里按 source 找渠道，这里按 type 找接入规则。
function channelInboundTriggers(channel) {
  const type=String(channel.type||'').toLowerCase()
  if (!type) return []
  const triggers=(work?.triggers||[]).filter((trigger)=>{
    // 显式绑定到本渠道的接入优先算配对。
    if (trigger.notifyChannelId) return trigger.notifyChannelId===channel.id
    const source=String(trigger.source||'').toLowerCase()
    return Boolean(source) && (source.includes(type) || type.includes(source))
  })
  return triggers
}

// channelReadyState 判断渠道是否具备回推条件：端点变量必须能解析，否则推送必然失败。
// 后端投递记录没有对外接口，这里只呈现「配没配好」，不假装有投递统计。
function channelReadyState(channel) {
  const subscribesWork=(channel.events||[]).includes('work')
  const hasEndpoint=Boolean(channel.urlRef)
  if (!channel.enabled) return {ok:false,text:'渠道已停用，不会回推'}
  if (!subscribesWork) return {ok:false,text:'未订阅看板事件（需在通知事件里加 work）'}
  if (!hasEndpoint) return {ok:false,text:'未配置端点变量，回推会失败'}
  return {ok:true,text:'回推就绪：评审 / 失败会推送到该群'}
}

function integrationPage(editable) {
  const isChannel=page==='channel'
  const list=isChannel?Object.values(db.channels||{}):Object.values(db.eventRules||{})
  const pageKey=isChannel?'channels':'event-rules'
  const cards=listPageSlice(pageKey,list).map((item)=>{
    const on=Boolean(item.enabled)
    const meta=isChannel
      ? [['类型',channelTypes[item.type]||item.type||'—'],['端点变量',item.urlRef||'—'],['通知事件',(item.events||[]).join(', ')||'—']]
      : [['来源',item.source||'—'],['工作流',db.workflows?.[item.workflowId]?.name||'—'],['目标环境',item.environment||'—'],...(item.autoDispatch?[['自动修复',`${item.executor||'未选执行器'} · ${localProjects.find((project)=>project.id===item.workspaceId)?.name||'未选项目'}`]]:[])]
    // 通知渠道要接上「入站建单」这条对侧链路：同一个 IM 群既是建单来源，也是回推目标。
    let inbound=''
    if (isChannel) {
      const triggers=channelInboundTriggers(item)
      const ready=channelReadyState(item)
      inbound=triggers.length
        ? `<p class="work-trigger-notify">${ico('message',12)} 入站建单：${triggers.map((trigger)=>`<button type="button" class="jump-chip" data-action="work-open-trigger" data-id="${escape(trigger.id)}" title="打开渠道接入">${escape(trigger.name)}</button>`).join('')}</p>`
        : `<p class="work-trigger-notify muted">${ico('message',12)} 没有对应的建单来源 <button type="button" class="jump-chip" data-action="jump" data-target="work" data-tab="triggers">去配置渠道接入</button></p>`
      inbound+=`<p class="work-trigger-notify${ready.ok?'':' muted'}">${ico('activity',12)} 出站回推：${escape(ready.text)}</p>`
    }
    // 事件规则指向它触发的执行蓝图 / 画布 / 执行器；通知渠道指向关联的框架与事件规则。
    const links=isChannel
      ? `${jump('event-rule','事件规则','','bolt')}${jump('framework','框架注册','','layers')}`
      : `${item.workflowId&&db.workflows?.[item.workflowId]?jump('canvas','打开画布',`data-flow="${escape(item.workflowId)}"`,'workflow'):''}${jump('templates','执行蓝图','','git-fork')}${item.workspaceId?jump('devices','研发项目','','monitor'):''}`
    return `<article class="integ-card">
      <div class="integ-card-head">
        <span class="integ-card-icon">${ico(isChannel?'bell':'bolt',15)}</span>
        <div class="integ-card-copy"><b>${label(item.name)}</b><small>${label(item.id)}</small></div>
        <span class="pill ${on?'completed':'pending'}">${on?'已启用':'已停用'}</span>
      </div>
      <dl class="integ-card-meta">${meta.map(([key,value])=>`<div><dt>${key}</dt><dd>${label(value)}</dd></div>`).join('')}</dl>
      ${inbound}
      ${links?`<div class="catalog-links">${links}</div>`:''}
      ${editable?`<div class="integ-card-foot">${button('编辑','channel-open',`data-id="${escape(item.id)}"`,'ghost')}</div>`:''}
    </article>`
  }).join('')
  const description=isChannel?'配置钉钉、飞书或 Webhook 通知。通知事件填 approval（工作流审批）或 work（看板评审/失败/确认），逗号分隔可同时订阅。同一渠道的入站建单在「任务工作台 → 接入」里配置，两端配对后才闭环。':'将 TB、Jenkins 或 Webhook 事件转为当前空间的工作项。'
  // 通知渠道页给出对侧入口，避免用户只看到「出站」而不知道「入站」在哪配。
  const links=isChannel?pageLinks([
    jump('work','任务工作台 · 渠道接入','data-tab="triggers"','message'),
    jump('event-rule','事件规则','','bolt'),
    jump('framework','框架注册','','layers'),
  ]):''
  return `${heading(pages[page].label,description,editable?button('＋ 新建','channel-new','','primary'):'')}
  ${links}
  ${list.length?`<div class="integ-grid">${cards}</div>${listPager(pageKey,list.length)}`:empty(isChannel?'还没有通知渠道':'还没有事件规则',editable?button('新建','channel-new','','primary'):'')}`
}

// 通知渠道 / 事件规则的编辑弹窗
function openIntegrationDialog(item, forceChannel=false) {
  const isChannel=forceChannel || page==='channel'
  const workflows=Object.values(db.workflows||{}).sort(sortName)
  const projects=[...localProjects].filter((project)=>project.reachable!==false)
  const current=item||{id:'',name:'',enabled:true,...(isChannel?{events:['work']}:{})}
  const event=Object.values(db.events||{}).find((entry)=>entry.ruleId===current?.id && entry.id===current?.lastEvent)
  const endpoint=current?.id && new URL(`/api/events/${encodeURIComponent(current.id)}/ingest`,location.origin).href
  const form=isChannel?`<div class="form-grid">${field('name','名称',current?.name,'text',true)}${select('type','类型',Object.entries(channelTypes).map(([id,name])=>option(id,name,current?.type)).join(''))}${field('urlRef','端点环境变量名',current?.urlRef,'text',true)}${field('secretRef','密钥环境变量名',current?.secretRef)}</div>${field('events','通知事件（逗号分隔：approval=工作流审批，work=看板事件）',current?.events?.join(', '))}<label class="check"><input type="checkbox" name="enabled" ${current?.enabled?'checked':''}>启用渠道</label>`:
    `<div class="form-grid">${field('name','规则名称',current?.name,'text',true)}${select('source','来源',['TB','jenkins','webhook'].map((source)=>option(source,source,current?.source)).join(''))}${field('secretRef','签名密钥环境变量名',current?.secretRef)}${select('workflowId','工作流',workflows.map((flow)=>option(flow.id,`${flow.name} · ${flowTypeLabel(flow)}`,current?.workflowId)).join(''))}${select('environment','目标环境',configList('environment').filter((config)=>!db.demo || config.id!=='prod').map((config)=>option(config.id,config.name,current?.environment||'dev')).join(''))}${select('priority','默认优先级',['P0','P1','P2','P3'].map((p)=>option(p,p,current?.priority||'P2')).join(''))}</div><section class="event-auto-fix"><header><span class="integ-card-icon">${ico('terminal',14)}</span><div><b>TB 缺陷自动修复</b><small>分析根因、修改代码并运行项目测试</small></div></header><div class="form-grid">${select('workspaceId','研发项目',option('','仅同步到看板',current?.workspaceId)+projects.map((project)=>option(project.id,`${project.name} · ${project.test||'未配置测试'}`,current?.workspaceId)).join(''))}${select('executor','编码执行器',['codex','opencode','codebuddy','claude'].map((id)=>option(id,id,current?.executor)).join(''))}</div><label class="check"><input type="checkbox" name="autoDispatch" ${current?.autoDispatch?'checked':''}>自动分析、修复并运行项目测试</label><p class="muted">自动修复必须选有测试命令的项目和可用 CLI；测试失败会自动修复重试，仍失败则停在待领取，不进入评审。</p></section><label class="check"><input type="checkbox" name="enabled" ${current?.enabled?'checked':''}>启用自动建单</label>${endpoint?`<label>事件接收地址<input readonly value="${escape(endpoint)}"></label><p class="muted">请求正文使用 HMAC-SHA256 签名，签名写入 X-OpenIter-Signature。</p>`:''}${event && db.runs[event.runId]?`<p class="muted">最近事件 ${label(event.id)} · ${runLink(db.runs[event.runId])}</p>`:''}`
  dialog(`${item?'编辑':'新建'}${isChannel?'通知渠道':'事件规则'}`,`<form id="integration-form" data-kind="${isChannel?'channel':'event-rule'}">
    ${field('id',isChannel?'渠道 ID':'规则 ID',current?.id,'text',true)}
    ${form}
    <div class="actions"><button class="button primary">保存</button>${button('取消','close')}</div>
  </form>`)
}

// agentResourceLinks 把 Agent 里填的「执行器 / 集成 ID / 工具」变成可点链接。
// 这些字段原本是纯文本，填错或填了不存在的 ID 也看不出来；这里逐项校验并给出跳转。
function agentResourceLinks(c) {
  if (!c) return ''
  const links=[]
  const configs=Object.values(db.configs||{})
  const byId=(kind,id)=>configs.find((config)=>config.kind===kind && config.id===id)
  // 执行器：可能是平台模型调用，也可能是某个 HTTP 执行器。
  if (c.executor && c.executor!=='model') {
    const executor=byId('executor',c.executor)
    links.push(executor
      ? jump('executor',`执行器 · ${executor.name||executor.id}`,`data-config="${escape(executor.id)}"`,'terminal')
      : jump('executor',`执行器 ${c.executor} 未登记`,'','circle-alert'))
  } else if (c.executor==='model') {
    // tab 取值必须与 aiPage 的 tabs id 一致，否则会落到默认页签。
    links.push(jump('ai','模型绑定','data-tab="models"','sliders'))
  }
  // 集成绑定：逐个校验存在性，缺失的直接标出来，避免运行到一半才发现调不通。
  for (const id of c.bindings||[]) {
    const integration=byId('integration',id)
    links.push(integration
      ? jump('integration',`集成 · ${integration.name||id}`,`data-config="${escape(id)}"`,'plug')
      : jump('integration',`集成 ${id} 未登记`,'','circle-alert'))
  }
  // 工具白名单：形如 mcpId.toolName 的条目对应到 MCP 服务。
  const mcpIds=new Set()
  for (const tool of c.tools||[]) {
    const key=String(tool).split(/[./]/)[0]
    if (key && db.mcpServers?.[key]) mcpIds.add(key)
  }
  for (const id of mcpIds) links.push(jump('mcp-server',`MCP · ${db.mcpServers[id].name||id}`,`data-mcp="${escape(id)}"`,'box'))
  if (!links.length) return ''
  return `<div class="catalog-links">${links.join('')}</div><p class="muted">以上链接可直接跳到对应能力页修改；标红表示 ID 在当前空间不存在。</p>`
}

function configFields(c) {
  const join = (list) => list?.join(', ') || ''
  if (page==='agent') return `<div class="form-grid">${field('role','角色',c.role)}${field('model','模型名称',c.model)}${select('executor','执行器',option('model','OpenAI 兼容模型',c.executor)+configList('executor').map((m)=>option(m.id,m.name,c.executor)).join(''))}${field('timeout','超时（秒）',c.timeout || 120,'number')}${field('retry','自动重试（模型节点）',c.retry || 0,'number')}</div>${field('prompt','提示词',c.prompt,'textarea')}
  <h3>上下文分层</h3><div class="form-grid">${Object.entries({always:'常驻规则',on_path:'路径规则',skills:'Skills',memo:'项目记忆'}).map(([key,title])=>field(key,title,c.context?.[key],'textarea')).join('')}</div><h3>工具、集成与 Schema</h3>${field('tools','工具白名单（逗号分隔）',join(c.tools))}${field('bindings','集成 ID（逗号分隔）',join(c.bindings))}<div class="form-grid">${field('before','执行前 Hook 标识',c.hooks?.on_before)}${field('after','执行后 Hook 标识',c.hooks?.on_after)}${field('inputSchema','输入 Schema',c.inputSchema)}${field('outputSchema','输出 Schema',c.outputSchema)}</div>`
  if (page==='framework') return `${field('image','Runner 镜像引用',c.image)}${field('artifacts','产物路径（逗号分隔）',join(c.artifacts))}${field('stages','阶段定义（JSON）',JSON.stringify(c.stages || [],null,2),'textarea',true)}`
  if (page==='environment') return `${select('integration','发布适配器',option('','未绑定',c.integration)+configList('integration').map((m)=>option(m.id,m.name,c.integration)).join(''))}${field('target','目标环境',c.target)}<div class="form-grid">${field('job','发布任务',c.job)}${field('rollbackJob','回滚任务',c.rollbackJob)}</div>${field('baseline','环境基线',c.baseline,'textarea')}${c.id==='prod'?'<p class="callout">生产发布需要独立的运维或管理员二次审批。</p>':''}`
  // 内置执行器没有端点/凭证可配：只展示说明，避免用户填了也永远调不通。
  if (isBuiltinExecutor(c)) {
    return `<div class="callout"><b>平台内置执行器</b><p>由平台插件在本机项目里直接运行，不读取端点与凭证。Playwright 测试需要本机安装 Node.js 与 npm，首次运行会自动安装项目测试依赖。</p></div>${field('image','镜像或主机标识（可选）',c.image)}`
  }
  // 本机 CLI 执行器同样没有端点：可执行文件按 PATH 探测，未安装时在对话输入框一键安装。
  if (isCLIExecutor(c)) {
    const spec=(chat.executors||[]).find((item)=>item.id===c.id)?.name||c.name||c.id
    return `<div class="callout"><b>本机 CLI 执行器 · ${escape(spec)}</b><p>由服务所在机器上的编码 Agent 命令在所选项目目录里执行，不需要 HTTP 端点与凭证。安装后需在对应 CLI 里完成登录或配置模型密钥。</p></div>${field('image','可执行文件路径（可选，留空走 PATH）',c.image)}`
  }
  return `${select('role','类型',(page==='executor'?['container','local-direct']:['mcp','webhook','jenkins']).map((id)=>option(id,id,c.role)).join(''))}${field('endpoint','端点环境变量名（OPENITER_ENDPOINT_…）',c.endpoint)}${field('authRef','凭证环境变量名（OPENITER_SECRET_…）',c.authRef)}${page==='executor'?field('image','镜像或主机标识',c.image):''}`
}

function canApproveStep(run, step) {
  const production = step.id.startsWith('prod-')
  return run.status==='waiting' && step.status==='waiting' && db.user.name!==run.owner && can('work:approve')
    && (!production || (can('work:release') && !(run.decisions||[]).some((d)=>d.approved && d.actor===db.user.name)))
}

export function pendingApprovals() {
  if (!can('work:approve')) return []
  return runs().flatMap((run)=>(run.steps||[]).filter((step)=>canApproveStep(run,step)).map((step)=>({run,step,at:run.updated})))
    .sort((a,b)=>String(a.at).localeCompare(String(b.at)))
}

export async function refreshPendingApprovals() {
  if (!can('work:approve')) return
  const current = db
  const fresh = await api('/bootstrap')
  if (db===current) db.runs=fresh.runs||{}
}

function approvalDesk() {
  const all = runs()
  const pending = pendingApprovals()
  const history = all.flatMap((run)=>(run.decisions||[]).map((decision)=>({run,decision,at:decision.at,step:(run.steps||[]).find((step)=>step.id===decision.node)})))
    .sort((a,b)=>String(b.at).localeCompare(String(a.at)))
  const reviewing = runView!=='history'
  const source = reviewing?pending:history
  const pageKey = reviewing?'approval-pending':'approval-history'
  const rows = listPageSlice(pageKey,source).map(({run,step,decision,at})=>{
    const issue=issueOfRun(run)
    // 审批对象是运行里的某个节点，但用户认的是工作台任务：标题优先用任务名，并给出直达入口。
    const title=issue?.title || runLabel(run)
    // 关联入口：任务（可操作）→ 执行蓝图（改流程）→ 报告（看结论），一条链走完。
    const links=[
      issue?`<button type="button" class="jump-chip" data-action="assistant-open-issue" data-id="${escape(issue.id)}" title="打开工作台任务">${ico('layout-dashboard',12)}工作台任务</button>`:'',
      db.workflows?.[run.workflow]?jump('canvas',db.workflows[run.workflow].name||run.workflow,`data-flow="${escape(run.workflow)}"`,'workflow'):'',
      runHasReport(run)?jump('reports','报告归档','','file-text'):'',
    ].filter(Boolean)
    return `<li class="approval-row">
    <div class="approval-row-main"><strong>${escape(title)}</strong><span>${label(step?.name||decision?.node)} · ${label(db.configs[run.environment]?.name||run.environment)} · ${label(run.owner)}</span>${decision?`<small>${label(decision.actor)}${decision.reason?' · '+label(decision.reason):''}</small>`:''}${links.length?`<div class="catalog-links">${links.join('')}</div>`:''}</div>
    <div class="approval-row-meta">${decision?`<span class="pill ${decision.approved?'completed':'rejected'}">${decision.approved?'已通过':'已打回'}</span>`:pill('waiting')}<time>${date(at)}</time></div>
    ${button(decision?'查看详情':'审阅材料','select-run',`data-id="${escape(run.id)}" data-node="${escape(step?.id||'')}"`,decision?'':'primary')}
  </li>`
  }).join('')
  const batch = reviewing && pending.some(({step})=>!step.id.startsWith('prod-')) ? button('批量审批','batch-approve') : ''
  // 审批的上游是任务工作台、下游是发布与报告：这里给出入口，形成「任务 → 审批 → 发布 → 报告」闭环。
  const links=pageLinks([
    jump('work','任务工作台','','layout-dashboard'),
    jump('gates','闸门策略','','shield'),
    jump('releases','发布与测试','','rocket'),
    jump('reports','报告归档','','file-text'),
  ])
  return `${heading('审批待办','',button('刷新','refresh')+batch)}
    ${links}
    <section class="approval-desk" aria-label="审批事项">
      <div class="approval-desk-tabs">${chipTabs({items:[{id:'pending',name:'待我审批',count:pending.length},{id:'history',name:'审批记录'}],active:reviewing?'pending':'history',action:'run-filter'})}</div>
      ${rows?`<ul class="approval-queue">${rows}</ul>${listPager(pageKey,source.length)}`:`<div class="approval-clear"><span>${ico('check-circle',22)}</span><strong>${reviewing?'没有待你审批的事项':'暂无审批记录'}</strong>${reviewing&&can('work:view')?button('返回任务工作台','navigate','data-id="work"','ghost'):''}</div>`}
    </section>${approvalDrawer()}`
}

function approvalDrawer() {
  const run = activeRun()
  const step = currentRunStep(run)
  const archived = run && runHasReport(run)
  const stepButton = (s)=>`<button type="button" class="timeline-step ${s.id===step?.id?'chosen':''}" data-action="step" data-id="${escape(s.id)}"><b><span aria-hidden="true">${nodeIcons[s.kind]}</span> ${label(s.name)}</b>${s.status==='completed'?'<i class="step-done" title="已完成">✓</i>':pill(s.status)}</button>`
  // 运行详情抽屉：概览 + 步骤时间线 + 当前步骤产物都在这里，列表页只留卡片。
  return run?`<button type="button" class="run-drawer-scrim ${runDrawerOpen?'show':''}" data-action="run-drawer-close" aria-label="关闭运行详情" tabindex="-1"></button>
  <aside class="run-drawer ${runDrawerOpen?'open':''}" aria-label="运行详情" aria-hidden="${runDrawerOpen?'false':'true'}">
    <header class="run-drawer-head">
      <div class="run-drawer-title"><span class="page-eyebrow"><i></i>审批详情</span><h2>${runLabel(run)} ${pill(run.status)}</h2><small class="muted">${label(db.workflows[run.workflow]?.name||run.workflow)} · ${label(run.environment)}${run.localWorkspace?` · 工作区 ${label(run.localWorkspace.name)}`:''} · ${label(run.owner)} · ${date(run.updated)}</small></div>
      <div class="run-drawer-tools">${db.workflows[run.workflow]?button('编排','open-flow',`data-id="${escape(run.workflow)}"`,'ghost'):''}${archived?`<a class="button primary" href="/api/runs/${escape(run.id)}/report" download>下载报告</a>`:''}${button('×','run-drawer-close','aria-label="关闭运行详情"','ghost')}</div>
    </header>
    <div class="run-drawer-body">
      ${run.workIssueId?`<div class="actions">${button('打开关联看板任务','assistant-open-issue',`data-id="${escape(run.workIssueId)}"`)}</div>`:''}
      ${step?stepDetails(run,step):empty('请选择节点')}
      <details class="approval-related"><summary>查看其他执行步骤</summary><div class="drawer-timeline">${run.steps.map(stepButton).join('')}</div></details>
      ${evidencePanel(run)}
    </div>
  </aside>`:''
}

function currentRunStep(run) {
  return run?.steps.find((s)=>s.id===selectedStep) || run?.steps.find((s)=>['running','waiting','failed','rejected'].includes(s.status)) || run?.steps.findLast((s)=>s.status==='completed') || run?.steps[0]
}

function stepDetails(run,step) {
  const production = step.id.startsWith('prod-')
  const canApprove = canApproveStep(run,step)
  const canRetry = step.status==='failed' && step.attempts<3 && (run.owner===db.user.name || can('work:retry'))
  const canRerun = !['running','waiting','waiting_issue_review'].includes(run.status) && step.status!=='skipped' && can('work:create')
  const events = run.events.filter((e)=>e.node===step.id)
  const evidence = new Set()
  const collect = (id) => {
    if (evidence.has(id)) return
    evidence.add(id)
    run.steps.find((s)=>s.id===id)?.needs?.forEach(collect)
  }
  step.needs?.forEach(collect)
  const upstream = run.steps.filter((s)=>evidence.has(s.id) && (s.output || s.files?.length))
  const downloads = (s) => (s.files || []).map((name)=>`<a class="button" href="/api/runs/${encodeURIComponent(run.id)}/nodes/${encodeURIComponent(s.id)}/artifacts/${encodeURIComponent(name)}" download>${label({'report.json':'下载验证报告','source.patch':'下载已验证补丁'}[name] || name)}</a>`).join('')
  return `<h2>${label(step.name)}</h2><p class="muted">${label(kinds[step.kind])} · 尝试 ${step.attempts} 次</p>
  ${step.error?`<p class="callout error">${label(step.error)}</p>`:''}${step.output?`<h3>执行产物</h3><div class="run-output">${cwRich(step.output)}</div>`:''}${step.files?.length?`<div class="actions">${downloads(step)}</div>`:''}
  ${run.intent.acceptance?`<h3>验收标准</h3><pre>${escape(run.intent.acceptance)}</pre>`:''}${upstream.length?`<h3>上游产物</h3>${upstream.map((s)=>`<details><summary>${label(s.name)}</summary>${s.output?`<pre>${escape(s.output)}</pre>`:''}${s.files?.length?`<div class="actions">${downloads(s)}</div>`:''}</details>`).join('')}`:''}
  ${step.status==='waiting' && !canApprove?`<p class="callout">${production?'等待独立的运维或管理员审批。':'等待有权限的非发起人审批。'}${db.demo?'演示模式可切换顶部角色。':''}</p>`:''}
  <div class="actions">${canApprove?button('通过','decision','data-id="approve"','primary')+button('打回','decision','data-id="reject"','danger'):''}${canRetry?button('重试节点','decision','data-id="retry"'):''}${canRerun?button('从节点重跑','rerun-node',`data-id="${escape(run.id)}" data-node="${escape(step.id)}"`):''}</div>
  <h3>运行事件</h3>${events.length?`<ol class="plain-list">${events.map((e)=>`<li><small>${date(e.at)}</small> ${label(e.message)}</li>`).join('')}</ol>`:'<p class="muted">暂无该节点的运行事件</p>'}${run.decisions.length?`<h3>审批历史</h3><ol class="plain-list">${run.decisions.map((d)=>`<li>${label(d.node)} · ${label(d.actor)} · ${d.approved?'通过':'打回'} ${label(d.reason)}</li>`).join('')}</ol>`:''}`
}

function drafts() {
  const list=Object.values(db.draftPrs||{}).sort((a,b)=>b.created.localeCompare(a.created))
  const mrs=Object.values(db.mergeRequests||{})
  const prRows=list.length
    ? listPageSlice('drafts-pr',list).map((item)=>`<div class="draft-row"><div><b>${label(item.branch)}</b><small>${label(item.runId)} · ${label(item.status)} · ${label(item.approver||'待审批')}</small></div><div class="actions">${button('查看会话日志','draft-view',`data-id="${escape(item.id)}"`)}${item.status==='draft'?button('评审通过','draft-decision',`data-id="${escape(item.id)}" data-decision="reviewed"`,'primary'):''}${item.status==='reviewed'?button('标记合并','draft-decision',`data-id="${escape(item.id)}" data-decision="merged"`,'primary'):''}</div></div>`).join('')+listPager('drafts-pr',list.length)
    : empty('暂无草稿 PR')
  const mrRows=mrs.length
    ? listPageSlice('drafts-mr',mrs).map((m)=>`<div class="draft-row"><div><b>${label(m.title)}</b><small>${label(m.sourceBranch)} → ${label(m.targetBranch)} · ${label(m.status)}</small></div><div class="actions">${m.url?`<a class="button" href="${escape(m.url)}" target="_blank" rel="noopener">查看 MR</a>`:''}</div></div>`).join('')+listPager('drafts-mr',mrs.length)
    : empty('暂无 MR')
  return `${heading('代码评审','')}<section class="panel"><div class="panel-head"><h2>草稿 PR</h2></div>${prRows}</section><section class="panel recent"><div class="panel-head"><h2>合并请求</h2></div>${mrRows}</section>`
}

function gates() {
  const defaults=[{id:'g1',gate:'G1',whenExpr:'priority in P0,P1',artifactRequired:'proposal.md,specs/',autoPassAllowed:false,approverRole:'lead'},{id:'g2',gate:'G2',whenExpr:'type==requirement',artifactRequired:'report.md',autoPassAllowed:false,approverRole:'qa'},{id:'cr',gate:'CR',whenExpr:'always',artifactRequired:'diff.patch',autoPassAllowed:false,approverRole:'lead'}]
  const stored=db.GatePolicies||db.gatePolicies||{}
  const items=defaults.map((d)=>({...d,...(stored[d.id]||{})})).concat(Object.values(stored).filter((p)=>!defaults.some((d)=>d.id===p.id)))
  const editable=can('gate:edit')
  const actions=editable?['g1','g2','cr'].map((id,idIndex)=>button('编辑 '+id.toUpperCase(),'gate-edit',`data-id="${id}"`,idIndex===2?'primary':'ghost')).join(''):''
  // 闸门的审批角色定义在角色权限页，这里直接给出反查入口，避免两处配置对不上。
  const roleLinks=pageLinks([
    jump('permission','角色权限','','key'),
    jump('inbox','审批待办','','check-circle'),
    jump('environment','环境管理','','globe'),
  ])
  return `${heading('闸门策略','按优先级和产物条件决定关卡是否必须人工放行。',actions)}${roleLinks}<section class="panel"><div class="panel-head"><h2>策略列表</h2></div><div class="table-scroll"><table><thead><tr><th>闸门</th><th>条件</th><th>必需产物</th><th>自动放行</th><th>审批角色</th><th>优先级</th><th></th></tr></thead><tbody>${items.map((p)=>`<tr><td>${label(p.gate)}</td><td>${label(p.whenExpr)}</td><td>${label(p.artifactRequired)}</td><td>${p.autoPassAllowed?'允许':'禁止'}</td><td>${label(p.approverRole)}</td><td>${label(p.priority||'P0')}</td><td>${jump('permission',`角色 · ${label(p.approverRole)}`,'','key')}</td></tr>`).join('')}</tbody></table></div></section>`
}

function skillRow(entry,canInstall) {
  const installed=skillInstalled(entry)
  const group=entry.group||'自定义'
  return `<div class="cap-skill-row ${installed?'installed':''}"><span class="cap-skill-icon">${ico('book-open',16)}</span><div class="cap-skill-copy"><div class="cap-skill-title"><b>${label(entry.name)}</b><span>${label(group)}</span>${installed?`<i class="cap-status ${installed.enabled?'on':''}">${installed.enabled?'启用':'停用'}</i>`:''}</div><p>${label(entry.description||'')}</p><details><summary>查看提示词</summary><pre>${escape(entry.content||'')}</pre></details></div><div class="cap-skill-actions">${canInstall?(installed?`<button type="button" class="skill-switch ${installed.enabled?'on':''}" data-action="skills-toggle" data-id="${escape(installed.id)}" aria-pressed="${installed.enabled}"><i></i>${installed.enabled?'已启用':'已停用'}</button><button type="button" class="button ghost" data-action="skills-remove" data-id="${escape(installed.id)}">卸载</button>`:`<button type="button" class="button primary" data-action="skills-install" data-id="${escape(entry.id)}">安装</button>`):(installed?'<span class="muted">已安装</span>':'<span class="muted">未安装</span>')}</div></div>`
}

function skillsPage() {
  const installed=assistantSkillList()
  const custom=installed.filter((skill)=>!skillLibrary.some((entry)=>entry.id===skill.id || entry.name===skill.name))
  const groups=[...new Set([...skillLibrary.map((entry)=>entry.group),...custom.map((skill)=>skill.group||'自定义')])]
  const canInstall=skillCanInstall()
  const rowsFor=(group)=>[...skillLibrary.filter((entry)=>entry.group===group),...custom.filter((skill)=>(skill.group||'自定义')===group)]
  const groupHtml=groups.map((group)=>{
    const rows=rowsFor(group)
    const installedRows=rows.map((entry)=>skillInstalled(entry)).filter(Boolean)
    const allEnabled=installedRows.length>0 && installedRows.every((skill)=>skill.enabled)
    const missingLibrary=rows.some((entry)=>skillLibrary.some((item)=>item.id===entry.id) && !skillInstalled(entry))
    return `<section class="panel cap-group-card"><div class="panel-head"><div><h2>${label(group)}</h2><p>${rows.length} 个技能 · 已安装 ${installedRows.length}</p></div><div class="actions">${canInstall&&installedRows.length?button(allEnabled?'全部停用':'全部启用','skills-group-toggle',`data-id="${escape(group)}" data-mode="${allEnabled?'off':'on'}"`,'ghost'):''}${canInstall&&missingLibrary?button('整组安装','skills-group-install',`data-id="${escape(group)}"`,'primary'):''}</div></div><div class="cap-list">${rows.map((entry)=>skillRow(entry,canInstall)).join('')}</div></section>`
  }).join('')
  const stats=[['book-open','技能库',skillLibrary.length,'内置可复用能力'],['check-circle','已安装',installed.length,'进入 AI 助手'],['sparkle','已启用',installed.filter((skill)=>skill.enabled).length,'对话时注入'],['layers','分组',groups.length,'按场景组织']]
  // 技能的上游是插件包、下游是 AI 助手：装完能直接去对话页验证是否生效。
  const links=pageLinks([
    jump('plugins','插件市场','','package'),
    jump('mcp-server','MCP 服务','','box'),
    jump('ai','助手设置','','sliders'),
    jump('agent','智能体','','bot'),
  ])
  return `${heading('Skills 技能','把可复用的工作方法沉淀成技能片段，按场景分组安装；安装后进入 AI 助手，对话时自动注入启用的技能。',button('助手设置','navigate','data-id="ai"','ghost'))}
  ${links}
  <section class="library-stats">${stats.map(([icon,name,value,hint])=>`<div class="library-stat"><span>${ico(icon,18)}</span><div><small>${name}</small><strong>${value}</strong><em>${hint}</em></div></div>`).join('')}</section>
  ${canInstall?'':'<div class="callout">当前角色只能查看技能库；安装、启用与卸载需要管理员权限。</div>'}
  <div class="cap-groups">${groupHtml||empty('技能库为空')}</div>`
}

function pluginsPage() {
  const installed=assistantSkillList()
  const canInstall=skillCanInstall()
  const groups=['全部',...new Set(capabilityPacks.map((pack)=>pack.group))]
  const view=packFilter==='all'?capabilityPacks:capabilityPacks.filter((pack)=>pack.group===packFilter)
  const completeCount=capabilityPacks.filter((pack)=>pack.skills.every((id)=>{const entry=skillLibrary.find((skill)=>skill.id===id);return entry && skillInstalled(entry)})).length
  const stats=[['package','插件包',capabilityPacks.length,'按场景组合能力'],['check-circle','完整安装',completeCount,'Skills 已就绪'],['box','已启用 MCP',Object.values(db.mcpServers||{}).filter((server)=>server.enabled).length,'可用连接'],['sparkle','已装技能',installed.length,'进入助手']]
  const cards=view.map((pack)=>{
    const skills=pack.skills.map((id)=>skillLibrary.find((skill)=>skill.id===id)).filter(Boolean)
    const installedSkills=skills.filter((entry)=>skillInstalled(entry))
    const readyMCP=pack.mcp.filter((id)=>db.mcpServers?.[id])
    const enabledMCP=readyMCP.filter((id)=>db.mcpServers[id].enabled)
    const missing=pack.mcp.filter((id)=>!db.mcpServers?.[id])
    const complete=installedSkills.length===skills.length
    const partial=installedSkills.length>0
    // MCP 与技能都要能点进去：装包前先看清每个连接配在哪、每个技能是什么，而不是只看到名字。
    const mcpLinks=(readyMCP.length?enabledMCP:readyMCP).map((id)=>jump('mcp-server',mcpPackNames[id]||id,`data-mcp="${escape(id)}"`,'box')).join('')
    const missingLinks=missing.map((id)=>jump('mcp-server',mcpPackNames[id]||id,`data-mcp="${escape(id)}"`,'plus')).join('')
    return `<article class="pack-card"><div class="pack-head"><span class="pack-icon">${ico(pack.icon,20)}</span><span class="pack-group">${label(pack.group)}</span><span class="pack-state ${complete?'done':partial?'partial':''}">${complete?'已安装':partial?'部分安装':'未安装'}</span></div><h3>${label(pack.name)}</h3><p>${label(pack.description)}</p><div class="pack-metrics"><div><small>Skills</small><b>${installedSkills.length}<em>/${skills.length}</em></b></div><div><small>MCP</small><b>${enabledMCP.length}<em>/${readyMCP.length}</em></b></div><div><small>待配置</small><b>${missing.length}</b></div></div><div class="pack-tags">${skills.map((entry)=>`<span>${label(entry.name)}</span>`).join('')}</div>${missing.length?`<p class="pack-missing">${ico('plug',13)} 待配置：</p><div class="catalog-links">${missingLinks}</div>`:''}<div class="pack-foot"><div class="catalog-links">${mcpLinks||jump('mcp-server','登记 MCP 服务','','box')}${jump('skills','Skills 技能','','book-open')}</div><div class="actions">${canInstall?`<button type="button" class="button ${complete?'ghost':'primary'}" data-action="pack-install" data-id="${pack.id}">${complete?'重新安装':'安装整包'}</button>${partial?`<button type="button" class="button ghost" data-action="pack-uninstall" data-id="${pack.id}">卸载技能</button>`:''}`:'<span class="muted">仅管理员可安装</span>'}</div></div></article>`
  }).join('')
  const links=pageLinks([
    jump('mcp-server','MCP 服务','','box'),
    jump('skills','Skills 技能','','book-open'),
    jump('integration','集成中心','','plug'),
    jump('agent','智能体','','bot'),
  ])
  return `${heading('插件市场','把一组 MCP 连接与 Skills 技能打包成可安装的插件；按场景整包安装，缺少端点的连接会明确列出。',button('MCP 服务','navigate','data-id="mcp-server"','ghost'))}
  ${links}
  <section class="library-stats">${stats.map(([icon,name,value,hint])=>`<div class="library-stat"><span>${ico(icon,18)}</span><div><small>${name}</small><strong>${value}</strong><em>${hint}</em></div></div>`).join('')}</section>
  <div class="pack-toolbar"><div class="run-filter-chips">${groups.map((group)=>`<button type="button" class="filter-chip ${packFilter===(group==='全部'?'all':group)?'active':''}" data-action="pack-filter" data-id="${group==='全部'?'all':escape(group)}">${group}</button>`).join('')}</div><span class="library-hint">整包安装 Skills，并启用已配置的 MCP</span></div>
  <div class="pack-grid">${cards||empty('没有匹配的插件包')}</div>
  <div class="callout">内置 MCP 已预置在「MCP 服务」里，默认停用：需先在服务端配好对应的 <code>OPENITER_MCP_*_URL</code> 环境变量才会真正接入。整包安装只新增技能并启用已配置的连接，不会覆盖现有技能内容。</div>`
}

// ---------- MCP 服务：卡片目录 ----------
let mcpFilter = 'all'
let mcpSort = 'tools'

const mcpToolCount = (server) => (server.tools || []).length

function mcpFormHtml(server, editable) {
  const current = server || {}
  const isEdit = Boolean(current.id)
  const groups = [...mcpGroupOptions, ...(isEdit && !mcpGroupOptions.includes(mcpGroupOf(current)) ? [mcpGroupOf(current)] : [])]
  return `<form id="mcp-form" ${editable ? '' : 'onsubmit="return false"'}>
  <div class="form-grid">${isEdit ? `<label>服务 ID<input name="id" value="${escape(current.id)}" readonly></label>` : field('id', '服务 ID', '', 'text', true)}${field('name', '名称', current.name, 'text', true)}</div>
  <div class="form-grid">${select('group', '所属分组', groups.map((group) => option(group, group, mcpGroupOf(isEdit ? current : { group: '研发工具' }))).join(''))}${select('transport', '传输', ['streamable-http', 'sse'].map((type) => option(type, type, current.transport)).join(''))}</div>
  ${field('urlRef', '端点环境变量名', current.urlRef, 'text', true)}${field('headersRef', '鉴权环境变量名', current.headersRef)}
  ${field('tools', '工具白名单（逗号分隔）', (current.tools || []).join(', '))}
  <label class="check"><input type="checkbox" name="readOnly" ${current.readOnly ? 'checked' : ''}>只读模式</label>
  <label class="check"><input type="checkbox" name="skipApproval" ${current.skipApproval ? 'checked' : ''}>AI 助手调用时跳过人工审批</label>
  <label class="check"><input type="checkbox" name="enabled" ${current.enabled ? 'checked' : ''}>启用</label>
  <p class="muted">密钥只存环境变量名，不会写入仓库或下发文件。跳过审批仅对只读类服务建议开启；灾难性命令（rm -rf /、mkfs 等）始终会被拦截。</p>
  <div class="actions">${editable ? '<button class="button primary">保存 MCP 服务</button>' : ''}</div></form>`
}

function openMcpDialog(server) {
  const editable = can('integration:edit')
  const title = `${server && server.id ? '编辑' : '新建'} MCP 服务${server && server.name ? ' · ' + label(server.name) : ''}`
  dialog(title, mcpFormHtml(server, editable), true)
}

function mcpCard(server, editable) {
  const group = mcpGroupOf(server)
  const search = [server.id, server.name, group, server.transport, server.urlRef, (server.tools || []).join(' ')].join(' ').toLowerCase()
  const ready = Boolean(server.urlRef)
  return `<article class="catalog-card mcp-card" data-group="${escape(group)}" data-search="${escape(search)}">
    <header><span class="catalog-icon">${ico('box', 18)}</span><div class="catalog-title"><b>${label(server.name)}</b><small>${label(server.id)} · ${label(group)}</small></div><span class="pill ${server.enabled ? 'completed' : 'failed'}"><i></i>${server.enabled ? '启用' : '停用'}</span></header>
    <p class="catalog-desc">${label(`${server.transport || 'streamable-http'} · ${server.urlRef || '未配置端点'}${server.headersRef ? ' · 已配鉴权' : ''}`)}</p>
    <div class="catalog-meta"><span>${mcpToolCount(server)} 个工具</span><span>${server.readOnly ? '只读' : '可写'}</span><span>${server.skipApproval ? '免审批' : '需审批'}</span>${server.builtin ? '<span class="builtin-pill">平台内置</span>' : ''}${ready ? '' : '<span>待补端点</span>'}</div>
    ${mcpLinks(server)}
    <footer class="catalog-actions">${editable ? button('编辑', 'mcp-edit', `data-id="${escape(server.id)}"`, 'primary') : ''}</footer>
  </article>`
}

// mcpLinks 把 MCP 连接接到上下游：哪些 Agent 绑定了它、属于哪个插件包、对应哪个集成。
// 没有下游时给出可点的新增入口，避免用户配完连接却不知道下一步该做什么。
function mcpLinks(server) {
  const links=[]
  const agents=configList('agent').filter((agent)=>{
    const tools=(agent.tools||[]).map((tool)=>String(tool))
    return tools.some((tool)=>tool===server.id || tool.startsWith(`${server.id}.`) || tool.startsWith(`${server.id}/`))
  })
  links.push(agents.length?jump('agent',`${agents.length} 个 Agent 在用`,'','bot'):jump('agent','尚未被 Agent 使用','','bot'))
  const packs=capabilityPacks.filter((pack)=>(pack.mcp||[]).includes(server.id))
  if (packs.length) links.push(jump('plugins',`${packs.length} 个插件包`, '','package'))
  else links.push(jump('plugins','加入插件包','','package'))
  const integration=Object.values(db.configs||{}).find((config)=>config.kind==='integration' && config.id===server.integrationId)
  if (integration) links.push(jump('integration',`集成 · ${integration.name||integration.id}`,`data-config="${escape(integration.id)}"`,'plug'))
  else links.push(jump('integration','登记集成','','plug'))
  return `<div class="catalog-links">${links.join('')}</div>`
}

function mcpFeatured(list, editable) {
  if (list.length < 2) return ''
  const richest = [...list].sort((a, b) => mcpToolCount(b) - mcpToolCount(a))[0]
  const enabled = list.find((server) => server.enabled)
  const idle = list.find((server) => !server.urlRef || !mcpToolCount(server))
  const seen = new Set()
  const cards = [['已启用', enabled], ['工具最全', richest], ['待完善', idle]]
    .filter(([, server]) => server && !seen.has(server.id) && seen.add(server.id))
  return `<section class="catalog-featured">${cards.map(([tag, server]) => `<article class="catalog-feature">
    <span class="catalog-feature-tag">${tag}</span>
    <b>${label(server.name)}</b>
    <small>${label(`${server.transport || 'streamable-http'} · ${mcpToolCount(server)} 个工具`)}</small>
    ${editable ? button('打开', 'mcp-edit', `data-id="${escape(server.id)}"`) : ''}
  </article>`).join('')}</section>`
}

let mcpQuery = ''
const mcpState = {sorted:[],editable:false}

function mcpListHtml() {
  const term = mcpQuery.trim().toLowerCase()
  const matched = mcpState.sorted.filter((server)=>{
    if (mcpFilter !== 'all' && mcpGroupOf(server) !== mcpFilter) return false
    if (!term) return true
    const search = [server.id,server.name,mcpGroupOf(server),server.transport,server.urlRef,(server.tools||[]).join(' ')].join(' ').toLowerCase()
    return search.includes(term)
  })
  const shown = listPageSlice('mcp',matched)
  const grid = shown.length
    ? `<div class="catalog-grid">${shown.map((server)=>mcpCard(server,mcpState.editable)).join('')}</div>`
    : `<div class="catalog-empty-block">${empty('没有匹配的 MCP 服务')}</div>`
  return `${grid}${listPager('mcp',matched.length)}`
}

function applyMcpFilter() {
  mcpQuery = $('#mcp-search')?.value || ''
  const state = listPaging.mcp ||= {page:1,size:10}
  state.page = 1
  renderListRegion('mcp')
}

function mcpServersPage() {
  const list = Object.values(db.mcpServers || {})
  const editable = can('integration:edit')
  const groups = mcpGroupOptions.filter((group) => list.some((server) => mcpGroupOf(server) === group))
  const sorted = [...list].sort((a, b) => {
    if (mcpSort === 'name') return String(a.name || '').localeCompare(String(b.name || ''), 'zh')
    if (mcpSort === 'group') return mcpGroupOf(a).localeCompare(mcpGroupOf(b), 'zh')
    return mcpToolCount(b) - mcpToolCount(a) || String(a.name || '').localeCompare(String(b.name || ''), 'zh')
  })
  const chips = [['all', '全部', list.length]].concat(groups.map((group) => [group, group, list.filter((server) => mcpGroupOf(server) === group).length]))
  Object.assign(mcpState,{sorted,editable})
  listRenderers.mcp=mcpListHtml
  const header = heading('MCP 服务', '按场景分组登记外部 MCP 连接，Agent 节点可绑定其工具；密钥只存环境变量引用。', button('插件市场', 'navigate', 'data-id="plugins"', 'ghost') + (editable ? button('＋ 新建', 'mcp-new', '', 'primary') : ''))
  // MCP 连接的上游是集成、下游是插件包与 Agent：给出整条链路的入口。
  const links = pageLinks([
    jump('integration','集成中心','','plug'),
    jump('plugins','插件市场','','package'),
    jump('skills','Skills 技能','','book-open'),
    jump('agent','智能体','','bot'),
  ])
  // 空库时不显示筛选栏，直接给一个可操作的引导块。
  if (!list.length) return `${header}${links}<div class="catalog-empty-block">${empty('暂无 MCP 服务，新建一个把外部工具接进来', editable ? button('＋ 新建 MCP 服务', 'mcp-new', '', 'primary') : '')}</div>`
  return `${header}
  ${links}
  <div class="catalog-bar">
    ${chipTabs({items:chips.map(([id,name,count])=>({id,name,count})),active:mcpFilter,action:'mcp-filter',variant:'segmented'})}
    <div class="catalog-tools">
      <label class="catalog-search">${ico('search', 14)}<input id="mcp-search" type="search" value="${escape(mcpQuery)}" placeholder="搜索名称 / ID / 分组 / 工具" aria-label="搜索 MCP 服务"></label>
      <select id="mcp-sort" aria-label="排序">${[['tools', '工具最多'], ['name', '名称'], ['group', '分组']].map(([id, name]) => option(id, name, mcpSort)).join('')}</select>
    </div>
  </div>
  ${mcpFeatured(list, editable)}
  ${listRegion('mcp',mcpListHtml())}`
}

function exportURL(action, target=exportTarget, agent=exportAgent) {
  return `/export/${action}/${encodeURIComponent(target)}${agent?`?agent=${encodeURIComponent(agent)}`:''}`
}

async function loadExport() {
  const request = ++exportRequest
  exportPreviewError = ''
  if (!exportTargets.length) {
    try { exportTargets = await api('/export/targets') } catch(error) { toast(error.message,true); return }
  }
  if (!exportTargets.some((item)=>item.id===exportTarget)) exportTarget=exportTargets[0]?.id||'codex'
  if (request!==exportRequest) return
  const [preview, devices, queue, projects] = await Promise.allSettled([api(exportURL('preview')), api('/agent/devices?includeOffline=1'), api('/export/queue'), api('/local/projects')])
  if (request!==exportRequest) return
  exportBundle = preview.status==='fulfilled' ? preview.value : null
  exportPreviewError = preview.status==='rejected' ? preview.reason.message : ''
  exportDevices = devices.status==='fulfilled' ? devices.value : []
  exportQueue = queue.status==='fulfilled' ? queue.value : []
  exportProjects = projects.status==='fulfilled' ? projects.value.filter((item)=>item.projectDir).sort((a,b)=>(a.name||a.id).localeCompare(b.name||b.id,'zh')) : []
  exportProjectsError = projects.status==='rejected' ? projects.reason.message : ''
  if (exportProjectID!==':manual' && !exportProjects.some((item)=>item.id===exportProjectID)) exportProjectID=''
  if (!exportDevices.some((item)=>item.id===exportDevice)) exportDevice=''
  if (page==='export') refreshContent()
}

function selectedExportProject() {
  return exportScope==='project' ? exportProjects.find((item)=>item.id===exportProjectID) : undefined
}

function localExportFiles(bundle) {
  return (bundle?.files || []).filter(({path}) => /^(?:\.codebuddy|\.claude|\.opencode|\.codex|\.gemini|\.github)\/(?:skills\/[a-z0-9-]+\/SKILL\.md|commands\/[a-z0-9-]+\.md)$/.test(path))
}

async function openIntegrationLocalInstall() {
  if (!can('integration:view') || !can('integration:edit')) return
  if (!exportTargets.length) exportTargets = await api('/export/targets')
  const agents = configList('agent').filter((item)=>item.skillIds?.length)
  dialog('安装到本机项目',`<div id="integration-local-install"><div class="form-grid">
    ${select('target','目标工具',exportTargets.map((item)=>option(item.id,item.name,exportTarget)).join(''))}
    ${select('agent','技能来源',option('','平台已启用技能',exportAgent)+agents.map((item)=>option(item.id,item.name,exportAgent)).join(''))}
    </div><p class="muted">选择项目文件夹后，安装技能和命令。MCP 配置可在能力下沉中下载或下发。</p>
    <div class="actions">${button('浏览本机目录…','integration-browse-local','','primary')}${button('取消','close')}</div></div>`)
}

// 本机可写的文件：技能、命令，以及 MCP 配置文件（.mcp.json 等）。
function localInstallableFiles(bundle) {
  return (bundle?.files || []).filter(({path}) => /^(?:\.codebuddy|\.claude|\.opencode|\.codex|\.gemini|\.github)\/(?:skills\/[a-z0-9-]+\/SKILL\.md|commands\/[a-z0-9-]+\.md)$/.test(path)
    || /^\.(?:mcp|codex|codebuddy)\.json$/.test(path) || path==='.mcp.json' || path==='.gemini/settings.json')
}

// 读取目录里已存在的同名 JSON 文件，用于合并 MCP 配置而不是整份覆盖。
async function readExistingJSON(parent, filename) {
  try {
    const handle = await parent.getFileHandle(filename)
    const file = await handle.getFile()
    const text = await file.text()
    return JSON.parse(text)
  } catch {
    return null
  }
}

async function installExportInBrowser(loadBundle) {
  if (!can('integration:edit') || typeof window.showDirectoryPicker!=='function') return
  // showDirectoryPicker 必须在用户手势的同步调用栈里发起，因此先选目录、后确认，
  // 否则 await 过确认框后再调用会被浏览器判定为非用户手势而直接抛错。
  let directory
  try {
    directory = await window.showDirectoryPicker({mode:'readwrite'})
  } catch (error) {
    if (error.name==='AbortError') return
    throw error
  }
  const bundle = loadBundle ? await loadBundle() : exportBundle
  const files = localInstallableFiles(bundle)
  if (!files.length) throw new Error('所选配置没有可安装的文件')
  const paths = files.map((file)=>file.path).join('\n')
  if (!(await confirmDialog(`本机目录「${directory.name}」\n\n${paths}\n\n写入时会更新同名文件，MCP 配置会与已有条目合并。`, '安装到本机'))) return
  let written = 0
  for (const {path,content} of files) {
    const segments = path.split('/')
    const filename = segments.pop()
    try {
      let parent = directory
      for (const segment of segments) parent = await parent.getDirectoryHandle(segment,{create:true})
      let payload = content
      // JSON 配置文件按顶层键合并，避免把用户已有的 MCP 服务器冲掉。
      if (filename.endsWith('.json')) {
        const existing = await readExistingJSON(parent, filename)
        if (existing && typeof existing==='object') {
          try {
            const incoming = JSON.parse(content)
            if (incoming && typeof incoming==='object' && !Array.isArray(incoming)) {
              const merged = {...existing}
              for (const [key, value] of Object.entries(incoming)) {
                merged[key] = (value && typeof value==='object' && !Array.isArray(value) && existing[key] && typeof existing[key]==='object' && !Array.isArray(existing[key]))
                  ? {...existing[key], ...value}
                  : value
              }
              payload = JSON.stringify(merged, null, 2) + '\n'
            }
          } catch { /* 解析失败就原样写入 */ }
        }
      }
      const file = await parent.getFileHandle(filename,{create:true})
      const writer = await file.createWritable()
      try {
        await writer.write(payload)
        await writer.close()
      } catch (error) {
        await writer.abort().catch(()=>{})
        throw error
      }
      written++
    } catch (error) {
      throw new Error(`已写入 ${written} 个文件。写入 ${path} 失败：${error.message}`)
    }
  }
  toast(`已安装到本机「${directory.name}」，写入 ${written} 个文件`)
}

function exportPage() {
  const bundle = exportBundle?.target===exportTarget ? exportBundle : null
  const project = selectedExportProject()
  // local = 用浏览器目录选择器直接写当前电脑；device = 已登记研发机；server = 平台服务所在主机。
  const remote = project ? Boolean(project.deviceId) : exportDestination==='device'
  const localMode = !project && exportDestination==='local'
  const deviceId = project ? project.deviceId : exportDevice
  const editable = can('integration:edit')
  // 本机模式由浏览器目录选择器决定落盘位置，不依赖「项目目录」是否选好。
  const destinationSelected = localMode || exportScope==='user' || Boolean(project) || exportProjectID===':manual'
  // 没有可用的已登记电脑时不再静默隐藏按钮，改为禁用并说明原因，避免用户找不到操作入口。
  const deviceReady = remote ? exportDevices.some((item)=>item.id===deviceId) : true
  const supportsLocal = typeof window.showDirectoryPicker==='function'
  const installLabel = remote
    ? (project?'下发到项目':'下发到所选电脑')
    : localMode
      ? (project?'安装到本机项目':'安装到本机')
      : (project?'安装到项目':'安装到平台主机')
  // 本机模式走浏览器目录选择器，不需要后端可用；其他模式仍需目标就绪。
  const installReady = localMode ? supportsLocal : deviceReady
  const installAction = installReady
    ? button(installLabel, localMode?'export-install-local':remote?'export-dispatch':'export-install','','primary')
    : button(installLabel, localMode?'export-install-local':remote?'export-dispatch':'export-install','disabled aria-disabled="true" title="当前浏览器不支持选择可写目录，请改用下载 ZIP"','primary')
  const actions = button('刷新预览','export-refresh','','ghost')+(bundle?`<a class="button" href="/api${exportURL('download')}" download>下载 ZIP</a>`+(editable&&destinationSelected?installAction:''):'')
  const headingHtml = heading('能力下沉','选择要安装的内容、编码工具和目标电脑。',actions)
  const agents = configList('agent').filter((item)=>item.skillIds?.length)
  const source = `<div class="panel padded export-destination">${select('exportAgent','配置来源',option('','平台 MCP 与已启用技能',exportAgent)+agents.map((item)=>option(item.id,`${item.name} · 绑定技能`,exportAgent)).join(''))}</div>`
  const tabs = exportTargets.map((item)=>`<button type="button" class="list-row ${item.id===exportTarget?'chosen':''}" data-action="export-target" data-id="${escape(item.id)}"><b>${label(item.name)}</b><small>${label(item.description)}</small></button>`).join('')
  const devices = exportDevices.length ? `<label>目标电脑<select id="export-device">${option('','请选择已登记设备',exportDevice)}${exportDevices.map((item)=>option(item.id,`${item.name} · ${item.online?'在线':'离线'}`,exportDevice)).join('')}</select></label><small>选择运行了研发机代理的本机或远程电脑。离线设备重连后继续安装。</small>` : `<div class="callout">请在目标电脑接入研发机代理，或下载 ZIP 手动安装。${button('查看研发机','navigate','data-id="devices"','ghost')}</div>`
  const protect = remote && (project || exportScope==='project') ? '<label class="check"><input type="checkbox" id="export-protect">自动恢复被修改的已下发文件</label>' : ''
  const projectField = select('exportProjectID','项目目录',option('','请选择当前空间的项目',exportProjectID)+exportProjects.map((item)=>option(item.id,item.name||item.id,exportProjectID)).join('')+option(':manual','手动输入路径',exportProjectID))
  const device = exportDevices.find((item)=>item.id===deviceId)
  const projectDetails = project ? `<p>${remote?(device?`${label(device.name||device.id)} · ${device.online?'在线':'离线，重连后下发'}`:label(deviceId)):'平台服务所在主机'}</p><p><code>${label(project.projectDir)}</code></p>${remote&&!device?'<p class="muted">请先用当前账号连接该项目绑定的研发机。</p>':''}` : ''
  const noProjects = exportProjects.length ? '' : `<p class="muted">${label(exportProjectsError||'当前空间暂无已登记项目。')}${button('查看研发机','navigate','data-id="devices"','ghost')}</p>`
  // 安装到：本机（当前电脑）/ 已登记研发机 / 平台服务所在主机，三选一。
  const destinationOptions = option('local','本机（当前电脑）',exportDestination)+option('device','已登记研发机（本机或远程）',exportDestination)+option('server','平台服务所在主机',exportDestination)
  const localTarget = supportsLocal
    ? `<p class="muted">点「安装到本机」会弹出浏览器目录选择器，直接把技能和命令写进你电脑上的项目目录，不经过平台服务器。</p>`
    : `<div class="callout">当前浏览器或站点不支持选择可写目录（需要 Chrome / Edge 且为 HTTPS 或 localhost）。可改用「下载 ZIP」解压到本机项目。</div>`
  const serverTarget = '<p class="muted">文件将写入运行 OpenIter 服务的主机，由服务账号安装。正式模式需开启本机安装。</p>'
  const manualTarget = `${select('exportDestination','安装到',destinationOptions)}${localMode?localTarget:remote?devices:serverTarget}`
  const installScope = select('exportScope','安装范围',option('project','项目目录',exportScope)+option('user','用户目录',exportScope))
  const localPicker = localMode && supportsLocal && localExportFiles(bundle).length
    ? `<small>技能与命令会写入你选择的目录；MCP 配置可通过下载 ZIP 或下发研发机安装。</small>`
    : ''
  const projectTarget = project ? projectDetails : (exportProjectID===':manual' ? `${manualTarget}${dirField('exportProjectDir','目标电脑上的项目绝对路径',exportProjectDir)}` : noProjects)
  // 选中「已登记电脑」但没有可用设备时，明确告知原因与下一步，而不是让按钮凭空消失。
  const deviceMissing = remote && !deviceReady
    ? `<div class="callout">当前没有可用的已登记电脑，无法下发。请先在「研发机」页用 host-agent 接入目标电脑，或把「安装到」改成「本机（当前电脑）」/「平台服务所在主机」，也可以直接下载 ZIP 手动解压。${button('查看研发机','navigate','data-id="devices"','ghost')}</div>`
    : ''
  // 本机模式：不需要「安装范围 / 项目目录」，直接说明会弹目录选择器。
  const scopeBody = localMode
    ? `${manualTarget}${localPicker}`
    : `${installScope}${exportScope==='project'?projectField+projectTarget+localPicker:manualTarget}`
  const scope = editable ? `<div class="padded export-destination"><h3>安装位置</h3>${scopeBody}${deviceMissing}${destinationSelected&&!localMode?protect:''}</div>` : ''
  const left = `<section class="panel"><div class="panel-head"><h2>目标工具</h2></div>${tabs}${scope}</section>`
  if (!bundle) return `${headingHtml}${source}<div class="split config-split">${left}<section class="panel padded">${empty(exportPreviewError||'正在生成配置预览…')}</section></div>`
  const envList = bundle.envVars?.length ? `<h3>需要的环境变量</h3><ul class="plain-list">${bundle.envVars.map((item)=>`<li><code>${label(item)}</code></li>`).join('')}</ul>` : ''
  const warnings = bundle.warnings?.length ? `<div class="callout">${bundle.warnings.map((item)=>label(item)).join('<br>')}</div>` : ''
  const files = bundle.files.map((file,index)=>`<details ${index===0?'open':''}><summary><b>${label(file.path)}</b> · <small>${label(file.note||'')}</small> ${button('复制','export-copy',`data-index="${index}"`,'ghost')}</summary><pre>${escape(file.content)}</pre></details>`).join('')
  return `${headingHtml}${source}<div class="split config-split">${left}<section class="panel padded"><h2>${label(bundle.targetName)} · 生成结果</h2><p class="muted">${label(bundle.installHint)}</p>${warnings}${envList}<h3>文件（${bundle.files.length}）</h3>${files}<div class="actions">${button('复制全部配置','export-copy-all','','ghost')}</div><p class="muted">生成时间：${date(bundle.generatedAt)}</p></section></div>${exportQueue.length?`<section class="panel recent"><div class="panel-head"><h2>下发记录</h2>${button('刷新记录','export-refresh','','ghost')}</div>${exportQueue.slice(0,15).map((job)=>`<div class="report-row"><div><b>${label(job.target)} · ${label(job.deviceId)}</b><small>${label(job.projectDir||'用户目录')} · ${date(job.created)}</small>${job.restoredAt?`<small>最近恢复 ${date(job.restoredAt)}</small>`:''}${job.error?`<small>${label(job.error)}</small>`:''}</div><span class="pill ${label({queued:'waiting',applied:'completed'}[job.status]||job.status)}">${label({queued:'待下发',running:'下发中',applied:job.protect?'已下发 · 自动恢复已开启':'已下发',failed:'失败',cancelled:'已取消'}[job.status]||job.status)}</span>${can('integration:edit') && (job.status==='queued' || (job.status==='applied' && job.protect))?button(job.status==='queued'?'取消下发':'关闭自动恢复','export-cancel',`data-id="${escape(job.id)}"`,'ghost'):''}</div>`).join('')}</section>`:''}`
}

async function loadDevices() {
  try {
    const [devices, projects, tools] = await Promise.all([
      api('/agent/devices'),
      api('/local/projects').catch(()=>[]),
      api('/local/tools').catch(()=>[]),
    ])
    exportDevices = devices
    localProjects = projects
    localTools = tools
    if (!exportDevices.some((item)=>item.id===exportDevice)) exportDevice=exportDevices[0]?.id||''
  } catch(error) { toast(error.message,true); return }
  if (page==='devices') refreshContent()
}

// 本机研发项目与工具链：支撑「自然语言 → 本机执行 → 自动化测试」链路。
let localProjects = []
let localTools = []
let localToolOutput = ''

// 从 bootstrap 载荷同步本机项目与工具链状态，避免额外请求。
function syncLocalState() {
  if (Array.isArray(db.localProjects)) localProjects = db.localProjects
  if (Array.isArray(db.localTools)) localTools = db.localTools
}

const toolReady = (name) => localTools.find((tool)=>tool.name===name)?.installed || false
const requiredTools = () => localTools.filter((tool)=>tool.required)
const toolsReady = () => requiredTools().every((tool)=>tool.installed)

function localToolCard(tool) {
  const badge = tool.installed
    ? '<span class="pill completed">已就绪</span>'
    : `<span class="pill ${tool.required?'failed':'pending'}">${tool.required?'缺失':'未安装'}</span>`
  const icon = /git/i.test(tool.name) ? 'git-fork' : /node|npm|pnpm|yarn/i.test(tool.name) ? 'package' : 'terminal'
  const action = tool.installed
    ? ''
    : (tool.install && can('work:create')
      ? button(`安装 ${tool.name}`,'local-tool-install',`data-id="${escape(tool.name)}"`,'primary')
      : (can('work:create') ? button('安装方式','local-tool-hint',`data-id="${escape(tool.name)}"`,'ghost') : ''))
  return `<article class="integ-card">
    <div class="integ-card-head">
      <span class="integ-card-icon">${ico(icon,15)}</span>
      <div class="integ-card-copy"><b>${label(tool.name)}</b><small>${label(tool.version||tool.hint||'未探测到版本')}</small></div>
      ${badge}
    </div>
    <dl class="integ-card-meta"><div><dt>路径</dt><dd><code>${label(tool.path||tool.binary||'—')}</code></dd></div></dl>
    ${action?`<div class="integ-card-foot">${action}</div>`:''}
  </article>`
}

function localProjectCard(project) {
  const state = project.reachable
    ? '<span class="pill completed">可执行</span>'
    : '<span class="pill failed">不可用</span>'
  const target = project.deviceId ? '远程研发机' : '平台主机'
  return `<article class="integ-card">
    <div class="integ-card-head">
      <span class="integ-card-icon">${ico('git-fork',15)}</span>
      <div class="integ-card-copy"><b>${label(project.name||project.id)}</b><small>${label(target)}${project.aliases?.length?` · 别名 ${label(project.aliases.join('、'))}`:''}</small></div>
      ${state}
    </div>
    <dl class="integ-card-meta">
      <div><dt>目录</dt><dd><code>${label(project.projectDir)}</code></dd></div>
      <div><dt>测试</dt><dd>${label(project.test||'未配置')}</dd></div>
      ${project.playwrightConfig?`<div><dt>Playwright</dt><dd>${label(project.playwrightConfig)}</dd></div>`:''}
      ${project.reason?`<div><dt>说明</dt><dd>${label(project.reason)}</dd></div>`:''}
    </dl>
    ${can('work:create')?`<div class="integ-card-foot">${button('本地研发任务','local-development',`data-workspace="${escape(project.id)}"`,'ghost')}${button('编辑','local-project-edit',`data-id="${escape(project.id)}"`,'ghost')}${button('移除','local-project-delete',`data-id="${escape(project.id)}"`,'danger')}</div>`:''}
  </article>`
}

// 目录选择器：目录逐层点选，选中后回填到调用方的输入框（类似 WorkBuddy 的项目路径选择）。
function dirPickerButton(fieldName, labelText='浏览…') {
  return button(labelText,'dir-pick',`data-dir-target="${escape(fieldName)}"`,'ghost')
}

// 带「浏览…」按钮的路径输入：手动输入与点选目录都支持。
function dirField(name, title, value='', required=false) {
  return `<label>${title}<span class="dir-field"><input name="${name}" type="text" value="${escape(value)}" placeholder="点「浏览…」选择，或直接粘贴绝对路径" ${required?'required':''}>${dirPickerButton(name)}</span></label>`
}

// localProjectForm 生成「登记 / 编辑本机项目」弹窗内容，和看板的新建任务一致，
// 不再在列表里内联展开表单：编辑态不再挤掉下方项目卡片，浏览目录时也能整窗暂存还原。
function localProjectForm(project={}) {
  return `<form id="local-project-form" data-id="${escape(project.id||'')}">
    <p class="muted">点「浏览…」在服务所在机器上逐层选择项目目录，普通目录和 Git 项目都可以；测试命令留空会自动识别（Go / npm / pnpm / pytest / cargo / maven / gradle / make），识别不到就跳过自动测试。</p>
    <div class="form-grid">${field('name','项目名称',project.name||'','text',true)}${dirField('projectDir','项目目录',project.projectDir||'',true)}</div>
    <div class="form-grid">${field('testCommand','测试命令（空格分隔，可留空自动识别）',project.test&&project.test!=='未配置测试'?project.test:'')}${field('playwrightConfig','Playwright 配置（项目内相对路径，可留空）',project.playwrightConfig||'')}</div>
    ${field('aliases','别名（逗号分隔，用于自然语言匹配项目）',(project.aliases||[]).join(', '))}
    <div class="actions"><button class="button primary">保存项目</button><button type="button" class="button" data-action="close">取消</button></div>
  </form>`
}

// openLocalProjectDialog 统一「登记 / 编辑」本机项目的弹窗入口。
function openLocalProjectDialog(project=null) {
  dialog(project?'编辑本机项目 · '+(project.name||project.id):'登记本机项目',localProjectForm(project||{}))
  document.querySelector('#local-project-form input[name="name"]')?.focus()
}

function deviceCard(item) {
  const online = Boolean(item.online)
  const address = [item.hostname, item.ip].filter(Boolean).join(' · ') || '等待上报'
  return `<article class="integ-card">
    <div class="integ-card-head">
      <span class="integ-card-icon">${ico('monitor',15)}</span>
      <div class="integ-card-copy"><b>${label(item.name||item.id)}</b><small>${label(item.os||'系统探测中')} · ${label(item.id)}</small></div>
      <span class="pill ${online?'completed':'pending'}">${online?'在线':'离线'}</span>
    </div>
    <dl class="integ-card-meta">
      <div><dt>地址</dt><dd>${label(address)}</dd></div>
      <div><dt>账号</dt><dd>${label(item.user||'—')}</dd></div>
      <div><dt>最近上线</dt><dd>${date(item.lastSeen)}</dd></div>
    </dl>
    <div class="integ-card-foot">${button(item.id===exportDevice?'已选择':'选择','device-pick',`data-id="${escape(item.id)}"`,'ghost')}${button('下发配置','device-open-export','','ghost')}</div>
  </article>`
}

function devicesPage() {
  const online = exportDevices.filter((item)=>item.online)
  const ready = localTools.filter((tool)=>tool.installed).length
  const missing = requiredTools().filter((tool)=>!tool.installed)
  const remoteProjects = localProjects.filter((item)=>item.deviceId).length
  const stats = `<section class="library-stats">
    <div class="library-stat"><span>${ico('monitor',18)}</span><div><small>在线研发机</small><strong>${online.length}<em>共 ${exportDevices.length} 台</em></strong></div></div>
    <div class="library-stat"><span>${ico('git-fork',18)}</span><div><small>本机项目</small><strong>${localProjects.length}<em>远程 ${remoteProjects} 个</em></strong></div></div>
    <div class="library-stat"><span>${ico('terminal',18)}</span><div><small>工具链就绪</small><strong>${ready}/${localTools.length||0}<em>${missing.length?`缺 ${missing.map((tool)=>tool.name).join('、')}`:'依赖齐全'}</em></strong></div></div>
    <div class="library-stat"><span>${ico('bolt',18)}</span><div><small>当前执行目标</small><strong>${exportDevice?1:0}<em>${label(exportDevices.find((item)=>item.id===exportDevice)?.name||'未选择研发机')}</em></strong></div></div>
  </section>`
  const devices = exportDevices.length
    ? `<div class="integ-grid">${exportDevices.map(deviceCard).join('')}</div>`
    : `<div class="device-empty"><b>还没有研发机接入</b><p>在目标电脑运行 host-agent 主动反向连接，无需公网 IP 或端口映射。连接后会自动出现在这里。</p><pre>go run ./cmd/host-agent -server wss://平台地址/api/agent/connect -token 设备ID -user 账号 -password 密码</pre>${button('复制接入命令','device-copy-install','','ghost')}</div>`
  const exec = `<form id="device-exec-form" class="device-exec">
    <div class="form-grid">${select('deviceId','目标研发机',exportDevices.length?exportDevices.map((item)=>option(item.id,`${item.name||item.id} · ${item.online?'在线':'离线'}`,exportDevice)).join(''):option('','暂无已登记研发机',''))}${field('workDir','工作目录（可选）','~/')}</div>
    <label>命令<textarea name="command" required placeholder="例如：git status --short">${escape(deviceOutput?'':'')}</textarea></label>
    <div class="actions"><button class="button primary" ${exportDevices.length?'':'disabled'}>执行</button>${button('下发 MCP / Skills','device-open-export','','ghost')}</div>
  </form>
  ${deviceOutput?`<h3>执行结果</h3><pre id="device-output">${escape(deviceOutput)}</pre>`:''}`
  const tools = localTools.length
    ? `<div class="integ-grid">${localTools.map(localToolCard).join('')}</div>${localToolOutput?`<h3>安装输出</h3><pre>${escape(localToolOutput)}</pre>`:''}`
    : '<p class="muted">正在探测本机工具链…</p>'
  const projects = localProjects.length
    ? `<div class="integ-grid">${localProjects.map(localProjectCard).join('')}</div>`
    : '<div class="callout">还没有登记本机项目。登记后即可在「AI 助手」或首页用一句自然语言让 OpenCode 在本机改代码、跑测试。</div>'
  return `<div class="device-page">${heading('研发机','通过反向隧道控制 NAT 后的 Linux / macOS / Windows 研发机，执行命令、下发配置与自动化测试。',`${jump('work','本机研发任务','','layout-dashboard')}${jump('executor',`${configList('executor').length} 个执行器`,'','terminal')}${jump('ai','AI 与模型','','sliders')}${button('刷新','device-refresh')}`)}
  ${stats}
  <section class="panel padded"><div class="panel-head"><div><h2>研发机</h2><p>选择一台研发机作为远程执行目标；离线设备会在重连后继续接收下发。</p></div><small>${online.length} 台在线</small></div>${devices}</section>
  <section class="panel padded"><div class="panel-head"><div><h2>远程执行</h2><p>在所选研发机上执行受限命令，用于排查环境与验证工具链。</p></div></div>${exec}</section>
  <section class="panel padded"><div class="panel-head"><div><h2>本机工具链</h2><p>OpenCode 负责改代码，测试执行器负责验证；缺失时可直接安装。</p></div></div>${tools}</section>
  <section class="panel padded"><div class="panel-head"><div><h2>本机项目</h2><p>平台登记的项目会成为本地研发任务可选的执行目录。</p></div>${can('work:create')?button('＋ 登记本机项目','local-project-new','','primary'):''}</div>${projects}</section></div>`
}

// 角色目录辅助：后端返回 [{id,name,codes,members,builtin}]，本地常量兜底。
const roleCatalog = () => (db.roles||[]).length ? db.roles : Object.keys(roles||{}).map((id)=>({id,name:roles[id],codes:db.rolePerms?.[id]?.codes||[],members:0,builtin:true}))
const roleNameById = (id) => roleCatalog().find((role)=>role.id===id)?.name || id
const roleMemberCount = (id) => (db.tenants?.users||[]).filter((item)=>item.role===id).length

function permissionPage() {
  const perms=Object.values(db.permissions||{})
  const rolePerms=db.rolePerms||{}
  const currentRole=selectedConfig||roleCatalog()[0]?.id||'member'
  const codes=rolePerms[currentRole]?.codes||[]
  const wildcard=codes.includes('*')
  const groups=[...new Set(perms.map((p)=>p.group||'其他'))]
  const editable=can('rbac:policy:edit')
  const typeNames=db.tenants?.typeNames||{}
  const typePerms=db.tenants?.typePerms||{}
  const accounts=db.tenants?.users||[]
  const myType=db.user.type||''
  const previewType=permPreviewType||myType
  const previewing=Boolean(previewType && previewType!==myType)
  const previewCodes=typePerms[previewType]||[]
  const permCount=(list)=>list.includes('*')?'全部':`${list.length} 项`
  const roleMembers=accounts.filter((item)=>item.role===currentRole)
  const currentRoleDef=roleCatalog().find((role)=>role.id===currentRole)
  return `${heading('权限管理','身份决定数据范围，角色决定操作能力；策略可按用户或租户再叠加覆盖。','')}

  <section class="perm-identity">
    <div class="perm-identity-row">
      <span class="perm-identity-label">租户身份</span>
      <div class="perm-chips">${Object.keys(typeNames).map((type)=>`<button type="button" class="perm-chip ${type===previewType?'active':''}" data-action="perm-preview" data-id="${escape(type)}" title="以该身份视角预览权限"><b>${label(typeNames[type])}</b><small>${permCount(typePerms[type]||[])}</small></button>`).join('')}</div>
      ${previewing?button('退出预览','perm-preview-exit','','ghost'):''}
      <details class="perm-identity-more"><summary>查看身份差异</summary>
        <table class="perm-matrix"><thead><tr><th>身份</th><th>数据范围</th><th>权限</th><th>说明</th></tr></thead><tbody>
          ${Object.keys(typeNames).map((type)=>`<tr class="${type===previewType?'chosen':''}"><td><b>${label(typeNames[type])}</b></td><td>${escape(identityFacts[type]?.[0]||'')}</td><td>${permCount(typePerms[type]||[])}</td><td class="muted">${escape(identityHints[type]||'')}</td></tr>`).join('')}
        </tbody></table>
      </details>
    </div>
  </section>

  <div class="perm-role-bar">
    <div class="perm-role-tabs">${roleCatalog().map((role)=>{
      const list=rolePerms[role.id]?.codes||[]
      const members=role.members ?? accounts.filter((item)=>item.role===role.id).length
      return `<button type="button" class="perm-role-tab ${role.id===currentRole?'active':''}" data-action="config" data-id="${escape(role.id)}" title="${list.includes('*')?'全部权限':list.length+' 项权限'} · ${members} 位成员">${label(role.name)}${role.builtin?'':'<i class="perm-role-self">自定义</i>'}</button>`
    }).join('')}</div>
    ${editable?button('＋ 新建角色','role-new','','ghost'):''}
  </div>

  <section class="panel perm-editor">
    <div class="panel-head">
      <div><h2>${label(roleNameById(currentRole))}</h2><p>${roleMembers.length} 位成员使用 · ${wildcard?'全部权限':codes.length+' 项权限'}${currentRoleDef?.builtin?' · 内置角色':' · 自定义角色'}</p></div>
      <div class="actions">
        <label class="perm-search">${ico('search',14)}<input id="perm-search" type="search" placeholder="搜索权限名称或权限码" aria-label="搜索权限"></label>
        ${button('有效权限','perm-inspect-open','','ghost')}
        ${editable&&!currentRoleDef?.builtin?button('删除角色','role-delete',`data-id="${escape(currentRole)}"`,'danger'):''}
      </div>
    </div>
    ${previewing?`<div class="callout perm-preview-note">正在以「${label(typeNames[previewType]||previewType)}」视角预览：该身份的数据范围是「${escape(identityFacts[previewType]?.[0]||'')}」，可叠加 ${previewCodes.includes('*')?'全部':'基线 '+previewCodes.length+' 项'}权限。角色权限仍作用在真实账号上。</div>`:''}
    ${wildcard?'<div class="callout">该角色拥有通配符 <b>*</b>，默认全部权限；取消勾选后落为显式清单。</div>':''}
    <form id="permission-form" data-role="${currentRole}">
      <div class="perm-groups">${groups.map((group)=>{
        const rows=perms.filter((p)=>(p.group||'其他')===group)
        return `<section class="perm-group"><div class="perm-group-head"><h3>${label(group)}</h3><span class="muted">${rows.length} 项</span>${editable?`${button('全选','perm-group-all',`data-group="${escape(group)}"`,'ghost')}${button('清空','perm-group-none',`data-group="${escape(group)}"`,'ghost')}`:''}</div>
        <div class="perm-list">${rows.map((p)=>{
          const checked=wildcard||codes.includes(p.code)
          return `<label class="perm-item perm-row" data-perm="${escape(`${p.name||''} ${p.code}`)}">
            <input type="checkbox" name="codes" data-group="${escape(group)}" data-orig="${checked?'1':'0'}" value="${escape(p.code)}" ${checked?'checked':''}>
            <span>${label(p.name||p.code)}</span>
            <code>${escape(p.code)}</code>
          </label>`
        }).join('')}</div></section>`
      }).join('')}</div>
      <p class="muted perm-empty" id="perm-empty" hidden>没有匹配的权限</p>
      ${editable?`<div class="perm-savebar" id="perm-savebar"><span id="perm-dirty">无未保存改动</span><div class="actions"><button type="button" class="button ghost" data-action="perm-reset">重置</button><button class="button primary">保存权限</button></div></div>`:'<p class="muted">你没有修改角色权限的权限。</p>'}
    </form>
  </section>`
}

// 有效权限查看器：收进弹窗，避免占掉一列宽度
function openPermInspect() {
  const accounts=db.tenants?.users||[]
  const typeNames=db.tenants?.typeNames||{}
  const inspected=accounts.find((item)=>item.name===permUser)||accounts[0]
  const codes=inspected?.permissions||[]
  const sources=inspected?.permissionSources||{}
  const tags=codes.includes('*')?'<span class="perm-tag strong">全部权限（通配符 *）</span>':codes.map((code)=>{
    const from=sources[code]||[]
    const cls=from.includes('identity')&&from.includes('role')?'both':(from[0]||'')
    return `<span class="perm-tag ${cls}">${label(code)}</span>`
  }).join('')||'<span class="muted">无任何权限</span>'
  dialog('有效权限查看器',`${accounts.length?`<label>账号<select id="perm-inspect">${accounts.map((item)=>option(item.name,`${item.name}（${typeNames[item.type]||'岗位身份'}）`,inspected?.name||'')).join('')}</select></label>`:'<p class="muted">暂无账号</p>'}
    ${inspected?`<p class="muted">角色：${label(roleNameById(inspected.role)||'—')}${inspected.orgId?' · '+label(orgName(inspected.orgId)):''}${inspected.lastLogin?' · 最近登录 '+date(inspected.lastLogin):''}</p>
    ${codes.length?`<div class="perm-legend"><span class="perm-tag identity">身份</span><span class="perm-tag role">角色</span><span class="perm-tag policy">策略</span></div>`:''}
    <div class="perm-tags">${tags}</div>`:''}
    <div class="actions">${button('关闭','close')}</div>`)
}


function updatePermDirty(form) {
  if (!form) return
  const rows=[...form.querySelectorAll('input[name="codes"]')]
  const changed=rows.filter((node)=>node.checked !== (node.dataset.orig==='1'))
  const bar=$('#perm-savebar')
  const label=$('#perm-dirty')
  if (bar) bar.classList.toggle('dirty', changed.length>0)
  if (label) label.textContent = changed.length ? `${changed.length} 项改动未保存` : '无未保存改动'
}

// 成员多选与搜索
function selectedMemberNames() {
  return [...document.querySelectorAll('[data-member-pick]')].filter((node)=>node.checked).map((node)=>node.dataset.memberPick)
}
function updateMemberBatch() {
  const names=selectedMemberNames()
  const bar=$('#member-batch')
  if (bar) bar.hidden=names.length===0
  const label=$('#member-batch-count')
  if (label) label.textContent=`已选 ${names.length} 位`
}
let memberQuery = ''
const memberState = {rows:[],key:'members'}

function membersListHtml() {
  const term=memberQuery.trim().toLowerCase()
  const matched=memberState.rows.filter((row)=>!term||row.search.includes(term))
  const shown=listPageSlice(memberState.key,matched)
  return matched.length
    ? `<div class="table-scroll"><table class="member-table"><thead><tr><th class="member-pick"><input type="checkbox" id="member-all" aria-label="全选"></th><th>成员</th><th>角色</th><th>用户类型</th><th>最近登录</th><th>加入时间</th><th>操作</th></tr></thead><tbody>${shown.map((row)=>row.html).join('')}</tbody></table></div>${listPager(memberState.key,matched.length)}`
    : '<p class="muted">没有匹配的成员</p>'
}

function filterMemberRows(term) {
  memberQuery=String(term||'')
  const state=listPaging[memberState.key] ||= {page:1,size:10}
  state.page=1
  renderListRegion('members')
}

// 邀请链接弹窗：生成 + 复制 + 撤销
async function openInviteDialog(orgId) {
  let items=[]
  try { items=await api(`/organizations/${encodeURIComponent(orgId)}/invites`) } catch { items=[] }
  const statusNames={pending:'待使用',used:'已使用',expired:'已过期',revoked:'已撤销'}
  const list=items.length?items.map((invite)=>{
    const pending=invite.status==='pending'
    return `<div class="invite-row"><div class="invite-copy"><b>${label(invite.name||'（由成员自填用户名）')}</b><small>${statusNames[invite.status]||invite.status} · ${label(invite.roleName||invite.role)} · 有效期至 ${date(invite.expires)}</small>${pending?`<code>${escape(invite.link)}</code>`:''}</div><div class="actions">${pending?button('复制','invite-copy',`data-id="${escape(invite.token)}" data-link="${escape(invite.link)}"`,'ghost')+button('撤销','invite-revoke',`data-id="${escape(invite.token)}"`,'danger'):''}</div></div>`
  }).join(''):'<p class="muted">还没有邀请记录</p>'
  dialog('邀请链接',`<form id="invite-link-form" data-id="${escape(orgId)}">
    <p class="muted">生成一次性链接，被邀请人自己设置密码，7 天内有效；管理员不接触成员密码。</p>
    <div class="form-grid">${field('name','预设用户名（可留空，由成员自填）','')}<label>角色<select name="role">${roleCatalog().map((role)=>option(role.id,role.name,'member')).join('')}</select></label></div>
    <div class="actions"><button class="button primary">生成邀请链接</button></div>
  </form><h3>邀请记录</h3><div class="invite-list">${list}</div>`)
}

// 邀请接受页：未登录也能打开，设置密码后自动登录
async function showInvitePage(token) {
  document.body.classList.add('auth-mode')
  let preview
  try {
    preview=await api(`/invites/${encodeURIComponent(token)}`)
  } catch (error) {
    app.innerHTML=`<div class="auth-page"><div class="auth-card"><h1>邀请已失效</h1><p class="auth-desc">${escape(error.message)}</p><a class="button primary auth-submit" href="/#/">返回首页</a></div></div>`
    return
  }
  app.innerHTML=`<div class="auth-page"><div class="auth-glow one"></div><div class="auth-glow two"></div>
    <div class="auth-card">
      <div class="auth-brand"><span class="auth-logo">${ico('sparkle',20)}</span><span><b>OpenIter</b><small>接受邀请</small></span></div>
      <h1>加入「${escape(preview.orgName||'租户')}」</h1>
      <p class="auth-desc">角色：${escape(preview.roleName||'成员')} · 有效期至 ${date(preview.expiresAt)}。设置密码后即可开始使用。</p>
      <form id="invite-accept-form" data-token="${escape(token)}">
        ${preview.name?`<label class="auth-field"><span>用户名</span><input value="${escape(preview.name)}" readonly></label>`:`<label class="auth-field"><span>用户名</span><input name="name" required autofocus></label>`}
        <label class="auth-field"><span>设置密码</span><input name="password" type="password" required minlength="6"></label>
        <label class="auth-field"><span>确认密码</span><input name="confirm" type="password" required minlength="6"></label>
        <p class="auth-error" id="login-error" hidden></p>
        <button class="button primary auth-submit">接受邀请并登录</button>
      </form>
    </div></div>`
}

// 权限搜索：只隐藏不匹配的权限行，空分组与空态同步收起，避免整页重渲染。
function filterPermItems(term) {
  const needle=String(term||'').trim().toLowerCase()
  let visible=0
  document.querySelectorAll('.perm-item').forEach((node)=>{
    const hit=!needle || (node.dataset.perm||'').toLowerCase().includes(needle)
    node.hidden=!hit
    if (hit) visible++
  })
  document.querySelectorAll('.perm-group').forEach((group)=>{
    const rows=[...group.querySelectorAll('.perm-item')]
    group.hidden=rows.length>0 && rows.every((row)=>row.hidden)
  })
  const blank=$('#perm-empty')
  if (blank) blank.hidden=visible>0
}

// 四层身份的能力说明：解释「谁能看到什么、能改什么」，避免把租户边界理解成岗位分工。
const identityHints = {
  platform_admin:'跨客户看全域：组织、成员、Agent、运行、发布、策略与审计都能管理。',
  enterprise_admin:'只在本客户内：管成员、业务线、Agent、运行与发布；不能改平台级角色策略。',
  enterprise_member:'本客户内只读协作：查看 Agent、发起工作项、使用 AI 助手；不能改配置与成员。',
  consumer:'仅使用对外发布的 Agent 与 AI 助手，看不到交付数据与客户结构。',
}
const identityFacts = {
  platform_admin:['全域数据','可建租户','可改策略','可管成员'],
  enterprise_admin:['本客户数据','可管成员','可编 Agent','不可改策略'],
  enterprise_member:['本客户只读','可建工作项','可用 Agent','不可改配置'],
  consumer:['仅公开 Agent','可用助手','无交付数据','无组织信息'],
}

// 组织与成员页：左侧租户列表，右侧组织资料 + 成员管理 + 四层身份权限说明。
const auditLog = {items:[],total:0,truncated:false,loading:false,loaded:false,error:'',q:'',action:'',openRows:new Set()}
const auditActionFilters = [
  ['','全部动作'],['work.','任务与评审'],['run.','运行'],['workflow.','工作流'],
  ['ai.','AI 与模型'],['auth.','登录认证'],['user.','用户'],['org.','组织'],
  ['role.','角色'],['policy.','权限策略'],['invite.','邀请'],['export.','导出'],
  ['local_project.','本机项目'],['mcp.','MCP 服务'],['framework.','框架'],
  ['assistant.','助手操作'],['agent.','智能体'],['gate_policy.','闸门策略'],
  ['draft_pr.','PR 评审'],['work_trigger.','定时任务'],
]
const auditActionNames = {
  'auth.login':'登录','auth.password':'修改密码',
  'work.issue.save':'保存任务','work.issue.execution':'更新执行设置','work.issue.move':'移动任务',
  'work.issue.dispatch':'派发任务','work.issue.retry':'重试任务','work.issue.steer':'插话',
  'work.issue.accept':'接受任务','work.issue.route':'小队派发','work.issue.delete':'删除任务',
  'work.issue.review.approve':'评审通过','work.issue.review.reject':'评审驳回','work.issue.review.clarify':'需求澄清',
  'work.issue.workflow':'启动任务工作流','work.squad.save':'保存小队','work.squad.delete':'删除小队',
  'run.start':'启动运行','workflow.save':'保存工作流','workflow.delete':'删除工作流',
}
function auditActionLabel(action) {
  if (auditActionNames[action]) return auditActionNames[action]
  const group=auditActionFilters.find(([prefix])=>prefix && action.startsWith(prefix))
  const tail=group?action.slice(group[0].length):action
  return `${group?group[1]+' · ':''}${tail.replace(/\./g,' ')}`
}
function auditActionPill(action) {
  if (action.startsWith('auth.')||action.startsWith('role.')||action.startsWith('policy.')||action.startsWith('org.')) return 'warning'
  if (action.startsWith('run.')||action.startsWith('work.')) return 'running'
  if (action.includes('delete')||action.includes('remove')||action.includes('reject')) return 'failed'
  return 'pending'
}
function auditHasTrace(item) { return Boolean(item.ip||item.method||item.path||item.request||item.response) }
function auditCode(value, fallback='—') {
  const raw=String(value==null?'':value).trim()
  if (!raw) return `<span class="audit-empty">${escape(fallback)}</span>`
  let text=raw
  try { text=JSON.stringify(JSON.parse(raw),null,2) } catch (_) {}
  if (text.length>2400) text=text.slice(0,2400)+'\n…（已截断）'
  return escape(text)
}
async function loadAudits() {
  if (auditLog.loading) return
  auditLog.loading=true
  auditLog.error=''
  const params=new URLSearchParams()
  if (auditLog.q) params.set('q',auditLog.q)
  if (auditLog.action) params.set('action',auditLog.action)
  params.set('limit','1000')
  try {
    const data=await api('/audits?'+params.toString())
    auditLog.items=data.audits||[]
    auditLog.total=data.total||0
    auditLog.truncated=Boolean(data.truncated)
    auditLog.loaded=true
  } catch (error) {
    auditLog.error=error.message||'加载审计记录失败'
  } finally {
    auditLog.loading=false
    if (page==='audit') refreshContent(false)
  }
}
function auditPage() {
  if (!auditLog.loaded && !auditLog.loading) void loadAudits()
  const filters=auditActionFilters.map(([id,label])=>option(id,label,id===auditLog.action)).join('')
  const rows=auditLog.items.map((item,index)=>{
    const trace=auditHasTrace(item)
    const open=auditLog.openRows.has(index)
    const toggle=trace
      ? `<button type="button" class="audit-toggle" data-action="audit-toggle" data-id="${index}" aria-expanded="${open}" aria-label="${open?'收起':'展开'}请求详情">${open?'▾':'▸'}</button>`
      : '<span class="audit-toggle-placeholder"></span>'
    const detail=`<tr class="audit-row${trace?' has-trace':''}${open?' open':''}" data-audit-row="${index}">
      <td class="audit-time">${toggle}${escape(date(item.at))}</td>
      <td class="audit-actor">${escape(item.actor||'—')}</td>
      <td><span class="pill ${auditActionPill(item.action)}">${escape(auditActionLabel(item.action))}</span></td>
      <td class="audit-target" title="${escape(item.target||'')}">${escape((item.target||'—').slice(0,48))}</td>
      <td class="audit-ip">${item.ip?escape(item.ip):'<span class="audit-empty">—</span>'}</td>
      <td class="audit-detail" title="${escape(item.detail||'')}">${escape((item.detail||'—').slice(0,90))}</td>
      <td class="audit-space">${escape(item.space||'平台')}</td>
    </tr>`
    if (!trace) return detail
    const meta=`<div class="audit-trace-meta">
      <span><label>请求</label><code>${escape(item.method||'GET')} ${escape(item.path||'—')}</code></span>
      <span><label>来源 IP</label><code>${escape(item.ip||'—')}</code></span>
      <span><label>状态</label><span class="pill ${item.status>=400?'failed':'success'}">${escape(item.status||'—')}</span></span>
      <span><label>耗时</label><code>${item.durationMs?escape(item.durationMs)+' ms':'—'}</code></span>
    </div>`
    return `${detail}<tr class="audit-trace-row${open?' open':''}" data-audit-trace="${index}"><td colspan="7"><div class="audit-trace">
      ${meta}
      ${item.query?`<div class="audit-trace-block"><label>查询参数</label><pre>${auditCode(item.query)}</pre></div>`:''}
      <div class="audit-trace-block"><label>请求参数</label><pre>${auditCode(item.request,'该操作未记录请求体')}</pre></div>
      <div class="audit-trace-block"><label>返回内容</label><pre>${auditCode(item.response,'该操作未记录响应体')}</pre></div>
      <div class="audit-trace-block"><label>业务详情</label><pre>${auditCode(item.detail,'无')}</pre></div>
    </div></td></tr>`
  }).join('')
  const body=auditLog.error?`<p class="callout error" role="alert">${escape(auditLog.error)}</p>`
    :auditLog.loading&&!auditLog.loaded?'<p class="muted">正在载入审计记录…</p>'
    :rows?`<div class="table-scroll audit-table-scroll"><table class="audit-table"><thead><tr><th>时间</th><th>操作者</th><th>动作</th><th>对象</th><th>请求 IP</th><th>详情</th><th>空间</th></tr></thead><tbody>${rows}</tbody></table></div>`
    :empty('暂无审计记录')
  const note=auditLog.truncated?`<p class="muted audit-note">仅显示最近 1000 条，共 ${auditLog.total} 条。可缩小筛选范围查看更早记录。</p>`:''
  return `${heading('审计日志','配置变更、任务操作、审批、登录与执行动作全部留痕，按当前空间隔离。',button('刷新','audit-refresh','','ghost'))}
  <div class="record-pane audit-pane"><form id="audit-filter-form" class="audit-toolbar">
    <label class="audit-search">${ico('search',14)}<input type="search" name="q" value="${escape(auditLog.q)}" placeholder="搜索操作者、动作、对象、IP 或请求内容" aria-label="搜索审计记录"></label>
    <select name="action" aria-label="按动作筛选">${filters}</select>
    <button type="submit" class="button primary">筛选</button>
    <button type="button" class="button" data-action="audit-reset">重置</button>
  </form>
  <div class="audit-summary">
    <span class="audit-summary-item"><span>记录总数</span><b>${auditLog.total}</b></span>
    <span class="audit-summary-item"><span>当前空间</span><b>${escape(db.user.space||'平台')}</b></span>
    <span class="audit-summary-item"><span>当前筛选</span><b>${escape(auditLog.action?auditActionLabel(auditLog.action):'全部动作')}${auditLog.q?' · '+escape(auditLog.q):''}</b></span>
    <span class="audit-summary-tip">点击 ▸ 展开请求参数与返回内容</span>
  </div>
  ${body}${note}</div>`
}

function organizationsPage() {
  const data = db.tenants
  const editableOrg = can('org:edit')
  const editableMember = can('member:edit')
  if (!data) {
    return `${heading('组织与成员','客户是租户隔离边界：Agent、业务线、运行记录与会话都归属到租户。')}
      ${empty(editableOrg?'还没有租户数据':`当前身份（${label(identityLabel())}）无权查看租户结构，请联系平台管理者分配租户。`)}`
  }
  const rank = {platform:0, enterprise:1, personal:2}
  const orgs = (data.organizations||[]).slice().sort((a,b)=>(rank[a.type]??9)-(rank[b.type]??9) || String(a.created).localeCompare(String(b.created)))
  const current = orgs.find((org)=>org.id===selectedConfig) || orgs[0]
  const members = (data.members||[]).filter((member)=>member.orgId===current?.id)
  const users = data.users||[]
  const typeNames = data.typeNames||{}
  const orgRoleNames = data.orgRoleNames||{}
  const orgTypeNames = data.orgTypeNames||{platform:'平台租户', enterprise:'客户租户', personal:'个人租户'}
  const canCross = Boolean(data.scope?.canCross)
  const userOf = (name) => users.find((item)=>item.name===name)
  const membersOf = (orgID) => (data.members||[]).filter((member)=>member.orgId===orgID).length
  const currentTypeName = orgTypeNames[current?.type]||current?.type||''
  const stats = [
    ['平台租户', (data.counts?.platform)||0],
    ['客户租户', (data.counts?.enterprise)||0],
    ['个人租户', (data.counts?.personal)||0],
    ['账号', users.length],
  ]
  const orgGroups = ['platform','enterprise','personal'].map((type)=>({
    type,
    label: orgTypeNames[type]||type,
    items: orgs.filter((org)=>org.type===type),
  })).filter((group)=>group.items.length)

  const memberRow = (member) => {
    const account = userOf(member.userName)
    const typeOptions = Object.entries(typeNames).map(([id,name])=>option(id,name,account?.type||'')).join('')
    const search=`${member.userName} ${account?.role||''} ${typeNames[account?.type]||''}`.toLowerCase()
    const html=`<tr data-member-search="${escape(search)}">
      <td class="member-pick"><input type="checkbox" data-member-pick="${escape(member.userName)}" ${editableMember?'':'disabled'} aria-label="选择 ${escape(member.userName)}"></td>
      <td><button type="button" class="link-btn" data-action="member-open" data-id="${escape(member.userName)}"><b>${label(member.userName)}</b></button><small>${account?label(roleNameById(account.role)||'—'):'账号未在目录中'}</small></td>
      <td>${editableMember?`<select name="role" data-member="${escape(member.userName)}" class="inline-select">${roleCatalog().map((role)=>option(role.id,role.name,member.role)).join('')}</select>`:label(roleNameById(member.role)||'—')}</td>
      <td>${canCross&&editableMember?`<select name="type" data-member-type="${escape(member.userName)}" class="inline-select">${typeOptions}</select>`:label(typeNames[account?.type]||account?.type||'—')}</td>
      <td class="muted">${account?.lastLogin?date(account.lastLogin):'尚未登录'}</td>
      <td class="muted">${member.joined?date(member.joined):'—'}</td>
      <td>${editableMember?`<div class="actions">${button('保存','member-save',`data-id="${escape(member.userName)}"`,'ghost')}${button('移出','member-remove',`data-id="${escape(member.userName)}"`,'danger')}</div>`:'—'}</td>
    </tr>`
    return {search,html}
  }
  memberState.key=`members:${current?.id||'none'}`
  memberState.rows=members.map(memberRow)
  listRenderers.members=membersListHtml
  const candidates = users.filter((user)=>!members.some((member)=>member.userName===user.name))

  return `${heading('组织与成员','客户是租户隔离边界：Agent、业务线、运行记录与会话都归属到租户；平台管理者、客户与 C 端用户看到的是不同范围。',
    `${canCross?button('＋ 开通客户租户','org-new','','primary'):''}`)}
  <div class="tenant-overview">${stats.map(([name,value])=>`<span>${name}<b>${value}</b></span>`).join('')}</div>
  ${current?`<section class="panel tenant-panel">
    <div class="panel-head">
      <div><h2>${label(current.name)}</h2><p>${escape(currentTypeName)} · 租户 ID <code>${label(current.id)}</code> · 创建于 ${date(current.created)}</p></div>
      <div class="actions">
        ${orgs.length>1?`<label class="org-picker"><span>切换租户</span><select id="org-picker">${orgGroups.map((group)=>`<optgroup label="${escape(group.label)}">${group.items.map((org)=>option(org.id,org.name,current.id)).join('')}</optgroup>`).join('')}</select></label>`:''}
        ${editableOrg?button('编辑资料','org-edit','','ghost'):''}
        ${editableMember&&current.type!=='personal'?button('邀请链接','invite-link','','ghost'):''}
        ${editableMember&&current.type!=='personal'?button('＋ 邀请成员','user-invite','','primary'):''}
      </div>
    </div>
    <dl class="tenant-facts">
      <div><dt>租户类型</dt><dd>${escape(currentTypeName)}</dd></div>
      <div><dt>租户编码</dt><dd>${label(current.code)||'—'}</dd></div>
      <div><dt>状态</dt><dd>${current.status==='disabled'?'已停用':'正常'}</dd></div>
      <div><dt>负责人</dt><dd>${label(current.owner)||'—'}</dd></div>
      <div class="wide"><dt>说明</dt><dd>${escape(current.description||'—')}</dd></div>
    </dl>
    <div class="perm-section-head">
      <h3>成员 <span class="count-badge">${members.length}</span></h3>
      <div class="actions">${editableMember&&candidates.length?button('＋ 添加已有账号','member-add','','primary'):''}${editableMember&&members.length?`<label class="perm-search sm">${ico('search',13)}<input id="member-search" type="search" value="${escape(memberQuery)}" placeholder="搜索成员" aria-label="搜索成员"></label>`:''}</div>
    </div>
    ${editableMember&&members.length?`<div class="member-batch" id="member-batch" hidden>
      <span id="member-batch-count">已选 0 位</span>
      <select id="member-batch-role">${roleCatalog().map((role)=>option(role.id,role.name,'member')).join('')}</select>
      ${button('应用角色','member-batch-role','','primary')}
      ${button('移出','member-batch-remove','','danger')}
      ${button('清除','member-batch-clear','','ghost')}
    </div>`:''}
    ${members.length?`${listRegion('members',membersListHtml())}<p class="panel-foot muted">共 ${members.length} 位成员</p>`:empty('该租户还没有成员',editableMember&&current.type!=='personal'?button('邀请成员','user-invite','','primary'):'')}
    ${!editableMember?'<p class="muted">当前身份只能查看成员，不能调整。</p>':''}
  </section>`:empty('还没有租户')}`
}

// openMemberAddDialog 把「添加已有账号」从列表内联表单改成弹窗，和邀请成员的操作手感一致。
function openMemberAddDialog() {
  const orgId=selectedConfig
  const org=db.tenants?.organizations?.find((item)=>item.id===orgId)
  const users=(db.tenants?.users||[])
  const members=(db.tenants?.members||[]).filter((member)=>member.orgId===orgId)
  const typeNames=db.tenants?.typeNames||{}
  const candidates=users.filter((user)=>!members.some((member)=>member.userName===user.name))
  if (!candidates.length) { toast('没有可加入的已有账号，可用「邀请成员」新建账号',true); return }
  dialog('添加已有账号',`<form id="member-add-form" data-id="${escape(orgId)}">
    <p class="muted">把已有账号加入「${escape(org?.name||orgId||'当前租户')}」，不会新建账号。</p>
    <div class="form-grid"><label>账号<select name="userName">${candidates.map((user)=>option(user.name,`${user.name}（${typeNames[user.type]||user.type||'未分类'}）`, '')).join('')}</select></label><label>角色<select name="role">${roleCatalog().map((role)=>option(role.id,role.name,'member')).join('')}</select></label></div>
    <div class="actions"><button class="button primary">加入租户</button>${button('取消','close')}</div>
  </form>`)
}


function evidencePanel(run) {
  const selectedType = evidence.runId===run.id ? evidence.type : ''
  const tabs = [['logs','执行日志'],['tool-calls','工具调用'],['evidences','证据清单']]
  return `<details class="evidence-panel" ${selectedType?'open':''}><summary>运行证据</summary><div class="evidence-tabs">${tabs.map(([type,name])=>button(name,'load-evidence',`data-type="${type}" data-id="${escape(run.id)}" aria-pressed="${selectedType===type}"`,selectedType===type?'primary':'ghost')).join('')}</div><div id="evidence-body" aria-live="polite">${renderEvidence(run.id)}</div></details>`
}

function renderEvidence(runId) {
  if (evidence.runId!==runId) return '<p class="muted">选择要查看的证据类型</p>'
  if (!evidence.data.length) return '<p class="muted">暂无记录，可点击当前类型重新加载。</p>'
  if (evidence.type==='logs') return evidence.data.map((l)=>`<pre>${date(l.at)} [${label(l.node || l.source)}] ${escape(l.message)}</pre>`).join('')
  if (evidence.type==='tool-calls') return evidence.data.map((t)=>`<details><summary>${label(t.tool)} · ${t.durationMs||0}ms</summary><pre>${escape(t.result||'')}</pre></details>`).join('')
  return evidence.data.map((e)=>`<details><summary>${label(e.title)}</summary><pre>${escape(e.content)}</pre></details>`).join('')
}

function releases() {
  const list = runs().filter((run)=>run.steps.some((step)=>step.kind==='deploy' && ['running','completed','failed'].includes(step.status)))
  const records = db.deployments || {}
  const links=pageLinks([
    jump('inbox','审批待办','','check-circle'),
    jump('environment','环境管理','','globe'),
    jump('metrics','效能看板','','bar-chart'),
    jump('reports','报告归档','','file-text'),
  ])
  const shown=listPageSlice('releases',list)
  return `${heading('发布与测试','查看各环境的发布、验证和回滚结果。')}${links}<section class="panel">${list.length?`<div class="table-scroll"><table><thead><tr><th>工作项</th><th>环境</th><th>发布</th><th>发布后验证</th><th>回滚</th></tr></thead><tbody>${shown.map((run)=>{
    const publication = run.steps.find((step)=>step.kind==='deploy')
    const verification = run.steps.find((step)=>step.kind==='post-test')
    const rollback = records[`${run.id}|rollback`]
    const rollbackStatus = {rolled_back:'已回滚',rollback_failed:'回滚失败'}[rollback?.status]
    return `<tr><td>${runLink(run)}<small>${run.mode==='demo'?'演示运行':'真实执行'}</small></td><td>${label(run.environment)}</td><td>${pill(publication.status)}</td><td>${pill(verification?.status || 'pending')}</td><td>${rollbackStatus?`<span class="pill ${rollback.status==='rolled_back'?'completed':'failed'}">${rollbackStatus}</span>${rollback.rollbackTo?`<small>${label(rollback.rollbackTo)}</small>`:''}`:'—'}</td></tr>`
  }).join('')}</tbody></table></div>${listPager('releases',list.length)}`:empty('暂无发布记录')}</section>`
}

function runHasReport(run) {
  return ['completed','failed','rejected'].includes(run.status) || run.steps.some((step)=>step.kind==='archive' && step.status==='completed')
}

// ---------- 收件箱：唯一的「现在需要我做什么」入口 ----------
// 对齐 Multica 的 Inbox：把两类性质不同但都要人决策的事项放在一处——
//   1) 流程审批：运行停在 approval 节点，需要非发起人放行（原「审批待办」页）
//   2) 任务提醒：待评审 / 被阻塞 / 执行失败 / 被提及（原「任务工作台 · 待我处理」tab）
// 侧栏角标 = 两者之和，点进来默认落在最该处理的那一类。
let inboxView = 'todo'   // todo=待办（提醒+审批混排） | approvals=只看审批 | history=审批历史

function inboxApprovalItems() {
  const pending = pendingApprovals()
  // 审批记录有两类：流程节点的审批（runs.decisions）和看板任务的评审（bootstrap.reviewHistory）。
  // 之前只取前者，导致「通过评审/驳回」后审批记录仍为空。
  const history = [
    ...runs().flatMap((run)=>(run.decisions||[]).map((decision)=>({
      run, decision, at:decision.at, step:(run.steps||[]).find((step)=>step.id===decision.node),
    }))),
    ...(work.reviewHistory||[]).map((issueReview)=>({issueReview, at:issueReview.at})),
  ].sort((a,b)=>String(b.at).localeCompare(String(a.at)))
  return {pending, history}
}

// inboxReminderItems 把收件箱提醒转成统一条目结构，和审批混排后按时间倒序。
// kind 决定图标与文案，来源仍是 work.inbox，不新增后端概念。
function inboxReminderItems() {
  const kinds = {review:['待评审','shield'], blocked:['被阻塞','bolt'], failed:['执行失败','activity'], mention:['提及','message']}
  return (work.inbox||[]).map((item)=>{
    const [name,icon] = kinds[item.kind] || ['提醒','bell']
    return {
      kind:item.kind, at:item.at, read:Boolean(item.read), icon, name,
      title:item.title, detail:item.detail, issueId:item.issueId, inboxId:item.id,
    }
  })
}

function inboxPage() {
  if (!work.loaded && !work.loading) void loadWork()
  const {pending, history} = inboxApprovalItems()
  const reminders = inboxReminderItems()
  const unread = reminders.filter((item)=>!item.read)
  // 消息记录只是回看，不需要审批权限；审批相关视图才按权限收敛。
  const viewing = (inboxView==='approvals'||inboxView==='history') && !can('work:approve') ? 'todo' : inboxView

  // 待办 = 未读提醒 + 待审批，按时间倒序混排；审批项带「审阅材料」直达抽屉。
  const todoItems = [
    ...pending.map(({run,step,at})=>{
      const issue=issueOfRun(run)
      return {
        at, icon:'shield', name:step.id.startsWith('prod-')?'生产发布审批':'流程审批', title:issue?.title||runLabel(run),
        detail:[step.name,db.configs[run.environment]?.name||run.environment,run.owner].filter(Boolean).join(' · '),
        action:`<button type="button" class="button primary" data-action="select-run" data-id="${escape(run.id)}" data-node="${escape(step.id)}">审阅材料</button>`
          +(issue?`<button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">打开任务</button>`:''),
      }
    }),
    ...unread.map((item)=>({
      at:item.at, icon:item.icon, name:item.name, title:item.title, detail:item.detail,
      action:(item.issueId?`<button type="button" class="button" data-action="work-open" data-id="${escape(item.issueId)}">查看任务</button>`:'')
        +(item.kind==='review' && item.issueId && can('pr:review')?`<button type="button" class="button primary" data-action="work-review" data-approve="1" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">通过评审</button><button type="button" class="button danger" data-action="work-review" data-approve="0" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">驳回</button><button type="button" class="button" data-action="work-clarify" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">需求澄清</button>`:'')
        +`<button type="button" class="button" data-action="work-inbox-read" data-id="${escape(item.inboxId)}">标记已读</button>`,
    })),
  ].sort((a,b)=>String(b.at||'').localeCompare(String(a.at||'')))

  const row = (item)=>`<li>
    <header><b>${ico(item.icon,14)}${escape(item.title||'')}</b><span class="pill ${item.name==='执行失败'||item.name==='被阻塞'?'warning':'waiting'}">${escape(item.name)}</span></header>
    ${item.detail?`<p>${escape(item.detail)}</p>`:''}
    <div class="actions">${item.action||''}<time>${date(item.at)}</time></div>
  </li>`

  // 消息记录把提醒、待审批、已审批/已评审串成一条完整时间线，处理过的消息不再凭空消失。
  const messageRow = (item)=>`<li class="${item.read?'read':''}">
    <header><b>${ico(item.icon,14)}${escape(item.title||'')}</b><span class="pill ${item.tone||'waiting'}">${escape(item.status||item.name)}</span></header>
    ${item.detail?`<p>${escape(item.detail)}</p>`:''}
    <div class="actions">${item.action||''}<time>${date(item.at)}</time></div>
  </li>`
  const decisionLabel = (value)=>value==='approved'?'已通过':(value==='clarified'?'需求澄清':'已打回')
  const decisionTone = (value)=>value==='approved'?'completed':(value==='clarified'?'waiting':'rejected')
  const decisionIcon = (value)=>value==='approved'?'check-circle':(value==='clarified'?'file-text':'shield')
  const messageItems = [
    ...reminders.map((item)=>({
      at:item.at, icon:item.icon, read:item.read, title:item.title, detail:item.detail,
      status:item.read?'已处理':item.name,
      tone:item.read?'completed':(item.name==='执行失败'||item.name==='被阻塞'?'warning':'waiting'),
      action:(item.issueId?`<button type="button" class="button" data-action="work-open" data-id="${escape(item.issueId)}">查看任务</button>`:'')
        +(item.kind==='review'&&item.issueId&&can('pr:review')&&!item.read?`<button type="button" class="button primary" data-action="work-review" data-approve="1" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">通过评审</button><button type="button" class="button danger" data-action="work-review" data-approve="0" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">驳回</button><button type="button" class="button" data-action="work-clarify" data-id="${escape(item.issueId)}" data-inbox="${escape(item.inboxId)}">需求澄清</button>`:'')
        +(!item.read?`<button type="button" class="button" data-action="work-inbox-read" data-id="${escape(item.inboxId)}">标记已读</button>`:''),
    })),
    ...pending.map(({run,step,at})=>{
      const issue=issueOfRun(run)
      return {at, icon:'shield', read:false, title:issue?.title||runLabel(run),
        detail:[step.name,db.configs[run.environment]?.name||run.environment,run.owner].filter(Boolean).join(' · '),
        status:'待审批', tone:'waiting',
        action:`<button type="button" class="button primary" data-action="select-run" data-id="${escape(run.id)}" data-node="${escape(step.id)}">审阅材料</button>`+(issue?`<button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">打开任务</button>`:'')}
    }),
    ...history.map((item)=>{
      if (item.issueReview) {
        const review=item.issueReview
        return {at:item.at, icon:decisionIcon(review.decision), read:true,
          title:review.issueTitle||'任务评审',
          detail:`任务评审 · ${label(review.reviewer)}${review.note?' · '+label(review.note):''}`,
          status:decisionLabel(review.decision), tone:decisionTone(review.decision),
          action:`<button type="button" class="button" data-action="work-open" data-id="${escape(review.issueId)}">查看任务</button>`}
      }
      const issue=issueOfRun(item.run)
      const decision=item.decision
      return {at:item.at, icon:decision?.approved?'check-circle':'shield', read:true,
        title:issue?.title||runLabel(item.run),
        detail:`${label(item.step?.name||decision?.node)} · ${label(db.configs[item.run.environment]?.name||item.run.environment)} · ${label(item.run.owner)}${decision?' · '+label(decision.actor):''}`,
        status:decision?(decision.approved?'已通过':'已打回'):'待审批', tone:decision?(decision.approved?'completed':'rejected'):'waiting',
        action:button(decision?'查看详情':'审阅材料','select-run',`data-id="${escape(item.run.id)}" data-node="${escape(item.step?.id||'')}"`,decision?'':'primary')+(issue?`<button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">打开任务</button>`:'')}
    }),
  ].sort((a,b)=>String(b.at||'').localeCompare(String(a.at||'')))

  const approvalRow = ({run,step,decision,at,issueReview})=>{
    if (issueReview) return `<li>
      <header><b>${ico(decisionIcon(issueReview.decision),14)}${escape(issueReview.issueTitle||'任务评审')}</b>
        <span class="pill ${decisionTone(issueReview.decision)}">${decisionLabel(issueReview.decision)}</span></header>
      <p>${label('任务评审')} · ${label(issueReview.reviewer)}${issueReview.note?` · ${label(issueReview.note)}`:''}</p>
      <div class="actions"><button type="button" class="button" data-action="work-open" data-id="${escape(issueReview.issueId)}">查看任务</button><time>${date(at)}</time></div>
    </li>`
    const issue=issueOfRun(run)
    const title=issue?.title || runLabel(run)
    return `<li>
      <header><b>${ico(decision?'check-circle':'shield',14)}${escape(title)}</b>
        ${decision?`<span class="pill ${decision.approved?'completed':'rejected'}">${decision.approved?'已通过':'已打回'}</span>`:pill('waiting')}</header>
      <p>${label(step?.name||decision?.node)} · ${label(db.configs[run.environment]?.name||run.environment)} · ${label(run.owner)}${decision?` · ${label(decision.actor)}`:''}</p>
      <div class="actions">${button(decision?'查看详情':'审阅材料','select-run',`data-id="${escape(run.id)}" data-node="${escape(step?.id||'')}"`,decision?'':'primary')}${issue?`<button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">打开任务</button>`:''}<time>${date(at)}</time></div>
    </li>`
  }

  let body
  if (viewing==='approvals') {
    const key='inbox-approvals'
    const items=listPageSlice(key,pending)
    body = pending.length
      ? `<ul class="work-list">${items.map(approvalRow).join('')}</ul>${listPager(key,pending.length)}`
      : `<div class="approval-clear"><span>${ico('check-circle',22)}</span><strong>没有待你审批的事项</strong></div>`
  } else if (viewing==='history') {
    const key='inbox-history'
    const items=listPageSlice(key,history)
    body = history.length
      ? `<ul class="work-list">${items.map(approvalRow).join('')}</ul>${listPager(key,history.length)}`
      : `<div class="approval-clear"><span>${ico('clock',22)}</span><strong>暂无审批记录</strong></div>`
  } else if (viewing==='messages') {
    const key='inbox-messages'
    const items=listPageSlice(key,messageItems)
    body = messageItems.length
      ? `<ul class="work-list">${items.map(messageRow).join('')}</ul>${listPager(key,messageItems.length)}`
      : `<div class="approval-clear"><span>${ico('bell',22)}</span><strong>暂无消息记录</strong><p class="muted">任务进入评审、运行等待审批、被阻塞、执行失败或被提及时，都会在这里留下消息；处理过的也会保留。</p></div>`
  } else {
    const key='inbox-todo'
    const items=listPageSlice(key,todoItems)
    body = todoItems.length
      ? `<ul class="work-list">${items.map(row).join('')}</ul>${listPager(key,todoItems.length)}`
      : `<div class="approval-clear"><span>${ico('check-circle',22)}</span><strong>当前没有待处理事项</strong><p class="muted">这里只放需要你拍板的事：任务进入评审、运行等待审批、执行失败或被阻塞时自动出现。处理过的消息可在「消息记录」回看。</p><div class="actions"><button type="button" class="button" data-action="inbox-filter" data-id="messages">查看消息记录</button>${jump('work','去派发任务','','layout-dashboard')}${jump('canvas','去启动流程','','workflow')}${jump('integration','配置建单渠道','','plug')}</div></div>`
  }

  const tabs = [
    {id:'todo',name:'待办',count:todoItems.length},
    {id:'messages',name:'消息记录',count:messageItems.length},
    ...(can('work:approve')?[{id:'approvals',name:'待我审批',count:pending.length},{id:'history',name:'审批记录'}]:[]),
  ]
  const batch = viewing==='approvals' && pending.some(({step})=>!step.id.startsWith('prod-')) ? button('批量审批','batch-approve') : ''
  const links=pageLinks([
    jump('work','任务工作台','','layout-dashboard'),
    jump('metrics','效能洞察','','bar-chart'),
    jump('releases','发布与测试','','rocket'),
  ])
  return `<div class="inbox-page">${heading('收件箱','审批与提醒合并在一处：这里只放需要你决策的事，执行进展请到任务工作台。',button('刷新','refresh')+batch)}
    ${links}
    <section class="approval-desk" aria-label="收件箱">
      <div class="approval-desk-tabs">${chipTabs({items:tabs,active:viewing,action:'inbox-filter'})}</div>
      ${work.loading&&!work.loaded?'<div class="approval-clear inbox-loading"><span class="boot-spinner"></span><strong>正在载入待办…</strong></div>':body}
    </section>${approvalDrawer()}</div>`
}

// issueOfRun 把运行关联回工作台任务：报告是运行的产物，任务才是用户认得的入口。
// 任务可能已被删除或不在当前空间，查不到时返回 null，由调用方降级显示。
function issueOfRun(run) {
  const id = run?.workIssueId
  if (!id) return null
  return (work.issues||[]).find((issue)=>issue.id===id) || null
}

let reportQuery = ''
const reportState = {rows:[]}

function reportsListHtml() {
  const term=reportQuery.trim().toLowerCase()
  const matched=reportState.rows.filter((row)=>!term||row.search.includes(term))
  const shown=listPageSlice('reports',matched)
  const blank=empty(reportState.rows.length?'没有匹配的归档':'暂无归档记录')
  return `${shown.length?shown.map((row)=>row.html).join(''):blank}${listPager('reports',matched.length)}`
}

function reports() {
  const list = runs().filter(runHasReport)
  const links=pageLinks([
    jump('work','任务工作台','','layout-dashboard'),
    jump('metrics','效能看板','','bar-chart'),
    jump('releases','发布与测试','','rocket'),
    jump('inbox','审批待办','','check-circle'),
  ])
  const rows = list.map((r)=>{
    const issue = issueOfRun(r)
    // 任务标题优先于运行标题：用户在工作台认的是任务名，运行标题往往是节点意图。
    const title = issue?.title || r.intent?.title || r.id
    const search = [title,issue?.id||'',r.intent?.title||'',r.id,r.environment].join(' ').toLowerCase()
    const issueLink = issue
      ? `<button type="button" class="jump-chip" data-action="assistant-open-issue" data-id="${escape(issue.id)}" title="打开工作台任务">${ico('layout-dashboard',12)}${escape(issue.title)}</button>`
      : r.workIssueId
        ? `<span class="report-orphan" title="关联任务 ${escape(r.workIssueId)} 已不可见">${ico('circle-alert',12)}关联任务不可见</span>`
        : ''
    // runLink 的 text 是原样插入 HTML 的，任务标题必须转义后再传。
    const html=`<div class="report-row" data-search="${escape(search)}"><div>${runLink(r,escape(title))}<small>${label(r.environment)} · ${date(r.updated)}${r.workIssueId?` · 任务 ${escape(r.workIssueId)}`:''}</small>${issueLink?`<div class="catalog-links">${issueLink}</div>`:''}</div><a class="button" href="/api/runs/${escape(r.id)}/report" download>下载 Markdown</a></div>`
    return {search,html}
  })
  reportState.rows=rows
  listRenderers.reports=reportsListHtml
  return `<div class="reports-page">${heading('报告归档','查阅已归档的运行报告、审批记录和节点产物；每份报告都能回到它对应的工作台任务。')}${links}<section class="panel"><div class="panel-head"><h2>归档报告</h2><input id="report-filter" type="search" value="${escape(reportQuery)}" placeholder="搜索任务标题、运行 ID 或环境" aria-label="搜索归档"></div>${listRegion('reports',reportsListHtml())}</section></div>`
}

// workGroupOfIssue 取任务归属业务线，与 work.js 的 workGroupOf 同口径。
const workGroupOfIssue = (issue) => issue?.group || 'delivery'

function metrics() {
  // 效能看板全部取自任务工作台：work.issues / work.usage，不再混入工作流运行的 DORA 口径。
  if (!work.loaded && !work.loading) void loadWork()
  const issues = (work.issues||[]).filter(Boolean)
  const usage = (work.usage||[]).filter(Boolean)
  // 用量表按执行器聚合，没有 group 字段；用该执行器名下的任务反推业务线，缺省按 delivery。
  const assigneeGroups = new Map()
  issues.forEach((issue)=>{
    const assignee=issue.assignee||''
    if (!assigneeGroups.has(assignee)) assigneeGroups.set(assignee, workGroupOfIssue(issue))
  })
  const groupName = metricsGroup==='all' ? '全部业务线' : agentTeamInfo(metricsGroup).name
  const scopedIssues = metricsGroup==='all' ? issues : issues.filter((issue)=>workGroupOfIssue(issue)===metricsGroup)
  const scopedAssignees = new Set(scopedIssues.map((issue)=>issue.assignee||''))
  const scopedUsage = metricsGroup==='all' ? usage : usage.filter((row)=>scopedAssignees.has(row.assignee||''))
  const total = (rows,key)=>rows.reduce((sum,row)=>sum+(Number(row[key])||0),0)
  const runs = total(scopedUsage,'runs')
  const completed = total(scopedUsage,'completed')
  const failed = total(scopedUsage,'failed')
  const seconds = total(scopedUsage,'seconds')
  const doneIssues = scopedIssues.filter((issue)=>issue.state==='done').length
  const reviewed = scopedIssues.filter((issue)=>Boolean(issue.review)||Boolean(issue.reviewBy))
  const sentBack = reviewed.filter((issue)=>issue.review==='rejected'||issue.review==='clarified')
  const tried = scopedIssues.filter((issue)=>(Number(issue.attempts)||0)>0)
  const retried = tried.filter((issue)=>(Number(issue.attempts)||0)>1)
  const rate = (count,base)=>base ? `${Math.round(count/base*100)}%` : '—'
  const duration = runs ? (seconds/runs>=60 ? `${Math.round(seconds/runs/60)} 分钟` : `${Math.round(seconds/runs)} 秒`) : '—'
  const pct = (count,base)=>base ? Math.round(count/base*100) : null
  const stats = [
    {name:'任务总数', value:scopedIssues.length, icon:'layout-dashboard', tone:'blue', target:'work', hint:'任务工作台里的任务数', foot:`${doneIssues} 个已完成`},
    {name:'执行次数', value:runs, icon:'activity', tone:'violet', target:'work', hint:'任务执行次数（来自工作台用量）', foot:`${completed} 次完成 · ${failed} 次失败`},
    {name:'执行完成率', value:rate(completed,runs), icon:'check-circle', tone:'green', target:'work', hint:'执行完成次数 / 执行次数', progress:pct(completed,runs)},
    {name:'执行失败率', value:rate(failed,runs), icon:'circle-alert', tone:'amber', target:'work', hint:'执行失败或中止 / 执行次数', progress:pct(failed,runs)},
    {name:'平均耗时', value:duration, icon:'clock', tone:'blue', target:'work', hint:'每次任务执行的平均耗时', foot:`累计 ${Math.round(seconds/60)} 分钟`},
    {name:'人工打回率', value:rate(sentBack.length,reviewed.length), icon:'thumbs-down', tone:'amber', target:'inbox', hint:'驳回或需求澄清 / 已评审任务', progress:pct(sentBack.length,reviewed.length), foot:`已评审 ${reviewed.length} 个`},
    {name:'重试率', value:rate(retried.length,tried.length), icon:'refresh-cw', tone:'violet', target:'work', hint:'重试超过一次 / 有执行尝试的任务', progress:pct(retried.length,tried.length), foot:`有尝试 ${tried.length} 个`},
    {name:'完成任务', value:doneIssues, icon:'target', tone:'green', target:'work', hint:'状态为已完成的任务', progress:pct(doneIssues,scopedIssues.length)},
  ]
  // 业务线胶囊：任务与用量都属于同一份工作台快照，选中后整页按业务线重算。
  const groups = [...new Set(issues.map(workGroupOfIssue))].sort((a,b)=>a.localeCompare(b))
  const groupItems = [{id:'all',name:'全部业务线',count:issues.length},...groups.map((group)=>({id:group,name:agentTeamInfo(group).name,count:issues.filter((issue)=>workGroupOfIssue(issue)===group).length}))]
  const groupTabs = chipTabs({items:groupItems,active:metricsGroup,action:'metrics-group',className:'metrics-group-tabs'})
  const compareRows = groups.map((group)=>{
    const groupIssues = issues.filter((issue)=>workGroupOfIssue(issue)===group)
    const assignees = new Set(groupIssues.map((issue)=>issue.assignee||''))
    const groupUsage = usage.filter((row)=>assignees.has(row.assignee||''))
    const groupRuns = total(groupUsage,'runs')
    const groupDone = total(groupUsage,'completed')
    return `<tr>
      <td><button type="button" class="text-button" data-action="metrics-group" data-id="${escape(group)}">${escape(agentTeamInfo(group).name)}</button></td>
      <td>${jump('work',groupIssues.length,`data-group="${escape(group)}"`,'layout-dashboard')}</td>
      <td>${groupRuns}</td>
      <td>${groupDone}</td>
      <td><div class="metrics-rate"><span class="pill ${groupDone?'success':'pending'}">${rate(groupDone,groupRuns)}</span><i class="metrics-rate-bar"><b style="width:${groupRuns?Math.round(groupDone/groupRuns*100):0}%"></b></i></div></td>
    </tr>`
  }).join('')
  const compare = groups.length ? `<section class="panel metrics-compare"><div class="panel-head"><h2>业务线任务对比 <small>${groups.length}</small></h2><span class="muted">点业务线名切换上方指标；点任务数回看板按该业务线过滤</span></div><div class="padded"><table class="metrics-table"><thead><tr><th>业务线</th><th>任务数</th><th>执行次数</th><th>完成次数</th><th>完成率</th></tr></thead><tbody>${compareRows}</tbody></table></div></section>` : ''
  // 下钻入口仍指向任务与待办，报告/发布页保留作为任务产物的去处。
  const pending = pulse.loaded ? pulse.data.pendingApprovals : pendingApprovals().length
  const groupAttr = metricsGroup==='all' ? '' : `data-group="${escape(metricsGroup)}"`
  const drilldown = pageLinks([
    jump('work','任务工作台',groupAttr,'layout-dashboard'),
    jump('inbox',pending?`待我处理 ${pending}`:'待我处理','','check-circle'),
    jump('reports','报告归档','','file-text'),
    jump('releases','发布与测试','','rocket'),
  ],'指标下钻')
  const statCard = ({name,value,icon,tone,target,hint,foot,progress})=>`<button type="button" class="stat stat-link metric-card" data-action="jump" data-target="${target}" ${groupAttr} title="${escape(hint)}">
    <span class="stat-icon ${tone}">${ico(icon,17)}</span>
    <span class="metric-card-body"><small>${name}</small><strong>${value}</strong>${foot?`<em>${escape(foot)}</em>`:''}</span>
    ${typeof progress==='number'?`<i class="metric-bar"><b style="width:${Math.min(100,Math.max(0,progress))}%"></b></i>`:''}
    ${ico('arrow-up-right',12)}
  </button>`
  // 任务状态分布：一眼看出积压在哪一列，点击直接回看板对应状态。
  const stateTone = {backlog:'pending',todo:'pending',running:'running',review:'warning',done:'success',cancelled:'muted'}
  const stateRows = [['backlog','待规划'],['todo','待领取'],['running','执行中'],['review','待评审'],['done','已完成'],['cancelled','已取消']]
    .map(([id,name])=>({id,name,count:scopedIssues.filter((issue)=>issue.state===id).length}))
  const stateTotal = stateRows.reduce((sum,row)=>sum+row.count,0)
  const stateDist = stateTotal ? `<section class="panel metrics-states"><div class="panel-head"><h2>任务状态分布 <small>${stateTotal}</small></h2><span class="muted">点击状态回看板按状态过滤</span></div><div class="padded"><div class="metrics-state-bar">${stateRows.filter((row)=>row.count).map((row)=>`<i class="${stateTone[row.id]}" style="flex:${row.count}" title="${row.name} ${row.count} 个"></i>`).join('')}</div><ul class="metrics-state-legend">${stateRows.map((row)=>`<li><i class="${stateTone[row.id]}"></i><span>${row.name}</span><b>${row.count}</b><small>${stateTotal?Math.round(row.count/stateTotal*100):0}%</small></li>`).join('')}</ul></div></section>` : ''
  // 待处理改为工作任务视角：待评审、异常、被驳回/取消的任务。
  const attention = scopedIssues.filter((issue)=>issue.state==='review'||issue.error||issue.state==='cancelled'||(Number(issue.attempts)||0)>1)
  const stateLabel = (issue)=>issue.error?'任务异常':(issue.state==='cancelled'?'已取消':(issue.state==='review'?'待评审':'已重试'))
  const attentionRows = attention.length ? `<ul class="work-list">${attention.slice(0,20).map((issue)=>`<li>
    <header><b>${ico('layout-dashboard',14)}${escape(label(issue.title))}</b><span class="pill ${issue.error||issue.state==='cancelled'?'warning':'waiting'}">${stateLabel(issue)}</span></header>
    ${issue.error?`<p>${escape(issue.error)}</p>`:''}
    <div class="actions"><button type="button" class="button" data-action="work-open" data-id="${escape(issue.id)}">查看任务</button><time>${date(issue.updated||issue.created)}</time></div>
  </li>`).join('')}</ul>${listPager('metrics-attention',attention.length)}` : empty('暂无待处理任务')
  const howto = issues.length||runs ? '' : '<div class="callout metrics-howto"><b>还没有可统计的任务</b><p>效能看板的指标来自任务工作台的任务状态、执行用量与评审记录。先派发一个任务，执行完成后这里就有数。</p><div class="actions">'+jump('work','去派发任务',groupAttr,'layout-dashboard')+'</div></div>'
  const sourceNote = `指标来源：工作台任务 ${issues.length} 条 · 当前业务线 ${scopedIssues.length} 条 · 执行记录 ${total(usage,'runs')} 次 · 评审 ${reviewed.length} 条（不使用工作流运行数据）`
  const subtitle = `任务效能 + AI 协作质量 · 当前视角：${escape(groupName)}。全部取自任务工作台：任务状态、执行用量与评审记录，只呈现系统趋势，不排名个人。`
  return `<div class="metrics-page">${heading('效能看板',subtitle)}${groupTabs}${drilldown}${howto}<div class="stats metrics-stats">${stats.map(statCard).join('')}</div>${stateDist}${compare}<div class="dashboard-grid"><section class="panel recent"><div class="panel-head"><h2>待处理任务 <small>${attention.length}</small></h2><div class="actions">${jump('inbox',pending?`待我处理 ${pending}`:'待我处理','','check-circle')}${jump('work','任务工作台',groupAttr,'layout-dashboard')}</div></div>${attentionRows}</section><section class="panel recent"><div class="panel-head"><h2>审计与空间</h2>${jump('orgs','租户与成员','','building')}</div><div class="padded"><p class="muted">组织 → 部门 → 项目三级空间，跨部门数据默认不可见；配置变更、审批、发布全部留痕。</p><p>空间：${label(db.user.space)} · 审计 ${Object.keys(db.audits||{}).length} 条 · 产物 ${Object.keys(db.artifacts||{}).length} 份</p><p class="muted">${sourceNote}</p></div></section></div></div>`
}
function policyPage() {
  const list=(db.policies||[]).slice().sort((a,b)=>(a.priority||0)-(b.priority||0)||String(a.name).localeCompare(String(b.name)))
  const editable=can('rbac:policy:edit')
  const subjectNames={user:'用户', org:'客户租户', department:'部门'}
  const subjectOf=(policy)=>{
    if(policy.subjectType==='user') return policy.userId||'—'
    if(policy.subjectType==='org') return orgName(policy.departmentId)
    return policy.departmentId||'—'
  }
  const active=list.filter((p)=>!p.status||p.status==='available').length
  const cards=list.map((policy)=>{
    const on=!policy.status||policy.status==='available'
    return `<article class="integ-card">
      <div class="integ-card-head">
        <span class="integ-card-icon">${ico('shield',15)}</span>
        <div class="integ-card-copy"><b>${label(policy.name)}</b><small>${label(policy.id)}</small></div>
        <span class="pill ${on?'completed':'pending'}">${on?'生效中':'已停用'}</span>
      </div>
      <dl class="integ-card-meta">
        <div><dt>主体</dt><dd>${label(subjectNames[policy.subjectType]||policy.subjectType)} · ${label(subjectOf(policy))}</dd></div>
        <div><dt>优先级</dt><dd>P${policy.priority??100}</dd></div>
        <div><dt>规则</dt><dd>${(policy.rules||[]).length} 条</dd></div>
      </dl>
      ${editable?`<div class="integ-card-foot">${button('编辑','policy-open',`data-id="${escape(policy.id)}"`,'ghost')}</div>`:''}
    </article>`
  }).join('')
  return `${heading('权限策略','角色权限打底，策略按优先级叠加；可按用户或客户租户下发 allow / deny，同一权限码首次命中定案（first-match-wins）。',editable?button('＋ 新建策略','policy-new','','primary'):'')}
  <div class="tenant-overview"><span>策略<b>${list.length}</b></span><span>生效中<b>${active}</b></span></div>
  ${list.length?`<div class="integ-grid">${cards}</div>`:empty('还没有策略',editable?button('新建策略','policy-new','','primary'):'')}`
}

// 策略编辑弹窗：主体、优先级、规则一次配好
function openPolicyDialog(policy) {
  const perms=Object.values(db.permissions||{})
  const accounts=db.tenants?.users||[]
  const orgs=(db.tenants?.organizations||[]).filter((org)=>org.type!=='personal')
  const current=policy||{id:'policy-'+Date.now().toString(36),name:'',priority:100,status:'available',subjectType:'user',rules:[]}
  const ref=current.subjectType==='user'?('user:'+(current.userId||'')):('org:'+(current.departmentId||''))
  const subjects=[
    ...accounts.map((item)=>option('user:'+item.name,`用户 · ${item.name}`,ref)),
    ...orgs.map((org)=>option('org:'+org.id,`租户 · ${org.name}`,ref)),
  ]
  const ruleRow=(rule,index)=>`<div class="rule-row">
    ${select('ruleEffect','效果',option('allow','允许',rule.effect||'allow')+option('deny','拒绝',rule.effect||'allow'))}
    ${select('ruleCode','权限码',perms.map((item)=>option(item.code,`${item.name||item.code} · ${item.code}`,rule.permissionCode)).join(''))}
    <input type="hidden" name="ruleId" value="${escape(rule.id||'')}">
    ${button('移除','policy-remove-rule',`data-index="${index}"`,'danger')}
  </div>`
  dialog(policy?'编辑策略':'新建策略',`<form id="policy-form" data-id="${escape(current.id)}">
    <input type="hidden" name="id" value="${escape(current.id)}">
    <div class="form-grid">${field('name','名称',current.name,'text',true)}${select('priority','优先级',[10,50,100,200,500].map((value)=>option(value,String(value),current.priority??100)).join(''))}</div>
    <div class="form-grid">
      <label>主体类型<select name="subjectType">${option('user','用户',current.subjectType)}${option('org','客户租户',current.subjectType)}</select></label>
      <label>对象<select name="subjectRef">${subjects.join('')||option('','暂无可选对象','')}</select></label>
    </div>
    <div class="form-grid">${select('status','状态',option('available','生效中',current.status||'available')+option('disabled','已停用',current.status))}${field('remark','备注',current.remark)}</div>
    <h3>规则（按顺序匹配，首次命中生效）</h3>
    <div id="policy-rules">${(current.rules||[]).map((rule,index)=>ruleRow(rule,index)).join('')}</div>
    ${button('＋ 添加规则','policy-add-rule','','ghost')}
    <div class="actions"><button class="button primary">保存策略</button>${policy?button('删除','policy-delete',`data-id="${escape(policy.id)}"`,'danger'):''}${button('取消','close')}</div>
  </form>`)
}


// ---------- 目录选择器（项目路径，交互对齐 WorkBuddy） ----------

// 打开目录选择弹窗；target 是回填字段名，path 是起始目录（空则由后端给默认根）。
// 目录选择器复用同一个 <dialog>：若当前已有弹窗（如「本地研发任务」表单），
// 先把内容摘成 Fragment 暂存，选完/取消后原样挂回，避免表单内容丢失。
function stashDialogForDirPicker() {
  if (!modal.open) return null
  const head = modal.querySelector('.dialog-head h2')
  const body = modal.querySelector('.dialog-body')
  if (!body) return null
  const frag = document.createDocumentFragment()
  while (body.firstChild) {
    // 旧的角色 alert 不搬走：恢复时 dialog() 会重建一个隐藏的，避免出现两个。
    if (body.firstChild.matches?.('[role="alert"]')) {
      body.removeChild(body.firstChild)
      continue
    }
    frag.appendChild(body.firstChild)
  }
  return {title: head?.textContent || '', frag, wide: modal.classList.contains('dialog-wide')}
}

function restoreStashedDialog(stash) {
  if (!stash) return false
  dialog(stash.title, '', stash.wide)
  const body = modal.querySelector('.dialog-body')
  if (body) body.appendChild(stash.frag)
  return true
}

async function openDirPicker(target, path='') {
  const fieldName = target || 'projectDir'
  // 点进子目录会再次调用本函数：此时弹窗里是目录选择器自身，不能再 stash，
  // 否则会把真正的父表单（如研发任务表单）覆盖掉。只有首次打开才暂存父弹窗。
  const parent = dirPicker ? dirPicker.parent : stashDialogForDirPicker()
  dirPicker = {target: fieldName, path, listing: null, error: '', parent}
  await renderDirPicker()
}

async function renderDirPicker() {
  if (!dirPicker) return
  let listing = null
  let error = ''
  try {
    listing = await api('/local/browse?path='+encodeURIComponent(dirPicker.path||''))
  } catch (err) {
    error = err.message
  }
  if (!dirPicker) return
  dirPicker.listing = listing
  dirPicker.error = error
  if (listing?.path) dirPicker.path = listing.path
  const title = `选择项目目录 · ${dirPicker.target==='exportProjectDir'?'安装目录':'本地项目'}`
  const body = error
    ? `<div class="callout error">${escape(error)}</div><div class="actions">${button('重试','dir-refresh','','primary')}${button('取消','close','','ghost')}</div>`
    : dirPickerBody(listing || {})
  dialog(title, body, true)
}

function dirPickerBody(listing) {
  const path = listing.path || ''
  const roots = listing.roots || []
  const entries = listing.entries || []
  // 面包屑：从根目录逐级拆开，每一级都可点击跳转。
  const root = roots.find((item)=>path===item.path || path.startsWith(item.path+'/'))
  const crumbs = []
  if (root) {
    const rest = path.slice(root.path.length).split('/').filter(Boolean)
    crumbs.push({name: root.name || root.path, path: root.path})
    let acc = root.path
    for (const part of rest) {
      acc = acc + '/' + part
      crumbs.push({name: part, path: acc})
    }
  }
  const crumbHtml = crumbs.length
    ? `<nav class="dir-crumbs">${crumbs.map((crumb,index)=>`${index?'<span class="dir-sep">/</span>':''}<button type="button" class="dir-crumb ${index===crumbs.length-1?'current':''}" data-action="dir-open" data-id="${escape(crumb.path)}">${escape(crumb.name)}</button>`).join('')}</nav>`
    : `<nav class="dir-crumbs"><span class="dir-crumb current">${escape(path||'未选择')}</span></nav>`
  const rootsHtml = roots.length>1
    ? `<div class="dir-roots">${roots.map((item)=>`<button type="button" class="dir-root ${path===item.path||path.startsWith(item.path+'/')?'active':''}" data-action="dir-open" data-id="${escape(item.path)}">${ico('box',13)}${escape(item.name||item.path)}</button>`).join('')}</div>`
    : ''
  const rows = entries.length
    ? entries.map((entry)=>`<button type="button" class="dir-row" data-action="dir-open" data-id="${escape(entry.path)}">
        <span class="dir-row-icon">${ico(entry.git?'git-fork':'box',15)}</span>
        <span class="dir-row-name">${escape(entry.name)}</span>
        ${entry.git?'<span class="pill completed">Git</span>':''}
        <span class="dir-row-arrow">${ico('chevron-right',14)}</span>
      </button>`).join('')
    : `<p class="muted dir-empty">${listing.error?escape(listing.error):'该目录下没有子目录'}</p>`
  const gitHint = listing.git
    ? '<span class="pill completed">当前目录是 Git 项目，可选用</span>'
    : '<span class="pill completed">普通目录，可直接选用</span>'
  return `<div class="dir-picker">
    ${rootsHtml}
    <div class="dir-bar">${crumbHtml}${button('刷新','dir-refresh','','ghost')}</div>
    <div class="dir-list" role="listbox" aria-label="子目录">${rows}${listing.truncated?'<p class="muted dir-empty">目录过多，仅显示前 400 个</p>':''}</div>
    <div class="dir-foot">
      <div class="dir-current"><small>已选目录</small><code>${escape(path||'—')}</code>${gitHint}</div>
      <div class="actions">
        ${listing.parent?button('上一层','dir-open',`data-id="${escape(listing.parent)}"`,'ghost'):''}
        ${button('取消','dir-cancel','','ghost')}
        <button type="button" class="button primary" data-action="dir-choose" data-id="${escape(path)}" ${path?'':'disabled'}>选用此目录</button>
      </div>
    </div>
  </div>`
}

// 把选中的目录回填到触发选择器的输入框。
async function applyDirChoice(path) {
  const fieldName = dirPicker?.target || 'projectDir'
  const parent = dirPicker?.parent || null
  dirPicker = null
  // 工作区下拉存的是项目 ID：选目录后先登记成项目，再选中它。
  if (fieldName==='workspaceId') {
    const name = path.split('/').filter(Boolean).pop() || path
    try {
      const saved = await api('/local/projects','POST',{name,projectDir:path,testCommand:[],playwrightConfig:'',aliases:[]})
      localProjects = await api('/local/projects').catch(()=>localProjects)
      db.localWorkspaces = localProjects.map((item)=>({id:item.id,name:item.name,test:item.test,aliases:item.aliases}))
      // 先恢复被暂存的父弹窗，再回填下拉，保证表单还在。
      if (!restoreStashedDialog(parent)) {
        if (modal.open) modal.close()
        refreshContent()
      }
      const select = document.querySelector('[name="workspaceId"]')
      if (select) {
        if (![...select.options].some((item)=>item.value===saved.id)) select.appendChild(new Option(saved.name, saved.id))
        select.value = saved.id
        select.dispatchEvent(new Event('change',{bubbles:true}))
      }
      toast('已登记并选中项目：'+saved.name)
    } catch (error) {
      restoreStashedDialog(parent)
      toast(error.message,true)
    }
    return
  }
  if (parent) {
    restoreStashedDialog(parent)
  } else if (modal.open) {
    modal.close()
  }
  const input = document.querySelector(`[name="${fieldName}"]`)
  if (input) {
    input.value = path
    input.dispatchEvent(new Event('input',{bubbles:true}))
    input.dispatchEvent(new Event('change',{bubbles:true}))
  }
  if (fieldName==='projectDir') {
    // 项目名称留空时用目录名兜底，减少一次输入。
    const nameInput = document.querySelector('#local-project-form [name="name"]')
    if (nameInput && !nameInput.value.trim()) {
      const base = path.split('/').filter(Boolean).pop() || ''
      if (base) nameInput.value = base
    }
  }
  if (fieldName==='exportProjectDir') exportProjectDir = path
  toast('已选择目录：'+path)
}

function requestCanvasFit(force=false) {
  if (page!=='canvas' || !flowDraft?.nodes?.length) return
  // force 用于面板展开/收起：即使节点被手动摆过，也重新按当前可见宽度缩放。
  if (!force && flowDraft.nodes.some((node)=>node.position)) return
  requestAnimationFrame(()=>{ if (page==='canvas') layoutGraph('fit') })
}

// jumpTo 处理关联跳转：先按 target 打开目标页/弹窗，再按需带上上下文。
// 支持的 data 属性：
//   data-flow   工作流 ID → 直接进编排画布
//   data-issue  任务 ID → 打开任务详情
//   data-agent  Agent ID → 打开 Agent 配置
//   data-config 配置 ID（框架/执行器/环境/集成）→ 打开对应编辑弹窗
//   data-tab    目标页内的子标签（如 ai=providers / event-rule / channel）
function jumpTo(node) {
  const target=node.dataset.target||''
  const flowId=node.dataset.flow||''
  const issueId=node.dataset.issue||''
  const agentId=node.dataset.agent||''
  const configId=node.dataset.config||''
  const mcpId=node.dataset.mcp||''
  const runId=node.dataset.run||''
  const gateId=node.dataset.gate||''
  const tab=node.dataset.tab||''
  // 业务线下钻：卡片/任务上的业务线胶囊跳转时带上归属，落到目标页直接筛到该业务线。
  const group=node.dataset.group||''
  // 关掉当前弹窗：从弹窗里点跳转时，否则会盖住目标页面。
  if (modal?.open) modal.close()
  // 配置类页面共用一套「先跳页、再按 id 打开详情」的逻辑，避免每个分支重复。
  const openConfig=(kind,id)=>{
    navigate(kind)
    if (!id) return
    const item=db.configs?.[id]
    if (item) openConfigDialog(kind,item)
  }
  switch (target) {
    case 'work':
      // tab 让「通知渠道 → 渠道接入」这类跨页跳转直接落到目标子页签。
      if (group) work.group=group
      if (tab) work.tab=tab
      if (issueId) { navigate('work'); void openWorkIssue(issueId); return }
      navigate('work')
      return
    case 'templates':
      navigate('templates')
      return
    case 'canvas': {
      if (flowId && db.workflows?.[flowId]) openFlow(db.workflows[flowId])
      navigate('canvas')
      const nodeId=node.dataset.node
      if (page==='canvas' && nodeId && flowDraft?.nodes?.some((step)=>step.id===nodeId)) {
        selectedStep=nodeId
        inspectorOpen=true
        refreshContent(false)
      }
      return
    }
    case 'agent':
      navigate('agent')
      if (agentId) openAgentDialog(agentId)
      return
    case 'devices':
      navigate('devices')
      return
    case 'ai':
      if (tab) aiTab=tab
      navigate('ai')
      return
    case 'framework':
      openConfig('framework',configId)
      return
    case 'executor':
      openConfig('executor',configId)
      return
    case 'environment':
      openConfig('environment',configId)
      return
    case 'integration':
      openConfig('integration',configId)
      return
    case 'channel':
      navigate('channel')
      return
    case 'event-rule':
      navigate('event-rule')
      return
    // MCP 服务：可带 mcp 定位到具体连接，打开编辑弹窗。
    case 'mcp-server':
      navigate('mcp-server')
      if (mcpId && db.mcpServers?.[mcpId]) openMcpDialog(structuredClone(db.mcpServers[mcpId]))
      return
    case 'skills':
      navigate('skills')
      return
    case 'plugins':
      navigate('plugins')
      return
    // 闸门策略：可带 gate 直接打开某条闸门的编辑弹窗。
    case 'gates':
      navigate('gates')
      if (gateId) {
        const stored=db.GatePolicies||db.gatePolicies||{}
        const policy=stored[gateId]||{id:gateId}
        dialog('编辑闸门策略 · '+gateId.toUpperCase(),`<form id="gate-form"><input type="hidden" name="id" value="${escape(gateId)}"><div class="form-grid">${field('gate','闸门',policy.gate||gateId.toUpperCase())}${field('whenExpr','触发条件',policy.whenExpr)}${field('priority','优先级',policy.priority||'P0')}${field('approverRole','审批角色',policy.approverRole||'lead')}</div>${field('artifactRequired','必需产物（逗号分隔）',policy.artifactRequired)}<label class="check"><input type="checkbox" name="autoPassAllowed" ${policy.autoPassAllowed?'checked':''}>允许自动放行</label><div class="actions"><button class="button primary">保存策略</button>${button('取消','close')}</div></form>`)
      }
      return
    case 'permission':
      navigate('permission')
      return
    case 'policy':
      navigate('policy')
      return
    case 'orgs':
      navigate('orgs')
      return
    case 'approvals':
      navigate('approvals')
      return
    case 'metrics':
      if (group) { metricsGroup=group; localStorage.setItem('openiter-metrics-group',group) }
      navigate('metrics')
      return
    case 'reports':
      navigate('reports')
      return
    case 'releases':
      navigate('releases')
      return
    case 'drafts':
      navigate('drafts')
      return
    case 'export':
      navigate('export')
      return
    // 运行详情：运行抽屉挂在收件箱，历史链接统一落到这里并直接展开对应运行。
    // navigate 会重置抽屉状态，所以必须先跳页再打开。
    case 'run':
      if (!runId) { navigate('inbox'); return }
      selected=runId
      selectedStep=''
      navigate('inbox')
      runDrawerOpen=true
      refreshContent(false)
      watchRun()
      return
    case 'runs':
      navigate('work')
      return
    default:
      navigate(target||'home')
  }
}

function navigate(next) {
  next=String(next||'').replace(/^\/+/,'')
  // 运行监控已收进任务工作台，旧链接与书签统一落到工作台。
  if (next==='runs') next='work'
  // 审批待办已升级为收件箱：旧书签 #approvals 一律落到收件箱的审批 tab，
  // 无审批权限时收件箱自动只显示「待办」，不会出现空页。
  if (next==='approvals') {
    inboxView='approvals'
    next='inbox'
  }
  if (!pages[next]) next='home'
  if (!can(pagePerm[next])) {
    const hub=hubOf(next)?.[1]
    const fallback=hub?.base===next?hub.tabs.find(([tab])=>can(pagePerm[tab]))?.[0]:''
    if (fallback) next=fallback
    else {
      toast('没有访问「'+(pages[next]?.label||next)+'」的权限',true)
      // 落地页无权限时回落到指挥中心，避免停在「正在载入」的空白壳里。
      if (next!=='home') return navigate('home')
      return
    }
  }
  if (page!==next) { selectedStep=''; selectedConfig=''; inspectorOpen=false; chatSource?.close(); source?.close(); source=null; runDrawerOpen=false; if (page==='work') { stopWorkLiveWatch(); work.detail='' } }
  // 跳转页面时收起仍打开着的弹窗（模板详情、配置编辑等），避免遮住新页面。
  if (modal.open) modal.close()
  page=next
  if (location.hash!==`#${next}`) location.hash=next
  render()
  if (next==='export') loadExport()
  if (next==='work') void loadWork(true)
  // 概览的「今日战报/今日动态/复盘」依赖看板数据，进首页时补一次，避免统计恒为 0。
  if (next==='home' && can('work:view')) void loadWork()
  if (next==='home' && can('work:view') && runs().some((run)=>run.workIssueId && ['waiting_issue_review','running','waiting'].includes(run.status))) {
    const current=db
    void api('/bootstrap').then((fresh)=>{
      if (db===current && page==='home') {
        db.runs=fresh.runs
        refreshContent(false)
      }
    }).catch(()=>{})
  }
  if (next==='orca') void loadOrca()
  if (next==='devices') loadDevices()
  if (next==='canvas') requestCanvasFit()
  // 报告归档 / 效能洞察 / 收件箱都要按 workIssueId 反查任务名，
  // 必须先有工作台数据，否则关联列会全是「不可见」或直接不显示任务入口。
  if (['reports','metrics','approvals','inbox'].includes(next) && can('work:view')) void loadWork()
  watchRun()
}

// isApprovalSurface 判断当前是否停在「审批」表面：审批页、收件箱的审批 tab，
// 以及任务工作台的待我处理 tab 都复用同一套运行抽屉。
function isApprovalSurface() {
  return page==='approvals' || page==='inbox' || (page==='work' && work.tab==='inbox')
}

function activeRun() {
  return runDrawerOpen && isApprovalSurface() ? db.runs[selected] : undefined
}

// ---------- 工作区实时订阅 ----------
// 侧栏角标、收件箱、效能洞察以前都靠「进页面拉一次快照」，
// 后台跑完任务 / 别人提交审批 / Agent 失败时数字不会动。这里改成常驻 SSE：
// 后端任何一次写入都会推进版本号并推一份轻量摘要过来。
let pulseRefreshTimer

function applyPulse(next) {
  if (!next) return
  const previous = pulse.data
  pulse.loaded = true
  pulse.version = Number(next.version)||0
  pulse.data = {
    pendingApprovals: next.pendingApprovals||0,
    inboxUnread: next.inboxUnread||0,
    reviewIssues: next.reviewIssues||0,
    failedIssues: next.failedIssues||0,
    issues: next.issues||{},
    totalRuns: next.totalRuns||0,
    totalCost: next.totalCost||0,
  }
  // 只在角标数字真的变了才重绘侧栏：SSE 心跳与无关写入不触发 DOM 重建，
  // 否则用户正在输入的搜索框会被打断。
  const badgeChanged = ['pendingApprovals','inboxUnread','reviewIssues','failedIssues'].some((key)=>previous[key]!==pulse.data[key])
  if (badgeChanged) {
    document.querySelectorAll('.side-nav .nav-item').forEach((item)=>{
      const id = item.dataset.id
      const count = navBadgeCount(id)
      const node = item.querySelector('.nav-badge')
      if (!count) { node?.remove(); return }
      const text = count>99?'99+':String(count)
      if (node) { node.textContent = text; node.setAttribute('aria-label',`${count} 项待办`) }
      else {
        const badge=document.createElement('i')
        badge.className='nav-badge'
        badge.setAttribute('aria-label',`${count} 项待办`)
        badge.textContent=text
        item.querySelector('.nav-active-dot')?.before(badge) || item.append(badge)
      }
    })
  }
  const states=new Set([...Object.keys(previous.issues||{}),...Object.keys(pulse.data.issues)])
  const boardChanged=[...states].some((state)=>(previous.issues?.[state]||0)!==(pulse.data.issues[state]||0))
  if (page==='work' && (boardChanged || badgeChanged)) {
    clearTimeout(pulseRefreshTimer)
    pulseRefreshTimer=setTimeout(()=>{ if (page==='work') void refreshWorkOnPulse() },250)
  } else if (['home','inbox','approvals','metrics'].includes(page) && badgeChanged) {
    clearTimeout(pulseRefreshTimer)
    pulseRefreshTimer=setTimeout(()=>{ if (['home','inbox','approvals','metrics'].includes(page)) refreshContent(false) },400)
  }
}

function startPulse() {
  stopPulse()
  if (!db.user?.name) return
  // EventSource 不能带自定义头：演示模式下把身份放进查询参数（后端 demoUser 会读）。
  const stream = new EventSource(`/api/work/events${db.demo?`?demoRole=${encodeURIComponent(role)}`:''}`)
  pulse.source = stream
  stream.addEventListener('pulse',(event)=>{
    try { applyPulse(JSON.parse(event.data)) } catch { /* 半包数据丢弃，等下一帧 */ }
  })
  stream.onerror = ()=>{
    // EventSource 自带重连；这里只记录退避状态，避免浏览器在会话过期时疯狂重连。
    stream.close()
    pulse.source = null
    clearTimeout(pulse.retry)
    pulse.retry = setTimeout(startPulse,8000)
  }
}

function stopPulse() {
  clearTimeout(pulse.retry)
  pulse.retry = null
  pulse.source?.close()
  pulse.source = null
}

// watchRun 订阅单条运行的进展：后端 /api/runs/{id}/events 每 400ms 推一次 run，
// 终态（completed/failed/rejected 等）时由服务端主动关流。用它替代轮询，
// 运行详情抽屉里的步骤状态、审批按钮、产物链接才能实时刷新。
// 复用的模块级 source 保证同一时刻只有一条运行订阅，切运行/关抽屉会先断开上一条。
export function runEventStream(id) {
  return new EventSource(`/api/runs/${encodeURIComponent(id)}/events${db.demo?`?demoRole=${encodeURIComponent(role)}`:''}`)
}

function watchRun() {
  source?.close()
  source = null
  const run = activeRun()
  if (!run?.id || !['running','waiting'].includes(run.status)) return
  const stream = runEventStream(run.id)
  source = stream
  const user = db.user?.name
  stream.addEventListener('run',(event)=>{
    let updated
    try { updated = JSON.parse(event.data) } catch { return /* 半包数据丢弃，等下一帧 */ }
    if (!updated?.id || db.user?.name!==user) return
    db.runs[updated.id] = updated
    if (selected===updated.id && runDrawerOpen) refreshContent(false)
    if (stream === source && !['running','waiting'].includes(updated.status||'')) {
      stream.close()
      source = null
    }
  })
  stream.onerror = ()=>{
    // 终态时服务端会关流，EventSource 自动重连到此即止；用户/页面已切换则彻底断开。
    if (stream === source && db.user?.name===user && runDrawerOpen && selected===run.id) return
    stream.close()
    if (stream === source) source = null
  }
}

function openFlow(flow, draft=false) {
  flowDraft = structuredClone(flow)
  flowIsPreview = draft
  selectedStep = ''
  inspectorOpen = false
  linkFrom = ''
  graphScroll = [0,0]
  graphZoom = 1
  // 切换工作流时节点库业务线回到跟随当前工作流，避免残留上一次的显式选择看起来「不联动」。
  paletteTeam = ''
  try { localStorage.removeItem('openiter-palette-team') } catch {}
  // 切换工作流时结束旧的试运行，避免进度串到其他画布。
  trial.controller?.abort()
  trial.controller = null
  trial.busy = false
  trial.result = null
  trial.error = ''
  trial.setId = ''
}

function saveFlowDialog(runAfterSave=false) {
  applyNode($('#node-form'))
  if (!flowDraft.nodes.length) throw new Error('请先添加节点')
  refreshContent()
  const suffix = Date.now().toString(36)
  const id = `${flowDraft.id.slice(0,52)}-${suffix}`
  dialog(runAfterSave?'保存后启动':'保存工作流副本',`<form id="save-flow-form" data-run="${runAfterSave}">${field('name','工作流名称',flowDraft.name,'text',true)}<details><summary>工作流 ID</summary>${field('id','工作流 ID',id,'text',true)}</details><div class="actions"><button class="button primary">${runAfterSave?'保存并填写工作项':'保存副本'}</button>${button('取消','close')}</div></form>`)
}

// 顶部账号菜单在点击菜单项后立即收起，避免弹窗打开后菜单仍挂在下拉层。
function hideUserMenu() {
  const menu = $('#user-menu')
  if (menu) menu.hidden = true
  document.querySelector('[data-action="user-menu"]')?.setAttribute('aria-expanded','false')
}

function dialog(title,content,wide=false) {
  modal.classList.toggle('dialog-wide',Boolean(wide))
  // 弹窗结构固定为「标题栏 + 可滚动主体」，长内容只在主体内滚动，标题与关闭按钮始终可见。
  modal.innerHTML=`<div class="dialog-head"><h2>${title}</h2><button type="button" class="dialog-close" data-action="close" aria-label="关闭" title="关闭"><span aria-hidden="true">✕</span></button></div><div class="dialog-body"><p class="callout error" role="alert" hidden></p>${content}</div>`
  const body = modal.querySelector('.dialog-body')
  if (body) body.scrollTop = 0
  if (!modal.open) modal.showModal()
}

let confirmResolve
function settleConfirm(ok) {
  const resolve=confirmResolve
  confirmResolve=null
  resolve?.(ok)
}
function confirmDialog(message,title='请确认') {
  settleConfirm(false)
  return new Promise((resolve)=>{
    confirmResolve=resolve
    dialog(title,`<p class="confirm-message">${escape(message).replace(/\n/g,'<br>')}</p><div class="actions"><button type="button" class="button primary" data-action="confirm-yes">确定</button>${button('取消','confirm-no')}</div>`)
  })
}

// promptDialog 与 confirmDialog 同一套弹窗框架，返回用户输入；点取消/关闭/ESC 返回 null。
// 不依赖浏览器原生 prompt（原生弹窗样式与产品不一致，且在部分内嵌浏览器里会被拦截）。
let promptResolve
function settlePrompt(value) {
  const resolve=promptResolve
  promptResolve=null
  resolve?.(value)
}
function promptDialog(message,title='请输入',placeholder='') {
  settlePrompt(null)
  return new Promise((resolve)=>{
    promptResolve=resolve
    dialog(title,`<p class="confirm-message">${escape(message).replace(/\n/g,'<br>')}</p><textarea id="prompt-input" class="prompt-input" rows="3" placeholder="${escape(placeholder)}"></textarea><div class="actions prompt-actions"><button type="button" class="button primary" data-action="prompt-yes">确定</button>${button('取消','prompt-no')}</div>`)
    const input=$('#prompt-input')
    if (input) {
      input.focus()
      // 回车确定、Shift+Enter 换行，与对话输入框的键盘习惯一致。
      input.addEventListener('keydown',(event)=>{
        if (event.key==='Enter' && !event.shiftKey) { event.preventDefault(); modal.querySelector('[data-action="prompt-yes"]')?.click() }
      })
    }
  })
}

const localDevelopmentFlow = (type='requirement') => `local-development-${type==='bug'?'bug':'requirement'}`

function localDevelopmentButton() {
  return !db.demo && can('work:create') && db.workflows[localDevelopmentFlow()] ? button('本地研发任务','local-development','','primary') : ''
}

// 本地研发链路就绪提示：项目缺失或依赖缺失时给出可直接操作的入口。
function localReadyBanner() {
  if (db.demo || !can('work:create') || chat.group !== 'delivery') return ''
  const missing = localTools.filter((tool)=>tool.required && !tool.installed)
  if (!localProjects.length) {
    return `<div class="cw-local-note">还没有登记本机项目，OpenCode 无法在本机改代码。<button type="button" class="cw-local-link" data-action="navigate" data-id="devices">去研发机登记 →</button></div>`
  }
  if (missing.length) {
    return `<div class="cw-local-note warn">本机缺少 ${missing.map((tool)=>tool.name).join('、')}，本地研发任务会失败。<button type="button" class="cw-local-link" data-action="navigate" data-id="devices">去安装 →</button></div>`
  }
  return ''
}

const localWorkspaces = () => db.localWorkspaces || []

function workflowNeedsWorkspace(id, includeOptional=false) {
  const metadata=db.workflowProjects?.[id]
  const nodes=db.workflows?.[id]?.nodes||[]
  const localStage=nodes.some((node)=>['local:code','local:test'].includes(node.command))
  const openSpec=!db.demo&&nodes.some((node)=>(includeOptional||!node.optional)&&node.command?.startsWith('/opsx:'))
  return Boolean(id?.startsWith('local-development-')||localStage||openSpec||metadata?.required||(includeOptional&&metadata?.optional))
}

function suggestedWorkspace(text='') {
  const options=localWorkspaces()
  if (options.length===1) return options[0].id
  const description=String(text).toLowerCase()
  const matches=options.filter((workspace)=>[workspace.name,...(workspace.aliases||[])].some((word)=>{
    const alias=word.trim().toLowerCase()
    if (!alias) return false
    if (/^[a-z0-9_-]+$/.test(alias)) return description.split(/[^a-z0-9_-]+/).includes(alias)
    return description.includes(alias)
  }))
  return matches.length===1?matches[0].id:''
}

function workspacePicker(selected='', visible=true) {
  const options=localWorkspaces()
  const workspace=options.find((item)=>item.id===selected)
  const hint=workspace?.test || (options.length?'请选择要执行的项目':db.localWorkspaceError || '服务尚未配置可用的本地工作区')
  return `<div data-local-workspace ${visible?'':'hidden'}><label>本地工作区<select name="workspaceId" aria-describedby="local-workspace-test" ${visible?'required':'disabled'}>${option('','请选择工作区',selected)}${options.map((item)=>option(item.id,item.name,selected)).join('')}</select></label><div class="dir-picker-inline">${button('浏览选择目录…','dir-pick','data-dir-target="workspaceId"','ghost')}<small>还没登记项目时，可直接选目录并自动登记为工作区。</small></div><p class="muted" id="local-workspace-test">${label(hint)}</p></div>`
}

function updateWorkspaceHint(form) {
  const select=form.elements.workspaceId
  const workspace=localWorkspaces().find((item)=>item.id===select.value)
  form.querySelector('#local-workspace-test').textContent=workspace?.test || (localWorkspaces().length?'请选择要执行的项目':db.localWorkspaceError || '服务尚未配置可用的本地工作区')
}

function newRun(workflow='', intent={}, natural=true, workspaceId='') {
  const local = workflow.startsWith('local-development-')
  if (local && natural) {
    dialog('本地研发任务',`<form id="intent-form" data-local="true" ${workspaceId?'data-workspace-manual="true"':''}><p class="muted">OpenCode 在目标项目的独立工作区实施需求，随后执行项目测试并归档结果。</p>${field('text','要实现什么？',intent.description,'textarea',true)}${workspacePicker(workspaceId || suggestedWorkspace(intent.description))}<div class="actions"><button class="button primary">生成工作项</button>${button('取消','close')}</div></form>`)
    return
  }
  // 只列与识别类型匹配的工作流；没有匹配时回落到同类型的第一个，避免下拉为空。
  const available = Object.values(db.workflows).filter((w)=>w.framework!=='local-development').sort(sortName)
  const matched = available.filter((w)=>w.id===workflow || !intent.type || w.type===intent.type)
  const options = matched.length ? matched : available
  const environment = configList('environment').filter((c)=>!db.demo || c.id!=='prod')
  const chosen = workflow || options.find((w)=>w.type===(intent.type||'requirement'))?.id || options[0]?.id || ''
  const needsWorkspace=workflowNeedsWorkspace(chosen)
  // 验收标准不再必填：AI 没给就按描述自动生成，用户可改。
  const acceptance = intent.acceptance || defaultAcceptanceText(intent)
  const flowInfo = local
    ? 'OpenCode 改代码 → 自动化测试 → 归档结果'
    : (()=>{ const flow = db.workflows[chosen]; return flow ? `${flow.nodes.length} 个节点 · ${flow.nodes.filter((n)=>n.kind==='approval').length} 个审批点` : '' })()
  const flowName = db.workflows[chosen]?.name || chosen
  // 已识别过意图（来自工作台输入框 / 编排卡片）时，不再展示重复的自然语言表单。
  const needDescribe = natural && !intent.title && !intent.description
  dialog(local?'确认本地研发任务':'确认并启动开发',`${needDescribe?`<form id="intent-form">${field('text','自然语言需求','','textarea',true)}<div class="actions"><button class="button">提取 Intent</button></div></form>`:''}
  <form id="start-form">
  ${chatDeliver?`<div class="cw-deliver-brief"><b>来自 AI 助手讨论（${chatDeliver.answers} 位 Agent）</b>${escape(chatDeliver.brief)}</div>`:''}
  <div class="start-summary">
    <span class="pill ${intent.type==='bug'?'failed':'completed'}">${intent.type==='bug'?'识别为缺陷':'识别为需求'}</span>
    <span class="pill">${intent.priority||'P2'}</span>
    <small>${label(flowName)} · ${label(flowInfo)}</small>
  </div>
  ${workspacePicker(needsWorkspace?(workspaceId || suggestedWorkspace(intent.description)):'',needsWorkspace)}
  <div class="form-grid">${field('title','标题',intent.title,'text',true)}${field('source','来源单号',intent.source)}</div>
  <div class="form-grid">${field('description','需求或问题描述',intent.description,'textarea',true)}${field('acceptance','验收标准（可留空自动生成）',acceptance,'textarea')}</div>
  <div class="form-grid">${local?`<input type="hidden" name="workflow" value="${escape(chosen)}"><input type="hidden" name="environment" value="dev"><p class="muted">${label(flowInfo)}</p>`:`${select('workflow','工作流',options.map((w)=>option(w.id,flowOptionLabel(w),chosen)).join(''))}${select('environment','环境',environment.map((c)=>option(c.id,c.name,'dev')).join(''))}`}${select('priority','优先级',['P0','P1','P2','P3'].map((p)=>option(p,p,intent.priority || 'P2')).join(''))}</div>
  ${field('evidence','证据或复现说明',intent.evidence,'textarea')}
  ${local?'':'<label class="check"><input type="checkbox" name="includeOptional">运行可选阶段</label>'}
  ${runApprovalField(chosen)}
  <label class="check"><input type="checkbox" name="confirmed" required checked>我已核对以上信息</label><div class="actions"><button class="button primary" ${chosen?'':'disabled'}>${ico('rocket',14)} 启动开发</button>${button('取消','close')}</div>${chosen?'':'<p class="callout">没有可用工作流，请先在工作流页面保存编排。</p>'}</form>`)
  // 摘要已渲染进弹窗 DOM，清掉中间态，避免下次从其他入口发起时重复展示。
  chatDeliver = null
}

// 执行模式：与 AI 助手同款口径。默认逐步审批；只有管理员才能选「全权执行」。
function runApprovalField(workflowId='') {
  const isAdmin = ['admin','superadmin','owner'].includes(db.user?.role)
  const flow = db.workflows[workflowId] || null
  const approvals = flow ? flow.nodes.filter((node)=>node.kind==='approval').length : 0
  const hasMCP = flow?.nodes?.some((node)=>node.kind==='mcp')
  if (hasMCP) {
    return `<input type="hidden" name="approvalMode" value="manual"><p class="deliver-hint">${ico('shield',12)} 此流程含外部 MCP 操作，必须逐步人工审批；全权执行模式不可用于该流程。</p>`
  }
  if (!isAdmin) {
    // 非管理员不给选项，但仍显式下发 manual，避免后端收到空值产生歧义。
    return `<input type="hidden" name="approvalMode" value="manual">
      <p class="deliver-hint">${ico('shield',12)} 逐步审批：${approvals?`${approvals} 个审批节点会停下来等你确认`:'当前编排没有审批节点'}。全权执行需要管理员权限。</p>`
  }
  const current = runApprovalDefault === 'full_access' ? 'full_access' : 'manual'
  return `<div class="approval-mode-field">
    <label>执行模式<select name="approvalMode">
      ${option('manual','逐步审批（每个审批节点停下来等你确认）',current)}
      ${option('full_access','全权执行（审批节点自动放行，生产发布仍需确认）',current)}
    </select></label>
    <p class="deliver-hint">${ico('shield',12)} 全权执行会跳过 ${approvals} 个审批节点；生产环境的二次审批始终保留。</p>
  </div>`
}

// 群聊转开发任务：把讨论结论带进确认页，用户只需确认类型与编排。
async function openChatDeliverDialog() {
  if (!chatDeliver) return
  const brief = chatDeliver.brief
  let intent = {title:'', description:brief, type:'requirement', priority:'P2'}
  try {
    intent = await api('/intent','POST',{text:brief})
    // 识别不出标题时用最初那句提问兜底，保证标题不为空。
    if (!String(intent.title||'').trim()) intent.title = chatDeliver.question.slice(0,60)
    // 用完整讨论记录覆盖描述，保留协作组结论而不只是首句。
    intent.description = brief
  } catch (error) {
    toast('意图识别失败，已用讨论内容填充：'+error.message,true)
    intent.title = chatDeliver.question.slice(0,60)
  }
  newRun('', intent, false)
}

// 与后端 defaultAcceptance 同构：用户没写验收标准时给一条可执行的兜底。
function defaultAcceptanceText(intent) {
  const title = String(intent.title || intent.description || '').trim().slice(0,60)
  if (!title) return ''
  return intent.type==='bug'
    ? `问题不再复现，且相关用例通过：「${title}」`
    : `按描述完成实现，关键路径有自动化测试覆盖，且现有用例不回归：「${title}」`
}

const items = (value) => String(value || '').split(/[,，]/).map((entry)=>entry.trim()).filter(Boolean)

async function onSubmit(event) {
  const form = event.target
  const formID = form.getAttribute('id')
  if (!formID) return
  event.preventDefault()
  const input = Object.fromEntries(new FormData(form))
  const submitter = event.submitter
  if (submitter) submitter.disabled = true
  try {
    switch(formID) {
      case 'chat-feedback-form': {
        const content=String(input.content||'').trim()
        if (!content) { toast('请先填写反馈内容',true); break }
        const index=Number(form.dataset.index)
        await api(`/chat/sessions/${encodeURIComponent(chat.sessionId)}/messages/feedback`,'POST',{index,feedback:content})
        chat.messages[index].feedback=content
        modal.close()
        toast('反馈已提交')
        refreshChatTurn()
        break
      }
      case 'work-issue-form': await submitWorkIssue(form,event.submitter); break
      case 'work-execution-form': await submitWorkExecution(form); break
      case 'work-skill-form': await submitWorkSkill(form); break
      case 'work-auto-form': await submitWorkAutopilot(form); break
      case 'work-worktree-form': await submitWorkWorktree(form); break
      case 'work-squad-form': await submitWorkSquad(form); break
      case 'work-split-form': await submitWorkSplit(form); break
      case 'work-trigger-form': await submitWorkTrigger(form); break
      case 'work-reject-form': await submitWorkReject(form); break
      case 'work-clarify-form': await submitWorkClarify(form); break
      case 'orca-automation-form': await submitOrcaAutomation(form); break
      case 'orca-artifact-form': await submitOrcaArtifact(form); break
      case 'orca-element-form': await submitOrcaElement(form); break
      case 'orca-layout-form': await submitOrcaLayout(form); break
      case 'orca-review-form': await submitOrcaReview(form); break
      case 'orca-tool-form': await submitOrcaTool(form); break
      case 'work-comment-form': await submitWorkComment(form); break
      case 'login-form': {
        const errorNode=$('#login-error')
        if (errorNode) errorNode.hidden=true
        try {
          await api('/login','POST',{username:input.username,password:input.password})
          await boot()
        } catch (error) {
          if (errorNode) { errorNode.textContent=error.message; errorNode.hidden=false }
        }
        break
      }
      case 'password-form': {
        const oldPassword = String(input.oldPassword || '')
        const newPassword = String(input.newPassword || '')
        if (String(input.confirmPassword || '') !== newPassword) throw new Error('两次输入的新密码不一致')
        if (newPassword.length < 6) throw new Error('新密码至少 6 位')
        if (newPassword === oldPassword) throw new Error('新密码不能与当前密码相同')
        await api('/profile/password','POST',{oldPassword,newPassword})
        modal.close()
        toast('密码已修改，下次登录请使用新密码')
        break
      }
      case 'team-form': {
        const name=String(input.name||'').trim()
        if (!name) throw new Error('请填写业务线名称')
        if (allAgentTeams().some((team)=>team.name===name)) throw new Error('业务线已存在')
        const id='team-'+Date.now().toString(36)
        const saved=await api(`/configs/${encodeURIComponent(id)}`,'PUT',{id,kind:'agent-line',name,description:input.description||'自定义业务线',orgId:input.orgId||''})
        db.configs[id]=saved
        agentTeam=id
        localStorage.setItem('openiter-agent-team',agentTeam)
        modal.close(); refreshContent(); toast('业务线已创建')
        break
      }
      case 'team-capabilities-form': {
        const teamId=form.dataset.id
        const team=agentTeamInfo(teamId)
        const capabilities=[...form.querySelectorAll('[data-capability]')].map((row)=>({
          id:String(row.querySelector('[name=capId]')?.value||'').trim().toLowerCase(),
          name:String(row.querySelector('[name=capName]')?.value||'').trim(),
          description:String(row.querySelector('[name=capDescription]')?.value||'').trim(),
        })).filter((item)=>item.id||item.name)
        if (!capabilities.length) throw new Error('至少保留一个子能力')
        const seen=new Set()
        for (const capability of capabilities) {
          if (!/^[a-z0-9][a-z0-9-]{0,63}$/.test(capability.id)) throw new Error('子能力 ID 只能包含小写字母、数字和连字符')
          if (seen.has(capability.id)) throw new Error(`子能力 ID 重复：${capability.id}`)
          if (!capability.name) throw new Error(`请填写子能力 ${capability.id} 的名称`)
          seen.add(capability.id)
        }
        const existing=db.configs[teamId]
        const saved=await api(`/configs/${encodeURIComponent(teamId)}`,'PUT',{
          id:teamId,
          kind:existing?.kind || 'agent-line',
          name:team.name,
          description:team.description,
          orgId:existing?.orgId || '',
          capabilities,
        })
        db.configs[saved.id]=saved
        modal.close()
        refreshContent()
        toast('子能力已保存')
        break
      }
      case 'quick-start-form': {
        const text=String(input.text||'').trim()
        if (!text) break
        if (!can('work:create')) throw new Error('当前角色没有创建工作项的权限')
        const intent=await api('/intent','POST',{text})
        newRun('',intent,false)
        break
      }
      case 'deliver-with-form': {
        const text = String(input.text||'').trim()
        if (!text) break
        const workflowId = form.dataset.workflow
        const flow = db.workflows[workflowId]
        const intent = await api('/intent','POST',{text})
        // 用户明确选了这条编排，就尊重选择，不再按识别类型改写工作流。
        if (flow) intent.type = flow.type
        newRun(workflowId, intent, false)
        break
      }
      case 'deliver-form': {
        const text=String(input.text||'').trim()
        if (!text) break
        if (!can('work:create')) throw new Error('当前角色没有创建工作项的权限')
        const intent=await api('/intent','POST',{text})
        // 把工作台上选的执行模式带进确认页，避免用户要再选一次。
        runApprovalDefault = input.autoApprove ? 'full_access' : 'manual'
        // 勾了「在本机执行」且已登记项目时，直接走本地研发链路，省掉再选一次工作流。
        const wantLocal = Boolean(input.local) && localWorkspaces().length>0
        if (wantLocal) {
          newRun(localDevelopmentFlow(intent.type),intent,false,suggestedWorkspace(text))
        } else {
          newRun('',intent,false)
        }
        break
      }
      case 'intent-form': {
        const workflow = $('#start-form [name="workflow"]')?.value || ''
        const intent = await api('/intent','POST',{text:input.text})
        newRun(form.dataset.local || workflow.startsWith('local-development-') ? localDevelopmentFlow(intent.type) : workflow,intent,false,input.workspaceId)
        break
      }
      case 'trial-form': {
        trial.input = String(input.input||'').trim()
        trial.model = String(input.trialModel||'')
        const vars = parseTrialVariables(form.querySelector('[name="variables"]')?.value)
        trial.variables = vars
        const setId = String(input.setId||'')
        trial.setId = setId
        if (setId && trial.sets.find((item)=>item.id===setId)) {
          const set = trial.sets.find((item)=>item.id===setId)
          if (set.input) trial.input = set.input
          if (set.variables) trial.variables = set.variables
        }
        if (!trial.input) throw new Error('请填写试运行输入')
        await runTrial()
        break
      }
      case 'trial-set-form': {
        const saved = await api('/workflow-trial-sets','POST',{
          name:String(input.name||'').trim(),
          workflow:flowDraft?.id||'',
          input:String(input.input||''),
          variables:parseTrialVariables(input.variables),
        })
        trial.sets = [saved,...trial.sets.filter((item)=>item.id!==saved.id)]
        trial.setId = saved.id
        modal.close(); refreshContent(); toast('测试集已保存')
        break
      }
      case 'start-form': {
        const {workflow,environment,workspaceId,confirmed,includeOptional,approvalMode,...intent}=input
        intent.type=db.workflows[workflow]?.type
        const issueBody=[intent.description,intent.acceptance?`验收标准：${intent.acceptance}`:'',intent.evidence?`证据或复现说明：${intent.evidence}`:'',intent.source?`来源单号：${intent.source}`:''].filter(Boolean).join('\n\n')
        const issue=await api('/work/issues','POST',{title:intent.title,body:issueBody,priority:intent.priority||'P2',workspaceId,labels:[],executionMode:'workflow',workflowId:workflow,environment})
        let run
        try {
          run=await api('/runs','POST',{workflow,environment,workspaceId,workIssueId:issue.id,confirmed:Boolean(confirmed),includeOptional:Boolean(includeOptional),approvalMode:approvalMode||'manual',intent})
        } catch (error) {
          chatDeliver=null
          modal.close()
          toast(`任务已保留在看板，但运行未启动：${error.message}`,true)
          await loadWork(true)
          navigate('work')
          break
        }
        db.runs[run.id]=run
        selected=run.id
        selectedStep=''
        runView='pending'
        runDrawerOpen=false
        chatDeliver=null
        modal.close()
        await loadWork(true)
        navigate('work')
        toast(`任务已创建，工作流已启动：${issue.title}`)
        break
      }
      case 'global-search-form': {
        runGlobalSearch(String(input.term || ''))
        break
      }
      case 'audit-filter-form': {
        auditLog.q=String(input.q||'').trim()
        auditLog.action=String(input.action||'')
        auditLog.openRows.clear()
        auditLog.loaded=false
        await loadAudits()
        break
      }
      case 'audit-reset': {
        auditLog.q=''
        auditLog.action=''
        auditLog.openRows.clear()
        auditLog.loaded=false
        await loadAudits()
        break
      }
      case 'audit-toggle': {
        const index=Number(target.dataset.id)
        const row=document.querySelector(`[data-audit-row="${index}"]`)
        const traceRow=document.querySelector(`[data-audit-trace="${index}"]`)
        const open=!row?.classList.contains('open')
        if (open) auditLog.openRows.add(index)
        else auditLog.openRows.delete(index)
        row?.classList.toggle('open',open)
        traceRow?.classList.toggle('open',open)
        target.setAttribute('aria-expanded',String(open))
        target.textContent=open?'▾':'▸'
        break
      }
      // 顶栏搜索回车走表单提交（原生 search 输入在无表单时会丢事件），统一复用同一套搜索逻辑。
      case 'global-search-bar': {
        runGlobalSearch(input.query || '')
        break
      }
      case 'team-action-form': {
        await changeChatTeam(form.dataset.task,form.dataset.module,{action:form.dataset.kind,content:input.content})
        break
      }
      case 'pipeline-edit-form': {
        const stageId=form.dataset.stage
        const output=String(input.output||'')
        if (!output.trim()) throw new Error('文档内容不能为空')
        const task=chat.sessions.find((item)=>item.id===form.dataset.task)
        if (!task) break
        const result=await api('/chat/pipeline/stage','PUT',{sessionId:task.id,stageId,output})
        cwRememberSession({...task,pipeline:result.pipeline||task.pipeline})
        chat.pipelineEdit=null
        refreshChatTurn()
        toast('文档已保存，将作为下游阶段的输入')
        break
      }
      case 'chat-form': {
        if (chat.busy || chat.talking || currentChatExecution()) break
        if (chat.imagesLoading) { toast('图片还在读取中，请稍候',true); break }
        const question=String(input.question||'').trim()
        if (!question && !chat.images.length) { cwFocusComposer(); break }
        // 未安装的执行器先引导安装，避免发出去才失败（看板任务会话同样可能走执行器）。
        if (cwExecutorActive() && cwExecutor().available===false) {
          toast(`${cwExecutor().name} 尚未安装，请先点击旁边的「安装」`, true)
          break
        }
        // 本机 CLI 执行器需要在项目目录里运行：没选项目时先引导选择，避免发出去才失败。
        if (cwExecutorActive() && !chat.workspaceId) {
          toast(`请先在输入框下方选择本机项目，再交给 ${cwExecutor().name} 执行`, true)
          chat.menu='group'
          refreshContent()
          break
        }
        if (cwWorkIssueID()) {
          await sendChatTurn(question,false)
          break
        }
        // 本地研发任务：不走对话接口，直接落成本机研发任务。
        if (chat.mode==='local') {
          if (chat.images.length) { toast('本地研发任务暂不支持图片附件，请先移除图片',true); break }
          if (!localWorkspaces().length) {
            dialog('还没有可用的本机项目',`<p class="muted">本地研发任务需要先在「研发机」页登记一个项目目录，并确认 OpenCode 已就绪。</p><div class="actions">${button('去研发机登记','navigate','data-id="devices"','primary')}${button('关闭','close','','ghost')}</div>`)
            break
          }
          newRun(localDevelopmentFlow(),{description:question},true,chat.workspaceId)
          break
        }
        // 选了工作流就按它的顺序执行：先建任务再启动运行，进度在任务详情里看。
        if (chat.workflowId) {
          if (chat.images.length) { toast('按工作流执行暂不支持图片附件，请先移除图片',true); break }
          try {
            await cwLaunchWorkflow(question)
          } catch (error) {
            toast(error.message,true)
          }
          break
        }
        const task=chat.mode==='workflow'
        if (task && !cwAgents().length) { toast('该业务线还没有可用专家',true); break }
        await sendChatTurn(question,task)
        break
      }
      case 'integration-form': {
        const isChannel=form.dataset.kind==='channel'
        const value={...input,enabled:Boolean(input.enabled)}
        if (isChannel) value.events=items(value.events)
        else {
          value.type=db.workflows[value.workflowId]?.type
          value.autoDispatch=Boolean(input.autoDispatch)
        }
        const saved=await api(`/${isChannel?'channels':'event-rules'}/${encodeURIComponent(value.id)}`,'PUT',value)
        if (isChannel) db.channels[value.id]=saved; else db.eventRules[value.id]=saved
        selectedConfig=value.id
        if (modal?.open) modal.close()
        refreshContent(); toast('配置已保存')
        break
      }
      case 'framework-form': {
        const saved = await saveFrameworkForm(form)
        frameworkDraft = null
        modal.close()
        refreshContent()
        toast('框架已保存：'+saved.name)
        break
      }
      case 'fw-stage-form': {
        if (!frameworkDraft) throw new Error('框架草稿已失效，请重新打开')
        const index = Number(form.dataset.index)
        const stage = {id:String(input.id||'').trim(),name:String(input.name||'').trim(),kind:input.kind||'agent',agent:input.agent||'',command:input.command||'',optional:Boolean(input.optional)}
        if (!stage.id || !stage.name) throw new Error('请填写阶段 ID 与名称')
        if (stage.kind==='agent' && !stage.agent) throw new Error(`阶段「${stage.name}」需要选择执行 Agent（或把节点类型改成审批/门禁等）`)
        if (frameworkDraft.stages.some((item,i)=>i!==index && item.id===stage.id)) throw new Error('阶段 ID 重复：'+stage.id)
        if (index>=0) frameworkDraft.stages[index]=stage
        else frameworkDraft.stages.push(stage)
        frameworkDraft.text=JSON.stringify(frameworkDraft.stages,null,2)
        frameworkDraft.error=''
        renderFrameworkDialog(); toast('阶段已更新')
        break
      }
      case 'config-form': {
        const kind=form.dataset.kind
        const c = kind==='agent' ? agentPayload(form) : {...input,kind}
        if (kind==='framework') { c.stages=JSON.parse(c.stages); c.artifacts=items(c.artifacts) }
        db.configs[c.id]=await api(`/configs/${encodeURIComponent(c.id)}`,'PUT',c)
        selectedConfig=c.id
        if (kind==='agent') {
          agentTeam=agentTeamOf(c)
          localStorage.setItem('openiter-agent-team',agentTeam)
        }
        if (modal?.open) modal.close()
        refreshContent()
        toast('配置已保存')
        break
      }
      case 'invite-link-form': {
        const orgId=form.dataset.id||selectedConfig
        const invite=await api(`/organizations/${encodeURIComponent(orgId)}/invites`,'POST',{name:input.name||'',role:input.role||'member'})
        try { await copyText(invite.link) } catch {}
        await openInviteDialog(orgId)
        toast('邀请链接已生成，可直接发送')
        break
      }
      case 'invite-accept-form': {
        const errorNode=$('#login-error')
        if (errorNode) errorNode.hidden=true
        try {
          if (input.password!==input.confirm) throw new Error('两次输入的密码不一致')
          await api(`/invites/${encodeURIComponent(form.dataset.token)}/accept`,'POST',{name:input.name||'',password:input.password})
          location.hash=''
          await boot()
          toast('已加入，欢迎使用')
        } catch (error) {
          if (errorNode) { errorNode.textContent=error.message; errorNode.hidden=false } else { toast(error.message,true) }
        }
        break
      }
      case 'user-invite-form': {
        const orgId=form.dataset.id||selectedConfig
        const payload={name:input.name,password:input.password,role:input.role||'member',orgId}
        if (input.type) payload.type=input.type
        const created=await api('/users','POST',payload)
        await Promise.all([loadRoles(),loadTenants()])
        modal.close(); refreshContent(); toast('已邀请：'+created.name)
        break
      }
      case 'role-new-form': {
        const role=await api('/roles','POST',{name:input.name,description:input.description||''})
        await loadRoles()
        selectedConfig=role.id
        modal.close(); refreshContent(); toast('角色已创建')
        break
      }
      case 'org-form': {
        const id=form.dataset.id
        await api(`/organizations/${encodeURIComponent(id)}`,'PUT',{name:input.name,code:input.code,description:input.description,type:input.type,status:input.status,owner:input.owner})
        await loadTenants()
        if (modal?.open) modal.close()
        refreshContent(); toast('租户资料已保存')
        break
      }
      case 'org-new-form': {
        const org=await api('/organizations','POST',{name:input.name,code:input.code,type:input.type||'enterprise',owner:input.owner})
        selectedConfig=org.id
        await loadTenants(); modal.close(); refreshContent(); toast('组织已创建')
        break
      }
      case 'member-add-form': {
        const orgId=form.dataset.id||selectedConfig
        await api(`/organizations/${encodeURIComponent(orgId)}/members/${encodeURIComponent(input.userName)}`,'PUT',{role:input.role||'member'})
        form.closest('dialog')?.close()
        await loadTenants(); refreshContent(); toast('成员已加入')
        break
      }
      case 'node-form': {
        applyNode(form)
        refreshContent()
        toast('节点已更新')
        break
      }
      case 'add-form': {
        const name=input.name.trim()
        if (!name) throw new Error('请填写节点名称')
        // 与节点库一致：按当前业务线挑 Agent，不再固定绑研发的 analyst。
        const team=paletteTeamId()
        const agent=input.kind==='agent'
          ? (configList('agent').find((item)=>agentTeamOf(item)===team)?.id || configList('agent')[0]?.id)
          : undefined
        const config=agent?db.configs[agent]:null
        addGraphNode({name,kind:input.kind,agent,group:config?agentTeamOf(config):team,category:config?agentCapabilityOf(config):'',parent:input.parent})
        modal.close()
        refreshContent()
        $('.graph-node.chosen')?.scrollIntoView({block:'nearest',inline:'nearest'})
        break
      }
      case 'save-flow-form': {
        const draft={...flowDraft,id:input.id,name:input.name}
        if (db.workflows[draft.id]) throw new Error('工作流 ID 已存在，请更换 ID')
        const saved=await api(`/workflows/${encodeURIComponent(draft.id)}`,'PUT',draft)
        db.workflows[saved.id]=saved
        flowDraft=structuredClone(saved)
        flowIsPreview=false
        modal.close()
        refreshContent()
        toast('工作流副本已保存')
        if (form.dataset.run==='true') newRun(saved.id)
        break
      }
      case 'rerun-form': {
        const updated=await api(`/runs/${encodeURIComponent(form.dataset.id)}/rerun`,'POST',input)
        db.runs[updated.id]=updated;modal.close();refreshContent();watchRun();toast('已从节点重新运行');break
      }
      case 'batch-form': {
        const chosen=new FormData(form).getAll('runs')
        if (!chosen.length) throw new Error('请选择要处理的工作项')
        const result=await api('/runs/batch','POST',{runs:chosen,node:input.node,decision:input.decision,reason:input.reason})
        modal.close();await load();refreshContent();watchRun();toast(`已处理 ${result.updated} / ${chosen.length} 项`);break
      }
      case 'mcp-form': {
        const value={...input,tools:items(input.tools),readOnly:Boolean(input.readOnly),skipApproval:Boolean(input.skipApproval),enabled:Boolean(input.enabled)}
        const saved=await api(`/mcp-servers/${encodeURIComponent(value.id)}`,'PUT',value)
        db.mcpServers[value.id]=saved;selectedConfig=value.id;modal.close();refreshContent();toast('MCP 服务已保存');break
      }
      case 'gate-form': {
        const value={...input,id:input.id,gate:input.gate||input.id.toUpperCase(),autoPassAllowed:Boolean(input.autoPassAllowed)}
        const saved=await api(`/gate-policies/${encodeURIComponent(value.id)}`,'PUT',value)
        db.GatePolicies ||= {}
        db.GatePolicies[value.id]=saved
        modal.close(); refreshContent(); toast('闸门策略已保存'); break
      }
      case 'policy-form': {
        const rows=[...form.querySelectorAll('#policy-rules .rule-row')]
        const rules=rows.map((row)=>({
          id:row.querySelector('[name="ruleId"]')?.value||'',
          effect:row.querySelector('[name="ruleEffect"]')?.value||'allow',
          permissionCode:row.querySelector('[name="ruleCode"]')?.value||'',
        })).filter((rule)=>rule.permissionCode)
        if (!rules.length) throw new Error('请至少添加一条规则')
        const subject=String(input.subjectRef||'')
        const [kind,ref]=subject.split(':')
        const subjectType=input.subjectType||(kind==='org'?'org':'user')
        const value={id:input.id,name:input.name,subjectType,userId:subjectType==='user'?ref:'',departmentId:subjectType==='user'?'':ref,priority:Number(input.priority||100),status:input.status||'available',remark:input.remark,rules}
        const saved=await api(`/policies/${encodeURIComponent(value.id)}`,'PUT',value)
        const list=db.policies||[]
        const index=list.findIndex((item)=>item.id===saved.id)
        if (index>=0) list[index]=saved; else list.push(saved)
        db.policies=list
        selectedConfig=saved.id
        if (modal?.open) modal.close()
        refreshContent();toast('策略已保存，权限缓存已刷新');break
      }
      case 'permission-form': {
        const role=form.dataset.role
        const codes=[...form.querySelectorAll('input[name="codes"]:checked')].map((node)=>node.value)
        const before=(db.rolePerms[role]?.codes||[]).filter((code)=>code!=='*')
        const added=codes.filter((code)=>!before.includes(code))
        const removed=before.filter((code)=>!codes.includes(code))
        if (added.length || removed.length) {
          const nameOf=(code)=>Object.values(db.permissions||{}).find((item)=>item.code===code)?.name || code
          const body=`<p class="muted">将修改「${escape(label(roleNameById(role)))}」，影响 ${roleMemberCount(role)} 位成员。</p>
            ${added.length?`<p><b>新增 ${added.length} 项</b></p><ul class="plain-list">${added.map((code)=>`<li>${escape(nameOf(code))} <small>${escape(code)}</small></li>`).join('')}</ul>`:''}
            ${removed.length?`<p><b>移除 ${removed.length} 项</b></p><ul class="plain-list">${removed.map((code)=>`<li>${escape(nameOf(code))} <small>${escape(code)}</small></li>`).join('')}</ul>`:''}`
          settleConfirm(false)
          const confirmed=await new Promise((resolve)=>{
            confirmResolve=resolve
            dialog('确认保存权限',`${body}<div class="actions"><button type="button" class="button primary" data-action="confirm-yes">确定保存</button>${button('取消','confirm-no')}</div>`)
          })
          if (!confirmed) break
        }
        const saved=await api(`/permissions/${encodeURIComponent(role)}`,'PUT',{role,codes})
        db.rolePerms[role]=saved
        await loadRoles()
        refreshContent();toast('权限已保存');break
      }
      case 'save-template-form': {
        const saved=await api('/templates','POST',input)
        db.templates ||= {}
        db.templates[saved.id]=saved
        selectedTemplate=`template:${saved.id}`
        toast('模板已保存：'+saved.name)
        modal.close(); refreshContent(); break
      }
      case 'generate-ai-flow-form': {
        const result=await api('/workflow-generate','POST',input)
        openFlow(result.workflow,true)
        modal.close()
        refreshContent()
        requestCanvasFit()
        if (result.questions?.length) toast('草稿已生成，请补充：'+result.questions.join('；'))
        else toast('AI 工作流草稿已生成，请检查节点后保存')
        break
      }
      case 'generate-flow-form': {
        const {framework,type}=input
        // 非研发业务线没有对应框架，按子能力目录本地生成草稿，不走 /workflow-preview。
        const team = form.dataset.team || 'delivery'
        const flow = team==='delivery'
          ? await api('/workflow-preview','POST',{framework,type})
          : buildTeamFlowDraft(team, framework, type)
        openFlow(flow,true)
        modal.close()
        refreshContent()
        requestCanvasFit()
        break
      }
      case 'ai-account-form': {
        const draft=aiCurrentProviderDraft()
        draft.accounts.push({label:input.label||'账号 '+(draft.accounts.length+1),apiKey:input.apiKey,enabled:true,keyHint:escape((input.apiKey||'').slice(-4))})
        modal.close(); refreshContent(); break
      }
      case 'ai-accounts-import-form': {
        const draft=aiCurrentProviderDraft()
        const lines=String(input.keys||'').split(/\r?\n/).map((line)=>line.trim()).filter(Boolean)
        if (!lines.length) throw new Error('请至少填写一行密钥')
        for (const line of lines) {
          const split=line.indexOf(':')
          const label=split>0?line.slice(0,split).trim():'账号 '+(draft.accounts.length+1)
          const apiKey=(split>0?line.slice(split+1):line).trim()
          if (!apiKey) continue
          draft.accounts.push({label,apiKey,enabled:true,keyHint:escape(apiKey.slice(-4))})
        }
        openAIProviderDialog(aiProviderDraft,aiProviderDraft.code?'编辑账号接入':'新建账号接入')
        toast('已导入 '+lines.length+' 个账号，请保存接入'); break
      }
      case 'ai-provider-form': {
        const draft=aiProviderDraft||{}
        const accounts=(draft.accounts||[]).map((item,i)=>({label:input['account-label-'+i]||item.label||'',apiKey:input['account-key-'+i]||'',enabled:Boolean(input['account-enabled-'+i])}))
        const value={code:input.code,name:input.name,baseUrl:input.baseUrl,protocol:input.protocol,priority:Number(input.priority)||0,enabled:Boolean(input.enabled),description:input.description||'',apiKey:input.apiKey||'',accounts}
        const result=await api('/ai/providers','POST',value)
        Object.assign(ai,result); aiProviderDraft=undefined; selectedConfig=value.code
        modal.close(); refreshContent(); toast('账号接入已保存'); break
      }
      case 'ai-model-form': {
        const refs=new Map()
        for (const [key,value] of Object.entries(input)) {
          if (!key.startsWith('upstream-') && !key.startsWith('weight-')) continue
          const ref=key.slice(key.indexOf('-')+1)
          if (!refs.has(ref)) refs.set(ref,{ref})
          const item=refs.get(ref)
          if (key.startsWith('upstream-')) item.upstream=value
          else item.weight=Number(value)||1
        }
        const checked=[...form.querySelectorAll('[data-ai-ref]')].filter((node)=>node.checked).map((node)=>node.dataset.aiRef)
        const value={name:input.name,accounts:[...refs.values()].filter((item)=>checked.includes(item.ref)),setDefault:Boolean(input.setDefault),priceInput:Number(input.priceInput)||0,priceOutput:Number(input.priceOutput)||0}
        const result=await api('/ai/models','POST',value)
        Object.assign(ai,result); aiModelDraft=undefined; selectedConfig=value.name
        modal.close(); refreshContent(); toast('模型已保存'); break
      }
      case 'ai-assistant-form': {
        const draft=aiAssistantDraft||ai.assistant||{}
        const skills=(draft.skills||[]).map((skill,i)=>({...skill,name:input['skill-name-'+i]||skill.name,group:input['skill-group-'+i]||skill.group||'自定义',description:input['skill-desc-'+i]||'',content:input['skill-content-'+i]||'',enabled:Boolean(input['skill-enabled-'+i])}))
        // 工具开关是多选：用 getAll 收集勾选项，再取差集得到停用清单。
        const checkedTools=new Set(new FormData(form).getAll('tool-enabled').map(String))
        const disabledTools=(ai.assistantTools||[]).map((tool)=>tool.name).filter((name)=>!checkedTools.has(name))
        const value={systemPrompt:input.systemPrompt||'',promptExtra:input.promptExtra||'',maxSteps:Number(input.maxSteps)||6,approvalMode:input.approvalMode||'manual',skills,disabledTools}
        const result=await api('/ai/assistant','PUT',value)
        Object.assign(ai,result); aiAssistantDraft=undefined
        refreshContent(); toast(disabledTools.length?`助手设置已保存，已停用 ${disabledTools.length} 个工具`:'助手设置已保存'); break
      }
      case 'ai-route-form': {
        if (!aiRouteDraft) throw new Error('路由组草稿已失效，请重新打开')
        if (!(aiRouteDraft.models||[]).length) throw new Error('请至少添加一个成员模型')
        const value={id:aiRouteDraft.id||'',name:input.name,strategy:input.strategy,template:aiRouteDraft.template||'',models:aiRouteDraft.models,enabled:Boolean(input.enabled)}
        const result=await api('/ai/route-groups','POST',value)
        Object.assign(ai,result); aiRouteDraft=undefined; modal.close(); refreshContent(); toast('路由组已保存'); break
      }
      case 'ai-route-exclude-form': {
        const providers=new FormData(form).getAll('providers')
        const result=await api('/ai/route-settings','PUT',{...(ai.routeSettings||{}),excludeProviders:providers})
        Object.assign(ai,result); modal.close(); refreshContent(); toast('已保存排除供应商'); break
      }
      case 'ai-token-form': {
        const models=new FormData(form).getAll('models')
        const value={id:aiTokenDraft?.id||'',name:input.name,models,quota:Number(input.quota)||0,expiresAt:input.expiresAt||'',enabled:Boolean(input.enabled)}
        const result=await api('/ai/tokens','POST',value)
        ai.tokens=result.tokens||[]
        aiTokenDraft=undefined
        if (result.key) {
          aiTokenPlain=result.key
          dialog('令牌已创建',`<p class="muted">请立即复制并妥善保存，列表只显示掩码。</p><pre>${escape(result.key)}</pre><div class="actions">${button('复制密钥','ai-token-copy-key','','primary')}${button('关闭','close','','ghost')}</div>`)
        } else {
          modal.close()
        }
        refreshContent(); toast('令牌已保存'); break
      }
      case 'device-exec-form': {
        if (!String(input.deviceId||'').trim()) throw new Error('请先选择在线研发机')
        if (!String(input.command||'').trim()) throw new Error('请输入要执行的命令')
        const result=await api('/agent/exec','POST',{deviceId:input.deviceId,command:input.command,workDir:input.workDir,timeout:Number(input.timeout)||120000})
        deviceOutput=(result.output||'')+(result.error?`\n[错误] ${result.error}`:'')
        if (result.exitCode!==0) deviceOutput+=`\n[退出码] ${result.exitCode}`
        refreshContent()
        toast(result.exitCode===0?'命令执行完成':'命令已执行，存在错误',result.exitCode!==0)
        break
      }
      case 'local-project-form': {
        const projectDir=String(input.projectDir||'').trim()
        if (!projectDir) throw new Error('请填写项目绝对路径')
        const editing=form.dataset.id||''
        const saved=await api('/local/projects','POST',{
          ...(editing?{id:editing}:{}),
          name:String(input.name||'').trim(),
          projectDir,
          testCommand:String(input.testCommand||'').trim().split(/\s+/).filter(Boolean),
          playwrightConfig:String(input.playwrightConfig||'').trim(),
          aliases:items(input.aliases),
        })
        localProjects=await api('/local/projects').catch(()=>localProjects)
        db.localWorkspaces=localProjects.map((item)=>({id:item.id,name:item.name,test:item.test,aliases:item.aliases}))
        form.closest('dialog')?.close()
        refreshContent()
        toast(`${editing?'项目已更新':'项目已登记'}：${saved.name}`)
        break
      }
      case 'chat-group-form': {
        const projectDir=String(input.projectDir||'').trim()
        if (!projectDir) throw new Error('请选择项目目录')
        const known=localProjects.find((item)=>item.projectDir===projectDir && item.reachable)
        const project=known || await api('/local/projects','POST',{
          name:String(input.name||'').trim()||projectDir.split(/[\\/]/).filter(Boolean).pop(),
          projectDir,
          testCommand:String(input.testCommand||'').trim().split(/\s+/).filter(Boolean),
        })
        if (!known) localProjects=[...localProjects,{...project,reachable:true}]
        if (!localWorkspaces().some((item)=>item.id===project.id)) db.localWorkspaces=[...localWorkspaces(),project]
        chat.workspaceId=project.id
        cwRememberConfig('workspace', project.id)
        modal.close()
        refreshChatTurn()
        toast(`已选择项目：${project.name}，助手可直接读写该项目`)
        break
      }
      case 'decision-form': {
        const run=activeRun()
        const updated=await api(`/runs/${run.id}/${form.dataset.decision}`,'POST',input)
        db.runs[updated.id]=updated
        modal.close()
        if (page==='work') {
          runDrawerOpen=false
          toast(form.dataset.decision==='reject'?'已打回':'已提交处理结果')
        }
        refreshContent()
        watchRun()
        break
      }
    }
  } catch(error) { toast(error.message,true) }
  finally { if (submitter) submitter.disabled=false }
}

async function onClick(event) {
  // Agent 选项用 div 承载以避免与外层 label 嵌套；整行点击等同于勾选复选框。
  const agentOption=event.target.closest?.('.work-agent-option')
  if (agentOption && !event.target.closest('input')) {
    event.preventDefault()
    const input=agentOption.querySelector('input[name="agentIds"]')
    if (input) { input.checked=!input.checked; updateWorkIssueAssignment(input.form) }
    return
  }
  const target=event.target.closest('[data-action]')
  if (!target) return
  const {action,id}=target.dataset
  if ((chat.busy || chat.talking) && ['chat-new','chat-open','chat-delete'].includes(action)) {
    toast('当前会话正在处理消息或任务。')
    return
  }
  try {
    if (action==='work-channel-new') { openIntegrationDialog(null,true); return }
    if (action.startsWith('work-')) {
      if (action==='work-tab' && id!=='inbox' && runDrawerOpen) { runDrawerOpen=false; watchRun() }
      await workAction(action,target)
      return
    }
    if (action.startsWith('orca-')) {
      await orcaAction(action,target)
      return
    }
    switch(action) {
      case 'navigate': navigate(id); break
      // 关联跳转：jump-chip 统一入口，按 data-target 跳到目标页并可带上下文（工作流/Agent/任务/MCP/运行）。
      case 'jump': jumpTo(target); break
      case 'audit-refresh': {
        auditLog.loaded=false
        await loadAudits()
        toast('审计日志已刷新')
        break
      }
      case 'nav-toggle': {
        navCollapsed=!navCollapsed
        localStorage.setItem('openiter-nav-collapsed',navCollapsed?'1':'0')
        document.querySelector('.shell')?.classList.toggle('nav-collapsed',navCollapsed)
        const toggleLabel = navCollapsed?'展开侧栏':'收起侧栏'
        target.title=toggleLabel
        target.setAttribute('aria-label',toggleLabel)
        target.setAttribute('aria-expanded',String(!navCollapsed))
        break
      }
      case 'theme-toggle': {
        const menu=$('#theme-menu')
        if (!menu) break
        const open=menu.hidden
        menu.hidden=!open
        target.setAttribute('aria-expanded',String(open))
        break
      }
      case 'user-menu': {
        const menu=$('#user-menu')
        if (!menu) break
        const open=menu.hidden
        menu.hidden=!open
        target.setAttribute('aria-expanded',String(open))
        break
      }
      case 'team-new': {
        const orgField = db.user.type==='platform_admin' ? select('orgId','归属组织',orgOptions(db.user.orgId||'')) : ''
        dialog('新建业务线',`<form id="team-form">${field('name','业务线名称','','text',true)}${field('description','业务线说明','','textarea')}${orgField}<p class="muted">业务线用于按场景组织 Agent；创建后可继续添加 Agent 成员。</p><div class="actions"><button class="button primary">创建业务线</button>${button('取消','close')}</div></form>`)
        break
      }
      case 'team-capabilities': {
        openTeamCapabilities(id)
        break
      }
      case 'capability-add': {
        const rows=$('#team-capability-rows')
        if (!rows) break
        rows.insertAdjacentHTML('beforeend',capabilityEditorRow({},false))
        rows.lastElementChild?.querySelector('input')?.focus()
        break
      }
      case 'capability-remove': {
        target.closest('[data-capability]')?.remove()
        break
      }
      case 'home-team': {
        homeTeam=id
        localStorage.setItem('openiter-home-team',id)
        refreshContent()
        break
      }
      // 今日战报直达：数字点进去就是对应的看板/运行视图，不用过去再筛一次。
      case 'home-stat': {
        const team=target.dataset.team
        const workTab=target.dataset.work
        if (team) { agentTeam=team; selectedConfig=''; localStorage.setItem('openiter-agent-team',team) }
        if (workTab) {
          // 「今日任务/已完成/失败」落到看板；「成功率」落到用量视图看执行质量。
          work.tab=workTab==='usage'?'usage':'board'
          navigate('work')
          break
        }
        navigate(id)
        break
      }
      // 复盘：把今天的失败/打回/重试交给助手，直接产出改进项。
      case 'home-retro': {
        if (chat.busy || chat.talking) { toast('请等待当前会话完成',true); break }
        const dayStart=new Date(); dayStart.setHours(0,0,0,0)
        const dayEnd=new Date(dayStart); dayEnd.setDate(dayEnd.getDate()+1)
        const happenedToday=(value)=>{const at=new Date(value||'');return !Number.isNaN(at.getTime())&&at>=dayStart&&at<dayEnd}
        const failed=work.issues.filter((issue)=>issue.state!=='done' && issue.error && happenedToday(issue.updated))
        const rejected=work.issues.filter((issue)=>issue.review==='rejected' && happenedToday(issue.updated))
        const retried=work.issues.filter((issue)=>(issue.attempts||0)>1 && happenedToday(issue.updated))
        const failedRuns=runs().filter((run)=>['failed','rejected'].includes(run.status)&&happenedToday(run.updated))
        const lines=[
          failedRuns.length?`运行失败：${failedRuns.map((run)=>`「${run.intent.title}」`).join('、')}`:'',
          failed.length?`任务错误：${failed.map((issue)=>`「${issue.title}」(${issue.error||'未记录原因'})`).join('、')}`:'',
          rejected.length?`评审打回：${rejected.map((issue)=>`「${issue.title}」`).join('、')}`:'',
          retried.length?`今天有更新的多次尝试任务：${retried.map((issue)=>`「${issue.title}」累计尝试 ${issue.attempts} 次`).join('、')}`:'',
        ].filter(Boolean)
        Object.assign(chat,{tab:'chat',sessionId:'',messages:[],pendingWorkIssueID:'',sendError:'',lastQuestion:'',modelName:'',pipeline:null,pipelineStage:'',pipelineEdit:null,liveStage:null,images:[],quickOpen:false})
        chat.draft=lines.length
          ? `帮我复盘今天的工作：\n${lines.join('\n')}\n\n请给出根因分析、改进项（含负责人建议）和下次如何避免。`
          : '帮我复盘今天的工作，总结完成情况、风险与下一步建议。'
        navigate('chat')
        cwFocusComposer()
        break
      }
      case 'home-team-manage': {
        agentTeam=id
        localStorage.setItem('openiter-agent-team',id)
        navigate('agent'); selectedConfig=''; refreshContent()
        break
      }
      case 'home-team-new': {
        homeTeam=id; agentTeam=id
        localStorage.setItem('openiter-home-team',id)
        localStorage.setItem('openiter-agent-team',id)
        navigate('agent'); selectedConfig='new'; agentTab='basic'; refreshContent()
        break
      }
      case 'agent-team': {
        agentTeam=id
        localStorage.setItem('openiter-agent-team',id)
        selectedConfig=''
        refreshContent()
        break
      }
      case 'agent-team-more': showEmptyTeams=!showEmptyTeams; refreshContent(); break
      case 'metrics-group': {
        metricsGroup=id||'all'
        localStorage.setItem('openiter-metrics-group',metricsGroup)
        refreshContent()
        break
      }
      case 'profile-settings': {
        hideUserMenu()
        const user = db.user || {}
        dialog('个人设置', `<dl class="profile-list">
          <div><dt>用户名</dt><dd>${escape(user.name || '—')}</dd></div>
          <div><dt>角色</dt><dd>${escape(roleLabel(user.role) || user.role || '—')}</dd></div>
          <div><dt>身份</dt><dd>${escape(identities[user.type] || user.type || '—')}</dd></div>
          <div><dt>所属组织</dt><dd>${escape(user.orgId ? orgName(user.orgId) : '平台共享')}</dd></div>
          <div><dt>工作空间</dt><dd>${escape(user.space || '—')}</dd></div>
          <div><dt>最近登录</dt><dd>${date(user.lastLogin)}</dd></div>
        </dl><p class="muted">账号与权限由平台统一维护，如需调整请联系管理员。</p>
        <div class="actions"><button type="button" class="button primary" data-action="change-password">${ico('key',13)} 修改密码</button>${button('关闭','close')}</div>`)
        break
      }
      case 'change-password': {
        hideUserMenu()
        dialog('修改密码', `<form id="password-form">
          ${field('oldPassword','当前密码','','password',true)}
          ${field('newPassword','新密码','','password',true)}
          ${field('confirmPassword','确认新密码','','password',true)}
          <p class="muted">新密码至少 6 位。修改后当前登录仍然有效，下次登录请使用新密码；由部署配置（OPENITER_USERS）提供的账号重启服务后会恢复原密码。</p>
          <div class="actions"><button class="button primary">保存新密码</button>${button('取消','close')}</div>
        </form>`)
        break
      }
      case 'logout': {
        stopPulse()
        try { await api('/logout','POST',{}) } catch {}
        showLogin('已退出登录')
        break
      }
      case 'perm-inspect-open': openPermInspect(); break
      case 'perm-preview': permPreviewType = id===db.user.type ? '' : id; refreshContent(); break
      case 'perm-preview-exit': permPreviewType=''; refreshContent(); break
      case 'perm-reset': {
        const form=$('#permission-form')
        if (!form) break
        form.querySelectorAll('input[name="codes"]').forEach((node)=>{ node.checked = node.dataset.orig==='1' })
        updatePermDirty(form)
        break
      }
      case 'invite-link': {
        await openInviteDialog(selectedConfig)
        break
      }
      case 'invite-copy': {
        const link=target?.dataset?.link || ''
        if (link) { try { await copyText(link); toast('邀请链接已复制') } catch { toast('复制失败，请手动复制',true) } }
        break
      }
      case 'invite-revoke': {
        if (!(await confirmDialog('撤销后该链接立即失效，确认撤销？','撤销邀请'))) break
        await api(`/invites/${encodeURIComponent(id)}`,'DELETE')
        await openInviteDialog(selectedConfig)
        toast('邀请已撤销')
        break
      }
      case 'member-open': {
        const orgId=selectedConfig
        const account=(db.tenants?.users||[]).find((item)=>item.name===id)||{}
        const member=(db.tenants?.members||[]).find((item)=>item.orgId===orgId&&item.userName===id)||{}
        const codes=account.permissions||[]
        const sources=account.permissionSources||{}
        const tags=codes.includes('*')?'<span class="perm-tag strong">全部权限（通配符 *）</span>':codes.map((code)=>{
          const from=sources[code]||[]
          const cls=from.includes('identity')&&from.includes('role')?'both':(from[0]||'')
          return `<span class="perm-tag ${cls}">${label(code)}</span>`
        }).join('')||'<span class="muted">无任何权限</span>'
        dialog(`成员 · ${id}`,`<div class="member-detail">
          <div class="member-detail-head"><span class="member-detail-avatar">${escape(String(id).slice(0,1).toUpperCase())}</span><div><b>${label(id)}</b><small>${label(typeNames[account.type]||'岗位身份')} · ${label(roleNameById(account.role)||'—')}</small></div></div>
          <div class="member-detail-grid">
            <div><small>所属租户</small><b>${label(orgName(orgId))}</b></div>
            <div><small>租户角色</small><b>${label(roleNameById(member.role)||'—')}</b></div>
            <div><small>加入时间</small><b>${member.joined?date(member.joined):'—'}</b></div>
            <div><small>最近登录</small><b>${account.lastLogin?date(account.lastLogin):'尚未登录'}</b></div>
          </div>
          <h3>生效权限（${codes.includes('*')?'全部':codes.length} 项）</h3>
          ${codes.length?`<div class="perm-legend"><span class="perm-tag identity">身份</span><span class="perm-tag role">角色</span><span class="perm-tag policy">策略</span></div>`:''}
          <div class="perm-tags">${tags}</div>
        </div>`)
        break
      }
      case 'member-batch-role': {
        const names=selectedMemberNames()
        if (!names.length) break
        const role=$('#member-batch-role')?.value||'member'
        if (!(await confirmDialog(`把 ${names.length} 位成员的角色改为「${roleNameById(role)}」？`,'批量修改角色'))) break
        const result=await api(`/organizations/${encodeURIComponent(selectedConfig)}/members/batch`,'POST',{names,role})
        await Promise.all([loadRoles(),loadTenants()]); refreshContent(); toast(`已更新 ${result.changed} 位成员`)
        break
      }
      case 'member-batch-remove': {
        const names=selectedMemberNames()
        if (!names.length) break
        if (!(await confirmDialog(`把 ${names.length} 位成员移出该租户？`,'批量移出'))) break
        const result=await api(`/organizations/${encodeURIComponent(selectedConfig)}/members/batch`,'POST',{names,remove:true})
        await loadTenants(); refreshContent(); toast(`已移出 ${result.changed} 位成员`)
        break
      }
      case 'member-batch-clear': {
        document.querySelectorAll('[data-member-pick]').forEach((node)=>{ node.checked=false })
        const all=$('#member-all'); if (all) all.checked=false
        updateMemberBatch()
        break
      }
      case 'member-add': openMemberAddDialog(); break
      case 'user-invite': {
        const orgId=selectedConfig
        const org=db.tenants?.organizations?.find((item)=>item.id===orgId)
        dialog('邀请成员',`<form id="user-invite-form" data-id="${escape(orgId)}">
          <p class="muted">账号会立即加入「${escape(org?.name||orgId||'当前租户')}」，密码只存加盐哈希。</p>
          <div class="form-grid">${field('name','用户名','','text',true)}${field('password','初始密码','','password',true)}</div>
          <div class="form-grid"><label>角色<select name="role">${roleCatalog().map((role)=>option(role.id,role.name,role.id==='member'?'member':'')).join('')}</select></label>
          ${can('org:edit')||db.user.type==='platform_admin'?`<label>用户类型<select name="type">${option('enterprise_member','客户成员','enterprise_member')+option('enterprise_admin','客户管理员','')}</select></label>`:''}</div>
          <div class="actions"><button class="button primary">创建账号并加入</button>${button('取消','close')}</div>
        </form>`)
        break
      }
      case 'role-new': {
        dialog('新建角色',`<form id="role-new-form">${field('name','角色名称','','text',true)}${field('description','角色说明','','textarea')}<p class="muted">新角色默认没有任何权限，创建后在权限矩阵里勾选。</p><div class="actions"><button class="button primary">创建角色</button>${button('取消','close')}</div></form>`)
        break
      }
      case 'role-delete': {
        if (!(await confirmDialog(`删除角色「${roleNameById(id)}」？仅当该角色没有成员时可删除。`,'删除角色'))) break
        await api(`/roles/${encodeURIComponent(id)}`,'DELETE')
        selectedConfig=''
        await loadRoles(); refreshContent(); toast('角色已删除')
        break
      }
      case 'org-select': selectedConfig=id; memberQuery=''; refreshContent(); break
      case 'org-edit': {
        const org=(db.tenants?.organizations||[]).find((item)=>item.id===selectedConfig)
        if (!org) break
        const orgTypeNames=db.tenants?.orgTypeNames||{}
        const typeField=canCross && org.type!=='platform'
          ? select('type','租户类型',option('enterprise','客户租户',org.type)+option('personal','个人租户',org.type))
          : `<label>租户类型<input value="${escape(orgTypeNames[org.type]||org.type)}" readonly></label>`
        dialog('编辑租户资料',`<form id="org-form" data-id="${escape(org.id)}"><fieldset>
          <div class="form-grid">${field('name','租户名称',org.name,'text',true)}${field('code','租户编码',org.code)}</div>
          ${field('description','租户说明',org.description,'textarea')}
          <div class="form-grid">${typeField}${select('status','状态',option('active','正常',org.status)+option('disabled','停用',org.status))}</div>
          ${canCross?field('owner','租户负责人',org.owner):''}
          <div class="actions"><button class="button primary">保存租户</button>${button('取消','close')}${canCross&&org.type!=='platform'?button('删除租户','org-delete',`data-id="${escape(org.id)}"`,'danger'):''}</div>
        </fieldset></form>`)
        break
      }
      case 'org-new': {
        dialog('新建组织',`<form id="org-new-form">${field('name','组织名称','','text',true)}${field('code','组织编码')}${select('type','组织类型',option('enterprise','客户租户','enterprise')+option('personal','个人租户',''))}${field('owner','组织负责人（用户名）')}<p class="muted">客户租户之间数据隔离；个人租户只能访问对外发布的 Agent。</p><div class="actions"><button class="button primary">创建组织</button>${button('取消','close')}</div></form>`)
        break
      }
      case 'org-delete': {
        if (!(await confirmDialog('删除租户会同时清空成员关系，且要求租户下没有 Agent 与运行记录。确认删除？','删除租户'))) break
        await api(`/organizations/${encodeURIComponent(id)}`,'DELETE')
        selectedConfig=''
        await loadTenants()
        if (modal?.open) modal.close()
        refreshContent(); toast('租户已删除')
        break
      }
      case 'member-save': {
        const orgId=selectedConfig
        const roleSelect=[...document.querySelectorAll('select[data-member]')].find((node)=>node.dataset.member===id)
        const typeSelect=[...document.querySelectorAll('select[data-member-type]')].find((node)=>node.dataset.memberType===id)
        await api(`/organizations/${encodeURIComponent(orgId)}/members/${encodeURIComponent(id)}`,'PUT',{role:roleSelect?.value||'member'})
        if (typeSelect?.value) await api(`/users/${encodeURIComponent(id)}`,'PUT',{type:typeSelect.value,orgId})
        await Promise.all([loadRoles(),loadTenants()]); refreshContent(); toast('成员已更新')
        break
      }
      case 'member-remove': {
        if (!(await confirmDialog(`确认把 ${id} 移出该组织？`,'移出成员'))) break
        await api(`/organizations/${encodeURIComponent(selectedConfig)}/members/${encodeURIComponent(id)}`,'DELETE')
        await loadTenants(); refreshContent(); toast('成员已移出')
        break
      }
      case 'agent-team-new': {
        agentTeam=id
        localStorage.setItem('openiter-agent-team',id)
        agentTab='basic'
        openAgentDialog('new')
        break
      }
      case 'agent-new': agentTab='basic'; openAgentDialog('new'); break
      case 'agent-open': agentTab='basic'; openAgentDialog(id); break
      case 'agent-export': exportAgent=id; exportBundle=null; navigate('export'); break
      case 'theme-pick': {
        applyTheme(id)
        const menu=$('#theme-menu')
        if (menu) menu.hidden=true
        document.querySelector('[data-action="theme-toggle"]')?.setAttribute('aria-expanded','false')
        const dot=$('#theme-dot')
        if (dot) dot.className='theme-dot '+id
        document.querySelectorAll('.theme-option').forEach((option)=>option.classList.toggle('active',option.dataset.id===id))
        break
      }
      case 'mode-pick': {
        applyMode(id)
        document.querySelectorAll('.theme-mode button').forEach((button)=>button.classList.toggle('active',button.dataset.id===id))
        break
      }
      case 'scale-pick': {
        applyUiScale(id)
        document.querySelectorAll('.theme-scale button').forEach((button)=>button.classList.toggle('active',button.dataset.id===String(uiScale)))
        break
      }
      case 'locale-pick': {
        setLocale(id)
        const menu=$('#theme-menu')
        if (menu) menu.hidden=true
        document.querySelector('[data-action="theme-toggle"]')?.setAttribute('aria-expanded','false')
        break
      }
      case 'skills-install': {
        if (!skillCanInstall()) throw new Error('仅管理员可安装技能')
        const entry=skillLibrary.find((skill)=>skill.id===id)
        if (!entry) break
        const added=await installSkillEntries([entry])
        refreshContent(); toast(added?'已安装技能':'技能已存在'); break
      }
      case 'skills-remove': {
        if (!skillCanInstall()) throw new Error('仅管理员可卸载技能')
        await removeSkillEntries([{id}])
        refreshContent(); toast('已卸载技能'); break
      }
      case 'skills-toggle': {
        if (!skillCanInstall()) throw new Error('仅管理员可切换技能')
        const skills=assistantSkillList().map((skill)=>skill.id===id?{...skill,enabled:!skill.enabled}:skill)
        await saveAssistantSkills(skills); refreshContent(); break
      }
      case 'skills-group-install': {
        if (!skillCanInstall()) throw new Error('仅管理员可安装技能')
        const entries=skillLibrary.filter((entry)=>entry.group===id)
        const added=await installSkillEntries(entries)
        refreshContent(); toast(`已安装 ${added} 个技能`); break
      }
      case 'skills-group-toggle': {
        if (!skillCanInstall()) throw new Error('仅管理员可切换技能')
        const enabled=target.dataset.mode==='on'
        const skills=assistantSkillList().map((skill)=>(skill.group||'自定义')===id?{...skill,enabled}:skill)
        await saveAssistantSkills(skills); refreshContent(); toast(enabled?'已启用该组技能':'已停用该组技能'); break
      }
      case 'pack-install': {
        if (!skillCanInstall()) throw new Error('仅管理员可安装插件包')
        const pack=capabilityPacks.find((item)=>item.id===id)
        if (!pack) break
        const entries=pack.skills.map((skillId)=>skillLibrary.find((skill)=>skill.id===skillId)).filter(Boolean)
        const added=await installSkillEntries(entries)
        const missing=await enablePackMCP(pack)
        refreshContent()
        toast(`已安装 ${pack.name}${added?` · 新增 ${added} 个技能`:''}${missing.length?` · ${missing.length} 个 MCP 待配置`:''}`)
        break
      }
      case 'pack-uninstall': {
        if (!skillCanInstall()) throw new Error('仅管理员可卸载插件包')
        const pack=capabilityPacks.find((item)=>item.id===id)
        if (!pack) break
        const entries=pack.skills.map((skillId)=>skillLibrary.find((skill)=>skill.id===skillId)).filter(Boolean)
        await removeSkillEntries(entries)
        refreshContent(); toast('已卸载该包的技能，MCP 连接保留'); break
      }
      case 'pack-filter': packFilter=id; refreshContent(); break
      case 'quick-fill': {
        const input=$('#quick-start-form textarea')
        if (input) { input.value=id; input.focus(); input.dispatchEvent(new Event('input',{bubbles:true})) }
        break
      }
      case 'new':
        if (page==='canvas') {
          applyNode($('#node-form'))
          if (isFlowDraft()) {
            if (!can('template:edit')) throw new Error('请切换到已保存的工作流')
            saveFlowDialog(true)
            break
          }
        }
        newRun(id); break
      case 'close': modal.close(); break
      case 'confirm-yes': settleConfirm(true); modal.close(); break
      case 'confirm-no': modal.close(); break
      case 'prompt-yes': settlePrompt($('#prompt-input')?.value ?? ''); modal.close(); break
      case 'prompt-no': settlePrompt(null); modal.close(); break
      case 'template-open': openTemplateDialog(id); break
      case 'template-remove': {
        const key=String(id||'')
        const isTemplate=key.startsWith('template:')
        const targetId=isTemplate?key.slice('template:'.length):key
        const name=isTemplate?(db.templates?.[targetId]?.name||targetId):(db.workflows?.[targetId]?.name||targetId)
        if (!(await confirmDialog(`确认删除${isTemplate?'模板':'工作流'}「${name}」？删除后不可恢复。`,'删除'))) break
        await api(`/${isTemplate?'templates':'workflows'}/${encodeURIComponent(targetId)}`,'DELETE')
        if (isTemplate) delete db.templates[targetId]; else delete db.workflows[targetId]
        if (modal?.open) modal.close()
        refreshContent(); toast('已删除')
        break
      }
      case 'agent-tab': switchAgentTab(id); break
      case 'agent-workbench': navigate('chat'); break
      case 'local-development': {
        chat.taskMenu=false
        const workspaceId=String(target.dataset.workspace || (page==='chat'?chat.workspaceId:'') || '')
        if (!localWorkspaces().length) {
          dialog('还没有可用的本机项目',`<p class="muted">本地研发任务需要先在「研发机」页登记一个项目目录，并确认 OpenCode 已就绪。</p><div class="actions">${button('去研发机登记','navigate','data-id="devices"','primary')}${button('关闭','close','','ghost')}</div>`)
          break
        }
        newRun(localDevelopmentFlow(),{description:page==='chat'?chat.draft:''},true,workspaceId)
        break
      }
      case 'agent-publish': {
        const form=$('#config-form')
        if (!form) break
        const payload=agentPayload(form)
        if (!payload.id) throw new Error('请先保存智能体')
        payload.version=(payload.version||0)+1
        payload.publishedAt=new Date().toISOString()
        const saved=await api(`/configs/${encodeURIComponent(payload.id)}`,'PUT',payload)
        db.configs[payload.id]=saved
        selectedConfig=payload.id
        refreshContent()
        toast(`已发布 v${saved.version}`)
        break
      }
      case 'open-flow': openFlow(db.workflows[id]); navigate('canvas'); break
      case 'trial-toggle': {
        trial.open = !trial.open
        if (trial.open) await loadTrialSets()
        refreshContent()
        break
      }
      case 'trial-reset': trial.result=null; trial.error=''; refreshContent(); break
      case 'trial-save-set': {
        if (!trial.input.trim()) { toast('请先填写试运行输入',true); break }
        dialog('存为测试集',`<form id="trial-set-form"><div class="form-grid">${field('name','测试集名称',`${flowDraft?.name||'工作流'} · 用例`,'text',true)}</div><label>输入内容<textarea name="input" rows="4" required>${escape(trial.input)}</textarea></label><label>变量（每行 键=值）<textarea name="variables" rows="3">${escape(trialVariablesText())}</textarea></label><div class="actions"><button class="button primary">保存</button>${button('取消','close')}</div></form>`)
        break
      }
      case 'assistant-open-issue':
        if (can('work:view')) {
          runDrawerOpen=false
          work.tab='board'
          navigate('work')
          await openWorkIssue(id)
        }
        break
      // 从通知渠道卡片跳到对应的入站建单规则：落到「接入」页签并高亮这条规则。
      case 'work-open-trigger':
        if (can('work:view')) {
          work.tab='triggers'
          navigate('work')
          work.triggerHighlight=id
          refreshContent(false)
          requestAnimationFrame(()=>{
            const node=document.querySelector(`[data-trigger-id="${CSS.escape(id)}"]`)
            if (node) { node.scrollIntoView({block:'center',behavior:'smooth'}); node.classList.add('is-highlight') }
          })
        }
        break
      case 'assistant-open-run':
      case 'run': {
        let run=db.runs[id]
        if (action==='assistant-open-run' || !run) {
          try { run=await api(`/runs/${encodeURIComponent(id)}`); db.runs[run.id]=run } catch { /* 运行已不存在时仍回工作台 */ }
        }
        if (run?.workIssueId && can('work:view')) {
          work.tab='board'
          navigate('work')
          await openWorkIssue(run.workIssueId)
        } else {
          navigate('work')
        }
        break
      }
      case 'run-filter': runView=id; selectedStep=''; refreshContent(); watchRun(); break
      case 'inbox-filter':
        // 收件箱 tab：切到审批/历史时要补一次工作台数据（任务名靠它反查）。
        inboxView=id; selectedStep=''
        if (id!=='todo' && can('work:view')) void loadWork()
        refreshContent(false); watchRun(); break
      case 'inbox-review': {
        // 从收件箱直达任务评审：跳到工作台打开任务（看产出、用已有按钮通过或驳回），
        // 同时把这条提醒标记已读，避免处理完还留在待办里。
        const inboxId=target.dataset.inbox||''
        if (inboxId) { try { await api('/work/inbox/read','POST',{id:inboxId}) } catch { } }
        await loadWork(true)
        navigate('work')
        await openWorkIssue(id)
        toast('请确认执行结果后评审通过或驳回')
        break
      }
      case 'select-run':
        if (!isApprovalSurface() || !can('work:approve') || !db.runs[id]) break
        selected=id; selectedStep=target.dataset.node||''; runDrawerOpen=true; refreshContent(); watchRun(); break
      case 'run-drawer-close': runDrawerOpen=false; refreshContent(); watchRun(); break
      case 'node': {
        if (trial.open && trial.result) {
          const step = [...document.querySelectorAll('.trial-step')].find((item)=>item.dataset.id===id)
          if (step) {
            step.open = true
            step.scrollIntoView({block:'nearest'})
            break
          }
        }
        applyNode($('#node-form'))
        selectedStep=id
        inspectorOpen=true
        refreshContent()
        break
      }
      case 'step': selectedStep=id; runDrawerOpen=true; refreshContent(); break
      case 'blank-flow': {
        if ((isFlowDraft() || $('#node-form')?.dataset.edited) && !(await confirmDialog('放弃当前草稿并新建空白工作流？','新建空白工作流'))) break
        openFlow({id:'custom-flow',name:'自定义工作流',framework:flowDraft.framework,type:flowDraft.type,enabled:true,nodes:[]},true)
        // 新建的空草稿只在画布页可见，切到画布而不是停留在当前页重绘。
        navigate('canvas')
        break
      }
      case 'palette-add': addPaletteNode(target.dataset); break
      case 'graph-out': {
        applyNode($('#node-form'))
        linkFrom=linkFrom===id?'':id
        selectedStep=id
        inspectorOpen=true
        refreshContent()
        break
      }
      case 'graph-in':
        if (linkFrom) connectGraphNodes(linkFrom,id)
        else toast('请先选择上游节点的右侧连接点')
        break
      case 'graph-layout': {
        applyNode($('#node-form'))
        flowDraft.nodes.forEach((node)=>{delete node.position})
        graphScroll=[0,0]
        refreshContent()
        layoutGraph('fit')
        break
      }
      case 'graph-fit': applyNode($('#node-form')); refreshContent(); layoutGraph('fit'); break
      case 'graph-zoom-in': applyNode($('#node-form')); layoutGraph(0.15); break
      case 'graph-zoom-out': applyNode($('#node-form')); layoutGraph(-0.15); break
      case 'config': selectedConfig=id; refreshContent(); break
      case 'channel-new': openIntegrationDialog(); break
      case 'channel-open': openIntegrationDialog((page==='channel'?db.channels:db.eventRules)?.[id]); break
      case 'config-new': openConfigDialog(page,{kind:page}); break
      case 'config-new-cli-profile': openConfigDialog('framework',{kind:'framework',cliProfile:true}); break
      case 'config-edit': {
        const item=db.configs[id]
        if (item) openConfigDialog(target.dataset.kind||item.kind,item)
        break
      }
      case 'catalog-filter': catalogFilter=id; (listPaging.catalog ||= {page:1,size:10}).page=1; refreshContent(); break
      case 'mcp-filter': mcpFilter=id; (listPaging.mcp ||= {page:1,size:10}).page=1; refreshContent(); break
      case 'list-page': {
        const key=target.dataset.key
        const state=listPaging[key] ||= {page:1,size:10}
        state.page=Number(target.dataset.page)||1
        renderListRegion(key)
        break
      }
      case 'mcp-new': openMcpDialog({group:'研发工具',transport:'streamable-http',enabled:true,readOnly:false,tools:[]}); break
      case 'mcp-edit': {
        const server=db.mcpServers?.[id]
        if (server) openMcpDialog(structuredClone(server))
        break
      }
      case 'export-target': exportTarget=id; exportBundle=null; refreshContent(); await loadExport(); break
      case 'export-refresh': exportBundle=null; refreshContent(); await loadExport(); toast('配置预览已刷新'); break
      case 'export-cancel': {
        const job = exportQueue.find((item)=>item.id===id)
        const message = job?.status==='queued' ? '取消这次下发？' : '关闭此配置的自动恢复？设备上的文件将保留。'
        if (!(await confirmDialog(message))) break
        await api(`/export/queue/${encodeURIComponent(id)}`,'DELETE')
        await loadExport()
        break
      }
      case 'export-copy': {
        const file=exportBundle?.files?.[Number(target.dataset.index)]
        if (!file) break
        await copyText(file.content)
        toast('已复制 '+file.path)
        break
      }
      case 'export-copy-all': {
        const text=(exportBundle?.files||[]).map((file)=>`# ${file.path}\n${file.content}`).join('\n\n')
        if (!text) break
        await copyText(text)
        toast('已复制全部配置')
        break
      }
      case 'device-refresh': await loadDevices(); toast('研发机列表已刷新'); break
      case 'device-pick': exportDevice=id; refreshContent(); break
      case 'device-copy-install': await copyText('go run ./cmd/host-agent -server wss://平台地址/api/agent/connect -token 设备ID -user 账号 -password 密码'); toast('接入命令已复制'); break
      case 'device-open-export': navigate('export'); break
      case 'local-tool-install': {
        const name=String(id||'')
        if (!name) break
        toast(`正在安装 ${name}，请稍候…`)
        try {
          const result=await api('/local/tools/install','POST',{name})
          localToolOutput=result.output||''
        } catch(error) {
          localToolOutput=error.message
          throw error
        } finally {
          localTools=await api('/local/tools').catch(()=>localTools)
          refreshContent()
        }
        toast(`${name} 安装完成`)
        break
      }
      case 'local-tool-hint': {
        const tool=localTools.find((item)=>item.name===id)
        dialog(`${label(id)} 安装方式`,tool?.install?`<p class="muted">在服务所在机器执行：</p><pre>${escape(tool.install)}</pre><div class="actions">${button('复制命令','local-tool-copy',`data-id="${escape(tool.install)}"`,'primary')}${button('关闭','close','','ghost')}</div>`:`<p class="muted">${label(tool?.hint||'请手动安装后加入 PATH')}</p><div class="actions">${button('关闭','close','','ghost')}</div>`)
        break
      }
      case 'local-tool-copy': await copyText(String(id||'')); toast('安装命令已复制'); break
      case 'deliver-fill': {
        const textarea = $('#deliver-form [name="text"]')
        if (textarea) {
          textarea.value = id
          textarea.focus()
        }
        break
      }
      case 'deliver-with': {
        if (!can('work:create')) break
        const flow = db.workflows[id]
        if (!flow) { toast('该工作流已不存在',true); break }
        // 先只问「用这条编排做什么」，识别意图后再进确认页，避免两个表单叠在一起。
        const flowName = db.configs[flow.framework]?.name ? `${db.configs[flow.framework].name} / ${flow.name}` : flow.name
        dialog(`用「${flowName}」发起`, `<form id="deliver-with-form" data-workflow="${escape(id)}">
          <p class="muted">${flow.nodes.length} 个节点${flow.nodes.some((n)=>n.kind==='approval')?` · ${flow.nodes.filter((n)=>n.kind==='approval').length} 个审批点`:''}。描述你要完成的事，系统会据此填写标题与验收标准。</p>
          ${field('text','要做什么？','','textarea',true)}
          <div class="actions"><button class="button primary">下一步</button>${button('取消','close')}</div>
        </form>`)
        break
      }
      case 'dir-pick': {
        // 注意：外层已用 target 表示被点击的元素，这里不能同名声明，否则触发 TDZ 报错。
        const fieldName = target.dataset.dirTarget || 'projectDir'
        const current = document.querySelector(`[name="${fieldName}"]`)?.value?.trim() || ''
        await openDirPicker(fieldName, current)
        break
      }
      case 'dir-open': await openDirPicker(dirPicker?.target, id); break
      case 'dir-refresh': await renderDirPicker(); break
      case 'dir-choose': await applyDirChoice(id || dirPicker?.path || ''); break
      case 'dir-cancel': {
        // 取消只退出目录选择：若有被暂存的父弹窗（如研发任务表单）就还原它。
        const parent = dirPicker?.parent
        dirPicker = null
        if (!restoreStashedDialog(parent)) {
          if (modal.open) modal.close()
          refreshContent()
        }
        break
      }
      case 'local-project-new': openLocalProjectDialog(); break
      case 'local-project-edit': {
        const project=localProjects.find((item)=>item.id===id)
        if (project) openLocalProjectDialog(project)
        break
      }
      case 'local-project-delete': {
        if (!await confirmDialog('移除后不影响研发机上的实际目录，仅取消平台登记。')) break
        await api(`/local/projects/${encodeURIComponent(id)}`,'DELETE')
        localProjects=localProjects.filter((item)=>item.id!==id)
        db.localWorkspaces=localProjects.map((item)=>({id:item.id,name:item.name,test:item.test,aliases:item.aliases}))
        refreshContent()
        toast('项目已移除')
        break
      }
      case 'integration-local-install': await openIntegrationLocalInstall(); break
      case 'integration-browse-local': {
        const panel = target.closest('#integration-local-install')
        if (!panel) break
        const tool = panel.querySelector('[name="target"]').value
        const agent = panel.querySelector('[name="agent"]').value
        await installExportInBrowser(()=>api(exportURL('preview',tool,agent)))
        break
      }
      case 'export-browse-local':
      case 'export-install-local': await installExportInBrowser(); break
      case 'export-install':
      case 'export-dispatch': {
        const remote = action==='export-dispatch'
        const project = selectedExportProject()
        const deviceId = remote ? (project?.deviceId || exportDevice) : ''
        if (remote && !deviceId) throw new Error('请先在「研发机」页接入目标电脑，或把「安装到」改成「平台服务所在主机」')
        const targetId = exportTarget
        const scope = project ? 'project' : exportScope
        const projectDir = project ? project.projectDir : scope==='project' ? ($('[name="exportProjectDir"]')?.value || '').trim() : ''
        if (scope==='project' && !projectDir) throw new Error('请输入目标机器上的项目绝对路径')
        const files = (exportBundle?.files || []).filter((file)=>file.path!=='OPENITER-README.md').map((file)=>file.path)
        if (!files.length) break
        const location = remote ? exportDevices.find((item)=>item.id===deviceId)?.name || deviceId : '平台服务所在主机'
        const root = project ? `${project.name||project.id} · ${projectDir}` : projectDir || '用户目录'
        const protect = remote && scope==='project' && Boolean($('#export-protect')?.checked)
        const note = protect ? '\n文件被修改后，平台会自动恢复此次下发的内容。' : ''
        const installURL = exportURL(remote?'dispatch':'install',targetId)
        if (!(await confirmDialog(`${location} · ${root}\n\n${files.join('\n')}\n\n${exportAgent?'将写入所选智能体绑定的技能，并更新同名文件。':'将合并已有 MCP 配置并更新同名命令和技能。'}${note}`,remote?'下发配置':'安装配置'))) break
        const result=await api(installURL,'POST',{scope,projectDir,projectId:project?.id,...(remote?{deviceId,queueOffline:true,protect}:{})})
        if (remote && result.status) {
          toast('已提交下发，离线设备重连后会继续处理')
          await loadExport()
          break
        }
        const status = {created:'新增',updated:'更新',merged:'合并',unchanged:'无变化'}
        dialog('配置已写入',`<p>${label(location)} · ${label(result.root)}</p><ul class="plain-list">${result.files.map((file)=>`<li>${label(status[file.status] || file.status)} · <code>${label(file.path)}</code></li>`).join('')}</ul>${button('关闭','close')}`)
        break
      }
      case 'perm-group-all':
      case 'perm-group-none': {
        const form=$('#permission-form')
        if (!form) break
        form.querySelectorAll(`[name="codes"][data-group="${id}"]`).forEach((node)=>{ node.checked=action==='perm-group-all' })
        break
      }
      case 'gate-edit': {
        const stored=db.GatePolicies||db.gatePolicies||{}
        const p=stored[id]||{id}
        dialog('编辑闸门策略 · '+id.toUpperCase(),`<form id="gate-form"><input type="hidden" name="id" value="${escape(id)}"><div class="form-grid">${field('gate','闸门',p.gate||id.toUpperCase())}${field('whenExpr','触发条件',p.whenExpr)}${field('priority','优先级',p.priority||'P0')}${field('approverRole','审批角色',p.approverRole||'lead')}</div>${field('artifactRequired','必需产物（逗号分隔）',p.artifactRequired)}<label class="check"><input type="checkbox" name="autoPassAllowed" ${p.autoPassAllowed?'checked':''}>允许自动放行</label><div class="actions"><button class="button primary">保存策略</button>${button('取消','close')}</div></form>`)
        break
      }
      case 'policy-new': openPolicyDialog(); break
      case 'policy-open': openPolicyDialog((db.policies||[]).find((item)=>item.id===id)); break
      case 'policy-add-rule': {
        const container=$('#policy-rules')
        if (!container) break
        const index=container.children.length
        const perms=Object.values(db.permissions||{})
        container.insertAdjacentHTML('beforeend',`<div class="rule-row">${select('ruleEffect','效果',option('allow','允许','allow')+option('deny','拒绝','deny'))}${select('ruleCode','权限码',perms.map((p)=>option(p.code,`${p.name||p.code} · ${p.code}`)).join(''))}<input type="hidden" name="ruleId" value=""><button type="button" class="button danger" data-action="policy-remove-rule" data-index="${index}">移除</button></div>`)
        break
      }
      case 'policy-remove-rule': target.closest('.rule-row')?.remove(); break
      case 'policy-delete': {
        if (!(await confirmDialog('确认删除该策略？','删除策略'))) break
        await api(`/policies/${encodeURIComponent(id)}`,'DELETE')
        db.policies=db.policies.filter((p)=>p.id!==id)
        selectedConfig=''
        if (modal?.open) modal.close()
        refreshContent();toast('策略已删除');break
      }
      case 'open-agent': {
        const agent=db.configs[id]
        if (agent) {
          agentTeam=agentTeamOf(agent)
          localStorage.setItem('openiter-agent-team',agentTeam)
        }
        navigate('agent'); selectedConfig=id; refreshContent(); break
      }
      case 'fw-stage-add': frameworkStageDialog(-1); break
      case 'fw-stage-edit': frameworkStageDialog(Number(id)); break
      case 'fw-stage-del': {
        if (!frameworkSyncFromText()) { renderFrameworkDialog(); toast(frameworkDraft.error,true); break }
        frameworkDraft.stages.splice(Number(id),1)
        frameworkDraft.text=JSON.stringify(frameworkDraft.stages,null,2)
        renderFrameworkDialog(); toast('阶段已删除'); break
      }
      case 'fw-stage-up': {
        if (!frameworkSyncFromText()) { renderFrameworkDialog(); toast(frameworkDraft.error,true); break }
        const index=Number(id), list=frameworkDraft.stages
        if (index>0 && list[index]) { [list[index-1],list[index]]=[list[index],list[index-1]]; frameworkDraft.text=JSON.stringify(list,null,2) }
        renderFrameworkDialog(); break
      }
      case 'fw-stage-down': {
        if (!frameworkSyncFromText()) { renderFrameworkDialog(); toast(frameworkDraft.error,true); break }
        const index=Number(id), list=frameworkDraft.stages
        if (index<list.length-1) { [list[index+1],list[index]]=[list[index],list[index+1]]; frameworkDraft.text=JSON.stringify(list,null,2) }
        renderFrameworkDialog(); break
      }
      case 'fw-json-format': {
        if (!frameworkSyncFromText()) { renderFrameworkDialog(); toast(frameworkDraft.error,true); break }
        renderFrameworkDialog(); toast('已格式化 JSON'); break
      }
      case 'fw-json-validate': {
        if (!frameworkSyncFromText()) { renderFrameworkDialog(); toast(frameworkDraft.error,true); break }
        renderFrameworkDialog(); toast('JSON 校验通过 · '+frameworkDraft.stages.length+' 个阶段'); break
      }
      case 'fw-stage-cancel': renderFrameworkDialog(); break
      case 'fw-save-sync': {
        const saved = await saveFrameworkForm($('#framework-form'))
        frameworkDraft = null
        const result = await syncFrameworkFlows(saved.id)
        modal.close()
        refreshContent()
        toast(`框架已保存，工作流已同步（新建 ${result.created} · 更新 ${result.updated}）`)
        break
      }
      case 'fw-flow-preview': {
        const framework = frameworkDraft?.id || selectedConfig
        const flow = await api('/workflow-preview','POST',{framework,type:id})
        dialog('生成预览 · '+(id==='bug'?'缺陷流程':'需求流程'),`<div class="fw-preview">${flow.nodes.map((node,index)=>`<div class="fw-preview-step"><span>${String(index+1).padStart(2,'0')}</span><div><b>${label(node.name)}</b><small>${label(kinds[node.kind]||node.kind)}${node.agent?' · '+label(db.configs[node.agent]?.name||node.agent):''}${node.command?' · '+label(node.command):''}</small></div>${node.optional?'<span class="pill">可选</span>':''}</div>`).join('')}</div><div class="actions"><button class="button" data-action="close">关闭</button></div>`)
        break
      }
      case 'fw-flow-sync': {
        const framework = frameworkDraft?.id || selectedConfig
        const kind = id
        const name = kind==='bug'?'缺陷流程':'需求流程'
        if (!(await confirmDialog(`用当前框架阶段重新生成「${name}」？同名工作流的节点与依赖会被覆盖。`,'同步工作流'))) break
        const result = await syncFrameworkFlows(framework,kind)
        refreshContent()
        toast(`${name}已生成：新建 ${result.created} · 更新 ${result.updated}`)
        break
      }
      case 'fw-flow-open': openFlow(id); break
      case 'check-config': {
        const result=await api(`/configs/${encodeURIComponent(id)}/check`,'POST')
        // 内置执行器返回本机依赖清单：逐项展示，缺依赖时明确说缺什么。
        if (result?.checks?.length) {
          const rows=result.checks.map((check)=>`<div class="fw-preview-step"><span>${check.ok?'✓':'✕'}</span><div><b>${label(check.name)}</b><small>${label(check.hint||(check.ok?'已就绪':'未就绪'))}</small></div>${check.ok?'<span class="pill completed">通过</span>':'<span class="pill failed">缺失</span>'}</div>`).join('')
          dialog('本机依赖检查',`<div class="fw-preview">${rows}</div><div class="actions"><button class="button" data-action="close">关闭</button></div>`)
          break
        }
        toast('连通性测试通过')
        break
      }
      case 'refresh': await load(); render(); watchRun(); break
      case 'global-search': focusGlobalSearch(); break
      case 'global-search-clear': clearGlobalSearch(); break
      case 'ai-tab': aiTab=id; aiProviderDraft=undefined; aiModelDraft=undefined; aiAssistantDraft=undefined; aiTokenDraft=undefined; aiList.expanded.clear(); refreshContent(); break
      case 'ai-provider-new': openAIProviderDialog({code:'',name:'',baseUrl:'',protocol:'openai-chat',priority:10,enabled:true,description:'',apiKey:'',accounts:[]},'新建账号接入'); break
      case 'ai-provider-edit': {
        const found=(ai.providers||[]).find((item)=>item.code===id)
        if (found) openAIProviderDialog(structuredClone(found),'编辑账号接入 · '+found.name)
        break
      }
      case 'ai-provider-expand': if (aiList.expanded.has(id)) aiList.expanded.delete(id); else aiList.expanded.add(id); refreshContent(); break
      case 'ai-provider-delete': {
        if (!(await confirmDialog(`确认删除账号接入「${id}」？`,'删除账号接入'))) break
        await api('/ai/providers/delete','POST',{code:id}); await load(); aiProviderDraft=undefined; aiList.expanded.delete(id); modal.close(); refreshContent(); toast('账号接入已删除'); break
      }
      case 'ai-provider-test-batch': {
        const codes=[...document.querySelectorAll('.ai-row-check:checked')].map((node)=>node.value)
        if (!codes.length) { toast('请先勾选要检测的接入'); break }
        const results=[]
        for (const code of codes) {
          try { results.push(...(await api('/ai/providers/test','POST',{code})).map((item)=>({...item,provider:code}))) }
          catch(error) { results.push({provider:code,label:code,detail:error.message,success:false,latencyMs:0}) }
        }
        dialog('批量检测结果',`<div class="ai-check-list">${results.map((r)=>`<div class="ai-row"><span><b>${label(r.provider)} · ${label(r.label)}</b> <small>${label(r.ref)}</small><p class="${r.success?'':'muted'}">${label(r.detail)}</p></span><span class="pill ${r.success?'completed':'failed'}">${r.success?'正常':'失败'} · ${r.latencyMs}ms</span></div>`).join('')}</div><div class="actions"><button class="button" data-action="close">关闭</button></div>`)
        break
      }
      case 'ai-accounts-import': syncAIProviderDraft(); if (!aiProviderDraft) aiProviderDraft={code:'',name:'',baseUrl:'',protocol:'openai-chat',priority:10,enabled:true,description:'',apiKey:'',accounts:[]}; dialog('批量导入账号',`<form id="ai-accounts-import-form">${field('keys','每行一个账号，格式「标签:API Key」（也可只填 Key）','','textarea',true)}<div class="actions"><button class="button primary">导入到草稿</button>${button('取消','close')}</div></form>`); break
      case 'ai-provider-test': {
        const results=await api('/ai/providers/test','POST',{code:id})
        dialog('接入检测结果',`<div class="ai-check-list">${results.map((r)=>`<div class="ai-row"><span><b>${label(r.label)}</b> <small>${label(r.ref)}</small><p class="${r.success?'':'muted'}">${label(r.detail)}</p></span><span class="pill ${r.success?'completed':'failed'}">${r.success?'正常':'失败'} · ${r.latencyMs}ms</span></div>`).join('')}</div><div class="actions"><button class="button" data-action="close">关闭</button></div>`)
        break
      }
      case 'ai-account-add': { syncAIProviderDraft(); const draft=aiCurrentProviderDraft(); draft.accounts.push({label:'账号 '+(draft.accounts.length+1),apiKey:'',enabled:true}); openAIProviderDialog(draft,draft.code?'编辑账号接入':'新建账号接入'); break }
      case 'ai-account-toggle': { syncAIProviderDraft(); const draft=aiCurrentProviderDraft(); const account=draft.accounts[Number(id)]; if(account) account.enabled=account.enabled===false; openAIProviderDialog(draft,draft.code?'编辑账号接入':'新建账号接入'); break }
      case 'ai-account-remove': { syncAIProviderDraft(); const draft=aiCurrentProviderDraft(); draft.accounts.splice(Number(id),1); openAIProviderDialog(draft,draft.code?'编辑账号接入':'新建账号接入'); break }
      case 'ai-model-new': openAIModelDialog({name:'',default:false,accounts:[]},'新建模型'); break
      case 'ai-model-edit': {
        const found=(ai.models||[]).find((item)=>item.name===id)
        if (found) openAIModelDialog(structuredClone(found),'编辑模型 · '+found.name)
        break
      }
      case 'ai-model-delete': {
        if (!(await confirmDialog(`确认删除模型「${id}」？`,'删除模型'))) break
        await api('/ai/models/delete','POST',{name:id}); await load(); aiModelDraft=undefined; refreshContent(); toast('模型已删除'); break
      }
      case 'ai-model-test': { const result=await api('/ai/models/test','POST',{name:id}); dialog('连通性测试',`<p>${result.success?'测试通过':'测试失败'}</p><p class="muted">账号 ${label(result.account||'')} · 耗时 ${result.latencyMs||0} ms</p><pre>${escape(result.detail||'')}</pre><div class="actions"><button class="button" data-action="close">关闭</button></div>`); break }
      case 'ai-route-new': openAIRouteDialog({name:'',strategy:'failover',models:[],enabled:true},'新建路由组'); break
      case 'ai-route-template-edit': {
        const template=aiRouteTemplate(id)
        if (!template) break
        openAIRouteDialog({name:aiRouteUniqueName(template.name),strategy:template.strategy,template:template.id,models:[...(template.suggested||[])],enabled:true},'新建路由组 · '+template.name)
        break
      }
      case 'ai-route-from-template': {
        const template=aiRouteTemplate(id)
        if (!template) break
        if (!(template.suggested||[]).length) { toast('请先在「模型绑定」添加对外模型',true); break }
        const result=await api('/ai/route-groups','POST',{name:aiRouteUniqueName(template.name),strategy:template.strategy,template:template.id,models:[...(template.suggested||[])],enabled:true})
        Object.assign(ai,result); refreshContent(); toast('路由组已添加：'+template.name); break
      }
      case 'ai-route-edit': {
        const group=(ai.routeGroups||[]).find((item)=>item.id===id)
        if (group) openAIRouteDialog(structuredClone(group),'编辑路由组 · '+group.name)
        break
      }
      case 'ai-route-delete': {
        if (!(await confirmDialog('删除后该路由组名称不能再当 model 调用。确认删除？','删除路由组'))) break
        Object.assign(ai,await api('/ai/route-groups/delete','POST',{id})); refreshContent(); toast('路由组已删除'); break
      }
      case 'ai-route-add': {
        if (!aiRouteDraft) break
        if (!(aiRouteDraft.models||[]).includes(id)) aiRouteDraft.models=[...(aiRouteDraft.models||[]),id]
        openAIRouteDialog(aiRouteDraft,aiRouteDraft.id?'编辑路由组':'新建路由组'); break
      }
      case 'ai-route-remove': {
        aiRouteDraft?.models?.splice(Number(id),1)
        openAIRouteDialog(aiRouteDraft,aiRouteDraft?.id?'编辑路由组':'新建路由组'); break
      }
      case 'ai-route-up': {
        const index=Number(id), models=aiRouteDraft?.models||[]
        if (index>0 && models[index]) { [models[index-1],models[index]]=[models[index],models[index-1]] }
        openAIRouteDialog(aiRouteDraft,aiRouteDraft?.id?'编辑路由组':'新建路由组'); break
      }
      case 'ai-route-down': {
        const index=Number(id), models=aiRouteDraft?.models||[]
        if (index<models.length-1) { [models[index+1],models[index]]=[models[index],models[index+1]] }
        openAIRouteDialog(aiRouteDraft,aiRouteDraft?.id?'编辑路由组':'新建路由组'); break
      }
      case 'ai-route-toggle': await saveRouteSettings({autoCreate:!(ai.routeSettings?.autoCreate)}); break
      case 'ai-route-setting': {
        const [key,value]=String(id).split(':')
        if (key) await saveRouteSettings({[key]:value})
        break
      }
      case 'ai-route-custom-name': await saveRouteSettings({customName:$('#route-custom-name')?.value||''}); break
      case 'ai-route-exclude': {
        const excluded=new Set((ai.routeSettings?.excludeProviders||[]).map((code)=>code.toLowerCase()))
        dialog('排除供应商',`<form id="ai-route-exclude-form"><p class="muted">被排除的供应商不参与任何路由组的候选链。</p><div class="ai-model-picks">${(ai.providers||[]).map((provider)=>`<label class="check"><input type="checkbox" name="providers" value="${escape(provider.code)}" ${excluded.has(provider.code.toLowerCase())?'checked':''}> ${label(provider.name)}</label>`).join('')||'<p class="muted">暂无账号接入</p>'}</div><div class="actions"><button class="button primary">保存</button>${button('取消','close','','ghost')}</div></form>`)
        break
      }
      case 'ai-token-new': openAITokenDialog({name:'',models:[],quota:0,expiresAt:'',enabled:true},'新建调用令牌'); break
      case 'ai-token-edit': {
        const found=(ai.tokens||[]).find((item)=>item.id===id)
        if (found) openAITokenDialog(structuredClone(found),'编辑令牌 · '+found.name)
        break
      }
      case 'ai-token-delete': {
        if (!(await confirmDialog(`确认删除令牌「${id}」？已产生的用量明细会保留。`,'删除令牌'))) break
        ai.tokens=await api('/ai/tokens/delete','POST',{id}); refreshContent(); toast('令牌已删除'); break
      }
      case 'ai-token-copy': {
        const found=(ai.tokens||[]).find((item)=>item.id===id)
        if (!found?.key) { toast('该令牌没有可复制的密钥'); break }
        await copyText(found.key); toast('已复制令牌'); break
      }
      case 'ai-token-copy-key': if (aiTokenPlain) { await copyText(aiTokenPlain); toast('已复制令牌') } break
      case 'ai-usage-range': {
        aiUsageRange=id
        try { ai.usage=await api('/ai/usage?range='+id) } catch { ai.usage=null }
        refreshContent(); break
      }
      case 'ai-skill-add': aiCurrentAssistantDraft().skills.push({id:'skill-'+Date.now(),name:'',description:'',content:'',enabled:true}); refreshContent(); break
      case 'ai-skill-remove': aiCurrentAssistantDraft().skills.splice(Number(id),1); refreshContent(); break
      case 'chat-team-start': {
        chat.teamStarting=true
        chat.sendError=''
        refreshContent()
        cwFocusComposer()
        break
      }
      case 'chat-team-module': {
        const task=currentTeamTask()
        if (task) renderTeamModule(task,id)
        break
      }
      case 'chat-team-change': {
        await changeChatTeam(target.dataset.task,target.dataset.module,{action:id,planId:target.dataset.plan,content:target.dataset.path})
        break
      }
      case 'chat-new': {
        // 开新会话前先把当前会话的设置存回去，再按草稿设置初始化，
        // 避免新会话沿用上一个会话的模型/执行器/项目等，做到每个会话设置独立。
        if (chat.sessionId) cwSaveSessionConfig(chat.sessionId)
        chat.tab='chat'; chat.teamStarting=false; chat.teamTask=''; chat.sessionId=''; chat.pendingWorkIssueID=''; chat.messages=[]; chat.sendError=''; chat.lastQuestion=''; chat.modelName=''; chat.quickOpen=false; chat.expertOpen=false; chat.skillsOpen=false; chat.taskMenu=false; chat.skills=new Set(); chat.draft=''; chat.pipeline=null; chat.pipelineStage=''; chat.pipelineEdit=null; chat.liveStage=null
        cwApplySessionConfig(cwReadSessionConfig(''))
        refreshContent(); break
      }
      // 失败消息上的「重新提问」：取当前会话最后一条用户消息重发。
      // 之前这个按钮没有任何处理分支，点了完全没反应（前端唯一的孤儿 action）。
      case 'chat-retry': {
        const lastUser=[...(chat.messages||[])].reverse().find((item)=>item.role==='user')
        const question=String(lastUser?.content||chat.lastQuestion||'').trim()
        if (!question) { toast('没有可重试的提问',true); break }
        if (chat.talking||chat.busy) { toast('当前还在处理中，请稍候',true); break }
        // 去掉末尾的错误气泡，避免重试后出现两条错误。
        const tail=(chat.messages||[]).length
        while (chat.messages.length && ['error','notice'].includes(chat.messages[chat.messages.length-1].role)) chat.messages.pop()
        if (tail===chat.messages.length) { /* 没有可清理的错误气泡 */ }
        await sendChatTurn(question)
        break
      }
      case 'chat-execution-stop': {
        const job=chatExecutions.get(id)
        if (!job || job.stopping) break
        job.stopping=true
        refreshChatExecution()
        try {
          await api(`/chat/executions/${encodeURIComponent(id)}/stop`,'POST')
        } catch (error) {
          job.stopping=false
          refreshChatExecution()
          throw error
        }
        break
      }
      case 'chat-stop': chat.controller?.abort(); refreshChatTurn(); break
      case 'chat-quick-toggle': {
        chat.quickOpen=!chat.quickOpen
        chat.expertOpen=false
        chat.skillsOpen=false
        chat.menu=''
        chat.taskMenu=false
        refreshContent()
        if (!chat.quickOpen) cwFocusComposer()
        break
      }
      // 输入区三个弹层（＋ / 分组 / 权限）共用一套开关：同时只开一个。
      case 'chat-menu-toggle': {
        chat.menu = chat.menu===id ? '' : id
        // 打开任一弹层都收起其它独立菜单，避免叠层。
        if (chat.menu) { chat.expertOpen=false; chat.skillsOpen=false; chat.quickOpen=false; chat.taskMenu=false }
        refreshContent()
        break
      }
      case 'chat-test-approval-toggle': {
        chat.approveTests=!chat.approveTests
        refreshChatTurn()
        break
      }
      case 'chat-approve': {
        const approved=target.dataset.approved==='true'
        const message=chat.messages.find((item)=>item.role==='approval' && String(item.approvalId)===String(id))
        const execution=currentChatExecution()
        const approval=execution?.progress?.approval
        try {
          await api(`/chat/approvals/${encodeURIComponent(id)}/resolve`,'POST',{approved})
          const status=approved?'approved':'denied'
          if (message) message.status=status
          if (approval && String(approval.id)===String(id)) execution.approvalDecision={id:approval.id,status}
          toast(approved?'已允许本次操作':'已拒绝本次操作')
        } catch(error) {
          toast(error.message)
        }
        refreshChatTurn(true)
        break
      }
      case 'chat-group-pick': {
        const project=localWorkspaces().find((item)=>item.id===id)
        chat.workspaceId=project?.id || ''
        cwRememberConfig('workspace', chat.workspaceId)
        chat.menu=''
        refreshChatTurn()
        toast(project?`已选择项目：${project.name}，助手可直接读写该项目`:'已清除项目选择')
        break
      }
      case 'chat-group-browse': {
        chat.menu=''
        refreshChatTurn()
        dialog('选择本机项目',`<form id="chat-group-form"><p class="muted">普通目录或 Git 项目都可以，执行时会复制到隔离副本，不影响原目录。</p>${dirField('projectDir','项目目录')}${field('name','项目名称（默认使用目录名）')}${field('testCommand','测试命令（留空自动识别，识别不到则跳过测试）')}<div class="actions"><button class="button primary">选用项目</button>${button('取消','close')}</div></form>`)
        await openDirPicker('projectDir', '')
        break
      }
      case 'chat-perm-toggle': {
        chat.perm = chat.perm==='full' ? 'sandbox' : 'full'
        cwRememberConfig('perm', chat.perm==='full' ? 'full' : '')
        refreshContent()
        toast(chat.perm==='full'?'已允许完整访问，请留意操作范围':'已恢复默认权限（安全沙箱）')
        break
      }
      // 工作模式：普通聊天 / 执行工作流 / 本地研发任务，选择后决定发送按钮的行为。
      case 'chat-mode-pick': {
        const picked=cwChatModes.find((item)=>item.id===id)
        if (!picked) break
        if (!cwChatModeEnabled(picked)) { toast('先在「研发机」登记本机项目，才能发起本地研发任务',true); break }
        chat.mode=picked.id
        cwRememberConfig('mode', picked.id==='chat' ? '' : picked.id)
        chat.menu=''
        refreshContent()
        if (picked.id!=='local') cwFocusComposer()
        break
      }
      // 一键安装未就绪的执行器：后端只执行白名单命令，装完刷新目录并自动切过去。
      case 'chat-executor-install': {
        // 入口有两处：对话输入框的执行器下拉，以及「能力中心 → 执行器」卡片。
        // 卡片场景下 chat.executors 可能还没拉取，用配置名兜底展示。
        const target=(chat.executors||[]).find((item)=>item.id===id) || (db.configs?.[id] ? {id,name:db.configs[id].name} : null)
        if (!target || chat.executorInstalling) break
        chat.executorInstalling=true
        if (page==='chat') refreshChatTurn()
        else refreshContent(false)
        try {
          const result=await api(`/chat/executors/${encodeURIComponent(id)}/install`,'POST',{})
          chat.executors=await api('/chat/executors')
          const installed=(chat.executors||[]).find((item)=>item.id===id)
          if (installed?.available) {
            chat.executor=id
            cwRememberConfig('executor', id)
            const capabilityResult=result?.capabilities
            const syncedFiles=capabilityResult?.files?.length||0
            const capabilityWarning=result?.capabilityError
            toast(capabilityWarning
              ? `${target.name} 已安装并切换；MCP/Skills 自动下发未完成：${capabilityWarning}`
              : `${target.name} 已安装并切换，自动下发 MCP/Skills 配置${syncedFiles?`（${syncedFiles} 个文件）`:''}`,
              Boolean(capabilityWarning))
          } else {
            toast(`${target.name} 安装命令已执行，但仍未检测到可执行文件，请检查 PATH${result?.output?`：${String(result.output).split('\n').slice(-1)[0]}`:''}`, true)
          }
        } catch (error) {
          toast(error.message, true)
        } finally {
          chat.executorInstalling=false
          if (page==='chat') refreshChatTurn()
          else refreshContent(false)
        }
        break
      }
      // 「＋」菜单里的条目：能用现有能力的直接复用，没有对应能力的明确提示。
      case 'chat-add-file': chat.menu=''; $('#chat-image-input')?.click(); break
      case 'chat-add-shot': {
        chat.menu=''
        refreshContent()
        toast('截图后可直接粘贴到输入框（Ctrl/⌘ + V）')
        break
      }
      case 'chat-add-mode': {
        chat.menu=''
        chat.quickOpen=true
        refreshContent()
        break
      }
      case 'chat-add-conn': {
        chat.menu=''
        refreshContent()
        toast('连接器在「集成」里配置后即可选用',true)
        break
      }
      case 'chat-image-pick': {
        $('#chat-image-input')?.click()
        break
      }
      case 'chat-image-remove': {
        removeChatImage(Number(id))
        break
      }
      case 'chat-image-preview': {
        // 点消息里的缩略图看大图；图片来源从该消息的 images 字段取。
        const img=target.closest('.cw-msg-image')?.querySelector('img')
        if (!img) break
        dialog('查看图片',`<figure class="cw-img-viewer"><img src="${escape(img.getAttribute('src')||'')}" alt="图片"></figure>`)
        break
      }
      case 'chat-expert-toggle': {
        chat.expertOpen=!chat.expertOpen
        chat.quickOpen=false
        chat.skillsOpen=false
        // 必须一起收起 ＋ / 分组 / 权限 弹层，否则会与协作对象菜单叠成两块浮层。
        chat.menu=''
        chat.taskMenu=false
        if (chat.expertOpen && !cwExpertUnavailable() && can('work:view') && !work.loaded) {
          void loadWork()?.then(()=>{
            if (page==='chat' && chat.expertOpen && !cwExpertUnavailable()) refreshContent(false)
          })
        }
        refreshContent()
        if (!chat.expertOpen) cwFocusComposer()
        break
      }
      case 'chat-skills-toggle': {
        chat.skillsOpen=!chat.skillsOpen
        chat.quickOpen=false
        chat.expertOpen=false
        chat.menu=''
        chat.taskMenu=false
        refreshContent()
        if (!chat.skillsOpen) cwFocusComposer()
        break
      }
      case 'chat-skill-toggle': {
        if (!(chat.skills instanceof Set)) chat.skills=new Set()
        if (chat.skills.has(id)) chat.skills.delete(id)
        else chat.skills.add(id)
        cwSaveSessionConfig(chat.sessionId)
        refreshContent()
        break
      }
      case 'chat-skill-clear': chat.skills=new Set(); cwSaveSessionConfig(chat.sessionId); refreshContent(); break
      case 'chat-sidebar': setChatHistoryOpen(!$('.cw-shell.cw-side-open')); break
      case 'chat-sidebar-close': setChatHistoryOpen(false); break
      case 'chat-settings':
        if (can('agent:edit')) {
          aiTab='assistant'
          aiAssistantDraft=undefined
          navigate('ai')
        }
        break
      case 'chat-scroll-bottom': scrollChatBottom(true); break
      case 'chat-copy-msg': {
        const index=Number(id)
        const message=chat.messages[index]
        if (!message) break
        if (!(await copyWithToast(message.content||'','已复制该条消息'))) break
        chat.copiedIndex=index
        refreshChatTurn()
        setTimeout(()=>{ if (chat.copiedIndex===index) { chat.copiedIndex=-1; refreshChatTurn() } },1500)
        break
      }
      case 'chat-feedback': {
        const index=Number(id)
        const value=target.dataset.value||'like'
        const next=(chat.messages[index]?.feedback||'')===value?'':value
        await api(`/chat/sessions/${encodeURIComponent(chat.sessionId)}/messages/feedback`,'POST',{index,feedback:next})
        chat.messages[index].feedback=next
        toast(next==='like'?'已标记为有帮助':next==='dislike'?'已标记为没帮助':'已取消反馈')
        refreshChatTurn()
        break
      }
      case 'chat-more-close': {
        chat.execMoreIndex=null
        document.querySelector('.cw-more-menu')?.remove()
        document.querySelector('.cw-more-backdrop')?.remove()
        break
      }
      case 'chat-exec-more': {
        const index=Number(id)
        chat.execMoreIndex=chat.execMoreIndex===index?null:index
        refreshChatTurn()
        break
      }
      case 'chat-msg-delete': {
        const index=Number(id)
        chat.execMoreIndex=null
        await api(`/chat/sessions/${encodeURIComponent(chat.sessionId)}/messages`,'DELETE',{index})
        chat.messages.splice(index,1)
        chat.execMoreIndex=null
        refreshContent()
        toast('已删除该条消息')
        break
      }
      case 'chat-msg-feedback': {
        const index=Number(id)
        chat.execMoreIndex=null
        dialog('反馈',`<form id="chat-feedback-form" data-index="${index}"><p class="muted">告诉我们这条回复哪里可以改进。</p><textarea name="content" rows="4" style="display:block;width:100%;box-sizing:border-box;min-height:110px;padding:10px 12px;border:1px solid var(--border);border-radius:10px;background:var(--surface);color:var(--ink);font:inherit;font-size:12.5px;line-height:1.6;resize:vertical" placeholder="例如：结论不完整、代码改错了、回答太啰嗦"></textarea><div class="actions" style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px"><button type="submit" class="button primary">提交</button>${button('取消','confirm-no')}</div></form>`)
        break
      }
      case 'chat-msg-stats': {
        const index=Number(id)
        chat.execMoreIndex=null
        refreshChatTurn()
        setTimeout(()=>{
          const wrap=[...document.querySelectorAll('.cw-execution-toolbar')].find((bar)=>bar.querySelector(`[data-id="${index}"]`))?.closest('.cw-execution-progress')?.querySelector('.cw-usage-wrap')
          const pop=wrap?.querySelector('.cw-usage-pop')
          if (pop) {
            pop.hidden=false
            const backdrop=document.createElement('div')
            backdrop.className='cw-pop-backdrop'
            backdrop.dataset.action='chat-usage-close'
            document.body.appendChild(backdrop)
          } else toast('该条回复没有用量统计',true)
        },0)
        break
      }
      case 'chat-msg-copy-id': {
        const index=Number(id)
        chat.execMoreIndex=null
        const message=chat.messages[index]
        const requestId=message?.id?.startsWith('reply-')?message.id.slice(6):message?.runId||message?.id
        if (!requestId) { toast('该条回复没有请求ID',true); break }
        await copyWithToast(requestId,'已复制请求ID')
        break
      }
      case 'chat-usage-detail': {
        const pop=target.closest('.cw-usage-wrap')?.querySelector('.cw-usage-pop')
        if (!pop) break
        const opening=pop.hidden
        pop.hidden=!opening
        if (opening) {
          const backdrop=document.createElement('div')
          backdrop.className='cw-pop-backdrop'
          backdrop.dataset.action='chat-usage-close'
          document.body.appendChild(backdrop)
        } else document.querySelector('.cw-pop-backdrop')?.remove()
        break
      }
      case 'chat-usage-close': {
        document.querySelectorAll('.cw-usage-pop').forEach((pop)=>{ pop.hidden=true })
        document.querySelectorAll('.cw-pop-backdrop').forEach((node)=>node.remove())
        break
      }
      case 'chat-copy-code': {
        const code=target.closest('.cw-code-wrap')?.querySelector('code')
        await copyWithToast(code?code.innerText:'', '已复制')
        break
      }
      case 'chat-copy-tool': {
        const pre=target.closest('.cw-tool')?.querySelector('.cw-tool-pre')
        await copyWithToast(pre?pre.innerText:'','已复制工具输出')
        break
      }
      case 'chat-tool-expand': {
        const item=chat.messages[Number(id)]
        if (!item) break
        chat.messages[Number(id)]={...item,expanded:!item.expanded}
        refreshChatTurn(true)
        break
      }
      case 'task-flow': {
        const task=chat.sessions.find((item)=>item.id===id)
        if (task?.pipeline?.stages?.length) dialog('任务流程',cwTaskFlowMarkup(task),true)
        break
      }
      case 'task-flow-stage': refreshTaskFlow(id); break
      case 'chat-to-deliver': {
        if (!can('work:create')) { toast('当前角色没有创建任务的权限',true); break }
        const task=id?chat.sessions.find((item)=>item.id===id):null
        const taskMessages=task?await api(`/chat/sessions/${encodeURIComponent(task.id)}/messages`):null
        const discussion=taskMessages?[
          ...taskMessages.filter((item)=>item.role==='user').slice(0,1),
          ...(task.pipeline?.stages||[]).filter((stage)=>stage.output).map((stage)=>({role:'assistant',name:stage.name,content:stage.output})),
        ]:chat.messages
        const {question, brief, answers} = cwDiscussionBrief(discussion)
        if (!question) { toast('还没有可转换的讨论内容',true); break }
        chatDeliver = {question, brief, answers}
        await openChatDeliverDialog()
        break
      }
      case 'chat-expert': {
        if (cwExpertUnavailable()) break
        chat.expertOpen=false
        chat.group=id||''
        cwRememberConfig('group',chat.group)
        refreshContent()
        cwFocusComposer()
        break
      }
      case 'pipeline-copy':
      case 'pipeline-edit': {
        const task=chat.sessions.find((item)=>item.id===target.closest('[data-task]')?.dataset.task)
        const stage=task?.pipeline?.stages?.find((item)=>item.id===id)
        if (!stage?.output) break
        if (action==='pipeline-copy') {
          await copyText(stage.output)
          toast('已复制 '+stage.name)
        } else {
          chat.pipelineEdit={taskId:task.id,stageId:stage.id,output:stage.output}
          refreshChatTurn()
        }
        break
      }
      case 'pipeline-edit-cancel': {
        chat.pipelineEdit=null
        refreshChatTurn()
        break
      }
      case 'palette-toggle': {
        const collapsed=paletteCollapsed()
        localStorage.setItem('openiter-palette-collapsed',collapsed?'0':'1')
        refreshContent()
        requestCanvasFit(true)
        break
      }
      case 'inspector-toggle': {
        applyNode($('#node-form'))
        trial.open=false
        inspectorOpen=!inspectorOpen
        if (inspectorOpen && !selectedStep && flowDraft?.nodes?.length) selectedStep=flowDraft.nodes[0].id
        refreshContent()
        requestCanvasFit(true)
        break
      }
      case 'pipeline-run': {
        if (id) await sendChatTurn('',true,id)
        break
      }
      case 'chat-quick-fill': {
        chat.draft=id
        chat.quickOpen=false
        refreshContent()
        cwFocusComposer()
        break
      }
      case 'chat-delete': {
        if (!(await confirmDialog('确认删除该会话、消息和其中的任务？','删除会话'))) break
        await api(`/chat/sessions/${encodeURIComponent(id)}`,'DELETE')
        chat.sessions=chat.sessions.filter((s)=>s.id!==id && s.conversationId!==id)
        try { localStorage.removeItem(cwSessionConfigKey(id)) } catch { }
        if (chat.sessionId===id) { chat.sessionId=''; chat.messages=[]; chat.lastQuestion='' }
        refreshContent(); toast('会话已删除'); break
      }
      case 'chat-open': await openChatSession(id); break
      case 'approval': {
        await api(`/chat/approvals/${encodeURIComponent(id)}/resolve`,'POST',{approved:target.dataset.decision==='true',comment:''})
        modal.close(); toast('审批已提交'); break
      }
      case 'load-evidence': {
        const type=target.dataset.type
        const selection={runId:id,type,data:[]}
        evidence=selection
        const data=await api(`/runs/${encodeURIComponent(id)}/${type}`)
        if (evidence===selection && isApprovalSurface() && activeRun()?.id===id) {
          selection.data=data || []
          refreshContent()
        }
        break
      }
      case 'rerun-node': {
        const step=db.runs[id].steps.find((item)=>item.id===target.dataset.node)
        dialog('从节点重跑',`<form id="rerun-form" data-id="${escape(id)}"><input type="hidden" name="node" value="${escape(step.id)}"><p>从「${label(step.name)}」开始，重新执行它及其下游节点。</p>${field('reason','重跑原因或外部任务核对结果')}<button class="button primary">开始重跑</button></form>`)
        break
      }
      case 'batch-approve': {
        const waiting=runs().flatMap((run)=>{
          const step=run.steps.find((item)=>canApproveStep(run,item) && !item.id.startsWith('prod-'))
          return step ? [{run,step}] : []
        })
        const stage=waiting.find(({run})=>run.id===activeRun()?.id)?.step || waiting[0]?.step
        if (!stage) { toast('当前没有可批量审批的节点'); break }
        const group=waiting.filter(({step})=>step.id===stage.id)
        dialog('批量审批',`<form id="batch-form"><input type="hidden" name="node" value="${escape(stage.id)}"><p>${label(stage.name)} · ${group.length} 项</p>${group.map(({run})=>`<label class="check"><input type="checkbox" name="runs" value="${escape(run.id)}"> ${runLabel(run)}</label>`).join('')}${select('decision','决定',option('approve','通过','approve')+option('reject','打回','reject'))}${field('reason','理由','','textarea')}<button class="button primary">提交</button></form>`)
        break
      }
      case 'draft-view': dialog('会话日志',`<pre>${escape((db.draftPrs||{})[id]?.sessionLog||'')}</pre><button class="button" data-action="close">关闭</button>`); break
      case 'draft-decision': {
        const result=await api(`/draft-prs/${encodeURIComponent(id)}`,'POST',{decision:target.dataset.decision})
        db.draftPrs[id]=result; refreshContent(); toast('草稿 PR 状态已更新'); break
      }
      case 'add-node': {
        applyNode($('#node-form'))
        if (flowDraft.nodes.length>=40) throw new Error('每个工作流最多 40 个节点')
        dialog('添加节点',`<form id="add-form">${field('name','节点名称','','text',true)}${select('kind','节点类型',Object.entries(kinds).map(([key,name])=>option(key,name,'agent')).join(''))}${select('parent','接在哪个节点后',option('','作为起始节点',selectedStep)+flowDraft.nodes.map((node)=>option(node.id,node.name,selectedStep)).join(''))}<button class="button primary">添加</button></form>`)
        break
      }
      case 'remove-node': {
        const removing=flowDraft.nodes.find((node)=>node.id===id)
        if (!(await confirmDialog(`移除「${removing.name}」及其连线？`,'移除节点'))) break
        flowDraft.nodes=flowDraft.nodes.filter((n)=>n.id!==id).map((n)=>({...n,needs:n.needs?.filter((parent)=>parent!==id)}))
        selectedStep=''; inspectorOpen=false; refreshContent(); break
      }
      case 'save-template': dialog('另存为模板',`<form id="save-template-form"><input type="hidden" name="workflowId" value="${escape(id)}">${field('id','模板 ID',`template-${Date.now().toString(36)}`,'text',true)}${field('name','模板名称',db.workflows[id]?.name||'','text',true)}${field('category','分类','需求','text')}${field('description','说明','','textarea')}<button class="button primary">保存模板</button></form>`); break
      case 'save-flow': saveFlowDialog(); break
      case 'generate-ai-flow': {
        dialog('自然语言生成工作流',`<form id="generate-ai-flow-form">
          <p class="muted">输入目标和验收要求，可附墨刀原型链接。墨刀读取会使用只读 MCP 工具；数据库、WorkBuddy 和运维工具按已配置的 MCP 连接编排，并在运行时逐项审批。连接需先在「MCP 服务」中配置，令牌放在服务端环境变量里。</p>
          ${field('description','要实现什么？','','textarea',true)}
          ${field('prototypeUrl','墨刀原型链接（可选）','','url')}
          ${select('mcpServer','墨刀 MCP 连接',option('','不读取原型','')+Object.values(db.mcpServers||{}).filter((server)=>server.enabled).map((server)=>option(server.id,server.name,Object.values(db.mcpServers||{}).find((item)=>item.enabled&&/modao|墨刀/i.test(item.name))?.id||'')).join(''))}
          ${select('framework','工作流框架',frameworksForTeam(paletteTeamId()).map((item)=>option(item.id,item.name,flowDraft.framework)).join(''))}
          ${select('type','工作项类型',option('requirement','需求',flowDraft.type)+option('bug','缺陷',flowDraft.type))}
          <div class="actions"><button class="button primary">生成草稿</button>${button('取消','close')}</div>
        </form>`)
        break
      }
      case 'generate-flow': {
        // 研发交付有固定框架（openspec / spec-kit）可选；其它业务线按子能力目录生成，
        // 让「AI 短剧创作」点这里出的是剧本→分镜→角色→视频，而不是研发的 15 个阶段。
        const team = paletteTeamId()
        if (team !== 'delivery') {
          dialog('从业务线生成', `<form id="generate-flow-form" data-team="${escape(team)}"><p class="muted">按「${label(agentTeamInfo(team).name)}」的子能力顺序生成草稿：${paletteSections(team).find(([name])=>name==='执行')[1].filter(([, , kind, category])=>kind==='agent' && category).map(([, name])=>label(name)).join(' → ')}</p>${select('type','工作项类型',option('requirement','交付',flowDraft.type)+option('bug','问题处理',flowDraft.type))}<input type="hidden" name="framework" value="${escape(flowDraft.framework)}"><button class="button primary">生成草稿</button></form>`)
          break
        }
        dialog('从框架生成',`<form id="generate-flow-form" data-team="delivery">${select('framework','框架',frameworksForTeam(team).map((c)=>option(c.id,c.name,flowDraft.framework)).join(''))}${select('type','工作项类型',option('requirement','需求',flowDraft.type)+option('bug','缺陷',flowDraft.type))}<button class="button primary">生成草稿</button></form>`)
        break
      }
      case 'decision': {
        const run=activeRun()
        const step=currentRunStep(run)
        if (!step) return
        const title={approve:'通过审批',reject:'打回工作项',retry:'重试节点'}[id]
        dialog(title,`<form id="decision-form" data-decision="${id}"><input type="hidden" name="node" value="${escape(step.id)}"><p>${label(step.name)}</p>${field('reason',id==='retry'?'重试原因或外部任务核对结果':'审批理由','','textarea',id==='reject'||(id==='retry'&&['deploy','post-test'].includes(step.kind)))}<button class="button primary">${title}</button></form>`)
        break
      }
    }
  } catch(error) { toast(error.message,true) }
}

const app = $('#app')

// ---------------------------------------------------------------------------
// 登录：正式模式走应用内账号密码，演示模式自动使用当前演示身份。
// ---------------------------------------------------------------------------
function showLogin(message='') {
  // 会话失效/主动退出时断开实时订阅，避免在登录页持续重连。
  stopPulse()
  document.body.classList.add('auth-mode')
  app.innerHTML = `<div class="auth-page">
    <div class="auth-glow one"></div><div class="auth-glow two"></div>
    <div class="auth-card">
      <div class="auth-brand"><span class="auth-logo">${ico('sparkle',20)}</span><span><b>OpenIter</b><small>Agentic Delivery OS</small></span></div>
      <h1>登录工作台</h1>
      <p class="auth-desc">用平台账号登录。平台管理者看全域，客户管理员与客户成员只看本客户，C 端用户只能用已发布的 Agent。</p>
      <form id="login-form" autocomplete="on">
        <label class="auth-field"><span>用户名</span><input name="username" autocomplete="username" required autofocus></label>
        <label class="auth-field"><span>密码</span><input name="password" type="password" autocomplete="current-password" required></label>
        <p class="auth-error" id="login-error" ${message?'':'hidden'}>${escape(message)}</p>
        <button class="button primary auth-submit" type="submit">登录</button>
      </form>
      <div class="auth-roles">${['平台管理者','客户管理员','客户成员','C 端用户'].map((name)=>`<span>${name}</span>`).join('')}</div>
    </div>
  </div>`
}

async function boot() {
  try {
    const response = await fetch('/api/session',{credentials:'same-origin',headers:{'X-Demo-Role':role}})
    if (response.status === 401) {
      // 旧版本后端仍会返回 WWW-Authenticate，提示重启，避免用户卡在登录页反复失败。
      const legacy = response.headers.has('www-authenticate')
      showLogin(legacy ? '后端仍在运行旧版本，重启后即可使用新的登录页。' : '')
      return
    }
    if (!response.ok) throw new Error(`会话检查失败（${response.status}）`)
    const info = await response.json()
    document.body.classList.remove('auth-mode')
    db.demo = Boolean(info.demo)
    db.user = Object.assign({}, db.user, info.user)
    await load()
    // C 端用户没有交付与治理视角，登录后直接进 AI 助手。
    const landing = db.user.type==='consumer' ? 'chat' : (location.hash.slice(1).replace(/^\/+/,'') || 'home')
    navigate(landing)
    // 登录成功后建立常驻实时订阅：侧栏角标与指标从此跟着后端写入走。
    startPulse()
  } catch (error) {
    app.textContent = error.message
  }
}
modal.addEventListener('close',()=>{ settleConfirm(false); settlePrompt(null); chatDeliver=null })
document.addEventListener('pointerdown',(event)=>{
  // 小地图点击跳转：不参与节点拖拽手势，单独处理。
  if (event.target.closest('.cf-mini-map')) { minimapJump(event); return }
  beginGraphGesture(event)
})
document.addEventListener('pointermove',moveGraphGesture)
document.addEventListener('pointerup',endGraphGesture)
document.addEventListener('pointercancel',endGraphGesture)
document.addEventListener('keydown',(event)=>{
  // ⌘K / Ctrl+K 聚焦顶栏搜索，回车直接出结果，不弹窗。
  if ((event.metaKey||event.ctrlKey) && (event.key==='k'||event.key==='K')) {
    event.preventDefault()
    focusGlobalSearch()
    return
  }
  if (event.target.id==='global-search-input') {
    if (event.key==='Enter' && !event.isComposing) { event.preventDefault(); runGlobalSearch(event.target.value); return }
    if (event.key==='Escape') { clearGlobalSearch(); event.target.blur(); return }
  }
  // 整卡可点的卡片：键盘 Enter / 空格等同点击
  if ((event.key==='Enter'||event.key===' ') && event.target?.matches?.('[role="button"][data-action]')) {
    event.preventDefault()
    event.target.click()
    return
  }
  const themeMenuEl=$('#theme-menu')
  if (event.key==='Escape' && themeMenuEl && !themeMenuEl.hidden) {
    themeMenuEl.hidden=true
    document.querySelector('[data-action="theme-toggle"]')?.setAttribute('aria-expanded','false')
    return
  }
  if (event.key==='Escape' && !modal.open && document.querySelector('.work-detail-layer')) {
    stopWorkLiveWatch()
    work.detail=''
    work.executing=false
    refreshContent()
    return
  }
  if ((event.metaKey||event.ctrlKey) && event.key==='Enter' && event.target.closest?.('#quick-start-form')) {
    event.preventDefault()
    event.target.form?.requestSubmit()
    return
  }
  if (event.target.name==='question' && event.key==='Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    const send=$('#cw-send-btn')
    if (send && !send.disabled) event.target.form?.requestSubmit(send)
    return
  }
  if (event.key==='Escape' && page==='chat' && $('.cw-shell.cw-side-open')) {
    setChatHistoryOpen(false)
    return
  }
  if (event.key==='Escape' && chat.menu && page==='chat' && !modal.open) {
    chat.menu=''
    refreshContent()
    cwFocusComposer()
    return
  }
  if (event.key==='Escape' && chat.quickOpen && page==='chat' && !modal.open) {
    chat.quickOpen=false
    refreshContent()
    cwFocusComposer()
    return
  }
  if (event.key==='Escape' && chat.expertOpen && page==='chat' && !modal.open) {
    chat.expertOpen=false
    refreshContent()
    cwFocusComposer()
    return
  }
  if (event.key==='Escape' && chat.skillsOpen && page==='chat' && !modal.open) {
    chat.skillsOpen=false
    refreshContent()
    cwFocusComposer()
    return
  }
  if (event.key==='Escape' && page==='canvas' && linkFrom && !modal.open) {
    linkFrom=''
    $('.graph-port.armed')?.classList.remove('armed')
    $('#flow-hint').textContent='拖动节点摆放，从右侧连接点连到左侧'
    return
  }
  if (event.key==='Escape' && runDrawerOpen && isApprovalSurface() && !modal.open) {
    runDrawerOpen=false
    refreshContent()
    watchRun()
  }
})
document.addEventListener('click',(event)=>{if (!ignoreGraphClick) onClick(event)})
document.addEventListener('click',(event)=>{
  const userMenuEl=$('#user-menu')
  if (userMenuEl && !userMenuEl.hidden && !event.target.closest?.('.user-wrap')) {
    userMenuEl.hidden=true
    document.querySelector('[data-action="user-menu"]')?.setAttribute('aria-expanded','false')
  }
  const themeMenuEl=$('#theme-menu')
  if (themeMenuEl && !themeMenuEl.hidden && !event.target.closest?.('.theme-wrap')) {
    themeMenuEl.hidden=true
    document.querySelector('[data-action="theme-toggle"]')?.setAttribute('aria-expanded','false')
  }
  // 看板「显示状态」用原生 details 承载，点击弹框外要收起；弹框内操作（全选/清空/勾选）不受影响。
  const stateFilterEl=document.querySelector('.work-state-filter[open]')
  if (stateFilterEl && !event.target.closest?.('.work-state-filter')) stateFilterEl.open=false
})
// 浮层：捕获阶段先处理，点到各自容器外直接移除 DOM，避免被 onClick 的重渲染覆盖。
document.addEventListener('click',(event)=>{
  if (page!=='chat') return
  if (chat.execMoreIndex!=null && !event.target.closest?.('.cw-more-wrap')) {
    chat.execMoreIndex=null
    document.querySelector('.cw-more-menu')?.remove()
    document.querySelector('.cw-more-backdrop')?.remove()
  }
  if (document.querySelector('.cw-usage-pop:not([hidden])') && !event.target.closest?.('.cw-usage-wrap')) {
    document.querySelectorAll('.cw-usage-pop').forEach((pop)=>{ pop.hidden=true })
    document.querySelectorAll('.cw-pop-backdrop').forEach((node)=>node.remove())
  }
},{capture:true})
document.addEventListener('click',(event)=>{
  if (page!=='chat' || (!chat.quickOpen && !chat.expertOpen && !chat.skillsOpen && !chat.menu)) return
  const target=event.target
  if (target.closest?.('#cw-send-btn')) return
  // 点任意 chip 按钮交给 toggle 做互斥切换；其余区域（含输入框和其它 chip 的空白区）都算菜单外部，一律收起。
  if (chat.menu && !target.closest?.('[data-action="chat-menu-toggle"]') && !target.closest?.('.cw-quick-wrap') && !target.closest?.('#cw-run-menu')) {
    chat.menu=''
    refreshContent()
    return
  }
  if (chat.expertOpen && !target.closest?.('.cw-expert-wrap') && !target.closest?.('[data-action="chat-expert-toggle"]')) {
    chat.expertOpen=false
    refreshContent()
    return
  }
  if (chat.skillsOpen && !target.closest?.('.cw-skills-wrap') && !target.closest?.('[data-action="chat-skills-toggle"]')) {
    chat.skillsOpen=false
    refreshContent()
    return
  }
  if (chat.quickOpen && !target.closest?.('.cw-quick-wrap') && !target.closest?.('[data-action="chat-quick-toggle"]')) {
    chat.quickOpen=false
    refreshContent()
  }
})
document.addEventListener('scroll',(event)=>{
  if (event.target.id!=='chat-log') return
  const log=event.target
  const jump=$('#cw-jump')
  if (jump) jump.hidden=log.scrollHeight-log.scrollTop-log.clientHeight<160
},true)
document.addEventListener('submit',onSubmit)
document.addEventListener('compositionstart',(event)=>{
  if (event.target.matches('#chat-form textarea')) event.target.dataset.composing='true'
})
document.addEventListener('compositionend',(event)=>{
  if (!event.target.matches('#chat-form textarea')) return
  delete event.target.dataset.composing
  if (event.target.dataset.refreshAfterComposition==='true') {
    requestAnimationFrame(()=>{
      if (event.target.isConnected) refreshChatTurn()
    })
  }
})
document.addEventListener('change',async (event)=>{
  const target=event.target
  // 看板「每页条数」下拉：走 workAction 统一处理（重置页码并重渲染）。
  if (target.dataset?.actionChange==='work-page-size') {
    await workAction('work-page-size', target)
    return
  }
  if (target.dataset?.actionChange==='work-state-filter') {
    await workAction('work-state-filter', target)
    return
  }
  if (target.id==='team-task-select') {
    chat.teamTask=target.value
    chat.teamStarting=false
    chat.sendError=''
    refreshChatTurn()
    $('#team-task-select')?.focus({preventScroll:true})
    void syncChatTeam()
    return
  }
  if (target.name==='framework-pick' && target.value) {
    // 按业务线选框架：优先用该框架现有的需求工作流（其次任意一条），没有则按框架生成草稿。
    const candidates=Object.values(db.workflows).filter((w)=>w.framework===target.value)
    const picked=candidates.find((w)=>w.type==='requirement')||candidates[0]
    if (picked && (isFlowDraft() || $('#node-form')?.dataset.edited) && !(await confirmDialog('切换框架会丢弃当前草稿，继续？','选择框架'))) {
      target.value=flowDraft.framework||''
      return
    }
    const flow = picked ? picked : await api('/workflow-preview','POST',{framework:target.value,type:'requirement'})
    openFlow(flow,!picked)
    refreshContent()
    requestCanvasFit()
  }
  if (target.id==='palette-team') {
    // 业务线是画布的总开关：顶部框架下拉、节点库、画布内容一起切换。
    const team = target.value
    if (team && (isFlowDraft() || $('#node-form')?.dataset.edited) && !(await confirmDialog('切换业务线会丢弃当前草稿，继续？','切换业务线'))) {
      target.value = paletteTeam || ''
      return
    }
    paletteTeam = team
    if (team) localStorage.setItem('openiter-palette-team',team)
    else localStorage.removeItem('openiter-palette-team')
    if (team) {
      const flows = Object.values(db.workflows).filter((w)=>flowTeamId(w)===team)
      const picked = flows.find((w)=>w.type==='requirement') || flows[0]
      const flow = picked || buildTeamFlowDraft(team, '', 'requirement')
      openFlow(flow, !picked)
      // openFlow 会把业务线重置为“跟随工作流”；这里恢复用户刚选的显式业务线。
      paletteTeam = team
      localStorage.setItem('openiter-palette-team',team)
    }
    refreshContent()
    requestCanvasFit()
    return
  }
  if (target.id==='role') {
    role=target.value
    localStorage.setItem('openiter-role',role)
    // 身份变了就重建订阅：摘要按身份计算，复用旧连接会拿到上一个身份的数字。
    stopPulse()
    try { await load(); render(); watchRun(); startPulse() } catch(error) { toast(error.message,true) }
  }
})
function cwFilterSessions(term) {
  const needle=String(term||'').trim().toLowerCase()
  let visible=0
  document.querySelectorAll('.cw-session').forEach((row)=>{
    const hit=!needle || (row.dataset.search||'').includes(needle)
    row.hidden=!hit
    if (hit) visible++
  })
  document.querySelectorAll('.cw-session-group').forEach((group)=>{
    group.hidden=!Array.from(group.querySelectorAll('.cw-session')).some((row)=>!row.hidden)
  })
  const blank=$('#cw-session-empty')
  if (blank) blank.hidden=!(needle && !visible)
}

function cwFilterScopes(term) {
  const needle=String(term||'').trim().toLowerCase()
  let visible=0
  document.querySelectorAll('.cw-scope-option').forEach((row)=>{
    const hit=!needle || (row.dataset.search||'').includes(needle)
    row.hidden=!hit
    if (hit) visible++
  })
  document.querySelectorAll('.cw-scope-group').forEach((group)=>{
    group.hidden=!Array.from(group.querySelectorAll('.cw-scope-option')).some((row)=>!row.hidden)
  })
  const blank=$('#cw-scope-empty')
  if (blank) blank.hidden=!(!visible && needle)
}

function cwFocusComposer() {
  requestAnimationFrame(()=>{
    const input=$('#chat-form textarea')
    if (!input || input.disabled) return
    input.focus()
    const end=input.value.length
    input.setSelectionRange(end,end)
  })
}

function cwWorkIssueID() {
  return chat.sessionId ? (chat.sessions.find((item)=>item.id===chat.sessionId)?.workIssueId || '') : (chat.pendingWorkIssueID || '')
}

export function askAssistant(issue, draft='', workspaceId='', force=false) {
  if (!force && (chat.busy || chat.talking)) { toast('请等待当前会话完成',true); return }
  Object.assign(chat,{mode:'chat',tab:'chat',sessionId:'',messages:[],pendingWorkIssueID:issue?.id||'',workspaceId:workspaceId||chat.workspaceId,sendError:'',lastQuestion:'',modelName:'',pipeline:null,pipelineStage:'',pipelineEdit:null,liveStage:null,images:[],quickOpen:false})
  chat.draft=draft||`请帮我处理看板任务「${issue?.title||'新任务'}」，先说明当前状态和下一步。`
  navigate('chat')
  cwFocusComposer()
}

// 可靠打开一个会话：原 chat-open 的逻辑抽到这里，且刻意不经过 onClick 顶部的
// chat.busy/talking 闸门——「从任务详情查看会话」必须在执行中也能切过去看，
// 之前靠模拟 DOM click 触发 chat-open，执行中会被闸门吞掉，停在空的新会话页。
export async function openChatSession(id) {
  chat.teamStarting=false
  chat.teamTask=''
  chat.sessionId=id
  chat.sendError=''
  chat.quickOpen=false
  chat.expertOpen=false
  chat.skillsOpen=false
  chat.lastQuestion=''
  chat.draft=''
  const opened=(chat.sessions||[]).find((item)=>item.id===id)
  // 先恢复该会话自己保存的设置（模型/执行器/权限/模式/项目/专家），避免串到上个会话的值。
  const saved=cwReadSessionConfig(id)
  if (saved) cwApplySessionConfig(saved)
  else chat.group = opened?.group || ''
  if (!(chat.executors||[]).some((item)=>item.id===chat.executor && item.available)) chat.executor='builtin'
  const execForModel=(chat.executors||[]).find((item)=>item.id===chat.executor)
  if (chat.model && execForModel?.models?.length && !execForModel.models.includes(chat.model)) chat.model=''
  chat.pipeline=opened?.pipeline||null
  chat.pipelineStage=''
  chat.pipelineEdit=null
  const messages=await api(`/chat/sessions/${encodeURIComponent(id)}/messages`)
  if (chat.sessionId!==id) return
  chat.messages=messages
  const firstAsk=(chat.messages||[]).find((item)=>item.role==='user')?.content||''
  chat.lastQuestion=firstAsk
  document.querySelector('.cw-shell')?.classList.remove('cw-side-open')
  refreshContent()
}

// 从看板任务打开对应会话。两条绑定链路并不对称：正式派发写 issue.sessionId，
// 「让助手接手」只写 session.WorkIssueID。所以先认任务锚定的 sessionId，
// 失效再用 workIssueId 反查最近一个会话，都没有才新建。全程绕过 busy 闸门。
export async function openWorkIssueSession(issue) {
  if (!issue || !issue.id) return
  let executions=[]
  try {
    const boot = await api('/chat/bootstrap')
    if (Array.isArray(boot?.sessions)) chat.sessions = boot.sessions
    executions=boot?.executions||[]
  } catch { }
  let sessionId = issue.sessionId || ''
  if (!sessionId || !(chat.sessions||[]).some((s)=>s.id===sessionId)) {
    const linked = (chat.sessions||[])
      .filter((s)=>s.workIssueId===issue.id && !s.conversationId)
      .sort((a,b)=>String(b.updated||b.created||'').localeCompare(String(a.updated||a.created||'')))
    if (linked.length) sessionId = linked[0].id
  }
  if (sessionId && (chat.sessions||[]).some((s)=>s.id===sessionId)) {
    navigate('chat')
    await openChatSession(sessionId)
    for (const execution of executions) {
      if (execution.sessionId===sessionId) void watchChatExecution(execution)
    }
    return
  }
  askAssistant(issue, '', '', true)
}

function cwResizeComposer(input) {
  const lines=String(input.value||'').split('\n').length
  input.rows=Math.min(4,Math.max(1,lines))
  input.classList.toggle('cw-tall',input.value.length>120)
  const count=$('#cw-count')
  if (count) count.textContent=input.value.length?input.value.length+' 字':''
  const send=$('#cw-send-btn')
  const mode=cwChatMode().id
  const blocked=(mode==='chat' && Boolean(currentChatExecution())) || chat.imagesLoading || (!input.value.trim() && !chat.images.length) || (!chat.sessionId && (chat.busy || chat.talking))
  if (send) send.disabled=blocked || (mode==='workflow' ? chat.busy : chat.talking) || send.hasAttribute('data-unavailable')
}

document.addEventListener('input',(event)=>{
  const form=event.target.closest('#intent-form[data-local]')
  if (form && event.target.name==='text' && !form.dataset.workspaceManual) {
    form.elements.workspaceId.value=suggestedWorkspace(event.target.value)
    updateWorkspaceHint(form)
  }
  const nodeForm=event.target.closest('#node-form')
  if (nodeForm) nodeForm.dataset.edited='true'
  if (event.target.id==='ai-list-search') { applyAiFilter(); return }
  if (event.target.id==='catalog-search') { applyCatalogFilter(); return }
  if (event.target.id==='mcp-search') { applyMcpFilter(); return }
  if (event.target.classList.contains('work-search')) {
    updateWorkSearch(event.target.value)
    return
  }
  if (event.target.id==='template-search') {
    templateQuery=event.target.value
    const state=listPaging.templates ||= {page:1,size:10}
    state.page=1
    renderListRegion('templates')
    return
  }
  if (event.target.id==='perm-search') { filterPermItems(event.target.value); return }
  if (event.target.id==='member-search') { filterMemberRows(event.target.value); return }
  if (event.target.id==='org-picker') { selectedConfig=event.target.value; refreshContent(); return }
  if (event.target.id==='cw-session-search') { cwFilterSessions(event.target.value); return }
  if (event.target.id==='cw-scope-search') { cwFilterScopes(event.target.value); return }
  if (event.target.name==='question' && event.target.closest('#chat-form')) { chat.draft=event.target.value; cwResizeComposer(event.target); return }
  // 试运行输入实时同步到状态：重渲染（如切换节点、缩放画布）后不会丢草稿。
  if (event.target.closest('#trial-form')) {
    if (event.target.name==='input') trial.input=event.target.value
    if (event.target.name==='variables') trial.variables=parseTrialVariables(event.target.value)
    return
  }
  if (event.target.id!=='report-filter') return
  reportQuery=event.target.value
  const state=listPaging.reports ||= {page:1,size:10}
  state.page=1
  renderListRegion('reports')
})

document.addEventListener('dragover',(event)=>{
  const box=event.target.closest('.cw-compose-box')
  if (!box || !event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  event.dataTransfer.dropEffect='copy'
  box.classList.add('cw-image-drop')
})
document.addEventListener('dragleave',(event)=>{
  const box=event.target.closest('.cw-compose-box')
  if (box && !box.contains(event.relatedTarget)) box.classList.remove('cw-image-drop')
})
document.addEventListener('drop',async (event)=>{
  const box=event.target.closest('.cw-compose-box')
  if (!box || !event.dataTransfer?.files.length) return
  event.preventDefault()
  box.classList.remove('cw-image-drop')
  const files=Array.from(event.dataTransfer.files).filter((file)=>file.type.startsWith('image/'))
  if (!files.length) { toast('请拖入图片文件',true); return }
  await addChatImages(files)
  cwFocusComposer()
})

document.addEventListener('change',async (event)=>{
  const target=event.target
  if (target.id==='chat-image-input') {
    if (target.files?.length) await addChatImages(target.files)
    // 清空 value，允许连续选择同一张图（否则 change 不触发）。
    target.value=''
  }
})
document.addEventListener('paste',async (event)=>{
  if (!event.target.closest('#chat-form')) return
  const items=Array.from(event.clipboardData?.items||[]).filter((item)=>item.type && item.type.startsWith('image/'))
  if (!items.length) return
  // 有图片时阻止默认粘贴，避免把二进制内容塞进 textarea。
  event.preventDefault()
  const files=items.map((item)=>item.getAsFile()).filter(Boolean)
  if (files.length) await addChatImages(files)
})
document.addEventListener('change',(event)=>{
  const target=event.target
  if (target.name==='workspaceId' && target.form?.matches('#intent-form, #start-form')) {
    target.form.dataset.workspaceManual='true'
    const confirmed=target.form.elements.confirmed
    if (confirmed) confirmed.checked=false
    updateWorkspaceHint(target.form)
  }
  if (['workflow','includeOptional'].includes(target.name) && target.form?.id==='start-form') {
    const {workflow,includeOptional,workspaceId,description}=target.form.elements
    const needsWorkspace=workflowNeedsWorkspace(workflow.value,Boolean(includeOptional?.checked))
    target.form.querySelector('[data-local-workspace]').hidden=!needsWorkspace
    workspaceId.disabled=!needsWorkspace
    workspaceId.required=needsWorkspace
    if (needsWorkspace&&!workspaceId.value) workspaceId.value=suggestedWorkspace(description.value)
    updateWorkspaceHint(target.form)
  }
  const nodeForm=event.target.closest('#node-form')
  if (nodeForm) nodeForm.dataset.edited='true'
  // 顶栏搜索框的 change 在 Enter 提交后也会触发；此时由 keydown 负责，避免重复渲染。
  if (target.id==='global-search-input') { globalSearchValue=target.value; return }
  if (event.target.dataset?.actionChange==='list-page-size') {
    const key=target.dataset.key
    const size=Number(target.value)
    const state=listPaging[key] ||= {page:1,size:10}
    state.size=Number.isFinite(size)&&size>0?size:0
    state.page=1
    renderListRegion(key)
    return
  }
  if (event.target.id==='ai-list-status') applyAiFilter()
  if (event.target.id==='catalog-sort') { catalogSort=event.target.value; refreshContent(); return }
  if (event.target.id==='catalog-team') { catalogTeam=event.target.value; applyCatalogFilter(); return }
  if (event.target.id==='mcp-sort') { mcpSort=event.target.value; refreshContent(); return }
  if (event.target.id==='mcp-sort') { mcpSort=event.target.value; refreshContent(); return }
  if (event.target.closest('#permission-form') && event.target.name==='codes') { updatePermDirty(event.target.form); return }
  if (event.target.id==='perm-inspect') { permUser=event.target.value; openPermInspect(); return }
  if (event.target.id==='member-all') {
    document.querySelectorAll('[data-member-pick]').forEach((node)=>{ if (!node.disabled) node.checked=event.target.checked })
    updateMemberBatch(); return
  }
  if (event.target.dataset.memberPick) { updateMemberBatch(); return }
  if (event.target.id==='export-device') { exportDevice=event.target.value; exportProjectDir=''; refreshContent() }
  if (event.target.name==='deviceId' && event.target.closest('#device-exec-form')) exportDevice=event.target.value
  if (event.target.name==='exportProjectID') { exportProjectID=event.target.value; refreshContent() }
  if (event.target.name==='exportDestination') { exportDestination=event.target.value; exportProjectDir=''; refreshContent() }
  if (event.target.name==='exportAgent') { exportAgent=event.target.value; exportBundle=null; exportPreviewError=''; refreshContent(); loadExport() }
  if (event.target.name==='exportProjectDir') exportProjectDir=event.target.value
  if (event.target.name==='exportScope') { exportScope=event.target.value; refreshContent() }
  if (event.target.name==='model' && event.target.closest('#chat-form')) {
    chat.model=event.target.value
    cwRememberConfig('model', chat.model)
    // 运行设置是条件渲染的浮层，不刷新 DOM 的话 select 会停留在旧值，
    // 看起来像「没选上」。刷新浮层让选中态立刻可见。
    refreshChatTurn()
  }
  // 执行器切换：系统自带用平台模型，CLI 执行器接管本轮（模型下拉同步禁用）。
  if (event.target.name==='executor' && event.target.closest('#chat-form')) {
    chat.executor=event.target.value
    cwRememberConfig('executor', chat.executor==='builtin' ? '' : chat.executor)
    // 上个执行器的模型名不能直接带给新执行器；发送时会被过滤成「自动」，
    // 这里先清掉，让下拉如实显示「自动」。
    const picked=(chat.executors||[]).find((item)=>item.id===chat.executor)
    if (chat.model && picked?.models?.length && !picked.models.includes(chat.model)) {
      chat.model=''
      cwRememberConfig('model','')
    }
    refreshChatTurn()
  }
  if (event.target.closest('#trial-form')) {
    if (event.target.name==='trialModel') trial.model=event.target.value
    if (event.target.name==='setId') {
      trial.setId=event.target.value
      const set=trial.sets.find((item)=>item.id===trial.setId)
      // 选中测试集后立刻回填输入，避免用户再手动复制一遍。
      if (set) { trial.input=set.input||''; trial.variables=set.variables||{}; refreshContent() }
    }
  }
  if (event.target.id==='chat-group-pick') {
    // 群成员在会话内固定：切换业务线时新开会话，避免同一会话混入两条业务线的 Agent。
    chat.group=event.target.value||'all'
    cwRememberConfig('group',chat.group)
    const current=(chat.sessions||[]).find((item)=>item.id===chat.sessionId)
    if (current && (current.group||'all')!==chat.group) {
      chat.sessionId=''
      chat.messages=[]
      chat.lastQuestion=''
      chat.draft=''
    }
    refreshContent()
  }
  if (event.target.name==='group' && event.target.closest('#config-form')) syncAgentCapability(event.target)
})
window.addEventListener('hashchange',()=>{ const next=location.hash.slice(1); if (next!==page) navigate(next) })
await boot()
