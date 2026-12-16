package model

import "time"

// AgentDevice 是一台主动连接平台的本机代理。
type AgentDevice struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	User        string    `json:"user"`
	Space       string    `json:"space"`
	OS          string    `json:"os,omitempty"`
	Hostname    string    `json:"hostname,omitempty"`
	IP          string    `json:"ip,omitempty"`
	ConnectedAt time.Time `json:"connectedAt"`
	LastSeen    time.Time `json:"lastSeen"`
	Online      bool      `json:"online"`
}

type ConfigDispatch struct {
	ID         string          `json:"id"`
	DeviceID   string          `json:"deviceId"`
	Owner      string          `json:"owner"`
	Space      string          `json:"space"`
	Target     string          `json:"target"`
	Scope      string          `json:"scope"`
	ProjectDir string          `json:"projectDir,omitempty"`
	Status     string          `json:"status"`
	Protect    bool            `json:"protect"`
	RestoredAt *time.Time      `json:"restoredAt,omitempty"`
	Error      string          `json:"error,omitempty"`
	Files      []ExportFile    `json:"files,omitempty"`
	Installed  []InstalledFile `json:"installed,omitempty"`
	Created    time.Time       `json:"created"`
}

// AgentTask 是平台经长连接下发给本机代理的任务。
type AgentTask struct {
	ID        string       `json:"id"`
	Action    string       `json:"action"`
	Target    string       `json:"target"`
	Scope     string       `json:"scope"`
	Files     []ExportFile `json:"files"`
	CreatedAt time.Time    `json:"createdAt"`
}

// AgentResult 是本机代理回传的执行结果。
type AgentResult struct {
	TaskID string          `json:"taskId"`
	OK     bool            `json:"ok"`
	Files  []InstalledFile `json:"files,omitempty"`
	Error  string          `json:"error,omitempty"`
	At     time.Time       `json:"at"`
}
