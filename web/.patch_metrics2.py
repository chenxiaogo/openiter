from pathlib import Path

p = Path('app.js')
s = p.read_text()

# 1) 指标卡定义：改成带图标/色调/进度的结构
old_stats = """  const stats = [
    ['任务总数', scopedIssues.length, 'work', '任务工作台里的任务数'],
    ['完成任务', doneIssues, 'work', '状态为已完成的任务'],
    ['执行次数', runs, 'work', '任务执行次数（来自工作台用量）'],
    ['执行完成率', rate(completed,runs), 'work', '执行完成次数 / 执行次数'],
    ['执行失败率', rate(failed,runs), 'work', '执行失败或中止 / 执行次数'],
    ['平均耗时', duration, 'work', '每次任务执行的平均耗时'],
    ['人工打回率', rate(sentBack.length,reviewed.length), 'inbox', '驳回或需求澄清 / 已评审任务'],
    ['重试率', rate(retried.length,tried.length), 'work', '重试超过一次 / 有执行尝试的任务'],
  ]"""
new_stats = """  const pct = (count,base)=>base ? Math.round(count/base*100) : null
  const stats = [
    {name:'任务总数', value:scopedIssues.length, icon:'layout-dashboard', tone:'blue', target:'work', hint:'任务工作台里的任务数', foot:`${doneIssues} 个已完成`},
    {name:'执行次数', value:runs, icon:'activity', tone:'violet', target:'work', hint:'任务执行次数（来自工作台用量）', foot:`${completed} 次完成 · ${failed} 次失败`},
    {name:'执行完成率', value:rate(completed,runs), icon:'check-circle', tone:'green', target:'work', hint:'执行完成次数 / 执行次数', progress:pct(completed,runs)},
    {name:'执行失败率', value:rate(failed,runs), icon:'circle-alert', tone:'amber', target:'work', hint:'执行失败或中止 / 执行次数', progress:pct(failed,runs)},
    {name:'平均耗时', value:duration, icon:'clock', tone:'blue', target:'work', hint:'每次任务执行的平均耗时', foot:`累计 ${Math.round(seconds/60)} 分钟`},
    {name:'人工打回率', value:rate(sentBack.length,reviewed.length), icon:'thumbs-down', tone:'amber', target:'inbox', hint:'驳回或需求澄清 / 已评审任务', progress:pct(sentBack.length,reviewed.length), foot:`已评审 ${reviewed.length} 个`},
    {name:'重试率', value:rate(retried.length,tried.length), icon:'refresh-cw', tone:'violet', target:'work', hint:'重试超过一次 / 有执行尝试的任务', progress:pct(retried.length,tried.length), foot:`有尝试 ${tried.length} 个`},
    {name:'完成任务', value:doneIssues, icon:'target', tone:'green', target:'work', hint:'状态为已完成的任务', progress:pct(doneIssues,scopedIssues.length)},
  ]"""
assert s.count(old_stats) == 1
s = s.replace(old_stats, new_stats)

# 2) 业务线对比：加完成率内联进度条
old_row = """      <td>${groupRuns}</td>
      <td>${groupDone}</td>
      <td><span class="pill ${groupDone?'success':'pending'}">${rate(groupDone,groupRuns)}</span></td>"""
new_row = """      <td>${groupRuns}</td>
      <td>${groupDone}</td>
      <td><div class="metrics-rate"><span class="pill ${groupDone?'success':'pending'}">${rate(groupDone,groupRuns)}</span><i class="metrics-rate-bar"><b style="width:${groupRuns?Math.round(groupDone/groupRuns*100):0}%"></b></i></div></td>"""
assert s.count(old_row) == 1
s = s.replace(old_row, new_row)

# 3) 指标卡渲染 + 新增任务状态分布面板
old_card = """  const statCard = ([name,value,target,hint])=>`<button type="button" class="stat stat-link" data-action="jump" data-target="${target}" ${groupAttr} title="${escape(hint)}"><span class="stat-icon blue">◒</span><span><small>${name}</small><strong>${value}</strong></span>${ico('arrow-up-right',12)}</button>`"""
new_card = """  const statCard = ({name,value,icon,tone,target,hint,foot,progress})=>`<button type="button" class="stat stat-link metric-card" data-action="jump" data-target="${target}" ${groupAttr} title="${escape(hint)}">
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
  const stateDist = stateTotal ? `<section class="panel metrics-states"><div class="panel-head"><h2>任务状态分布 <small>${stateTotal}</small></h2><span class="muted">点击状态回看板按状态过滤</span></div><div class="padded"><div class="metrics-state-bar">${stateRows.filter((row)=>row.count).map((row)=>`<i class="${stateTone[row.id]}" style="flex:${row.count}" title="${row.name} ${row.count} 个"></i>`).join('')}</div><ul class="metrics-state-legend">${stateRows.map((row)=>`<li><i class="${stateTone[row.id]}"></i><span>${row.name}</span><b>${row.count}</b><small>${stateTotal?Math.round(row.count/stateTotal*100):0}%</small></li>`).join('')}</ul></div></section>` : ''"""
assert s.count(old_card) == 1
s = s.replace(old_card, new_card)

# 4) 页面组装：插入状态分布
old_body = """<div class="stats">${stats.map(statCard).join('')}</div>${compare}"""
new_body = """<div class="stats metrics-stats">${stats.map(statCard).join('')}</div>${stateDist}${compare}"""
assert s.count(old_body) == 1
s = s.replace(old_body, new_body)

p.write_text(s)
print('metrics ui upgraded')
