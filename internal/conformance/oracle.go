package conformance

// The layer 1 oracle, written from 02-semantics.md §3-§5 and §9 and
// 04-grammar.md validation rules 6-7 alone. It must not import any
// implementation package (07 Oracles).

// gitPairs are the four reachable (state, touched) pairs of 02 §4.
var gitPairs = []struct {
	state   string
	touched bool
}{
	{"exists", true},
	{"exists", false},
	{"removed", false},
	{"missing", false},
}

// Skips reports whether skipIf skips a related path in state (02 §3).
func Skips(skipIf, state string) bool {
	switch skipIf {
	case "missing":
		return state == "missing"
	case "exists":
		return state == "exists"
	case "absent":
		return state == "missing" || state == "removed"
	}
	return false
}

// SkipReason is the 02 §5 reason code of a skipIf skip.
func SkipReason(skipIf string) string {
	return map[string]string{
		"missing": "related_missing",
		"exists":  "related_exists",
		"absent":  "related_absent",
	}[skipIf]
}

// Holds reports whether one expect value is true (02 §4).
func Holds(value, state string, touched bool) bool {
	switch value {
	case "touched":
		return touched
	case "untouched":
		return !touched && state != "removed"
	case "exists":
		return state == "exists"
	case "absent":
		return state == "removed" || state == "missing"
	case "none":
		return true
	}
	panic("unknown expect value " + value)
}

// Cause is the reason a failed expect value gives (02 §5 reason selection).
func Cause(value, state string) string {
	switch value {
	case "touched":
		switch state {
		case "removed":
			return "removed"
		case "missing":
			return "missing"
		}
		return "not_touched"
	case "exists":
		if state == "removed" {
			return "removed"
		}
		return "missing"
	case "untouched":
		if state == "removed" {
			return "removed"
		}
		return "touched"
	case "absent":
		return "exists"
	}
	panic("no cause for " + value)
}

// reasonRank is the 02 §5 order among causes of failed assertions.
var reasonRank = map[string]int{"removed": 0, "missing": 1, "not_touched": 2, "touched": 3, "exists": 4}

// generated is the 02 §9 message text after "<ruleId>: <related> ".
var generated = map[string]string{
	"removed":     "was removed by this change",
	"missing":     "does not exist",
	"not_touched": "was not touched",
	"touched":     "was touched",
	"exists":      "exists but must not",
}

func isNone(expect []string) bool { return len(expect) == 1 && expect[0] == "none" }

// Accepts applies validation rules 6 and 7 (04 Validation) to a combination.
func Accepts(skipIf string, expect []string) bool {
	if isNone(expect) {
		return true // rule 7 exempts none; rule 6 allows absent with none
	}
	if skipIf == "absent" {
		return false // rule 6
	}
	canPass, canFail := false, false
	for _, p := range gitPairs {
		if Skips(skipIf, p.state) {
			continue
		}
		all := true
		for _, v := range expect {
			all = all && Holds(v, p.state, p.touched)
		}
		if all {
			canPass = true
		} else {
			canFail = true
		}
	}
	return canPass && canFail // rule 7
}

// Outcome is the oracle's per-pair evaluation: "skipped" with the skip reason,
// "info", "pass", or "fail" with the earliest cause (02 §5 order).
func Outcome(skipIf string, expect []string, state string, touched bool) (status, reason string) {
	if Skips(skipIf, state) {
		return "skipped", SkipReason(skipIf)
	}
	if isNone(expect) {
		return "info", ""
	}
	for _, v := range expect {
		if Holds(v, state, touched) {
			continue
		}
		if r := Cause(v, state); reason == "" || reasonRank[r] < reasonRank[reason] {
			reason = r
		}
	}
	if reason == "" {
		return "pass", ""
	}
	return "fail", reason
}

// GeneratedMessage is the 02 §9 text: "<ruleID>: <related> <text>".
func GeneratedMessage(ruleID, related, reason string) string {
	return ruleID + ": " + related + " " + generated[reason]
}
