package engine

import (
	"github.com/dills122/kyn/internal/changeset"
)

// RulePreview is one rule of the resolve preview (03 §9).
type RulePreview struct {
	RuleID    string
	SetAside  []string   // sorted paths
	Instances []Instance // sorted by Name
}

// Preview is the --dry-run-resolve model (03 §8, §9). Every list is non-nil.
type Preview struct {
	Mode             changeset.Mode
	RemovalInfo      bool
	ChangedFiles     []string // Set.Touched paths, every one (dropped included)
	RemovedFiles     []string // Set.Removed
	DroppedFiles     []string // Set.Dropped
	MatchedInstances int
	Rules            []RulePreview // every rule, zeros included
	Exit             int           // 1 when opt.FailOnEmpty and MatchedInstances == 0, else 0
}

// NewPreview turns a Resolution into the preview. It evaluates nothing; only
// opt.FailOnEmpty is read.
func NewPreview(r *Resolution, opt Options) *Preview {
	pv := &Preview{
		Mode:         r.Set.Mode,
		RemovalInfo:  r.Set.RemovalInfo,
		ChangedFiles: make([]string, 0, len(r.Set.Touched)),
		RemovedFiles: append([]string{}, r.Set.Removed...),
		DroppedFiles: append([]string{}, r.Set.Dropped...),
		Rules:        make([]RulePreview, 0, len(r.Rules)),
	}
	for _, c := range r.Set.Touched {
		pv.ChangedFiles = append(pv.ChangedFiles, c.Path)
	}
	index := make(map[string]int, len(r.Rules))
	for i, rule := range r.Rules {
		index[rule.ID] = i
		pv.Rules = append(pv.Rules, RulePreview{RuleID: rule.ID, SetAside: []string{}, Instances: []Instance{}})
	}
	// Resolution lists are sorted by rule, then name or path, so appending
	// keeps each rule's lists sorted.
	for _, in := range r.Instances {
		rp := &pv.Rules[index[in.Rule.ID]]
		rp.Instances = append(rp.Instances, in)
		pv.MatchedInstances++
	}
	for _, a := range r.SetAside {
		rp := &pv.Rules[index[a.RuleID]]
		rp.SetAside = append(rp.SetAside, a.Path)
	}
	if opt.FailOnEmpty && pv.MatchedInstances == 0 {
		pv.Exit = 1
	}
	return pv
}
