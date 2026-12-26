package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// lateBy is how a message is held against the place it was asked for.
type lateBy string

const (
	// byReply: its contents are a late.Reply, read only through the slot of the place.
	byReply lateBy = "reply"
	// byHand: compared where it is received (nothing but a test keeps the comparison).
	byHand lateBy = "hand"
	// byAny: taken wherever the user is now, however late it is: the end of a write or of a
	// sending, a reading of what all screens share.
	byAny lateBy = "any"
	// byNone: not the answer of a reading (a timer, a message around another, a request).
	byNone lateBy = "none"
)

// lateMsgs344 are all the messages of the package: by what each is held against the place it
// was asked for, and when it is taken. A new one is to be put here, as a late.Reply unless
// it is right to take it late (Issue #344).
var lateMsgs344 = map[string]struct {
	by   lateBy
	when string
}{
	// The repository's screen: readings.
	"previewMsg": {byReply, "the file open and the number of its last read"},
	// By hand: it is of no place (the list is always there), only of a time, before or after.
	"boardMsg":        {byHand, "read after the list shown (readSpan); overlapping it, read again"},
	"overviewMsg":     {byReply, "the change open, and read after the overview shown (readSpan)"},
	"gitMsg":          {byReply, "the base and head of the overview shown, else read again"},
	"versionsMsg":     {byReply, "the change open; the diffs of its thread's versions are read either way"},
	"verDiffMsg":      {byReply, "the response screens of its thread waiting for its key"},
	"specMsg":         {byReply, "the key of the openspec shown, else read again"},
	"specFileMsg":     {byReply, "the key of the file chosen"},
	"artifactsMsg":    {byReply, "the change open, its artifacts' list on the stack, the last reading it asked for (seq)"},
	"artifactEditMsg": {byReply, "the change open, its artifacts' list on the stack and no input open"},
	"headMsg":         {byReply, "the change and the heads of the overview shown, else read again"},
	"rangeMsg":        {byReply, "the key of the range shown, else read again"},
	"marksMsg":        {byReply, "the key of the marks of the file on the diff (change, head, range, layers, file); else read again when the file is shown"},
	"codeSpansMsg":    {byReply, "the last reading of colours asked for (its file and its number); kept by the file, so shown on no other"},
	"codePiecesMsg":   {byReply, "the last reading of the pieces' colours asked for, its screen not left; kept by the piece"},
	"spaceMsg":        {byReply, "the key of the diff shown (change, range, base, head) while w hides the spaces, else read again"},
	"fixDiffMsg":      {byReply, "the response screens waiting for its key"},
	"originMsg":       {byReply, "the response screens of its thread"},
	"touchedMsg":      {byReply, "the response screens waiting for its key"},
	// By hand: put under its own key (the change and the thread), so shown for no other, and
	// taken when it is of an earlier overview too, as long as none later was.
	"codeMsg":        {byHand, "the thread's code, unless one of a later overview was read"},
	"convMsg":        {byReply, "the key of the conversation shown, else read again"},
	"watchMsg":       {byReply, "the change open, else what was shown is taken away"},
	"revLookupMsg":   {byReply, "the input of a name it was typed on, still on its change's confirmation screen"},
	"askIgnoredMsg":  {byAny, "put on the screen it was read for (v), on show or not"},
	"restackMsg":     {byAny, "put on the screen it was read for (v), on show or not"},
	"baseChoicesMsg": {byAny, "put on the screen it was read for (v), on show or not"},
	"baseSetMsg":     {byAny, "the end of a write: the screen it was made on (v) closed, the change read again"},
	"planBasesMsg":   {byReply, "the confirmation of the planned branch it was read for, still on show"},
	"dvMsg":          {byAny, "the store's version: every reading"},

	// The repository's screen: what opens a screen or a question.
	// A confirmation screen's reading is taken for its change (a failure is said wherever the
	// user is in it), and what it opens is held against its place by openLate (at), which may
	// wait there.
	"respPrepMsg":       {byReply, "the change open, then openLate's place (at); read again, the screen still there or left for the diff, and waiting"},
	"reviewPrepMsg":     {byReply, "the change open, then openLate's place (at); read again, the screen still there or left for the diff, and waiting"},
	"sendListMsg":       {byReply, "the change open, then openLate's place (at)"},
	"sendViewMsg":       {byReply, "the list of what to send it was asked on, on the stack or left for the diff"},
	"sendAllMsg":        {byAny, "the end of an approval: what was approved is sent; the list it was made on (v) only while it is there"},
	"confirmReadMsg":    {byReply, "the change open, then openLate's place (at); read again, the screen still there and waiting"},
	"ffPrepMsg":         {byReply, "the change open, then openLate's place (at); read again, the screen still there"},
	"findLinkMsg":       {byReply, "the change and the stay (askRead), then openLate's place (at); an error anywhere"},
	"linkedPRMsg":       {byReply, "the change and the stay (askRead), then openLate's place (at); an error anywhere"},
	"autoLinkMsg":       {byAny, "kept under its change (id); what a key goes on with is held against openLate's place (at)"},
	"candidatesMsg":     {byReply, "the change and the stay (askRead); an error anywhere"},
	"othersReadMsg":     {byReply, "the change and the stay (askRead); an error anywhere"},
	"theirsSettingsMsg": {byReply, "the change and the stay (askRead); an error anywhere"},
	"pubDiffMsg":        {byReply, "the confirmation screen of what it is the diff of (diffOf)"},
	"respDiffMsg":       {byReply, "the confirmation screen of what it is the diff of (diffOf), left for the diff too"},

	// The repository's screen: the end of a write, a sending or a sync.
	"doneMsg":           {byAny, "a write's end is said anywhere"},
	"confirmDoneMsg":    {byAny, "an approval's end is said anywhere; its screen closed when there (the screen to send's too)"},
	"sendMsg":           {byAny, "what was sent is said anywhere"},
	"syncMsg":           {byAny, "a sync's end is kept under its change (id)"},
	"fileSeenMsg":       {byAny, "a mark's write is put on under its change (change); an error is said anywhere"},
	"followedMsg":       {byAny, "what was aligned by itself is said anywhere, by its pull request"},
	"startedMsg":        {byReply, "the review started is opened where it was asked for (startPlace); said anywhere"},
	"plannedStartedMsg": {byReply, "the review started is opened where it was asked for (startPlace); said anywhere"},
	"mineStartedMsg":    {byReply, "the review started is opened where it was asked for (startPlace); said anywhere"},
	"refreshedMsg":      {byAny, "ctrl+r's end is said anywhere"},
	"readMsg":           {byAny, "a failure is said anywhere; the mark moved on the overview of its change"},
	"cleanedMsg":        {byAny, "what was cleaned up is said anywhere"},
	"ffDoneMsg":         {byAny, "said anywhere; put on its change's screen when there"},
	"refsDoneMsg":       {byAny, "said anywhere; its screen (v) closed"},
	"askDoneMsg":        {byAny, "said anywhere; its screen (v) closed"},
	"askSaidMsg":        {byAny, "said anywhere; its screen (v) closed"},
	"restackAskedMsg":   {byAny, "said anywhere; its screen (v) closed"},
	"layoutMsg":         {byAny, "a failure to keep the split is said anywhere"},
	"editorDoneMsg":     {byAny, "the input open; its folder is removed either way"},

	// The key screen. By hand: wkMsg's owner is compared once for all of them, before the
	// screen sees any, and one of a screen gone into is handed on to it.
	"wkMsg":            {byHand, "the key screen open (owner)"},
	"wkLoadedMsg":      {byHand, "the key screen open (owner)"},
	"wkStartedMsg":     {byHand, "the key screen open (owner)"},
	"wkReceivedMsg":    {byHand, "the key screen open (owner)"},
	"wkInterruptedMsg": {byHand, "the key screen open (owner)"},
	"wkDoneMsg":        {byHand, "the key screen open (owner)"},

	// The view over the repositories: readings. gen changes when a repository is gone into or
	// left; "outside" is no repository's screen on show.
	"regMsg":        {byReply, "gen, outside"},
	"peekMsg":       {byReply, "gen, outside; no longer being read either way"},
	"othersMsg":     {byReply, "gen, outside; no longer being read either way"},
	"crossSyncMsg":  {byReply, "gen, outside; no longer syncing either way"},
	"crossLinkMsg":  {byReply, "gen, outside; no longer looking either way"},
	"plannedMsg":    {byReply, "gen, outside; no longer being read either way"},
	"pickMsg":       {byReply, "gen, the folder tab there"},
	"ghOwnerMsg":    {byReply, "gen, the GitHub tab there with nothing typed or read"},
	"ghSearchMsg":   {byReply, "gen, the GitHub tab there, its last search (seq)"},
	"regLookMsg":    {byReply, "gen, the GitHub tab there"},
	"regPlanMsg":    {byReply, "gen, the GitHub tab there"},
	"dashResMsg":    {byReply, "the reading the results wait for (mark), then gen; no longer being read either way"},
	"crossWatchMsg": {byAny, "every reading of the watches"},
	"peekTickMsg":   {byReply, "the last wait of the cursor (seq), still on the row"},
	"peekOpenedMsg": {byReply, "the preview's gen, none open; else its store is closed"},

	// The view: what opens a screen or a question.
	"placeCheckedMsg": {byReply, "gen, the entry of the same repository with the same text"},
	"rowLookMsg":      {byReply, "askLate's place (at), then gen, outside"},
	"migPeekMsg":      {byReply, "askLate's place (at), then gen, outside; no longer being read either way"},
	"wtListMsg":       {byReply, "askLate's place (at), then gen, outside"},
	"fetchPeekMsg":    {byReply, "askLate's place (at), then gen (which is of that place), outside"},
	"leftAskMsg":      {byReply, "the last asked (seq), outside, on the dashboard with nothing typed"},
	"enteredMsg":      {byReply, "gen, outside; else its store is closed"},

	// The view: the end of a write or a fetch.
	"crossWriteMsg": {byReply, "gen, outside; the registration's screen is closed either way; an error anywhere"},
	"regWrittenMsg": {byReply, "gen; an error anywhere"},
	// By hand: what ran is of no place, and one fetch goes on at a time.
	// By hand: the view takes no key while it migrates, so it is still where it was.
	"autoMigMsg":      {byHand, "the migration on opening goes on, for the store it waits for (autoMig)"},
	"getRanMsg":       {byHand, "a fetch goes on (fetchQ)"},
	"fetchedMsg":      {byHand, "a fetch goes on (fetchQ)"},
	"dashCanceledMsg": {byAny, "a request's cancelling is said anywhere"},
	"leftDoneMsg":     {byAny, "a cleaning up is said anywhere"},
	"followLeftMsg":   {byAny, "a merge's end is said anywhere, with its repository"},
	"movedMsg":        {byAny, "a cleaning up is said anywhere"},

	// Messages around another: what is inside is held against its own place too.
	"innerMsg":        {byReply, "gen, a repository's screen on show"},
	"prevMsg":         {byReply, "the preview's gen, one open; else the editor's folder is removed"},
	"hereMsg":         {byAny, "the screen of the repository started in is always there"},
	"trackedMsg":      {byNone, "a write's message, counted"},
	"crossTrackedMsg": {byNone, "a write's message, counted"},
	"editorClosedMsg": {byNone, "the editor's message, noted"},
	// The user's command is of no screen (#395): its end goes to the line below whatever is
	// on show, and nowhere else. The pull request is named in the line.
	"openDoneMsg": {byAny, "the line below only: said on any screen, the dashboard too"},
	// The agents' terminals are of no screen (#433): the news name their change.
	"nudgeTickMsg": {byAny, "the line below only: said on any screen, the dashboard too"},
	"nudgeWinMsg":  {byHand, "the window (v) there and its last run (seq); a paste's end is said anywhere"},

	// Not answers of a reading. The two by hand hold nothing that could be shown elsewhere:
	// only which key they are the end of.
	"motionExpiredMsg": {byHand, "the last key of two begun (seq)"},
	"dashGMsg":         {byHand, "the last g begun (seq)"},
	"tickMsg":          {byNone, "a timer"},
	"syncTickMsg":      {byNone, "a timer"},
	"cleanTickMsg":     {byNone, "a timer"},
	"followTickMsg":    {byNone, "a timer"},
	"crossTickMsg":     {byNone, "a timer"},
	"crossAutoMsg":     {byNone, "a timer"},
	"plannedTickMsg":   {byNone, "a timer"},
	"glyphAskMsg":      {byNone, "a timer"},
	"glyphTimeoutMsg":  {byNone, "a timer"},
	"mdRetryMsg":       {byNone, "a timer"},
	"mdDoneMsg":        {byNone, "the drawer's end: what is drawn is kept by its text"},
	"withdrewMsg":      {byNone, "the end of a write of a text: a function that checks for itself"},
	"navOutMsg":        {byNone, "the screen gone into asks to go back"},
	"quitMsg":          {byNone, "a request from outside"},
	"remoteMsg":        {byNone, "a request from outside"},
	"remoteNoteMsg":    {byNone, "news of the lane"},
}

