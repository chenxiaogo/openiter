package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"openiter/internal/model"
)

// appState 用一行 BLOB 保存整个 model.Data：业务层仍是「全量快照 + 全量写回」语义，
// 只是持久化介质从 JSON 文件换成 SQLite，写入由 GORM 事务保证原子性。
type appState struct {
	ID      uint   `gorm:"primaryKey"`
	Payload []byte `gorm:"type:blob;not null"`
}

// appMeta 保存不随业务数据快照走的配置项（如 JWT 签名密钥）。
type appMeta struct {
	Key   string `gorm:"primaryKey;size:128"`
	Value string `gorm:"type:text"`
}

type Store struct {
	mu   sync.Mutex
	data Data
	db   *gorm.DB
}

// sqlitePath 把历史上的 *.json 状态路径映射为同名 *.db，
// 这样 OPENITER_STATE / 测试夹具无需改动，老 JSON 还能被自动导入。
func sqlitePath(path string) string {
	ext := filepath.Ext(path)
	if strings.EqualFold(ext, ".json") {
		// 保留旧版本从大写或混合大小写后缀生成的 SQLite 文件。
		if ext != ".json" {
			if _, err := os.Stat(path + ".db"); !os.IsNotExist(err) {
				return path + ".db"
			}
		}
		return strings.TrimSuffix(path, ext) + ".db"
	}
	return path
}

func Open(path string) (*Store, error) {
	dbPath := sqlitePath(path)
	if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// SQLite 是单写者：限制为一个连接并开启 WAL，避免并发 Update / Meta 写互相报 database is locked。
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		return nil, err
	}
	if err := db.Exec("PRAGMA synchronous=FULL").Error; err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(&appState{}, &appMeta{}); err != nil {
		return nil, err
	}

	s := &Store{db: db, data: Seed()}
	var row appState
	err = db.First(&row, 1).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		// 首次切到 SQLite 时，只从独立的历史 JSON 路径导入。
		if dbPath != path {
			if legacy, readErr := os.ReadFile(path); readErr == nil {
				if unmarshalErr := json.Unmarshal(legacy, &s.data); unmarshalErr != nil {
					return nil, unmarshalErr
				}
			} else if !os.IsNotExist(readErr) {
				return nil, readErr
			}
		}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(row.Payload, &s.data); err != nil {
			return nil, err
		}
	}
	s.data.Normalize()
	err = s.Update(func(data *Data) error {
		// 启动时一次性补齐内置业务线子能力目录：流水线阶段完全由它派生，
		// 老库里缺这条配置会退化成单阶段「需求理解」，与前端展示的阶段数对不上。
		// 放在启动迁移而不是 Normalize，是因为 Normalize 每次写入都会跑，
		// 用户主动删掉的业务线会被反复加回来。
		SeedAgentLines(data)
		model.RetireLegacyStorageLine(data)
		// 工作台示例：首次启动注入 Playbook / 定时任务 / 小队示例，降低上手门槛。
		// 用版本号控制「只注入一次」，用户删掉后重启不会复活。
		SeedWorkboardExamples(data)
		// 能力中心：清掉无关的 IoT 技能种子，补齐内置 Skills 与 MCP 服务目录。
		// 同样按版本号只跑一次，用户删掉后不复活。
		SeedCapabilities(data)
		// CLI 能力模板：按研发场景提供功能交付/缺陷修复/自动化测试等开箱配置，可按项目自定义 Skills。
		model.SeedCLIProfiles(data)
		// 执行器卡片：把 CLI 执行器目录补进「能力中心 → 执行器」，与聊天下拉同源。
		SeedExecutorCatalog(data)
		// 业务线贯穿：历史任务/运行没有 group 字段，补默认业务线，
		// 否则按业务线筛选时存量数据会整体消失。运行优先跟随其关联任务。
		for id, issue := range data.WorkIssues {
			if issue.Group == "" {
				issue.Group = "delivery"
				data.WorkIssues[id] = issue
			}
		}
		for id, run := range data.Runs {
			if run.Group == "" {
				if issue, ok := data.WorkIssues[run.WorkIssueID]; ok && issue.Group != "" {
					run.Group = issue.Group
				} else {
					for _, step := range run.Steps {
						if step.Kind == "agent" && step.Group != "" {
							run.Group = step.Group
							break
						}
					}
				}
				if run.Group == "" {
					run.Group = "delivery"
				}
				data.Runs[id] = run
			}
		}
		for id, execution := range data.ChatExecutions {
			if execution.Status == "running" {
				execution.Status = "failed"
				execution.Error = "服务重启，执行已中断。请检查项目中的改动后再重试。"
				data.ChatExecutions[id] = execution
				if _, exists := data.Sessions[execution.SessionID]; exists {
					data.Messages[execution.SessionID] = append(data.Messages[execution.SessionID], model.ChatMessage{ID: model.ChatExecutionReplyID(id), SessionID: execution.SessionID, Role: "assistant", Agent: execution.Executor, Content: execution.Error, At: time.Now().UTC()})
				}
			}
		}
		for id, job := range data.ExportQueue {
			if job.Status == "running" {
				job.Status = "queued"
				data.ExportQueue[id] = job
			}
		}
		for id, run := range data.Runs {
			if run.Status != "running" {
				continue
			}
			for i := range run.Steps {
				if run.Steps[i].Status != "running" {
					continue
				}
				run.Steps[i].Status = "failed"
				run.Steps[i].Error = "服务重启导致执行中断，请核对外部任务后重试"
				run.Steps[i].Finished = time.Now().UTC()
				run.Status = "failed"
				run.Record(run.Steps[i].ID, run.Steps[i].Error)
			}
			if run.Status == "failed" {
				data.Runs[id] = run
			}
		}
		return nil
	})
	return s, err
}

// Meta 读取独立配置项；不存在时返回 ok=false。
func (s *Store) Meta(key string) (string, bool) {
	var row appMeta
	if err := s.db.Where("key = ?", key).First(&row).Error; err != nil {
		return "", false
	}
	return row.Value, true
}

// SetMeta 写入独立配置项（ upsert ）。
func (s *Store) SetMeta(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, UpdateAll: true}).
		Create(&appMeta{Key: key, Value: value}).Error
}

func (s *Store) SnapshotData() (Data, error) {
	payload, err := s.Snapshot()
	if err != nil {
		return Data{}, err
	}
	var data Data
	if err := json.Unmarshal(payload, &data); err != nil {
		return Data{}, err
	}
	data.Normalize()
	return data, nil
}

func (s *Store) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Marshal(s.data)
}

func (s *Store) Update(fn func(*Data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	var next Data
	if err := json.Unmarshal(encoded, &next); err != nil {
		return err
	}
	next.Normalize()
	if err := fn(&next); err != nil {
		return err
	}
	encoded, err = json.Marshal(next)
	if err != nil {
		return err
	}
	if err := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, UpdateAll: true}).
		Create(&appState{ID: 1, Payload: encoded}).Error; err != nil {
		return err
	}
	s.data = next
	return nil
}
