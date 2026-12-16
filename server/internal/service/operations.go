package service

import (
	"fmt"
	"strings"
	"time"
)

func (a *Service) CollectEvidences(run Run) {
	_ = a.Update(func(d *Data) error {
		collectEvidences(d, run)
		return nil
	})
}

func collectEvidences(d *Data, run Run) {
	if latest, exists := d.Runs[run.ID]; exists && !latest.Updated.Equal(run.Updated) {
		return
	}
	var text strings.Builder
	fmt.Fprintf(&text, "# 证据清单 · %s\n\n", run.Intent.Title)
	for _, step := range run.Steps {
		if step.Output == "" && step.Error == "" {
			continue
		}
		fmt.Fprintf(&text, "## %s\n\n%s\n", step.Name, step.Output)
		if step.Error != "" {
			fmt.Fprintf(&text, "异常：%s\n", step.Error)
		}
	}
	key := run.ID + "|evidence"
	d.Evidences[key] = Evidence{ID: key, RunID: run.ID, Node: "all", Kind: "evidence", Title: "运行证据清单", Content: text.String(), Space: run.Space, Created: time.Now().UTC()}
}
