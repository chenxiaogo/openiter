const fs = require('fs');
const path = '/home/chenguohong/go/src/openiter/web/work.js';
let s = fs.readFileSync(path, 'utf8');

// ---- 详情页：在 usage line 后插入 Orca 面板调用 ----
const f2 = '    ${workIssueUsageLine(issue)}';
if (!s.includes(f2)) { console.log('F2_NOT_FOUND'); process.exit(1); }
s = s.replace(f2, '    ${workIssueUsageLine(issue)}\n    ${workOrcaSection(issue)}');

// ---- Orca 融合面板函数 ----
const anchor = '// 子任务：同 stage 并行执行，后一 stage 等前一 stage 全部完成（有序屏障）。';
if (!s.includes(anchor)) { console.log('F3_NOT_FOUND'); process.exit(1); }
const fn = `// workOrcaSection 任务详情内嵌的 Orca 能力面板：抓取元素、行内批注、关联产物。
// 融合点：看板任务与 Orca 能力共享 issueId，数据就地展示，不再跳页。
function workOrcaSection(issue) {
  const elements=work.issueElements||[]
  const reviews=work.issueReviews||[]
  const artifacts=work.issueArtifacts||[]
  if (!elements.length && !reviews.length && !artifacts.length) return ''
  const pending=reviews.filter((item)=>!item.resolved&&!item.sentToAgent).length
  const parts=[]
  if (elements.length) {
    const rows=elements.map((item)=>'<li><header><b>&lt;'+escape(item.tagName)+'&gt; '+escape(item.selector)+'</b><small>'+cwClock(item.at)+'</small></header>'+(item.note?'<p>批注：'+escape(item.note)+'</p>':'')+'</li>').join('')
    parts.push('<details class="work-logs"><summary>页面元素 <small>'+elements.length+' 个</small></summary><ul class="work-list">'+rows+'</ul></details>')
  }
  if (reviews.length) {
    const rows=reviews.map((item)=>'<li class="'+(item.resolved?'read':'')+'"><header><b>'+escape(item.file)+(item.line?':'+item.line:'')+'</b><span class="pill '+(item.sentToAgent?'success':'warning')+'">'+(item.sentToAgent?'已回传':'待回传')+'</span></header><p>'+escape(item.content)+'</p></li>').join('')
    const sendBtn=pending?'<div class="actions"><button type="button" class="button primary" data-action="work-reviews-send" data-id="'+escape(issue.id)+'">回传并修复</button></div>':''
    parts.push('<details class="work-logs" open><summary>行内批注 <small>'+pending+' 条待回传</small></summary><ul class="work-list">'+rows+'</ul>'+sendBtn+'</details>')
  }
  if (artifacts.length) {
    const rows=artifacts.map((item)=>'<li><header><b>'+escape(item.name)+'</b><span class="pill pending">'+escape(item.contentType)+'</span></header><div class="actions"><button type="button" class="button" data-action="work-artifact-share" data-id="'+escape(item.id)+'">分享</button></div></li>').join('')
    parts.push('<details class="work-logs"><summary>关联产物 <small>'+artifacts.length+' 份</small></summary><ul class="work-list">'+rows+'</ul></details>')
  }
  return '<h3>Orca 能力</h3>'+parts.join('')
}

`;
s = s.replace(anchor, fn + anchor);
fs.writeFileSync(path, s);
console.log('PATCHED');
