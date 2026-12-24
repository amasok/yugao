package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The guide fields of the tools' results (openspec/changes/archive/2026-12-15-mcp-tool-prefix design.md
// 3.3): the fields where yugao tells the agent what to call next. With --tool-prefix,
// their strings go through Text; nothing else of a result changes. Which fields they are
// is decided by the type and the Go field, not by the JSON key alone: a "reason" may be
// yugao's guide, the agent's own words or a fixed value.

// fieldKey is a field of a struct type, by its Go name.
type fieldKey struct {
	t reflect.Type
	f string
}

func field[T any](name string) fieldKey { return fieldKey{reflect.TypeFor[T](), name} }

// guideFields are the fields whose strings (or strings of whose arrays) are yugao's
// guides: they name the tools.
var guideFields = map[fieldKey]bool{
	// What to call next.
	field[readmodel.ChangeResult]("NextAction"):    true,
	field[readmodel.DetailResult]("NextAction"):    true,
	field[readmodel.DescribeResult]("NextAction"):  true,
	field[readmodel.RequestResult]("NextAction"):   true,
	field[readmodel.AddressedResult]("NextAction"): true,
	field[readmodel.WaitResult]("NextAction"):      true,
	field[readmodel.GroupCreated]("NextAction"):    true,
	field[readmodel.RequestTaken]("OldDraftsHint"): true,
	// yugao's notes, warnings and why a thing cannot be read.
	field[readmodel.RequestResult]("Warnings"):   true,
	field[readmodel.Diff]("Note"):                true,
	field[readmodel.Status]("Note"):              true,
	field[readmodel.StatusPlanned]("Reason"):     true,
	field[readmodel.PlannedNote]("Text"):         true,
	field[readmodel.StatusReviews]("Reason"):     true,
	field[readmodel.StatusReviews]("DirectNote"): true,
	field[readmodel.StatusReviews]("TeamNote"):   true,
	field[readmodel.RepoNote]("Text"):            true,
	field[readmodel.CrossRepo]("Reason"):         true,
	field[readmodel.Approval]("Reason"):          true,
	field[readmodel.ApprovalScreen]("Warnings"):  true,
	field[readmodel.ApprovalList]("Note"):        true,
	field[readmodel.ApprovalListRepo]("Reason"):  true,
	// list_events's fixed words (GitHub's gap names get_status; nothing from GitHub or a
	// store's text is in them).
	field[readmodel.EventLine]("Summary"): true,
}

// keepFields are the fields whose JSON name looks like a guide's but that hold the
// agent's, the user's or GitHub's words, or a fixed value, or that hold objects whose
// own fields are in the tables: never through Text.
var keepFields = map[fieldKey]bool{
	// The agent's words.
	field[readmodel.ReviewProposalItem]("Reason"):   true,
	field[readmodel.ApprovalSend]("ProposedReason"): true,
	// The conversation (the user's and the agents' words).
	field[readmodel.Messages]("Messages"):     true,
	field[readmodel.MessageResult]("Message"): true,
	field[readmodel.Thread]("Messages"):       true, // a count
	// The user's note on a request and the agent's own word on how it went.
	field[readmodel.Request]("Note"):       true,
	field[readmodel.Request]("ResultNote"): true,
	// What is sent to GitHub, the code, the round's message.
	field[readmodel.ApprovalSend]("Text"):             true,
	field[readmodel.DiffLine]("Text"):                 true,
	field[readmodel.OpenspecContent]("Text"):          true, // a file of the repository
	field[readmodel.ChangeDetail]("LastRoundMessage"): true,
	// What the sending recorded (GitHub's answers among them).
	field[readmodel.ApprovalRecordedOp]("Message"): true,
	field[readmodel.ApprovalRecordedOp]("Warning"): true,
	// An approval's summary (of the change, its title among it).
	field[readmodel.ApprovalItem]("Summary"): true,
	// Fixed values.
	field[readmodel.EventLine]("Reason"):             true, // failed or held
	field[readmodel.EventLine]("Message"):            true, // a message's id
	field[readmodel.StatusReviews]("DirectNoteKind"): true,
	field[readmodel.StatusReviews]("TeamNoteKind"):   true,
	field[readmodel.TUIOpened]("Reason"):             true, // open_in_tui: not_running and the like
	field[readmodel.TUIOpened]("HeldReason"):         true, // a word of the CLI's; always empty here
	field[readmodel.GroupCreated]("ReasonKept"):      true, // whether the agent's reason was kept
	field[readmodel.MergedStep]("Reason"):            true, // the kind of why a cleanup left something: dirty and the like
	// Arrays of objects, whose fields are above.
	field[readmodel.StatusPlanned]("Notes"):     true,
	field[readmodel.StatusReviews]("MineNotes"): true,
	field[readmodel.StatusReviews]("Notes"):     true,
	field[readmodel.CrossRepo]("Summary"):       true, // counts only
}

