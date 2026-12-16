package enum

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/dircmnt"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// parseDirective parses ls, the //kama:enum lines of one doc comment. Each
// line parses on its own, and the items of the lines join in source order.
func (s source) parseDirective(ls []*ast.Comment) (directive, error) {
	dir := directive{pos: ls[0].Pos()}
	// seen holds the position of each option and each variant name given.
	seen := map[string]token.Pos{}

	for _, c := range ls {
		d, _ := dircmnt.Parse(c.Text)
		start := c.Pos() + token.Pos(len(c.Text)-len(d.Args))

		items, err := expr.Parse(d.Args)
		if err != nil {
			return directive{}, fmt.Errorf("%w: %s: %w", ErrDirective, s.at(c.Pos()), err)
		}

		for _, item := range items {
			pos := start + token.Pos(item.Start.Offset)

			key, err := dir.add(item, pos)
			if err != nil {
				return directive{}, fmt.Errorf("%w: %s: %w", ErrDirective, s.at(pos), err)
			}

			if prev, ok := seen[key]; ok {
				return directive{}, fmt.Errorf(
					"%w: %s: %s is given at %s too", ErrDirective, s.at(pos), key, s.at(prev),
				)
			}

			seen[key] = pos
		}
	}

	if err := dir.check(seen); err != nil {
		return directive{}, fmt.Errorf("%w: %s: %w", ErrDirective, s.at(dir.pos), err)
	}

	return dir, nil
}

// add adds item, at pos, to dir. It returns the key a repeat of item
// repeats: the option, or the variant with its name.
func (dir *directive) add(item expr.Arg, pos token.Pos) (string, error) {
	switch item.Name {
	case optExport, optTagged:
		b, ok := item.Value.(expr.Bool)
		if !ok {
			return "", fmt.Errorf("%s takes True or False, not %s", item.Name, item.Value)
		}

		dir.setFlag(item.Name, b.Value)

		return "option " + item.Name, nil
	case optName, optTag:
		v, ok := word(item.Value)
		if !ok || (item.Name == optName && !token.IsIdentifier(v)) {
			return "", fmt.Errorf(
				"%s takes a Go identifier or a string, not %s",
				item.Name,
				item.Value,
			)
		}

		if item.Name == optName {
			dir.name = v
		} else {
			dir.tag = v
		}

		return "option " + item.Name, nil
	case "":
		return dir.addPositional(item.Value, pos)
	}

	dir.variants = append(dir.variants, variant{name: item.Name, value: item.Value, pos: pos})

	return "variant " + item.Name, nil
}

func (dir *directive) setFlag(name string, v bool) {
	if name == optExport {
		dir.export = v
	} else {
		dir.tagged = v
	}
}

// addPositional adds n, a positional item at pos, to dir.
func (dir *directive) addPositional(n expr.Node, pos token.Pos) (string, error) {
	c, ok := n.(expr.Call)
	if !ok {
		return "", fmt.Errorf("%s is no option and no variant; write Name or Name=value", n)
	}

	switch {
	case !c.Parens && (c.Name == optExport || c.Name == optTagged):
		dir.setFlag(c.Name, true)
		return "option " + c.Name, nil
	case !c.Parens && (c.Name == optName || c.Name == optTag):
		return "", fmt.Errorf("%s needs a value, as in %s=\"x\"", c.Name, c.Name)
	case !c.Parens:
		dir.variants = append(dir.variants, variant{name: c.Name, pos: pos})
		return "variant " + c.Name, nil
	case c.Name != escapeCall:
		return "", fmt.Errorf(
			"%s() is unknown; name a variant the bare form cannot carry with %s(\"Name\", value)",
			c.Name, escapeCall,
		)
	}

	return dir.addEscaped(c, pos)
}

// addEscaped adds the variant of c, a call variant("Name") or
// variant("Name", value), at pos.
func (dir *directive) addEscaped(c expr.Call, pos token.Pos) (string, error) {
	if len(c.Args) < 1 || len(c.Args) > 2 ||
		opiter.SlicesValues(c.Args).Any(func(a expr.Arg) bool { return a.Name != "" }) {
		return "", fmt.Errorf("%s takes a name and an optional value: %s", escapeCall, c)
	}

	name, ok := c.Args[0].Value.(expr.String)
	if !ok || name.Value == "" {
		return "", fmt.Errorf("the name of %s is a non-empty string: %s", escapeCall, c)
	}

	v := variant{name: name.Value, pos: pos}
	if len(c.Args) == 2 {
		v.value = c.Args[1].Value
	}

	dir.variants = append(dir.variants, v)

	return "variant " + v.name, nil
}

// check reports the options of dir that do not go together. seen holds
// the keys of the items given.
func (dir directive) check(seen map[string]token.Pos) error {
	_, export := seen["option "+optExport]

	switch {
	case len(dir.variants) == 0:
		return fmt.Errorf("the directive names no variant")
	case dir.tagged && export:
		return fmt.Errorf("export applies to a const enum; a tagged enum takes its name from name")
	case dir.tagged && (dir.name == "" || dir.tag == ""):
		return fmt.Errorf("a tagged enum needs name and tag, as in name=Pet, tag=\"kind\"")
	case !dir.tagged && (dir.name != "" || dir.tag != ""):
		return fmt.Errorf("name and tag apply to a tagged enum; add tagged")
	}

	return nil
}

// word returns the text of n, a bare word or a string.
func word(n expr.Node) (string, bool) {
	switch x := n.(type) {
	case expr.String:
		return x.Value, x.Value != ""
	case expr.Call:
		return x.Name, !x.Parens && len(x.Args) == 0
	}

	return "", false
}
