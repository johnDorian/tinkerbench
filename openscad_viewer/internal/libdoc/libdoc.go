// Package libdoc indexes the documentation of the OpenSCAD libraries on the library path, so
// an agent can look up a module's usage and arguments instead of guessing them.
//
// BOSL2 documents every public module, function and constant in a comment block in front of
// it (the source of its online docs):
//
//	// Module: cuboid()
//	// Synopsis: Creates a cube with chamfering and roundovers.
//	// Topics: Shapes (3D), Attachable
//	// Usage: Standard Cubes
//	//   cuboid(size, [anchor=], [spin=], [orient=]);
//	// Description:
//	//   Creates a cube or cuboid object, ...
//	// Arguments:
//	//   size = The size of the cube, a number or length 3 vector.
//	//   ---
//	//   chamfer = Size of chamfer, inset from sides.  Default: No chamfering.
//	// Example:
//	//   cuboid(40, rounding=5);
//
// Section headers have one space after the slashes, their body lines three. Modules and
// functions without such a block (other libraries, workbench.scad) are indexed from their
// declaration, which gives at least the parameter list with its defaults.
package libdoc

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Arg is one documented argument. Named arguments come after the "---" line in BOSL2 and
// must be passed by name.
type Arg struct {
	Name  string
	Desc  string
	Named bool
}

// Usage is one usage group: an optional title and its call lines.
type Usage struct {
	Title string
	Lines []string
}

// Entry is one module, function or constant.
type Entry struct {
	Name        string
	Kind        string // module, function, function&module or constant
	File        string // path relative to its library root, with forward slashes
	Line        int    // 1-based line of the doc block or declaration
	Aliases     []string
	Synopsis    string
	Topics      []string
	SeeAlso     string
	Usage       []Usage
	Description string
	Args        []Arg
	Examples    []string
	Signature   string // the declaration, for entries without a doc block
}

// Documented reports whether the entry came from a doc block.
func (e *Entry) Documented() bool { return e.Signature == "" }

// Index is the documentation of every library file found.
type Index struct {
	entries  []*Entry
	byName   map[string][]*Entry
	includes map[string][]string // file -> the include lines its header asks for
	Files    int
}

// skipDirs are folders of a library that hold no library code (BOSL2 ships these).
var skipDirs = map[string]bool{"tests": true, "test": true, "examples": true, "tutorials": true,
	"scripts": true, "images": true, "resources": true, "docs": true}

const maxFile = 4 << 20

// Load indexes the .scad files under each root, in order; a file path seen under an earlier
// root hides the same path under a later one, as on OPENSCADPATH. Missing roots are skipped.
func Load(roots []string) *Index {
	ix := &Index{byName: map[string][]*Entry{}, includes: map[string][]string{}}
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != root && (strings.HasPrefix(d.Name(), ".") || skipDirs[strings.ToLower(d.Name())]) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".scad") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if seen[rel] {
				return nil
			}
			if info, err := d.Info(); err != nil || info.Size() > maxFile {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			seen[rel] = true
			ix.Add(rel, string(src))
			return nil
		})
	}
	return ix
}

// Add indexes one file's source under the given relative path.
func (ix *Index) Add(file, src string) {
	entries, includes := Parse(file, src)
	ix.Files++
	if len(includes) > 0 {
		ix.includes[file] = includes
	}
	for _, e := range entries {
		ix.entries = append(ix.entries, e)
		ix.byName[e.Name] = append(ix.byName[e.Name], e)
		for _, a := range e.Aliases {
			ix.byName[a] = append(ix.byName[a], e)
		}
	}
}

// Len is the number of entries.
func (ix *Index) Len() int { return len(ix.entries) }

// Includes are the lines a file's header says to include it with (BOSL2's "Includes:").
func (ix *Index) Includes(file string) []string { return ix.includes[file] }

