const fs = require('fs');
const path = '/home/chenguohong/go/src/openiter/web/work.js';
let s = fs.readFileSync(path, 'utf8');

const anchor = "import { orca, loadOrca, loadOrcaReviews } from './orca.js'";
if (!s.includes(anchor)) { console.log('ANCHOR_NOT_FOUND'); process.exit(1); }
const fn = anchor + `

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
}`;
s = s.replace(anchor, fn);
fs.writeFileSync(path, s);
console.log('PATCHED');