// guideNode is where the guide fields are in the JSON of a type: the keys of an object
// (a struct), or the elements of an array or the values of a map.
type guideNode struct {
	keys map[string]guideEdge
	elem *guideNode
}

// guideEdge is a key of an object: whether its value is a guide, and the node of the
// value's type.
type guideEdge struct {
	guide bool
	next  *guideNode
}

// guidePlan is the guide fields of the JSON of t: nil when it has none.
func guidePlan(t reflect.Type) *guideNode {
	if t == nil {
		return nil
	}
	n := guideType(t, map[reflect.Type]*guideNode{})
	if !hasGuide(n, map[*guideNode]bool{}) {
		return nil
	}
	return n
}

var marshalerType = reflect.TypeFor[json.Marshaler]()

// guideType is the node of t, made once per type (a type may hold itself).
func guideType(t reflect.Type, memo map[reflect.Type]*guideNode) *guideNode {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType) {
		return nil
	}
	if n, ok := memo[t]; ok {
		return n
	}
	switch t.Kind() {
	case reflect.Struct:
		n := &guideNode{keys: map[string]guideEdge{}}
		memo[t] = n
		jsonFields(t, func(owner reflect.Type, f reflect.StructField, name string) {
			n.keys[name] = guideEdge{guide: guideFields[fieldKey{owner, f.Name}], next: guideType(f.Type, memo)}
		})
		return n
	case reflect.Slice, reflect.Array, reflect.Map:
		if t.Kind() != reflect.Map && t.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		n := &guideNode{}
		memo[t] = n
		n.elem = guideType(t.Elem(), memo)
		return n
	}
	return nil
}

// jsonFields calls f with each field of the struct t that encoding/json writes, with the
// struct that declares it and its JSON name: the fields of an embedded struct without a
// name come first, so that t's own fields of the same name win.
func jsonFields(t reflect.Type, f func(owner reflect.Type, sf reflect.StructField, name string)) {
	var own []reflect.StructField
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		ft := sf.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if sf.Anonymous && name == "" && ft.Kind() == reflect.Struct {
			jsonFields(ft, f)
			continue
		}
		if !sf.IsExported() {
			continue
		}
		own = append(own, sf)
	}
	for _, sf := range own {
		name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
		if name == "" {
			name = sf.Name
		}
		f(t, sf, name)
	}
}

// hasGuide reports whether a guide field is reached from n.
func hasGuide(n *guideNode, seen map[*guideNode]bool) bool {
	if n == nil || seen[n] {
		return false
	}
	seen[n] = true
	for _, e := range n.keys {
		if e.guide || hasGuide(e.next, seen) {
			return true
		}
	}
	return hasGuide(n.elem, seen)
}

// guideResult puts the guide fields of the result r through Text: its structured
// content, and the text content that is the same JSON.
func (p ToolPrefix) guideResult(r *mcp.CallToolResult, plan *guideNode) error {
	if plan == nil || !p.on() {
		return nil
	}
	raw, ok := r.StructuredContent.(json.RawMessage)
	if !ok {
		return nil
	}
	out, err := rewriteGuides(raw, plan, p)
	if err != nil {
		return err
	}
	if bytes.Equal(out, raw) {
		return nil
	}
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok && tc.Text == string(raw) {
			tc.Text = string(out)
		}
	}
	r.StructuredContent = json.RawMessage(out)
	return nil
}

