package app

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
)

// bundleFiles are the files Fritzing gets in the .fzz: the project's files and the imported parts
// its sketch uses, with each part's artwork given its own file where two views share an image.
func (a *App) bundleFiles(name string) ([]project.File, error) {
	files, err := a.collectBundle(name)
	if err != nil {
		return nil, err
	}
	return separateArtwork(files), nil
}

// Fritzing 0.9.6 (MainWindow::copySvg) finds a view's artwork by file name: every bundled svg whose
// name contains the image path after its folder is copied and taken out of the list. When two
// views of one part name the same image (a typical icon view reuses the breadboard picture), the
// second lookup finds nothing and logs "svg matching fz path ... not found". The harmless log line
// hides real warnings, so the later view gets its own copy of the svg, under a name that no other
// lookup matches. The .fzp in the bundle names the copy; stored files are not changed.
var imageRef = regexp.MustCompile(`<(\w+View)\b|<layers\b[^>]*?\bimage="([^"]*)"`)

// separateArtwork returns files with a copy of the artwork for every repeated image path in the
// .fzp files. It reads only; files that are not .fzp or lack their artwork are left alone.
func separateArtwork(files []project.File) []project.File {
	names := map[string]bool{}
	subpaths := map[string]bool{}
	for _, f := range files {
		names[f.Name] = true
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".fzp") {
			continue
		}
		for _, m := range imageRef.FindAllStringSubmatch(f.Content, -1) {
			if m[2] != "" {
				if _, sub := subpathOf(m[2]); sub != "" {
					subpaths[sub] = true
				}
			}
		}
	}

	seen := map[string]bool{} // image paths already claimed by an earlier view
	var extra []project.File
	out := make([]project.File, 0, len(files))
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".fzp") {
			out = append(out, f)
			continue
		}
		content := rewriteImages(f.Content, func(view, image string) string {
			if !seen[image] {
				seen[image] = true
				return image
			}
			folder, sub := subpathOf(image)
			if sub == "" {
				return image
			}
			src := artworkFile(files, folder, sub)
			if src == nil {
				return image
			}
			newSub := freeName(strings.TrimSuffix(sub, ".svg"), strings.TrimSuffix(view, "View"), folder, names, subpaths)
			newFile := "svg." + folder + "." + newSub
			names[newFile] = true
			subpaths[newSub] = true
			extra = append(extra, project.File{Name: newFile, Content: src.Content})
			return folder + "/" + newSub
		})
		out = append(out, project.File{Name: f.Name, Content: content})
	}
	return append(out, extra...)
}

// subpathOf splits an image path "breadboard/x.svg" into its folder and the rest after the first
// slash, which is what Fritzing matches file names against.
func subpathOf(image string) (folder, sub string) {
	folder, sub, ok := strings.Cut(image, "/")
	if !ok {
		return "", ""
	}
	return folder, sub
}

// artworkFile finds the bundled svg for an image: the svg.<folder>.<name> the bundle stores it
// under, or the plain name.
func artworkFile(files []project.File, folder, sub string) *project.File {
	for _, want := range []string{"svg." + folder + "." + sub, sub} {
		for i := range files {
			if files[i].Name == want {
				return &files[i]
			}
		}
	}
	return nil
}

// freeName is "<stem>_<view>.svg" (with a number if taken), such that no bundled file name contains
// it and it contains no other image's path: the lookup for either would otherwise take the other's
// file.
func freeName(stem, view, folder string, names, subpaths map[string]bool) string {
	if view == "" {
		view = "view"
	}
	for n := 1; ; n++ {
		base := stem + "_" + view
		if n > 1 {
			base += strconv.Itoa(n)
		}
		cand := base + ".svg"
		file := "svg." + folder + "." + cand
		if names[file] || clashes(cand, file, names, subpaths) {
			continue
		}
		return cand
	}
}

func clashes(cand, file string, names, subpaths map[string]bool) bool {
	for n := range names {
		if strings.Contains(n, cand) {
			return true
		}
	}
	for s := range subpaths {
		if s != "" && strings.Contains(file, s) {
			return true
		}
	}
	return false
}

// rewriteImages replaces the image attribute of the layers elements that repeat an image. repl
// gets the view element the layers sit in (breadboardView, ...) and the image path, and returns the
// path to write.
func rewriteImages(fzp string, repl func(view, image string) string) string {
	var b strings.Builder
	last, view := 0, ""
	for _, m := range imageRef.FindAllStringSubmatchIndex(fzp, -1) {
		if m[2] >= 0 { // a view element
			view = fzp[m[2]:m[3]]
			continue
		}
		if m[4] < 0 { // not an image attribute
			continue
		}
		image := fzp[m[4]:m[5]]
		next := repl(view, image)
		if next == image {
			continue
		}
		b.WriteString(fzp[last:m[4]])
		b.WriteString(next)
		last = m[5]
	}
	b.WriteString(fzp[last:])
	return b.String()
}