// Lookup returns the entries with this name or alias; "cuboid()" and "cuboid" are the same.
// A bare declaration is left out when a doc block covers the name (BOSL2 declares a
// function stub next to many documented modules).
func (ix *Index) Lookup(name string) []*Entry {
	all := ix.byName[cleanName(name)]
	var docs []*Entry
	for _, e := range all {
		if e.Documented() {
			docs = append(docs, e)
		}
	}
	if len(docs) > 0 {
		return docs
	}
	return all
}

// shadowed reports whether e is a bare declaration of a name some doc block covers.
func (ix *Index) shadowed(e *Entry) bool {
	if e.Documented() {
		return false
	}
	for _, o := range ix.byName[e.Name] {
		if o.Documented() {
			return true
		}
	}
	return false
}

// Search finds entries by the words of query (case ignored), looked for in the name and
// aliases, then the synopsis, topics and file, then the description. Entries matching more
// words come first; among those, name matches, then documented entries, then shorter names.
func (ix *Index) Search(query string, limit int) []*Entry {
	words := strings.Fields(strings.ToLower(strings.ReplaceAll(query, "()", "")))
	if len(words) == 0 {
		return nil
	}
	type hit struct {
		e            *Entry
		found, score int
	}
	q := strings.Join(words, "_")
	var hits []hit
	for _, e := range ix.entries {
		if ix.shadowed(e) {
			continue
		}
		names := strings.ToLower(e.Name + " " + strings.Join(e.Aliases, " "))
		meta := strings.ToLower(e.Synopsis + " " + strings.Join(e.Topics, " ") + " " + e.File)
		desc := strings.ToLower(e.Description)
		found, inName, inMeta := 0, 0, 0
		for _, w := range words {
			switch {
			case strings.Contains(names, w):
				inName++
			case strings.Contains(meta, w):
				inMeta++
			case !strings.Contains(desc, w):
				continue
			}
			found++
		}
		if found == 0 {
			continue
		}
		score := 4 // only in the description
		switch {
		case strings.EqualFold(e.Name, q) || containsFold(e.Aliases, q):
			score = 0
		case inName == len(words) && strings.HasPrefix(strings.ToLower(e.Name), words[0]):
			score = 1
		case inName == len(words):
			score = 2
		case inName+inMeta == found:
			score = 3
		}
		hits = append(hits, hit{e, found, score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.found != b.found {
			return a.found > b.found
		}
		if a.score != b.score {
			return a.score < b.score
		}
		if a.e.Documented() != b.e.Documented() {
			return a.e.Documented()
		}
		if len(a.e.Name) != len(b.e.Name) {
			return len(a.e.Name) < len(b.e.Name)
		}
		return a.e.Name < b.e.Name
	})
	var out []*Entry
	seen := map[*Entry]bool{}
	for _, h := range hits {
		if seen[h.e] {
			continue
		}
		seen[h.e] = true
		out = append(out, h.e)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func cleanName(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "()"))
}

var (
	// "// Usage: Title", "// Example(3D,Med): Title", "// Function&Module: xcopies()"
	headerRe = regexp.MustCompile(`^// ([A-Za-z][A-Za-z &]*?)(\([^)]*\))?:(.*)$`)
	declRe   = regexp.MustCompile(`^(module|function)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
	linkRe   = regexp.MustCompile(`\{\{([^}]*)\}\}`)
	// "size", "l / length / h / height", "r1|d1"
	argNameRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\s*[/|,]\s*[A-Za-z_$][A-Za-z0-9_$]*)*$`)
)

var entryKinds = map[string]string{"module": "module", "function": "function",
	"function&module": "function&module", "constant": "constant"}

