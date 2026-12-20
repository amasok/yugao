package mcpserver

import (
	"context"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The prompt ask_review (Issue #35, openspec/changes/archive/2026-12-06-ask-agent design-entry.md 7 章): the
// user picks it in the client to ask the agent about a change, a thread or a range of the
// diff. A prompt's text reaches the agent as the user's words, trusted more than a tool's
// result: so it has none of the material (other people's text), only the question, the
// ids yugao found and fixed words. The agent reads the material with the tools, where it
// is marked external.

const askPromptName = "ask_review"

var (
	errPromptNumber   = i18n.Errorf(tPromptNumber)
	errPromptLineOnly = i18n.Errorf(tPromptLineOnly)
)

// addPrompts adds ask_review, its texts in the server's language.
func (s *Server) addPrompts(srv *mcp.Server) {
	l := s.Lang
	arg := func(name, desc string, required bool) *mcp.PromptArgument {
		return &mcp.PromptArgument{Name: name, Description: desc, Required: required}
	}
	args := []*mcp.PromptArgument{
		arg("question", pAskQuestion.F(l, app.MaxAskQuestion), true),
		arg("change", pAskChange.In(l), false),
		arg("thread", pAskThread.In(l), false),
		arg("path", pAskPath.In(l), false),
		arg("line", pAskLine.In(l), false),
		arg("start_line", pAskStartLine.In(l), false),
		arg("side", pAskSide.In(l), false),
	}
	if s.reposOn() {
		// Only when [mcp] repos is not empty (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 1 章).
		args = append(args, arg("repo", pAskRepo.In(l), false))
	}
	p := &mcp.Prompt{
		Name:        askPromptName,
		Title:       pAskTitle.In(l),
		Description: pAskDesc.In(l),
		Arguments:   args,
	}
	srv.AddPrompt(p, s.askReview)
	s.publicPrompt(p)
}

// askReview is ask_review's message: the question, what it is about (checked as the client
// may read it) and how to answer.
func (s *Server) askReview(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	var args map[string]string
	if req != nil && req.Params != nil {
		args = req.Params.Arguments
	}
	question, err := app.AskQuestion(args["question"])
	if err != nil {
		return nil, toolError(s.Lang, err)
	}
	t := app.AskTarget{Change: args["change"], Thread: args["thread"]}
	_, hasLine := args["line"]
	_, hasStart := args["start_line"]
	_, hasSide := args["side"]
	if path := args["path"]; path != "" {
		r := app.AskRange{Path: path, Side: args["side"]}
		if r.Line, err = promptNumber(args, "line"); err != nil {
			return nil, toolError(s.Lang, err)
		}
		if r.StartLine, err = promptNumber(args, "start_line"); err != nil {
			return nil, toolError(s.Lang, err)
		}
		t.Range = &r
	} else if hasLine || hasStart || hasSide {
		return nil, toolError(s.Lang, errPromptLineOnly)
	}
	// The repository asked about: the server's own, or the one the user allowed that repo
	// names, opened only to read (its store is not made).
	f, release, err := s.face(ctx, args["repo"], Target{Change: args["change"], Thread: args["thread"]}, false)
	if err != nil {
		return nil, toolError(s.Lang, err)
	}
	defer release()
	p, err := f.Agent.Query.AskPoint(ctx, promptBy(req), t)
	if err != nil {
		return nil, toolError(s.Lang, err)
	}
	return &mcp.GetPromptResult{
		Description: pAskResult.In(s.Lang),
		Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: askPromptTextIn(s.Lang, s.ToolPrefix, question, args["repo"], p)}}},
	}, nil
}

// promptNumber is argument name as a line: decimal digits only ("" when not given is 0).
func promptNumber(args map[string]string, name string) (int, error) {
	v, ok := args[name]
	if !ok || v == "" {
		return 0, nil
	}
	if len(v) > 9 || strings.Trim(v, "0123456789") != "" {
		return 0, &app.InputError{Field: name, Err: errPromptNumber}
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, &app.InputError{Field: name, Err: errPromptNumber}
	}
	return n, nil
}

// askPromptTextIn is the prompt's words in l: the question, the ids and the place yugao
// found, and how to read the material, of a change of the repository repo names
// (owner/name, already checked by the lookup; "" for the server's own): the tools are to
// be given the same repo. Only the fixed words go through tp's Text, before the values are
// put in (design.md 3.2): the question, repo, the path and the ids are as they came.
func askPromptTextIn(l i18n.Lang, tp ToolPrefix, question, repo string, p app.AskPoint) string {
	var b strings.Builder
	b.WriteString(tp.Text(pAskHead.In(l)))
	b.WriteString(question)
	b.WriteString(pAskAbout.In(l))
	if repo != "" {
		b.WriteString(pAskRepoIs.F(l, termsafe.Visible(repo)))
	}
	b.WriteString(pAskChgIs.F(l, p.Change))
	switch {
	case p.Thread != "":
		b.WriteString(pAskThrIs.F(l, p.Thread))
	case p.Range != nil:
		r := p.Range
		lines := strconv.Itoa(r.Line)
		if r.StartLine != r.Line {
			lines = pAskLines.F(l, r.StartLine, r.Line)
		}
		b.WriteString(pAskRange.F(l, strconv.Quote(termsafe.Visible(r.Path)), r.Side, lines, r.HeadOID))
	default:
		b.WriteString(pAskWhole.In(l))
	}
	b.WriteString(tp.Text(pAskHow.In(l)))
	return b.String()
}

// promptBy is the reader of a prompt: agent:mcp:<the client's name>.
func promptBy(req *mcp.GetPromptRequest) actor.Actor {
	name := ""
	if req != nil && req.Session != nil {
		if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
			name = p.ClientInfo.Name
		}
	}
	return actor.AgentMCP(termsafe.String(name))
}
