package engine

import (
	"sort"
	"strconv"

	"github.com/dills122/kyn/internal/changeset"
	"github.com/dills122/kyn/internal/policy"
)

// Status is a result's status (02-semantics.md §5).
type Status string

const (
	StatusPass    Status = "pass"
	StatusFail    Status = "fail"
	StatusInfo    Status = "info"
	StatusSkipped Status = "skipped"
)

// Reason is a skipped or failed result's reason code (02 §5).
type Reason string

const (
	ReasonRelatedMissing Reason = "related_missing"
	ReasonRelatedExists  Reason = "related_exists"
	ReasonRelatedAbsent  Reason = "related_absent"
	ReasonChangeType     Reason = "change_type"
	ReasonRemoved        Reason = "removed"
	ReasonMissing        Reason = "missing"
	ReasonNotTouched     Reason = "not_touched"
	ReasonTouched        Reason = "touched"
	ReasonExists         Reason = "exists"
)

// Text is the reason's 02 §5 text, or "" for the empty reason.
func (r Reason) Text() string {
	switch r {
	case ReasonRelatedMissing:
		return "related is missing"
	case ReasonRelatedExists:
		return "related exists"
	case ReasonRelatedAbsent:
		return "related is absent"
	case ReasonChangeType:
		return "no source has a listed changeType"
	case ReasonRemoved:
		return "removed by this change"
	case ReasonMissing:
		return "does not exist"
	case ReasonNotTouched:
		return "not touched"
	case ReasonTouched:
		return "was touched"
	case ReasonExists:
		return "exists but must not"
	}
	return ""
}

// ChangeTypeTrace is the changeType clause of an explain trace.
type ChangeTypeTrace struct {
	Value   []policy.ChangeType
	Matched bool // some source's status is listed
}

// SkipIfTrace is the skipIf clause of an explain trace: the state seen and
// whether skipIf alone skips the instance.
type SkipIfTrace struct {
	Value   policy.Gate
	State   State
	Skipped bool
}

// ExpectTrace is one expect value of an explain trace.
type ExpectTrace struct {
	Value  policy.Assertion
	Passed bool
	Cause  Reason // "" when Passed
}

// Trace is the explain trace of one result.
type Trace struct {
	ChangeType *ChangeTypeTrace // nil when the rule has no changeType
	SkipIf     *SkipIfTrace     // nil when SkipIf == "never"
	Expect     []ExpectTrace    // non-nil; empty when the instance was skipped
}

// Result is one evaluated instance.
type Result struct {
	Instance
	Status  Status
	Reason  Reason   // "" on pass and info
	Message string   // fail: authored, else the 02 §9 text; info: authored or ""; otherwise ""
	Flags   []string // the rule's flags when it applied, else empty (non-nil)
	Trace   Trace
}

// Summary is the 03 §8 summary. Evaluated is Passed + Failed + Info; Errors
// and Warnings count failed results of severity error and warn; Empty is true
// when no rule produced an instance.
type Summary struct {
	Evaluated, Passed, Failed, Info, Skipped, Errors, Warnings int
	Empty                                                      bool
}

// Run is the outcome of a check or explain. Every list is non-nil.
type Run struct {
	Mode                  changeset.Mode
	RemovalInfo           bool
	Rules                 []*policy.Rule // every rule, in ID order
	Summary               Summary
	Flags                 []string   // sorted union over applied results
	RulesWithoutInstances []string   // sorted IDs
	SetAside              []SetAside // sorted by rule ID, then path
	Results               []Result   // the Instances order
	FailOnEmpty           bool
	Headline              string // "PASS", "FAIL" or "NON-BLOCKING"
	HeadlineText          string // the 03 §6 text headline
	OK                    bool   // Exit == 0
	Exit                  int    // 0 or 1
}

