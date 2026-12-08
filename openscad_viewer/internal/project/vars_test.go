package project

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTopLevelAssignments(t *testing.T) {
	for _, c := range []struct {
		name string
		src  string
		want []string // names, in order
	}{
		{"plain", "a = 1;\nb = [1,\n 2];\n", []string{"a", "b"}},
		{"dollar special", "$fn = 32;\nw=2;", []string{"$fn", "w"}},
		{"module body is not top level", "module m() {\n  r = 1;\n}\nw = 2;\n", []string{"w"}},
		{"function definition is not an assignment", "function f(x) = x * 2;\nw = 1;\n", []string{"w"}},
		{"if body is not a top-level assignment", "if (true) x = 1;\ny = 2;\n", []string{"y"}},
		{"comments hide names", "// wall = 9;\n/* wall = 9; */\nwall = 2; // x\n", []string{"wall"}},
		{"strings hide names and semicolons", "label = \"wall = 9; x\";\nwall = 2;\n", []string{"label", "wall"}},
		{"escaped quote in a string", "s = \"a\\\"; b = 1\";\nw = 1;\n", []string{"s", "w"}},
		{"include and use end at >", "include <BOSL2/std.scad>\nuse <lib.scad>\nwall = 2;\n", []string{"wall"}},
		{"equality is not assignment", "a == 2;\nb = 3;\n", []string{"b"}},
		{"nested assignment in let is not top level", "x = let(q = 2) q;\n", []string{"x"}},
		{"no semicolon at end is not an assignment", "a = 1;\nb = 2", []string{"a"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, a := range topLevelAssignments(c.src) {
				got = append(got, a.name)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("names = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSetVariableText(t *testing.T) {
	for _, c := range []struct {
		name    string
		src     string
		values  map[string]string
		want    string
		wantErr string
	}{
		{
			name:   "trailing customizer comment is kept",
			src:    "wall = 2; // [1:0.5:10]\nhole_d = 3;\n",
			values: map[string]string{"wall": "2.4"},
			want:   "wall = 2.4; // [1:0.5:10]\nhole_d = 3;\n",
		},
		{
			name:   "multi-line expression is replaced up to the semicolon",
			src:    "size = [\n  40,\n  20\n]; // [10:100]\nh = 5;\n",
			values: map[string]string{"size": "[50, 20]"},
			want:   "size = [50, 20]; // [10:100]\nh = 5;\n",
		},
		{
			name:   "several values, file order kept",
			src:    "wall = 2;\nhole_d = 3;\n",
			values: map[string]string{"hole_d": "3.2", "wall": "2.4"},
			want:   "wall = 2.4;\nhole_d = 3.2;\n",
		},
		{
			name:   "string value is quoted by the caller",
			src:    "label = \"A\";\n",
			values: map[string]string{"label": `"B;C"`},
			want:   "label = \"B;C\";\n",
		},
		{
			name:   "name in a comment or string is ignored",
			src:    "// wall = 9;\n/* wall = 9; */\nlabel = \"wall = 9;\";\nwall = 2; // x\n",
			values: map[string]string{"wall": "3"},
			want:   "// wall = 9;\n/* wall = 9; */\nlabel = \"wall = 9;\";\nwall = 3; // x\n",
		},
		{
			name:    "variable inside a module body is not top level",
			src:     "module m() {\n  r = 1;\n}\nw = 2;\n",
			values:  map[string]string{"r": "5"},
			wantErr: `no top-level variable "r" in main.scad; top-level variables are: w`,
		},
		{
			name:    "unknown name lists the variables that exist",
			src:     "wall = 2;\nhole_d = 3;\n",
			values:  map[string]string{"depth": "4"},
			wantErr: `no top-level variable "depth" in main.scad; top-level variables are: wall, hole_d`,
		},
		{
			name:    "unknown name in a file with no variables",
			src:     "cube(1);\n",
			values:  map[string]string{"x": "1"},
			wantErr: "the file has no top-level variables",
		},
		{
			name:   "the last of repeated assignments takes effect, so it changes",
			src:    "a = 1;\na = 2;\n",
			values: map[string]string{"a": "5"},
			want:   "a = 1;\na = 5;\n",
		},
		{
			name:   "include before the assignment",
			src:    "include <BOSL2/std.scad>\nwall = 2;\n",
			values: map[string]string{"wall": "2.5"},
			want:   "include <BOSL2/std.scad>\nwall = 2.5;\n",
		},
		{
			name:   "special variable",
			src:    "$fn = 32;\n",
			values: map[string]string{"$fn": "64"},
			want:   "$fn = 64;\n",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := SetVariableText(MainFile, c.src, c.values)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				var ue *UnknownVarsError
				if !errors.As(err, &ue) {
					t.Fatalf("want *UnknownVarsError, got %T", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestChangeNote(t *testing.T) {
	_, changes, err := SetVariableText(MainFile, "wall = 2;\nhole_d = 3;\nlen = 9;\n",
		map[string]string{"hole_d": "3.2", "wall": "2.4", "len": "9"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ChangeNote(changes), "wall 2 → 2.4, hole_d 3 → 3.2"; got != want {
		t.Fatalf("note = %q, want %q", got, want)
	}
}

func TestChangeNoteShortensLongText(t *testing.T) {
	long := "[" + strings.Repeat("1, ", 40) + "1]"
	got := ChangeNote([]VarChange{{Name: "v", Old: long, New: "[]"}})
	if !strings.HasPrefix(got, "v [1, 1, ") || !strings.HasSuffix(got, "… → []") || len([]rune(got)) > 90 {
		t.Fatalf("note = %q", got)
	}
}

func TestStoreSetVariables(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("box", "", "wall = 2; // [1:0.5:10]\nhole_d = 3;\n", "t"); err != nil {
		t.Fatal(err)
	}
	v, lines, err := s.SetVariables("box", MainFile, map[string]string{"wall": "2.4", "hole_d": "3.2"}, "agent", "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Note != "wall 2 → 2.4, hole_d 3 → 3.2" || v.Source != "agent" {
		t.Fatalf("version = %+v", v)
	}
	if !reflect.DeepEqual(lines, []int{1, 2}) {
		t.Fatalf("lines = %v", lines)
	}
	if c, _ := s.ReadFile("box", MainFile); c != "wall = 2.4; // [1:0.5:10]\nhole_d = 3.2;\n" {
		t.Fatalf("content = %q", c)
	}

	// An explicit note wins over the generated one.
	if v, _, err := s.SetVariables("box", MainFile, map[string]string{"wall": "2.6"}, "agent", "fit the lid"); err != nil || v.Note != "fit the lid" {
		t.Fatalf("explicit note: %+v %v", v, err)
	}

	// Setting the same values again changes nothing, so nothing is saved.
	before, _ := s.History("box", MainFile)
	if _, _, err := s.SetVariables("box", MainFile, map[string]string{"wall": "2.6"}, "agent", ""); err == nil || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("want nothing-changed error, got %v", err)
	}
	if after, _ := s.History("box", MainFile); len(after) != len(before) {
		t.Fatalf("a version was saved for a no-op")
	}

	// An unknown name saves nothing.
	if _, _, err := s.SetVariables("box", MainFile, map[string]string{"wall": "1", "depth": "4"}, "agent", ""); err == nil {
		t.Fatal("want unknown-variable error")
	}
	if c, _ := s.ReadFile("box", MainFile); strings.Contains(c, "wall = 1") {
		t.Fatalf("file changed on error: %q", c)
	}
}
