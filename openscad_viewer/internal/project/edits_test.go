package project

import (
	"reflect"
	"strings"
	"testing"
)

func TestApplyEditsTable(t *testing.T) {
	const src = "a = 1;\nb = 2;\nc = 3;\n"
	for _, c := range []struct {
		name     string
		edits    []Edit
		numbered bool
		want     string // empty means error
		wantErr  string
	}{
		{
			name:  "two edits, second sees the first",
			edits: []Edit{{Old: "a = 1;", New: "a = 10;"}, {Old: "a = 10;", New: "a = 100;"}},
			want:  "a = 100;\nb = 2;\nc = 3;\n",
		},
		{
			name:     "failing middle edit is an error with its index",
			edits:    []Edit{{Old: "a = 1;", New: "a = 9;"}, {Old: "missing", New: "x"}, {Old: "c = 3;", New: "c = 9;"}},
			numbered: true,
			wantErr:  "edits[1]: old_string not found in main.scad",
		},
		{
			name:     "ambiguous edit without replace_all",
			edits:    []Edit{{Old: "a", New: "x"}, {Old: ";", New: "!"}},
			numbered: true,
			wantErr:  "edits[1]: old_string occurs 3 times",
		},
		{
			name:  "ambiguous edit with replace_all",
			edits: []Edit{{Old: ";", New: "!", ReplaceAll: true}},
			want:  "a = 1!\nb = 2!\nc = 3!\n",
		},
		{
			name:     "empty old_string names its index",
			edits:    []Edit{{Old: "a = 1;", New: "a = 2;"}, {Old: "", New: "x"}},
			numbered: true,
			wantErr:  "edits[1]: old_string is empty",
		},
		{
			name:    "single edit keeps the unnumbered messages",
			edits:   []Edit{{Old: "missing", New: "x"}},
			wantErr: "old_string not found in main.scad",
		},
		{
			name:    "single edit with empty old_string",
			edits:   []Edit{{Old: "", New: "x"}},
			wantErr: "old_string is empty",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := applyEdits(src, MainFile, c.edits, c.numbered)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestEditFilesAllOrNothing(t *testing.T) {
	for _, c := range []struct {
		name    string
		edits   []Edit
		wantErr string
	}{
		{"success", []Edit{{Old: "cube(10);", New: "cube(20);"}, {Old: "sphere(5);", New: "sphere(6);"}}, ""},
		{"middle edit fails", []Edit{{Old: "cube(10);", New: "cube(20);"}, {Old: "nope", New: "x"}, {Old: "sphere(5);", New: "y"}}, "edits[1]: old_string not found"},
		{"edit 1 is ambiguous", []Edit{{Old: "cube(10);", New: "cube(20);"}, {Old: "(", New: "["}}, "edits[1]: old_string occurs 2 times"},
		{"empty list", nil, "edits is empty"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Create("box", "", "cube(10);\nsphere(5);\n", "t"); err != nil {
				t.Fatal(err)
			}
			before, _ := s.History("box", "")
			_, _, err = s.EditFiles("box", MainFile, c.edits, true, "agent", "two steps")
			after, _ := s.History("box", "")
			content, _ := s.ReadFile("box", MainFile)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				if content != "cube(10);\nsphere(5);\n" {
					t.Fatalf("file changed on error: %q", content)
				}
				if len(after) != len(before) {
					t.Fatalf("a version was saved on error: %d -> %d", len(before), len(after))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(after) != len(before)+1 {
				t.Fatalf("want one new version, got %d -> %d", len(before), len(after))
			}
			if last := after[len(after)-1]; last.Note != "two steps" || last.Source != "agent" {
				t.Fatalf("version = %+v", last)
			}
		})
	}
}

func TestEditFilesReturnsChangedLines(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\n"
	if _, err := s.Create("box", "", src, "t"); err != nil {
		t.Fatal(err)
	}
	_, lines, err := s.EditFiles("box", MainFile, []Edit{
		{Old: "l2\n", New: "l2\nextra\n"}, // inserts line 3
		{Old: "l9\n", New: ""},            // removes l9
	}, true, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	// new file: l1 l2 extra l3 .. l8 l10. The insert is line 3; the removal of l9 shows at
	// line 10, the line that now follows the gap.
	if want := []int{3, 10}; !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines = %v, want %v", lines, want)
	}
	if got := FormatLines(lines); got != "3, 10" {
		t.Fatalf("FormatLines = %q", got)
	}
}

func TestChangedLines(t *testing.T) {
	for _, c := range []struct {
		name, old, new string
		want           []int
	}{
		{"same", "a\nb\n", "a\nb\n", nil},
		{"replace middle", "a\nb\nc\n", "a\nX\nc\n", []int{2}},
		{"append", "a\n", "a\nb\nc\n", []int{2, 3}},
		{"remove first", "a\nb\nc\n", "b\nc\n", []int{1}},
		{"remove last", "a\nb\nc", "a\nb", []int{2}},
		{"two separate", "1\n2\n3\n4\n5\n", "1\nX\n3\n4\nY\n", []int{2, 5}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ChangedLines(c.old, c.new)
			if !reflect.DeepEqual(got, c.want) && !(len(got) == 0 && len(c.want) == 0) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestFormatLines(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{
		{nil, "none"},
		{[]int{5}, "5"},
		{[]int{12, 40, 41, 42}, "12, 40-42"},
		{[]int{1, 2, 4, 6, 7}, "1-2, 4, 6-7"},
	} {
		if got := FormatLines(c.in); got != c.want {
			t.Errorf("FormatLines(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