// Evaluate turns a Resolution into a Run: per instance changeType, then
// skipIf, then expect (02-semantics.md §3 to §5, §7), then the summary, the
// flags, the headline and the exit (03-instances-and-reports.md §5, §6).
// Results keep the Instances order. Only opt.FailOn and opt.FailOnEmpty are
// read. explain calls Evaluate with FailOnEmpty false and always exits 0,
// whatever Run.Exit says (Decision 7).
func Evaluate(r *Resolution, opt Options) *Run {
	run := &Run{
		Mode:                  r.Set.Mode,
		RemovalInfo:           r.Set.RemovalInfo,
		Rules:                 append([]*policy.Rule{}, r.Rules...),
		Flags:                 []string{},
		RulesWithoutInstances: []string{},
		SetAside:              append([]SetAside{}, r.SetAside...),
		Results:               make([]Result, 0, len(r.Instances)),
		FailOnEmpty:           opt.FailOnEmpty,
	}

	hasInstance := map[string]bool{}
	var flags []string
	blocking := false
	for _, in := range r.Instances {
		hasInstance[in.Rule.ID] = true
		res := evaluateInstance(in)
		run.Results = append(run.Results, res)
		flags = append(flags, res.Flags...)
		switch res.Status {
		case StatusPass:
			run.Summary.Passed++
		case StatusInfo:
			run.Summary.Info++
		case StatusSkipped:
			run.Summary.Skipped++
		case StatusFail:
			run.Summary.Failed++
			switch in.Rule.Severity {
			case "error":
				run.Summary.Errors++
			case "warn":
				run.Summary.Warnings++
			}
			if blocks(in.Rule.Severity, opt.FailOn) {
				blocking = true
			}
		}
	}
	run.Summary.Evaluated = run.Summary.Passed + run.Summary.Failed + run.Summary.Info
	run.Summary.Empty = len(r.Instances) == 0

	sort.Strings(flags)
	for i, f := range flags {
		if i == 0 || f != flags[i-1] {
			run.Flags = append(run.Flags, f)
		}
	}
	for _, rule := range r.Rules {
		if !hasInstance[rule.ID] {
			run.RulesWithoutInstances = append(run.RulesWithoutInstances, rule.ID)
		}
	}
	sort.Strings(run.RulesWithoutInstances)

	switch {
	case blocking:
		run.Exit, run.Headline, run.HeadlineText = 1, "FAIL", "FAIL"
	case opt.FailOnEmpty && run.Summary.Empty:
		run.Exit, run.Headline, run.HeadlineText = 1, "FAIL", "FAIL (nothing matched: --fail-on-empty)"
	case run.Summary.Failed > 0:
		run.Headline, run.HeadlineText = "NON-BLOCKING", "NON-BLOCKING"
	case run.Summary.Evaluated > 0:
		run.Headline, run.HeadlineText = "PASS", "PASS"
	case run.Summary.Skipped > 0:
		run.Headline = "PASS"
		run.HeadlineText = "PASS (nothing evaluated: " + strconv.Itoa(run.Summary.Skipped) + " skipped)"
	default:
		run.Headline, run.HeadlineText = "PASS", "PASS (nothing matched)"
	}
	run.OK = run.Exit == 0
	return run
}

// severityRank orders severities for --fail-on; an unknown or empty value
// ranks as error, the --fail-on default.
func severityRank(s policy.Severity) int {
	switch s {
	case "info":
		return 0
	case "warn":
		return 1
	}
	return 2
}

// blocks reports whether a failure of severity s is at or above failOn
// (02 §8); the zero failOn is error.
func blocks(s, failOn policy.Severity) bool {
	return severityRank(s) >= severityRank(failOn)
}

// causeOrder is the 02 §5 order in which a failed result's reason is chosen.
var causeOrder = []Reason{ReasonRemoved, ReasonMissing, ReasonNotTouched, ReasonTouched, ReasonExists}