// rewriteGuides is the JSON b with the strings of the guide fields plan finds through
// Text. The bytes of every other value are copied as they are (termsafe.JSON's escapes,
// numbers, <>&), and the whole is put through termsafe.JSON and json.Compact again. b
// itself when no string changes.
func rewriteGuides(b []byte, plan *guideNode, p ToolPrefix) ([]byte, error) {
	if plan == nil || !p.on() {
		return b, nil
	}
	if !json.Valid(b) {
		return nil, errNoJSON
	}
	w := guideWriter{b: b, p: p}
	if _, err := w.value(skipSpace(b, 0), plan, false); err != nil {
		return nil, err
	}
	if len(w.edits) == 0 {
		return b, nil
	}
	var out bytes.Buffer
	at := 0
	for _, e := range w.edits {
		out.Write(b[at:e.start])
		out.Write(e.text)
		at = e.end
	}
	out.Write(b[at:])
	safe, ok := termsafe.JSON(out.Bytes(), "")
	if !ok {
		return nil, errNoJSON
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, safe); err != nil {
		return nil, errNoJSON
	}
	return compact.Bytes(), nil
}

// guideWriter walks a valid JSON document and notes the strings to write anew.
type guideWriter struct {
	b     []byte
	p     ToolPrefix
	edits []guideEdit
}

// guideEdit is [start, end) of the document written as text.
type guideEdit struct {
	start, end int
	text       []byte
}

var errBadJSON = errors.New("mcpserver: not the JSON expected")

// value reads the value at i, of the node n, a guide's when guide: its end.
func (w *guideWriter) value(i int, n *guideNode, guide bool) (int, error) {
	b := w.b
	if i >= len(b) {
		return 0, errBadJSON
	}
	switch b[i] {
	case '"':
		end, err := stringEnd(b, i)
		if err != nil {
			return 0, err
		}
		if guide {
			if err := w.text(i, end); err != nil {
				return 0, err
			}
		}
		return end, nil
	case '{':
		i = skipSpace(b, i+1)
		if i < len(b) && b[i] == '}' {
			return i + 1, nil
		}
		for {
			kend, err := stringEnd(b, i)
			if err != nil {
				return 0, err
			}
			var key string
			if err := json.Unmarshal(b[i:kend], &key); err != nil {
				return 0, errBadJSON
			}
			i = skipSpace(b, kend)
			if i >= len(b) || b[i] != ':' {
				return 0, errBadJSON
			}
			var next *guideNode
			g := false
			if n != nil && !guide {
				if n.keys != nil {
					e := n.keys[key]
					next, g = e.next, e.guide
				} else {
					next = n.elem
				}
			}
			if i, err = w.value(skipSpace(b, i+1), next, g); err != nil {
				return 0, err
			}
			i = skipSpace(b, i)
			if i < len(b) && b[i] == ',' {
				i = skipSpace(b, i+1)
				continue
			}
			if i < len(b) && b[i] == '}' {
				return i + 1, nil
			}
			return 0, errBadJSON
		}
	case '[':
		i = skipSpace(b, i+1)
		if i < len(b) && b[i] == ']' {
			return i + 1, nil
		}
		var elem *guideNode
		if n != nil {
			elem = n.elem
		}
		for {
			var err error
			if i, err = w.value(i, elem, guide); err != nil {
				return 0, err
			}
			i = skipSpace(b, i)
			if i < len(b) && b[i] == ',' {
				i = skipSpace(b, i+1)
				continue
			}
			if i < len(b) && b[i] == ']' {
				return i + 1, nil
			}
			return 0, errBadJSON
		}
	}
	for i < len(b) && strings.IndexByte(",}] \t\r\n", b[i]) < 0 {
		i++
	}
	return i, nil
}

// text notes the string at [start, end) through Text, when it changes.
func (w *guideWriter) text(start, end int) error {
	var s string
	if err := json.Unmarshal(w.b[start:end], &s); err != nil {
		return errBadJSON
	}
	t := w.p.Text(s)
	if t == s {
		return nil
	}
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	if err := e.Encode(t); err != nil {
		return errBadJSON
	}
	w.edits = append(w.edits, guideEdit{start: start, end: end, text: bytes.TrimSuffix(buf.Bytes(), []byte("\n"))})
	return nil
}

// stringEnd is the end of the JSON string that starts at i.
func stringEnd(b []byte, i int) (int, error) {
	if i >= len(b) || b[i] != '"' {
		return 0, errBadJSON
	}
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1, nil
		}
	}
	return 0, errBadJSON
}

// skipSpace is the first index from i that is not JSON's white space.
func skipSpace(b []byte, i int) int {
	for i < len(b) && strings.IndexByte(" \t\r\n", b[i]) >= 0 {
		i++
	}
	return i
}
