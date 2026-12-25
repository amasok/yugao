package fakegithub

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"
)

// StackMakes is GitHub's making of stacks by REST (openspec/changes/archive/2026-12-25-stacked-prs
// design-github.md 1.2): POST …/stacks and POST …/stacks/{stack}/add.
type StackMakes struct {
	s *Server
	p *Pulls

	mu    sync.Mutex
	asks  []StackMake
	next  []StackFault
	seq   int
	onAsk func()
}

// StackMake is one asking for a stack, as it came: to a new one, or (AddTo) on top of one.
type StackMake struct {
	AddTo int
	Pulls []int
}

// ServeStackMakes answers the makings of stacks for p's repository. Their numbers go from 70.
func (s *Server) ServeStackMakes(p *Pulls) *StackMakes {
	m := &StackMakes{s: s, p: p, seq: 69}
	s.Handle("POST /repos/{owner}/{repo}/stacks", m.post)
	s.Handle("POST /repos/{owner}/{repo}/stacks/{stack}/add", m.post)
	return m
}

// Asks are the makings asked so far (refused ones too).
func (m *StackMakes) Asks() []StackMake {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asks)
}

// Next makes the next requests do fs, one each. Cut does what was asked and gives no answer.
func (m *StackMakes) Next(fs ...StackFault) { m.mu.Lock(); m.next = fs; m.mu.Unlock() }

// OnAsk runs f as an asking arrives, before GitHub looks at it.
func (m *StackMakes) OnAsk(f func()) { m.mu.Lock(); m.onAsk = f; m.mu.Unlock() }

func (m *StackMakes) post(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("owner") != m.p.owner || r.PathValue("repo") != m.p.name {
		m.s.t.Errorf("fakegithub: unexpected request %s %s", r.Method, r.URL.Path)
		restError(w, http.StatusNotFound, "Not Found", nil)
		return
	}
	var body struct {
		Pulls []int `json:"pull_requests"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		restError(w, http.StatusBadRequest, "Problems parsing JSON", nil)
		return
	}
	to := 0
	if s := r.PathValue("stack"); s != "" {
		to, _ = strconv.Atoi(s)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onAsk != nil {
		m.onAsk()
	}
	m.asks = append(m.asks, StackMake{AddTo: to, Pulls: body.Pulls})
	var f StackFault
	if len(m.next) > 0 {
		f, m.next = m.next[0], m.next[1:]
	}
	if f.answer(w) {
		return
	}
	number, code, refusal := m.make(to, body.Pulls)
	switch {
	case f.Cut:
		cut(m.s, w)
	case refusal != "":
		restError(w, code, refusal, nil)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		b, _ := json.Marshal(map[string]any{"number": number, "new_key": 1})
		_, _ = w.Write(b)
	}
}

func (m *StackMakes) make(to int, numbers []int) (number, code int, refusal string) {
	p := m.p
	p.mu.Lock()
	defer p.mu.Unlock()
	var have []*PR
	if to > 0 {
		if have = p.ofStack(to); len(have) == 0 {
			return 0, http.StatusNotFound, "Not Found"
		}
	}
	add := make([]*PR, 0, len(numbers))
	below := have
	for _, n := range numbers {
		pr := p.pr(n)
		if pr == nil {
			return 0, http.StatusNotFound, "Not Found"
		}
		if pr.State != "OPEN" || pr.Stack != nil || len(below) > 0 && pr.Base != below[len(below)-1].Head {
			return 0, http.StatusUnprocessableEntity, "Pull requests must form a stack"
		}
		add, below = append(add, pr), append(below, pr)
	}
	if len(below) < 2 || len(add) == 0 {
		return 0, http.StatusUnprocessableEntity, "A stack needs at least 2 pull requests"
	}
	code = http.StatusOK
	if to == 0 {
		m.seq++
		to, code = m.seq, http.StatusCreated
	}
	base := below[0].Base
	for i, pr := range below {
		pr.Stack = &Stack{Number: to, Size: len(below), Position: i + 1, Base: base}
	}
	return to, code, ""
}
