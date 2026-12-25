package policy

import (
	"regexp"
	"strings"
)

// A small YAML writer for generated configs. A node is written in block or
// flow style; a block node inside a flow node is written in flow style.

type scalarStyle int

const (
	stylePlain scalarStyle = iota
	styleDouble
	styleSingle
	styleLiteral // |- in block context, double quotes in flow context
	styleRaw     // written as given: integers, booleans, null
)

type ynode struct {
	kind   byte // 's' scalar, 'm' mapping, 'q' sequence, 'a' alias
	str    string
	style  scalarStyle
	anchor string // for an alias, the anchor it refers to
	keys   []*ynode
	vals   []*ynode
	items  []*ynode
	flow   bool
}

func yscalar(s string, style scalarStyle) *ynode { return &ynode{kind: 's', str: s, style: style} }
func yraw(s string) *ynode                       { return yscalar(s, styleRaw) }
func yalias(name string) *ynode                  { return &ynode{kind: 'a', anchor: name} }

func (n *ynode) set(k, v *ynode) { n.keys = append(n.keys, k); n.vals = append(n.vals, v) }

var plainSafe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_./-]*( [A-Za-z0-9_./-]+)*$`)

// canPlain reports whether s reads back as the same string when written
// plain, in block and flow context.
func canPlain(s string) bool {
	switch strings.ToLower(s) {
	case "true", "false", "null", "yes", "no", "on", "off", "y", "n", "nan", "inf":
		return false
	}
	return plainSafe.MatchString(s)
}

func (n *ynode) token() string {
	switch n.style {
	case stylePlain:
		if canPlain(n.str) {
			return n.str
		}
	case styleSingle:
		return "'" + strings.ReplaceAll(n.str, "'", "''") + "'"
	case styleRaw:
		return n.str
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(n.str) + `"`
}

func anchorPrefix(n *ynode) string {
	if n.anchor != "" && n.kind != 'a' {
		return "&" + n.anchor + " "
	}
	return ""
}

// inline writes n in flow style.
func inline(b *strings.Builder, n *ynode) {
	b.WriteString(anchorPrefix(n))
	switch n.kind {
	case 'a':
		b.WriteString("*" + n.anchor)
	case 's':
		b.WriteString(n.token())
	case 'q':
		b.WriteString("[")
		for i, it := range n.items {
			if i > 0 {
				b.WriteString(", ")
			}
			inline(b, it)
		}
		b.WriteString("]")
	case 'm':
		b.WriteString("{")
		for i := range n.keys {
			if i > 0 {
				b.WriteString(", ")
			}
			inline(b, n.keys[i])
			b.WriteString(": ")
			inline(b, n.vals[i])
		}
		b.WriteString("}")
	}
}

// block writes a mapping in block style at the given indent.
func block(b *strings.Builder, n *ynode, indent int) {
	pad := strings.Repeat(" ", indent)
	for i, k := range n.keys {
		v := n.vals[i]
		b.WriteString(pad)
		inline(b, k)
		b.WriteString(":")
		switch {
		case v.kind == 'm' && !v.flow && len(v.keys) > 0:
			if v.anchor != "" {
				b.WriteString(" &" + v.anchor)
			}
			b.WriteString("\n")
			block(b, v, indent+2)
		case v.kind == 'q' && !v.flow && len(v.items) > 0:
			if v.anchor != "" {
				b.WriteString(" &" + v.anchor)
			}
			b.WriteString("\n")
			for _, it := range v.items {
				b.WriteString(pad + "  - ")
				inline(b, it)
				b.WriteString("\n")
			}
		case v.kind == 's' && v.style == styleLiteral && v.str != "" && !strings.ContainsAny(v.str, "\n\\\"") &&
			strings.TrimSpace(v.str) == v.str:
			b.WriteString(" " + anchorPrefix(v) + "|-\n" + pad + "  " + v.str + "\n")
		default:
			b.WriteString(" ")
			inline(b, v)
			b.WriteString("\n")
		}
	}
}

// render writes a document whose root is a mapping.
func render(root *ynode) string {
	var b strings.Builder
	if root.flow {
		inline(&b, root)
		b.WriteString("\n")
	} else {
		block(&b, root, 0)
	}
	return b.String()
}