// Parse reads the doc blocks and declarations of one file. includes are the body lines of the
// file's "Includes:" header section.
func Parse(file, src string) (entries []*Entry, includes []string) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	documented := map[string]bool{}

	var cur *Entry     // entry the current section belongs to
	var section string // lower-case section name
	var usage *Usage
	var example *strings.Builder
	var desc []string
	flush := func() {
		if cur != nil {
			if example != nil {
				cur.Examples = append(cur.Examples, strings.TrimRight(example.String(), "\n"))
			}
			cur.Description = joinDescription(desc)
			entries = append(entries, cur)
		}
		cur, section, usage, example, desc = nil, "", nil, nil, nil
	}
	endExample := func() {
		if cur != nil && example != nil {
			cur.Examples = append(cur.Examples, strings.TrimRight(example.String(), "\n"))
		}
		example = nil
	}

	for i, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		if !strings.HasPrefix(line, "//") {
			flush()
			if m := declRe.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[2], "_") && !documented[m[2]] {
				entries = append(entries, &Entry{Name: m[2], Kind: m[1], File: file, Line: i + 1,
					Signature: declaration(lines, i)})
			}
			continue
		}
		if m := headerRe.FindStringSubmatch(line); m != nil {
			name := strings.ToLower(strings.TrimSpace(m[1]))
			value := strings.TrimSpace(m[3])
			if kind, ok := entryKinds[name]; ok {
				flush()
				cur = &Entry{Name: cleanName(value), Kind: kind, File: file, Line: i + 1}
				documented[cur.Name] = true
				continue
			}
			endExample()
			section, usage = name, nil
			switch name {
			case "section", "subsection", "libfile", "filetitle":
				flush()
			case "includes":
				section = "includes"
			}
			if cur == nil {
				continue
			}
			switch name {
			case "synopsis":
				cur.Synopsis = value
			case "topics":
				cur.Topics = splitList(value)
			case "see also":
				cur.SeeAlso = value
			case "aliases":
				cur.Aliases = splitList(value)
				for _, a := range cur.Aliases {
					documented[a] = true
				}
			case "usage":
				cur.Usage = append(cur.Usage, Usage{Title: value})
				usage = &cur.Usage[len(cur.Usage)-1]
			case "description":
				if value != "" {
					desc = append(desc, value)
				}
			case "example", "examples":
				example = &strings.Builder{}
				if value != "" {
					example.WriteString("// " + value + "\n")
				}
			}
			continue
		}
		body := bodyText(line)
		if section == "includes" && cur == nil {
			if t := strings.TrimSpace(body); t != "" {
				includes = append(includes, t)
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch section {
		case "usage":
			if t := strings.TrimSpace(body); t != "" && usage != nil {
				usage.Lines = append(usage.Lines, t)
			}
		case "description":
			desc = append(desc, body)
		case "arguments":
			t := strings.TrimSpace(body)
			switch {
			case t == "":
			case t == "---":
				cur.Args = append(cur.Args, Arg{Name: "---"})
			default:
				named := false
				for _, a := range cur.Args {
					if a.Name == "---" {
						named = true
					}
				}
				if n, d, ok := strings.Cut(t, " = "); ok && argNameRe.MatchString(strings.TrimSpace(n)) {
					cur.Args = append(cur.Args, Arg{Name: strings.TrimSpace(n), Desc: linkRe.ReplaceAllString(strings.TrimSpace(d), "$1"), Named: named})
				} else if k := len(cur.Args) - 1; k >= 0 && cur.Args[k].Name != "---" {
					cur.Args[k].Desc += " " + linkRe.ReplaceAllString(t, "$1")
				}
			}
		case "example", "examples":
			if example != nil {
				example.WriteString(body + "\n")
			}
		}
	}
	flush()

	// The "---" marker only served to tell positional from named arguments.
	for _, e := range entries {
		args := e.Args[:0]
		for _, a := range e.Args {
			if a.Name != "---" {
				args = append(args, a)
			}
		}
		e.Args = args
	}
	return entries, includes
}

// bodyText strips the slashes and up to three spaces of indentation from a body line.
func bodyText(line string) string {
	s := strings.TrimPrefix(line, "//")
	for range 3 {
		if !strings.HasPrefix(s, " ") {
			break
		}
		s = s[1:]
	}
	return s
}

