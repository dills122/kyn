package policy

import (
	"fmt"
	"strings"

	"github.com/dills122/kyn/internal/glob"
)

// has reports whether the rule wrote the field's key.
func (r *Rule) has(field string) bool {
	for _, f := range r.fields {
		if f.name == field {
			return true
		}
	}
	return false
}

func (r *Rule) isNone() bool { return len(r.Expect) == 1 && r.Expect[0] == "none" }

// validate runs pass 2 for one rule: validation rules 2 to 6 and 8, checked in
// the order 2, 5, 6, 3/4, 8. The first failure is returned. On success it
// sets r.Selector and r.Related.
func validate(r *Rule) *Error {
	// Rule 2: match.
	if !r.has("match") {
		return r.Errorf("match", "is required; write at least one glob that selects the rule's source files")
	}
	if len(r.Match) == 0 {
		return r.Errorf("match", "is empty; write at least one glob that selects the rule's source files")
	}
	var matchGlobs []*glob.Glob
	for _, g := range r.Match {
		cg, err := glob.Compile(g, true)
		if err != nil {
			return r.Errorf("match", err.Error())
		}
		matchGlobs = append(matchGlobs, cg)
	}
	for _, g := range r.Exclude {
		if _, err := glob.Compile(g, false); err != nil {
			return r.Errorf("exclude", err.Error())
		}
	}
	sel, err := glob.NewSelector(r.Match, r.Exclude)
	if err != nil {
		field := "match"
		if strings.HasPrefix(err.Error(), "exclude ") {
			field = "exclude"
		}
		return r.Errorf(field, err.Error())
	}

	// Rule 5: expect.
	if e := r.checkExpect(); e != nil {
		return e
	}

	// Rule 6.
	if e := r.checkRule6(); e != nil {
		return e
	}

	// Rules 3 and 4: related.
	if r.has("related") {
		tpl, err := glob.ParseTemplateWith(r.RelatedText, sel, glob.Options{ExcludeRelated: r.ExcludeRelated})
		if err != nil {
			text := err.Error()
			field := "related"
			switch {
			case strings.HasPrefix(text, "match "):
				field = "match"
			case strings.HasPrefix(text, "exclude "):
				field = "exclude"
			}
			return r.Errorf(field, text)
		}
		r.Related = tpl
	} else {
		for i, cg := range matchGlobs {
			if caps := cg.Captures(); len(caps) > 0 {
				return r.Errorf("match", fmt.Sprintf(
					"glob %q: capture {%s} is never used, because the rule has no related; write * in its place or add related",
					r.Match[i], caps[0].Name))
			}
		}
	}

	// Rule 7: reachable states.
	if e := r.checkRule7(); e != nil {
		return e
	}

	// Rule 8: informational rules.
	if r.isNone() {
		if r.has("severity") && r.Severity != "info" {
			return r.Errorf("severity", "expect: none rules are informational and must use severity: info; remove severity or choose another expect")
		}
		if r.Message == "" && len(r.Flags) == 0 {
			return r.Errorf("expect", "expect: none needs a message or flags, or the rule reports nothing; add one")
		}
	}

	r.Selector = sel
	return nil
}

func (r *Rule) checkExpect() *Error {
	if !r.has("expect") {
		return r.Errorf("expect", "is required; write what must be true of the related file (touched, untouched, exists or absent), or none for a rule that only reports")
	}
	if len(r.Expect) == 0 {
		return r.Errorf("expect", "is empty; write what must be true of the related file (touched, untouched, exists or absent), or none for a rule that only reports")
	}
	set := map[Assertion]bool{}
	for _, a := range r.Expect {
		switch a {
		case "touched", "untouched", "exists", "absent", "none":
			set[a] = true
		case "missing":
			return r.Errorf("expect", "missing is a skipIf state, not an expect value; write absent to require that the related file does not exist")
		default:
			return r.Errorf("expect", fmt.Sprintf("%q is not an expect value; use touched, untouched, exists, absent or none", string(a)))
		}
	}
	if set["none"] && len(set) > 1 {
		return r.Errorf("expect", "none stands alone; remove it or the other values")
	}
	if set["touched"] && set["untouched"] {
		return r.Errorf("expect", "touched and untouched contradict each other; keep one of them")
	}
	if set["exists"] && set["absent"] {
		return r.Errorf("expect", "exists and absent contradict each other; keep one of them")
	}
	return nil
}

func (r *Rule) checkRule6() *Error {
	hasRelated := r.has("related")
	if !hasRelated && !r.isNone() {
		return r.Errorf("related", "is required unless expect: none; add the path of the related file, or use expect: none for a rule that only reports")
	}
	if r.has("skipIf") && !hasRelated {
		return r.Errorf("skipIf", "requires related, because it looks at the related file; add related or remove skipIf")
	}
	if r.has("excludeRelated") && !hasRelated {
		return r.Errorf("excludeRelated", "requires related, because it decides whether paths shaped like related are set aside; add related or remove excludeRelated")
	}
	if r.has("skipIf") {
		switch r.SkipIf {
		case "missing", "exists":
		case "removed", "absent":
			if r.SkipIf == "removed" || !r.isNone() {
				return r.Errorf("skipIf", "absent is allowed only with expect: none; a removal never skips a rule that asserts something")
			}
		default:
			return r.Errorf("skipIf", fmt.Sprintf("%q is not a skipIf value; use missing or exists, or absent with expect: none", string(r.SkipIf)))
		}
	}
	if r.has("changeType") && len(r.ChangeType) == 0 {
		return r.Errorf("changeType", "is empty; remove the key to apply to every change type")
	}
	for _, c := range r.ChangeType {
		switch c {
		case "added", "modified", "renamed":
		default:
			return r.Errorf("changeType", fmt.Sprintf("%q is not a change type; use added, modified or renamed", string(c)))
		}
	}
	if r.has("severity") {
		switch r.Severity {
		case "info", "warn", "error":
		default:
			return r.Errorf("severity", fmt.Sprintf("%q is not a severity; use info, warn or error", string(r.Severity)))
		}
	}
	return nil
}
