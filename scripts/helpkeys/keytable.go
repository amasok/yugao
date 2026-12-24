package main

import (
	"errors"
	"fmt"
	"go/ast"
	"strings"
)

// keyTable is the value of a variable that is a screen's keys, keyTable[…]{…}
// (internal/tui/key_table.go).
func keyTable(e ast.Expr) (*ast.CompositeLit, bool) {
	c, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	x, ok := c.Type.(*ast.IndexExpr)
	if !ok {
		return nil, false
	}
	id, ok := x.X.(*ast.Ident)
	return c, ok && id.Name == "keyTable"
}

// tableText is a key table's items as the key list has them, without the screen's name;
// texts are the package's. What it cannot read is an error, so that no key is left out.
func tableText(t *ast.CompositeLit, texts map[string]pair) (pair, error) {
	lines, ok := field(t, "lines").(*ast.CompositeLit)
	if !ok {
		return pair{}, errors.New("its lines are not written in it")
	}
	var out [2][]string
	for _, e := range lines.Elts {
		line, ok := e.(*ast.CompositeLit)
		if !ok {
			return pair{}, errors.New("a line is not written in it")
		}
		var items [2][]string
		for _, e := range line.Elts {
			row, ok := e.(*ast.CompositeLit)
			if !ok {
				return pair{}, errors.New("a row is not written in it")
			}
			it, err := rowText(row, texts)
			if err != nil {
				return pair{}, err
			}
			for l := range items {
				items[l] = append(items[l], it[l])
			}
		}
		for l := range out {
			out[l] = append(out[l], strings.Join(items[l], "  "))
		}
	}
	return pair{strings.Join(out[0], "\n"), strings.Join(out[1], "\n")}, nil
}

// rowText is a row's item: its keys (none for a note) and what they do.
func rowText(row *ast.CompositeLit, texts map[string]pair) (pair, error) {
	keys := ""
	if k := field(row, "keys"); k != nil {
		var ok bool
		if keys, ok = literal(k); !ok {
			return pair{}, errors.New("the keys of a row are not a string")
		}
	}
	id, ok := field(row, "does").(*ast.Ident)
	if !ok {
		return pair{}, fmt.Errorf("what %q does is not the name of a text", keys)
	}
	does, ok := texts[id.Name]
	if !ok {
		return pair{}, fmt.Errorf("what %q does: there is no text %s", keys, id.Name)
	}
	if keys == "" {
		return does, nil
	}
	return pair{strings.ReplaceAll(keys, ", ", "・") + " " + does[0], keys + " " + does[1]}, nil // (tKeySep)
}

// field is the value of c's field name, nil when it is not written.
func field(c *ast.CompositeLit, name string) ast.Expr {
	for _, e := range c.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == name {
				return kv.Value
			}
		}
	}
	return nil
}
