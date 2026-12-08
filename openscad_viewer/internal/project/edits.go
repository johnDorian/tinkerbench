package project

import (
	"fmt"
	"sort"
	"strings"
)

// Edit is one exact-text replacement in a source file.
type Edit struct {
	Old        string
	New        string
	ReplaceAll bool
}

// applyEdits runs the edits in order on content; each one sees the result of the one before.
// Nothing is written here, so a failing edit leaves the caller with the original text. When
// numbered is set, errors name the edit by its index (edits[i]) so a multi-edit call says which
// one failed.
func applyEdits(content, file string, edits []Edit, numbered bool) (string, error) {
	for i, e := range edits {
		prefix := ""
		if numbered {
			prefix = fmt.Sprintf("edits[%d]: ", i)
		}
		if e.Old == "" {
			return "", fmt.Errorf("%sold_string is empty", prefix)
		}
		switch n := strings.Count(content, e.Old); {
		case n == 0:
			return "", fmt.Errorf("%sold_string not found in %s", prefix, file)
		case n > 1 && !e.ReplaceAll:
			return "", fmt.Errorf("%sold_string occurs %d times in %s; add context to make it unique or set replace_all", prefix, n, file)
		}
		if e.ReplaceAll {
			content = strings.ReplaceAll(content, e.Old, e.New)
		} else {
			content = strings.Replace(content, e.Old, e.New, 1)
		}
	}
	return content, nil
}

// maxDiffCells bounds the LCS table; past it every line of the changed middle counts as changed.
const maxDiffCells = 4_000_000

// ChangedLines returns the 1-based line numbers of new that differ from old, sorted. Added and
// replaced lines are reported as they are. For removed lines, the line that now follows the gap
// is reported (or the last line if the gap is at the end), so a deletion still shows up.
func ChangedLines(old, new string) []int {
	a := strings.Split(old, "\n")
	b := strings.Split(new, "\n")
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	am := a[p : len(a)-s]
	bm := b[p : len(b)-s]
	marks := map[int]bool{}
	// gap marks a removal just before b[at] (0-based, whole file): the line that now follows
	// it is at+1, or the last line when the removal is at the end.
	gap := func(at int) {
		l := min(at+1, len(b))
		marks[l] = true
	}
	na, nb := len(am), len(bm)
	if na*nb > maxDiffCells {
		for j := range bm {
			marks[p+j+1] = true
		}
		if na > 0 && nb == 0 {
			gap(p)
		}
	} else {
		// dp[i][j] is the LCS length of am[i:] and bm[j:].
		dp := make([][]int32, na+1)
		for i := range dp {
			dp[i] = make([]int32, nb+1)
		}
		for i := na - 1; i >= 0; i-- {
			for j := nb - 1; j >= 0; j-- {
				switch {
				case am[i] == bm[j]:
					dp[i][j] = dp[i+1][j+1] + 1
				case dp[i+1][j] >= dp[i][j+1]:
					dp[i][j] = dp[i+1][j]
				default:
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < na || j < nb {
			switch {
			case i < na && j < nb && am[i] == bm[j]:
				i++
				j++
			case i < na && (j == nb || dp[i+1][j] >= dp[i][j+1]):
				gap(p + j)
				i++
			default:
				marks[p+j+1] = true
				j++
			}
		}
	}
	out := make([]int, 0, len(marks))
	for l := range marks {
		if l >= 1 {
			out = append(out, l)
		}
	}
	sort.Ints(out)
	return out
}

// FormatLines writes line numbers compactly: "12, 40-42". No lines is "none".
func FormatLines(lines []int) string {
	if len(lines) == 0 {
		return "none"
	}
	var parts []string
	from, to := lines[0], lines[0]
	flush := func() {
		if from == to {
			parts = append(parts, fmt.Sprint(from))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", from, to))
		}
	}
	for _, l := range lines[1:] {
		if l == to+1 {
			to = l
			continue
		}
		flush()
		from, to = l, l
	}
	flush()
	return strings.Join(parts, ", ")
}

// EditFiles applies several edits to one file, in order, and saves the result as one version.
// All or nothing: if any edit fails nothing is written. It returns the changed line numbers.
// numbered says the edits came as a list, so errors carry their index.
func (s *Store) EditFiles(name, file string, edits []Edit, numbered bool, by, note string) (Version, []int, error) {
	if len(edits) == 0 {
		return Version{}, nil, fmt.Errorf("edits is empty")
	}
	return s.edit(name, file, edits, numbered, by, note)
}

// edit is the shared body of EditFile and EditFiles.
func (s *Store) edit(name, file string, edits []Edit, numbered bool, by, note string) (Version, []int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.ReadFile(name, file)
	if err != nil {
		return Version{}, nil, err
	}
	content, err := applyEdits(old, file, edits, numbered)
	if err != nil {
		return Version{}, nil, err
	}
	v, err := s.write(s.Dir(name), file, content, by, note)
	if err != nil {
		return Version{}, nil, err
	}
	return v, ChangedLines(old, content), nil
}
