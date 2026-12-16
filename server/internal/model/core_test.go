package model

import "testing"

func TestResolveNodeAgentByCapability(t *testing.T) {
	configs := map[string]Config{
		"coder-old":  {ID: "coder-old", Kind: "agent", Name: "旧开发", Group: "delivery", Category: "coding"},
		"coder-new":  {ID: "coder-new", Kind: "agent", Name: "新开发", Group: "delivery", Category: "coding", Version: 2},
		"tester":     {ID: "tester", Kind: "agent", Name: "测试", Group: "delivery", Category: "testing", Version: 1},
		"ops-helper": {ID: "ops-helper", Kind: "executor", Name: "执行器"},
	}
	node := Node{ID: "implement", Name: "功能开发", Kind: "agent", Group: "delivery", Category: "coding"}
	resolved, err := ResolveNodeAgent(node, configs)
	if err != nil {
		t.Fatalf("ResolveNodeAgent() error = %v", err)
	}
	if resolved.Agent != "coder-new" {
		t.Fatalf("expected published agent coder-new, got %q", resolved.Agent)
	}
	if resolved.Group != "delivery" || resolved.Category != "coding" {
		t.Fatalf("capability binding lost: %+v", resolved)
	}
}

func TestResolveNodeAgentExplicitAgent(t *testing.T) {
	configs := map[string]Config{
		"tester": {ID: "tester", Kind: "agent", Name: "测试", Group: "delivery", Category: "testing"},
	}
	node := Node{ID: "verify", Name: "验证", Kind: "agent", Agent: "tester"}
	resolved, err := ResolveNodeAgent(node, configs)
	if err != nil {
		t.Fatalf("ResolveNodeAgent() error = %v", err)
	}
	if resolved.Agent != "tester" || resolved.Group != "delivery" || resolved.Category != "testing" {
		t.Fatalf("explicit agent not normalized: %+v", resolved)
	}
}

func TestResolveNodeAgentLegacyRole(t *testing.T) {
	configs := map[string]Config{
		"coder": {ID: "coder", Kind: "agent", Name: "功能开发", Role: "coder"},
	}
	node := Node{ID: "implement", Name: "功能开发", Kind: "agent", Group: "delivery", Category: "coding"}
	resolved, err := ResolveNodeAgent(node, configs)
	if err != nil {
		t.Fatalf("ResolveNodeAgent() error = %v", err)
	}
	if resolved.Agent != "coder" || resolved.Group != "delivery" || resolved.Category != "coding" {
		t.Fatalf("legacy role was not mapped: %+v", resolved)
	}
}

func TestResolveNodeAgentMissingCapability(t *testing.T) {
	configs := map[string]Config{
		"tester": {ID: "tester", Kind: "agent", Name: "测试", Group: "delivery", Category: "testing"},
	}
	node := Node{ID: "implement", Name: "功能开发", Kind: "agent", Group: "delivery", Category: "coding"}
	if _, err := ResolveNodeAgent(node, configs); err == nil {
		t.Fatal("expected missing capability error")
	}
}

func TestValidateNodesAllowsCapabilityBinding(t *testing.T) {
	configs := map[string]Config{
		"coder": {ID: "coder", Kind: "agent", Name: "开发", Group: "delivery", Category: "coding"},
	}
	nodes := []Node{{ID: "implement", Name: "功能开发", Kind: "agent", Group: "delivery", Category: "coding"}}
	if err := ValidateNodes(nodes, configs); err != nil {
		t.Fatalf("ValidateNodes() error = %v", err)
	}
}

func TestRollbackToVersion(t *testing.T) {
	current := Deployment{Env: "production", Version: "v9", Status: "completed"}
	eligible := Deployment{Env: "production", Version: "v4", Status: "completed"}
	cases := []struct {
		name        string
		deployments []Deployment
		want        string
	}{
		{
			name: "highest eligible version in unsorted history",
			deployments: []Deployment{
				{Env: "production", Version: "v2", Status: "completed"},
				eligible,
				{Env: "production", Version: "v3", Status: "completed"},
			},
			want: "v4",
		},
		{
			name: "ignore deployments from another environment",
			deployments: []Deployment{
				{Env: "staging", Version: "v8", Status: "completed"},
				eligible,
			},
			want: "v4",
		},
		{
			name: "ignore deployments that did not complete",
			deployments: []Deployment{
				{Env: "production", Version: "v8", Status: "failed"},
				{Env: "production", Version: "v7", Status: "running"},
				eligible,
			},
			want: "v4",
		},
		{
			name:        "ignore current version",
			deployments: []Deployment{current, eligible},
			want:        "v4",
		},
		{
			name:        "ignore empty version",
			deployments: []Deployment{{Env: "production", Status: "completed"}},
			want:        "v0",
		},
		{
			name: "empty history uses fallback",
			want: "v0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RollbackToVersion(tc.deployments, current); got != tc.want {
				t.Errorf("RollbackToVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}