// evaluateInstance applies changeType, skipIf and expect to one instance.
// Both the changeType and the skipIf clause are always computed, so the
// trace reports them even when an earlier clause decided (Decision 5).
func evaluateInstance(in Instance) Result {
	rule := in.Rule
	res := Result{Instance: in, Flags: []string{}, Trace: Trace{Expect: []ExpectTrace{}}}

	ctExcluded := false
	if len(rule.ChangeType) > 0 {
		matched := sourceStatusListed(in.Sources, rule.ChangeType)
		res.Trace.ChangeType = &ChangeTypeTrace{Value: append([]policy.ChangeType{}, rule.ChangeType...), Matched: matched}
		ctExcluded = !matched
	}
	var skipReason Reason
	if rule.SkipIf != "" && rule.SkipIf != "never" {
		skipped, reason := skipIf(rule.SkipIf, in.State)
		res.Trace.SkipIf = &SkipIfTrace{Value: rule.SkipIf, State: in.State, Skipped: skipped}
		if skipped {
			skipReason = reason
		}
	}

	switch {
	case ctExcluded:
		res.Status, res.Reason = StatusSkipped, ReasonChangeType
		return res
	case skipReason != "":
		res.Status, res.Reason = StatusSkipped, skipReason
		return res
	}

	res.Flags = append(res.Flags, rule.Flags...)
	failed := map[Reason]bool{}
	for _, a := range rule.Expect {
		cause := expectCause(a, in.State, in.Touched)
		res.Trace.Expect = append(res.Trace.Expect, ExpectTrace{Value: a, Passed: cause == "", Cause: cause})
		if cause != "" {
			failed[cause] = true
		}
	}
	if len(failed) == 0 {
		res.Status = StatusPass
		if isNone(rule) {
			res.Status, res.Message = StatusInfo, rule.Message
		}
		return res
	}
	for _, c := range causeOrder {
		if failed[c] {
			res.Reason = c
			break
		}
	}
	res.Status = StatusFail
	res.Message = rule.Message
	if res.Message == "" {
		res.Message = generatedMessage(rule.ID, in.Related, res.Reason)
	}
	return res
}

// isNone reports whether the rule is informational (expect: none).
func isNone(r *policy.Rule) bool { return len(r.Expect) == 1 && r.Expect[0] == "none" }

// sourceStatusListed reports whether any source's status is listed (02 §7).
func sourceStatusListed(sources []changeset.Change, listed []policy.ChangeType) bool {
	for _, s := range sources {
		for _, ct := range listed {
			if string(s.Status) == string(ct) {
				return true
			}
		}
	}
	return false
}

// skipIf is the 02 §3 table: whether gate g skips an instance whose related
// path is in state st, and the skip's reason.
func skipIf(g policy.Gate, st State) (bool, Reason) {
	switch g {
	case "missing":
		return st == StateMissing, ReasonRelatedMissing
	case "exists":
		return st == StateExists, ReasonRelatedExists
	case "absent":
		return st == StateMissing || st == StateRemoved, ReasonRelatedAbsent
	}
	return false, ""
}

// expectCause is the 02 §4 and §5 tables: "" when assertion a holds for
// (st, touched), else the cause of its failure.
func expectCause(a policy.Assertion, st State, touched bool) Reason {
	switch a {
	case "touched":
		switch {
		case touched:
			return ""
		case st == StateRemoved:
			return ReasonRemoved
		case st == StateMissing:
			return ReasonMissing
		}
		return ReasonNotTouched
	case "untouched":
		switch {
		case st == StateRemoved:
			return ReasonRemoved
		case touched:
			return ReasonTouched
		}
		return ""
	case "exists":
		switch st {
		case StateExists:
			return ""
		case StateRemoved:
			return ReasonRemoved
		}
		return ReasonMissing
	case "absent":
		if st == StateExists {
			return ReasonExists
		}
		return ""
	}
	return "" // none
}

// generatedMessage is the 02 §9 message for a failure with the given reason.
func generatedMessage(ruleID, related string, reason Reason) string {
	switch reason {
	case ReasonRemoved:
		return ruleID + ": " + related + " was removed by this change"
	case ReasonMissing:
		return ruleID + ": " + related + " does not exist"
	case ReasonNotTouched:
		return ruleID + ": " + related + " was not touched"
	case ReasonTouched:
		return ruleID + ": " + related + " was touched"
	case ReasonExists:
		return ruleID + ": " + related + " exists but must not"
	}
	return ""
}