// Every message says in lateMsgs344 how it is held against the place it was asked for, and
// is a late.Reply exactly when it says so.
func TestLateMsgsAreListed(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(i fs.FileInfo) bool { return !strings.HasSuffix(i.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range pkgs["tui"].Files {
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(ts.Name.Name, "Msg") && !holdsReply(ts.Type) {
				return true
			}
			name := ts.Name.Name
			seen[name] = true
			rule, ok := lateMsgs344[name]
			switch reply := holdsReply(ts.Type); {
			case !ok:
				t.Errorf("%s: %s is not in lateMsgs344: say when it is taken, and make it a late.Reply unless it is right to take it late", fset.Position(ts.Pos()), name)
			case reply != (rule.by == byReply):
				t.Errorf("%s: %s: a late.Reply %v, listed as %q", fset.Position(ts.Pos()), name, reply, rule.by)
			}
			return true
		})
	}
	for name := range lateMsgs344 {
		if !seen[name] {
			t.Errorf("%s is listed and is no more", name)
		}
	}
}

// holdsReply reports whether the type x is a late.Reply or has one in it.
func holdsReply(x ast.Expr) bool {
	found := false
	ast.Inspect(x, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if p, ok := s.X.(*ast.Ident); ok && p.Name == "late" && s.Sel.Name == "Reply" {
				found = true
			}
		}
		return true
	})
	return found
}
