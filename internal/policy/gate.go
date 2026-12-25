package policy

import (
	"fmt"
	"strings"
)

type pairState int

const (
	stExists pairState = iota
	stRemoved
	stMissing
)

// gatePair is one reachable (related state, touched) combination of 02 section 4.
type gatePair struct {
	state   pairState
	touched bool
}

var reachablePairs = []gatePair{
	{stExists, true},
	{stExists, false},
	{stRemoved, false},
	{stMissing, false},
}

func (p gatePair) holds(a Assertion) bool {
	switch a {
	case "touched":
		return p.touched
	case "untouched":
		return !p.touched && p.state != stRemoved
	case "exists":
		return p.state == stExists
	case "absent":
		return p.state == stRemoved || p.state == stMissing
	}
	return false
}

// reachable reports whether the assertions can pass, and whether they can
// fail, over the pairs the gate does not skip.
func reachable(e []Assertion, g Gate) (canPass, canFail bool) {
	for _, p := range reachablePairs {
		switch g {
		case "missing":
			if p.state == stMissing {
				continue
			}
		case "exists":
			if p.state == stExists {
				continue
			}
		}
		all := true
		for _, a := range e {
			if !p.holds(a) {
				all = false
				break
			}
		}
		if all {
			canPass = true
		} else {
			canFail = true
		}
	}
	return canPass, canFail
}

// checkRule7 rejects an expect that can never pass or never fail under the
// rule's skipIf. expect: none is exempt.
func (r *Rule) checkRule7() *Error {
	if r.isNone() {
		return nil
	}
	canPass, canFail := reachable(r.Expect, r.SkipIf)
	if canPass && canFail {
		return nil
	}
	x := string(r.Expect[0])
	if len(r.Expect) > 1 {
		parts := make([]string, len(r.Expect))
		for i, a := range r.Expect {
			parts[i] = string(a)
		}
		x = "[" + strings.Join(parts, ", ") + "]"
	}
	gate := "no skipIf"
	if r.SkipIf != "" && r.SkipIf != "never" {
		gate = "skipIf: " + string(r.SkipIf)
	}
	if !canPass {
		return r.Errorf("expect", fmt.Sprintf("expect %s can never pass with %s, so the rule could only fail; change expect or skipIf", x, gate))
	}
	return r.Errorf("expect", fmt.Sprintf("expect %s can never fail with %s, so it checks nothing; use expect: none with flags to report without failing", x, gate))
}
