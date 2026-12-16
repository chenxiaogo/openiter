const fs = require('fs');
const path = '/home/chenguohong/go/src/openiter/web/work.js';
let s = fs.readFileSync(path, 'utf8');

// ---- 1) 跳页按钮改为就地加载 ----
const f1 = "case 'work-elements': navigate('orca'); orca.issueId=id; orca.tab='elements'; await loadOrca(true); break";
const t1 = "case 'work-elements': await openWorkIssue(id); refreshContent(false); break";
if (!s.includes(f1)) { console.log('F1_NOT_FOUND'); process.exit(1); }
s = s.replace(f1, t1);

const f2 = "case 'work-reviews': navigate('orca'); await loadOrcaReviews(id); orca.tab='reviews'; refreshContent(false); break";
const t2 = "case 'work-reviews': await openWorkIssue(id); refreshContent(false); break";
if (!s.includes(f2)) { console.log('F2_NOT_FOUND'); process.exit(1); }
s = s.replace(f2, t2);

// ---- 3) 新动作分发：回传批注并修复、产物分享 ----
const f3 = "      case 'work-inbox-read': {";
const t3 = `      case 'work-reviews-send': {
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
      case 'work-inbox-read': {`;
if (!s.includes(f3)) { console.log('F3_NOT_FOUND'); process.exit(1); }
s = s.replace(f3, t3);

// ---- 4) 关闭详情时清 Orca 状态 ----
const f4 = "      case 'work-close': work.detail=''; refreshContent(false); break";
const t4 = "      case 'work-close': work.detail=''; work.issueElements=[]; work.issueReviews=[]; work.issueArtifacts=[]; refreshContent(false); break";
if (!s.includes(f4)) { console.log('F4_NOT_FOUND'); process.exit(1); }
s = s.replace(f4, t4);

fs.writeFileSync(path, s);
console.log('PATCHED');
