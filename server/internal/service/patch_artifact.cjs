const fs = require('fs');
const path = '/home/chenguohong/go/src/openiter/server/internal/service/workboard.go';
let s = fs.readFileSync(path, 'utf8');

const anchor = `			// 事务外发 IM 通知（评审/失败）。
			go func(issue model.WorkIssue, status string) {`;
if (!s.includes(anchor)) { console.log('ANCHOR_NOT_FOUND'); process.exit(1); }

const insert = `			// 融合 Orca Artifacts：执行成功且产出足够长（>=200 字）时自动存为任务产物，
			// 评审人可在详情页直接预览/分享，不用手工复制评论正文。
			if execution.Status == "completed" && len(comment) >= 200 {
				artifact := model.WorkArtifact{
					ID: "artifact-" + id(), IssueID: key, ExecutionID: execution.ID,
					Name: "产出：" + issue.Title, ContentType: "text/markdown",
					Content: comment, Size: len(comment), Owner: issue.Owner,
					Space: issue.Space, OrgID: issue.OrgID, Created: now, Updated: now,
				}
				if data.WorkArtifacts == nil {
					data.WorkArtifacts = map[string]model.WorkArtifact{}
				}
				data.WorkArtifacts[artifact.ID] = artifact
			}
`;

s = s.replace(anchor, insert + anchor);
fs.writeFileSync(path, s);
console.log('PATCHED');
