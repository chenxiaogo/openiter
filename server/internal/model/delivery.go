package model

import (
	"sort"
	"time"
)

type GatePolicy struct {
	ID               string `json:"id"`
	Gate             string `json:"gate"`
	WhenExpr         string `json:"whenExpr,omitempty"`
	Priority         string `json:"priority,omitempty"`
	ArtifactRequired string `json:"artifactRequired,omitempty"`
	AutoPassAllowed  bool   `json:"autoPassAllowed,omitempty"`
	ApproverRole     string `json:"approverRole,omitempty"`
}

type Artifact struct {
	ID       string    `json:"id"`
	RunID    string    `json:"runId"`
	Node     string    `json:"node"`
	Kind     string    `json:"kind"`
	Path     string    `json:"path"`
	Checksum string    `json:"checksum"`
	Size     int       `json:"size"`
	Space    string    `json:"space"`
	Created  time.Time `json:"created"`
}

type DraftPR struct {
	ID         string    `json:"id"`
	RunID      string    `json:"runId"`
	Branch     string    `json:"branch"`
	SessionLog string    `json:"sessionLog"`
	Status     string    `json:"status"`
	Approver   string    `json:"approver,omitempty"`
	GateResult string    `json:"gateResult,omitempty"`
	Evidence   []string  `json:"evidence,omitempty"`
	Space      string    `json:"space"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

type Deployment struct {
	ID         string    `json:"id"`
	RunID      string    `json:"runId"`
	Job        string    `json:"job"`
	Version    string    `json:"version"`
	Env        string    `json:"env"`
	Status     string    `json:"status"`
	RollbackTo string    `json:"rollbackTo,omitempty"`
	Health     string    `json:"health,omitempty"`
	Space      string    `json:"space"`
	Started    time.Time `json:"started"`
	Finished   time.Time `json:"finished,omitempty"`
}

type Audit struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	Target     string    `json:"target"`
	Detail     string    `json:"detail,omitempty"`
	Space      string    `json:"space"`
	OrgID      string    `json:"orgId,omitempty"`
	IP         string    `json:"ip,omitempty"`
	Method     string    `json:"method,omitempty"`
	Path       string    `json:"path,omitempty"`
	Query      string    `json:"query,omitempty"`
	Request    string    `json:"request,omitempty"`
	Response   string    `json:"response,omitempty"`
	Status     int       `json:"status,omitempty"`
	DurationMS int64     `json:"durationMs,omitempty"`
	At         time.Time `json:"at"`
}

type Quota struct {
	Space         string `json:"space"`
	RunnerMinutes int    `json:"runnerMinutes"`
	ModelTokens   int    `json:"modelTokens"`
	Concurrency   int    `json:"concurrency"`
	UsedMinutes   int    `json:"usedMinutes"`
	UsedTokens    int    `json:"usedTokens"`
}

type Workspace struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
	Level  string `json:"level"`
	Shared bool   `json:"shared"`
}

func GatePolicies() []GatePolicy {
	return []GatePolicy{
		{ID: "g1", Gate: "G1", WhenExpr: "priority in P0,P1", Priority: "P0,P1", ArtifactRequired: "proposal.md,specs/", AutoPassAllowed: false, ApproverRole: "lead"},
		{ID: "g2", Gate: "G2", WhenExpr: "type==requirement", ArtifactRequired: "report.md", AutoPassAllowed: false, ApproverRole: "qa"},
		{ID: "cr", Gate: "CR", WhenExpr: "always", ArtifactRequired: "diff.patch", AutoPassAllowed: false, ApproverRole: "lead"},
	}
}

func RollbackToVersion(deployments []Deployment, current Deployment) string {
	versions := make([]string, 0)
	for _, item := range deployments {
		if item.Env != current.Env || item.Status != "completed" || item.Version == "" || item.Version == current.Version {
			continue
		}
		versions = append(versions, item.Version)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(versions)))
	if len(versions) > 0 {
		return versions[0]
	}
	return "v0"
}
