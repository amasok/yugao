package readmodel

// Screen is the values of one confirmation screen, what the user approves with one y (or
// one passkey's check): a PublishPreview, RespondPreview, MergePreview, ReviewPreview,
// EditPreview or LinkPreview (openspec/changes/archive/2026-12-25-approval-flow design.md 2.1). FFPreview is
// none: a fast-forward does not pass the outbox.
//
// A screen is passed as a value. A pointer to one has the methods too, so the compiler
// lets it through: what approves (internal/app) refuses it, and nil, before it calls any
// of them.
type Screen interface {
	// ScreenKind is the screen's kind (Screen*).
	ScreenKind() string
	// ScreenChange is the id of the change it is of.
	ScreenChange() string
	// ScreenRepo is the repository it is of (owner/name).
	ScreenRepo() string
	// isScreen keeps the screens to this package's.
	isScreen()
}

func (p PublishPreview) ScreenKind() string   { return ScreenPublish }
func (p PublishPreview) ScreenChange() string { return p.ChangeID }
func (p PublishPreview) ScreenRepo() string   { return p.Repo.String() }
func (p PublishPreview) isScreen()            {}

func (p RespondPreview) ScreenKind() string   { return ScreenRespond }
func (p RespondPreview) ScreenChange() string { return p.ChangeID }
func (p RespondPreview) ScreenRepo() string   { return p.Repo.String() }
func (p RespondPreview) isScreen()            {}

func (p MergePreview) ScreenKind() string   { return ScreenMerge }
func (p MergePreview) ScreenChange() string { return p.ChangeID }
func (p MergePreview) ScreenRepo() string   { return p.Repo.String() }
func (p MergePreview) isScreen()            {}

func (p ReviewPreview) ScreenKind() string   { return ScreenReview }
func (p ReviewPreview) ScreenChange() string { return p.ChangeID }
func (p ReviewPreview) ScreenRepo() string   { return p.Repo.String() }
func (p ReviewPreview) isScreen()            {}

func (p EditPreview) ScreenKind() string   { return ScreenEdit }
func (p EditPreview) ScreenChange() string { return p.ChangeID }
func (p EditPreview) ScreenRepo() string   { return p.Repo.String() }
func (p EditPreview) isScreen()            {}

func (p LinkPreview) ScreenKind() string   { return ScreenLink }
func (p LinkPreview) ScreenChange() string { return p.ChangeID }
func (p LinkPreview) ScreenRepo() string   { return p.Repo.String() }
func (p LinkPreview) isScreen()            {}
