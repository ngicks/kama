// Package pathglob matches slash-separated glob patterns against the files
// of an fs.FS.
//
// A pattern is a path as fs.ValidPath accepts it. Each element of it is a
// pattern of path.Match, which matches one element of a path, or **, which
// matches zero or more elements. schemas/**/*.json thus matches
// schemas/a.json and schemas/v1/b.json.
package pathglob

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// Match returns the paths of the files of fsys that pattern matches, sorted.
// A directory is never matched. A pattern whose leading directory, as Dir
// tells, does not exist matches nothing.
func Match(fsys fs.FS, pattern string) ([]string, error) {
	if err := Check(pattern); err != nil {
		return nil, err
	}

	elems := strings.Split(pattern, "/")

	var out []string

	root := Dir(pattern)

	err := fs.WalkDir(fsys, root, func(name string, d fs.DirEntry, err error) error {
		if name == root && errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}

		if err != nil {
			return err
		}

		if !d.IsDir() && match(elems, strings.Split(name, "/")) {
			out = append(out, name)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("pathglob: %q: %w", pattern, err)
	}

	slices.Sort(out)

	return out, nil
}

// Matches reports whether pattern matches name, a slash-separated path. A
// malformed pattern matches nothing.
func Matches(pattern, name string) bool {
	return Check(pattern) == nil && match(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

// Check reports a pattern that is no path fs.ValidPath accepts, such as one
// holding a .. element or starting with /, and an element that is no
// pattern of path.Match.
func Check(pattern string) error {
	if !fs.ValidPath(pattern) || pattern == "." {
		return fmt.Errorf(
			"pathglob: invalid pattern %q; want a slash-separated path relative to the root "+
				"without . or .. elements",
			pattern,
		)
	}

	for elem := range strings.SplitSeq(pattern, "/") {
		if _, err := path.Match(elem, ""); err != nil {
			return fmt.Errorf("pathglob: invalid pattern %q: element %q: %w", pattern, elem, err)
		}
	}

	return nil
}

// HasMeta reports whether pattern holds a character path.Match treats
// specially, so that it may match another path than its own.
func HasMeta(pattern string) bool { return strings.ContainsAny(pattern, `*?[\`) }

// Dir returns the directory of the leading elements of pattern that hold
// no character HasMeta looks for, without its last element, which names
// the files: schemas/**/*.json and schemas/a.json give schemas, and *.json
// gives ".".
func Dir(pattern string) string {
	elems := strings.Split(pattern, "/")
	elems = elems[:len(elems)-1]

	if i := slices.IndexFunc(elems, HasMeta); i >= 0 {
		elems = elems[:i]
	}

	if len(elems) == 0 {
		return "."
	}

	return path.Join(elems...)
}

// match reports whether the elements of a pattern match the elements of a
// path.
func match(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}

	if pattern[0] == "**" {
		return match(pattern[1:], name) || len(name) > 0 && match(pattern, name[1:])
	}

	if len(name) == 0 {
		return false
	}

	// Check has rejected a malformed element.
	ok, _ := path.Match(pattern[0], name[0])

	return ok && match(pattern[1:], name[1:])
}
