package project

import (
	"fmt"
	"sort"
	"strings"
)

// Top-level variables: statements `name = <expression>;` outside every brace, bracket and
// parenthesis. Comments and strings are skipped by the lexer, so a name inside them never counts.

type tokKind int

const (
	tokWord   tokKind = iota // identifiers, numbers, $special
	tokString                // "..." including the quotes
	tokPunct                 // one symbol, or one of ==, !=, <=, >=, &&, ||
)

type token struct {
	kind       tokKind
	text       string
	start, end int // byte offsets in the source
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// lex splits OpenSCAD source into tokens, dropping whitespace and comments.
func lex(src string) []token {
	var out []token
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			if j := strings.IndexByte(src[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(src)
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			if j := strings.Index(src[i+2:], "*/"); j >= 0 {
				i += 2 + j + 2
			} else {
				i = len(src)
			}
		case c == '"':
			j := i + 1
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			end := min(j+1, len(src))
			out = append(out, token{tokString, src[i:end], i, end})
			i = end
		case isWordByte(c):
			j := i
			for j < len(src) && isWordByte(src[j]) {
				j++
			}
			out = append(out, token{tokWord, src[i:j], i, j})
			i = j
		default:
			n := 1
			if i+1 < len(src) {
				two := src[i : i+2]
				switch two {
				case "==", "!=", "<=", ">=", "&&", "||":
					n = 2
				}
			}
			out = append(out, token{tokPunct, src[i : i+n], i, i + n})
			i += n
		}
	}
	return out
}

// assignment is a top-level `name = expr;`. The expression is src[start:end], without the
// surrounding spaces and without the `;` or any comment after it.
type assignment struct {
	name       string
	start, end int
}

func isIdent(s string) bool {
	if s == "" || isDigit(s[0]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isWordByte(s[i]) || s[i] == '.' {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// topLevelAssignments lists the top-level assignments of src in file order. A statement counts
// only at depth 0 and only at its start, so `if (c) x = 1;` and assignments inside module or
// function bodies are skipped. `include <...>` and `use <...>` end at their `>`, not at a `;`.
func topLevelAssignments(src string) []assignment {
	toks := lex(src)
	var out []assignment
	depth := 0
	stmtStart := true
	active := false // inside a top-level assignment, after its '='
	var cur assignment
	var exprFirst int // token index of the first expression token
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if stmtStart && depth == 0 {
			stmtStart = false
			if (t.text == "include" || t.text == "use") && i+1 < len(toks) && toks[i+1].text == "<" {
				for i+1 < len(toks) && toks[i+1].text != ">" {
					i++
				}
				i++ // now at '>' (or past the end)
				stmtStart = true
				continue
			}
			if t.kind == tokWord && isIdent(t.text) && i+1 < len(toks) && toks[i+1].text == "=" {
				cur = assignment{name: t.text}
				active = true
				i++ // at '='
				exprFirst = i + 1
				continue
			}
		}
		if t.kind != tokPunct {
			continue
		}
		switch t.text {
		case "(", "[", "{":
			depth++
		case ")", "]":
			depth--
		case "}":
			depth--
			if depth == 0 {
				stmtStart = true
			}
		case ";":
			if depth == 0 {
				stmtStart = true
				if active && i-1 >= exprFirst {
					cur.start = toks[exprFirst].start
					cur.end = toks[i-1].end
					out = append(out, cur)
				}
				active = false
			}
		}
	}
	return out
}

// VarChange is one top-level assignment whose expression was replaced.
type VarChange struct {
	Name string
	Old  string // expression text before
	New  string // expression text after
}

// UnknownVarsError means a name is not a top-level variable of the file.
type UnknownVarsError struct {
	File    string
	Unknown []string
	Known   []string // top-level variable names in the file, in file order
}

func (e *UnknownVarsError) Error() string {
	q := make([]string, len(e.Unknown))
	for i, n := range e.Unknown {
		q[i] = fmt.Sprintf("%q", n)
	}
	msg := fmt.Sprintf("no top-level variable %s in %s", strings.Join(q, ", "), e.File)
	if len(e.Known) == 0 {
		return msg + "; the file has no top-level variables"
	}
	return msg + "; top-level variables are: " + strings.Join(e.Known, ", ")
}

// SetVariableText replaces the expression of each named top-level assignment with the given
// OpenSCAD text. The rest of each line is kept, including a trailing customizer comment. If a
// name is assigned more than once, the last assignment is the one that takes effect, so that
// one changes. Unknown names are an *UnknownVarsError and nothing is changed. The changes come
// back in file order.
func SetVariableText(file, src string, values map[string]string) (string, []VarChange, error) {
	as := topLevelAssignments(src)
	last := map[string]assignment{}
	var known []string
	seen := map[string]bool{}
	for _, a := range as {
		last[a.name] = a
		if !seen[a.name] {
			seen[a.name] = true
			known = append(known, a.name)
		}
	}
	var unknown []string
	for n := range values {
		if _, ok := last[n]; !ok {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return "", nil, &UnknownVarsError{File: file, Unknown: unknown, Known: known}
	}
	type repl struct {
		a    assignment
		text string
	}
	var reps []repl
	for n, v := range values {
		reps = append(reps, repl{last[n], v})
	}
	sort.Slice(reps, func(i, j int) bool { return reps[i].a.start < reps[j].a.start })

	var b strings.Builder
	var changes []VarChange
	pos := 0
	for _, r := range reps {
		b.WriteString(src[pos:r.a.start])
		b.WriteString(r.text)
		pos = r.a.end
		changes = append(changes, VarChange{Name: r.a.name, Old: src[r.a.start:r.a.end], New: r.text})
	}
	b.WriteString(src[pos:])
	return b.String(), changes, nil
}

// ChangeNote describes changes for the history, e.g. "wall 2 → 2.4, hole_d 3 → 3.2".
// Unchanged values are left out.
func ChangeNote(changes []VarChange) string {
	var parts []string
	for _, c := range changes {
		if c.Old == c.New {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s → %s", c.Name, oneLine(c.Old), oneLine(c.New)))
	}
	return strings.Join(parts, ", ")
}

// oneLine collapses whitespace and shortens long text for a note.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}

// SetVariables sets top-level variables of a file to OpenSCAD literals (values, formatted by the
// caller) and saves the result as one version. An empty note gets a generated one. It returns
// the changed line numbers. Nothing is written when no value changes.
func (s *Store) SetVariables(name, file string, values map[string]string, by, note string) (Version, []int, error) {
	if len(values) == 0 {
		return Version{}, nil, fmt.Errorf("values is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.ReadFile(name, file)
	if err != nil {
		return Version{}, nil, err
	}
	content, changes, err := SetVariableText(file, old, values)
	if err != nil {
		return Version{}, nil, err
	}
	if content == old {
		return Version{}, nil, fmt.Errorf("nothing changed: %s already has these values", file)
	}
	if note == "" {
		note = ChangeNote(changes)
	}
	v, err := s.write(s.Dir(name), file, content, by, note)
	if err != nil {
		return Version{}, nil, err
	}
	return v, ChangedLines(old, content), nil
}
