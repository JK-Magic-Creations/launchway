package legacy

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The converter writes a definition saved in the old syntax in one of the two
// languages Launchway evaluates now: a filter in CEL, a mapping or a dedupe key
// in expr. Both languages offer helper functions of the same names (see
// internal/expression/helpers.go) that keep the old meaning: a path that is
// missing is null (at), and comparison reads numbers as numbers (eq, lt...).
// Where the old meaning and the language's own operator agree, the converter
// writes the operator, so that the result reads naturally.

// Target is the language a conversion writes.
type Target int

// The two targets.
const (
	ToCELText Target = iota
	ToExprText
)

// ErrNotConvertible marks an expression that cannot be converted.
var ErrNotConvertible = errors.New("the expression cannot be converted")

// Convert writes the old expression src in the target language.
func Convert(src string, to Target) (string, error) {
	e, err := Parse(src)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrNotConvertible, err)
	}
	w := &writer{to: to}
	if err := w.node(e.root); err != nil {
		return "", fmt.Errorf("%w: %v", ErrNotConvertible, err)
	}
	return w.sb.String(), nil
}

type writer struct {
	sb strings.Builder
	to Target
}

var renamed = map[string]string{"in": "oneOf", "contains": "includes", "startsWith": "begins", "endsWith": "ends", "glob": "glob",
	"<": "lt", "<=": "le", ">": "gt", ">=": "ge"}

func (w *writer) null() string {
	if w.to == ToExprText {
		return "nil"
	}
	return "null"
}

// group writes a child, in brackets unless it is a single thing.
func (w *writer) group(n node) error {
	if b, ok := n.(*binary); ok && infix(b) {
		w.sb.WriteByte('(')
		if err := w.node(n); err != nil {
			return err
		}
		w.sb.WriteByte(')')
		return nil
	}
	return w.node(n)
}

// infix reports a binary form that is written with an operator between its
// sides (the others are written as calls of a helper).
func infix(b *binary) bool {
	switch b.op {
	case "&&", "||":
		return true
	case "==", "!=":
		return plainText(b.l) || plainText(b.r)
	}
	return false
}

func (w *writer) node(n node) error {
	switch x := n.(type) {
	case *lit:
		return w.literal(x.v)
	case *list:
		w.sb.WriteByte('[')
		for i, it := range x.items {
			if i > 0 {
				w.sb.WriteString(", ")
			}
			if err := w.node(it); err != nil {
				return err
			}
		}
		w.sb.WriteByte(']')
	case *ref:
		return w.path(x)
	case *unary:
		w.sb.WriteByte('!')
		if w.to == ToExprText {
			return w.operand(x.x)
		}
		return w.group(x.x)
	case *call:
		return w.call(x)
	case *binary:
		return w.binary(x)
	default:
		return fmt.Errorf("unknown form %T", n)
	}
	return nil
}

func (w *writer) literal(v any) error {
	switch x := v.(type) {
	case nil:
		w.sb.WriteString(w.null())
	case bool:
		w.sb.WriteString(strconv.FormatBool(x))
	case string:
		w.sb.WriteString(strconv.Quote(x))
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		if !strings.ContainsAny(s, ".") {
			s += ".0"
		}
		w.sb.WriteString(s)
	default:
		return fmt.Errorf("unknown literal %T", v)
	}
	return nil
}

// path writes a path: the name alone, or at(name, [steps]) which gives null
// where the path ends.
func (w *writer) path(r *ref) error {
	if len(r.steps) == 1 {
		w.sb.WriteString(r.steps[0].name)
		return nil
	}
	w.sb.WriteString("at(" + r.steps[0].name + ", [")
	for i, s := range r.steps[1:] {
		if i > 0 {
			w.sb.WriteString(", ")
		}
		if s.isIdx {
			w.sb.WriteString(strconv.Itoa(s.index))
		} else {
			w.sb.WriteString(strconv.Quote(s.name))
		}
	}
	w.sb.WriteString("])")
	return nil
}

func (w *writer) call(c *call) error {
	name := c.fn
	if name == "string" {
		name = "text"
	}
	w.sb.WriteString(name + "(")
	for i, a := range c.args {
		if i > 0 {
			w.sb.WriteString(", ")
		}
		if err := w.node(a); err != nil {
			return err
		}
	}
	w.sb.WriteByte(')')
	return nil
}

// plainText reports a literal that the language's own == reads as the old
// comparison does: text that is not a number, true, false or null.
func plainText(n node) bool {
	l, ok := n.(*lit)
	if !ok {
		return false
	}
	switch v := l.v.(type) {
	case string:
		_, err := strconv.ParseFloat(v, 64)
		return err != nil
	case bool, nil:
		return true
	}
	return false
}

func (w *writer) binary(b *binary) error {
	switch b.op {
	case "&&", "||":
		if err := w.operand(b.l); err != nil {
			return err
		}
		w.sb.WriteString(" " + b.op + " ")
		return w.operand(b.r)
	case "==", "!=":
		if plainText(b.l) || plainText(b.r) {
			if err := w.group(b.l); err != nil {
				return err
			}
			w.sb.WriteString(" " + b.op + " ")
			return w.group(b.r)
		}
		if b.op == "!=" {
			w.sb.WriteByte('!')
		}
		return w.fn2("eq", b.l, b.r)
	}
	name, ok := renamed[b.op]
	if !ok {
		return fmt.Errorf("the operator %s", b.op)
	}
	return w.fn2(name, b.l, b.r)
}

// operand writes what a logical operator works on. In expr, whose own &&, || and !
// pass any value through, the operand is made to be true or false by yesno, as the
// old language required; CEL's operators insist on it themselves.
func (w *writer) operand(n node) error {
	if w.to != ToExprText {
		// A comparison binds tighter than && and ||, so it needs no brackets there.
		if b, ok := n.(*binary); ok && b.op != "&&" && b.op != "||" {
			return w.node(n)
		}
		return w.group(n)
	}
	if l, ok := n.(*lit); ok {
		if _, isBool := l.v.(bool); isBool {
			return w.node(n)
		}
	}
	if b, ok := n.(*binary); ok && (b.op == "&&" || b.op == "||") {
		return w.group(n)
	}
	if _, ok := n.(*unary); ok {
		return w.node(n)
	}
	w.sb.WriteString("yesno(")
	if err := w.node(n); err != nil {
		return err
	}
	w.sb.WriteByte(')')
	return nil
}

func (w *writer) fn2(name string, l, r node) error {
	w.sb.WriteString(name + "(")
	if err := w.node(l); err != nil {
		return err
	}
	w.sb.WriteString(", ")
	if err := w.node(r); err != nil {
		return err
	}
	w.sb.WriteByte(')')
	return nil
}