// joinDescription turns description body lines into paragraphs: BOSL2 marks a paragraph
// break with a line holding a single ".", and links other entries as {{name()}}.
func joinDescription(lines []string) string {
	var paras []string
	var cur []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "." || t == "" {
			if len(cur) > 0 {
				paras = append(paras, strings.Join(cur, " "))
				cur = nil
			}
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		paras = append(paras, strings.Join(cur, " "))
	}
	return linkRe.ReplaceAllString(strings.Join(paras, "\n\n"), "$1")
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// declaration is the module or function header starting at lines[i], up to the parenthesis
// that closes its parameter list, with whitespace collapsed and line comments dropped.
func declaration(lines []string, i int) string {
	var sb strings.Builder
	depth, started := 0, false
	for j := i; j < len(lines) && j < i+40; j++ {
		l := lines[j]
		if k := strings.Index(l, "//"); k >= 0 {
			l = l[:k]
		}
		for _, r := range l {
			sb.WriteRune(r)
			switch r {
			case '(':
				depth++
				started = true
			case ')':
				depth--
			}
			if started && depth == 0 {
				return strings.Join(strings.Fields(sb.String()), " ")
			}
		}
		sb.WriteByte(' ')
		if sb.Len() > 1000 {
			break
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ") + " …"
}

// Format writes an entry for the agent. Without full, the description is cut after
// maxDesc characters and only the first example is shown.
func (ix *Index) Format(e *Entry, full bool) string {
	const maxDesc = 1500
	var sb strings.Builder
	name := e.Name
	if e.Kind != "constant" {
		name += "()"
	}
	fmt.Fprintf(&sb, "%s: %s, %s:%d\n", name, e.Kind, e.File, e.Line)
	if e.Synopsis != "" {
		sb.WriteString(e.Synopsis + "\n")
	}
	if inc := ix.Includes(e.File); len(inc) > 0 {
		sb.WriteString("Needs: " + strings.Join(inc, "; ") + "\n")
	}
	if len(e.Aliases) > 0 {
		sb.WriteString("Aliases: " + strings.Join(e.Aliases, ", ") + "\n")
	}
	if e.Signature != "" {
		sb.WriteString("Declaration (no documentation): " + e.Signature + "\n")
	}
	for _, u := range e.Usage {
		sb.WriteString("Usage")
		if u.Title != "" {
			sb.WriteString(" (" + u.Title + ")")
		}
		sb.WriteString(":\n")
		for _, l := range u.Lines {
			sb.WriteString("  " + l + "\n")
		}
	}
	if len(e.Args) > 0 {
		sb.WriteString("Arguments:\n")
		named := false
		for _, a := range e.Args {
			if a.Named && !named {
				named = true
				sb.WriteString("  by name only:\n")
			}
			fmt.Fprintf(&sb, "  %s = %s\n", a.Name, a.Desc)
		}
	}
	if d := e.Description; d != "" {
		if !full && len(d) > maxDesc {
			cut := strings.LastIndexAny(d[:maxDesc], " \n")
			if cut < 0 {
				cut = maxDesc
			}
			d = d[:cut] + " … (full=true for the rest)"
		}
		sb.WriteString("Description:\n" + indent(d) + "\n")
	}
	if e.SeeAlso != "" {
		sb.WriteString("See also: " + e.SeeAlso + "\n")
	}
	examples := e.Examples
	if !full && len(examples) > 1 {
		examples = examples[:1]
	}
	for i, ex := range examples {
		sb.WriteString("Example:\n" + indent(ex) + "\n")
		if !full && i == 0 && len(e.Examples) > 1 {
			fmt.Fprintf(&sb, "(%d more examples with full=true)\n", len(e.Examples)-1)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

// Brief is a one-line description of an entry, for search results.
func (e *Entry) Brief() string {
	name := e.Name
	if e.Kind != "constant" {
		name += "()"
	}
	s := name + " [" + e.Kind + ", " + e.File + "]"
	if e.Synopsis != "" {
		s += " " + e.Synopsis
	} else if e.Signature != "" {
		s += " " + e.Signature
	}
	return s
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}
