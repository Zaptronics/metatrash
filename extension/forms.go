package extension

import (
	"context"
	"encoding/json"
	"time"
)

// Forms is implemented by the Host a module is given (Core 0.108.0): a module
// type-asserts its Host to it to read form templates and to check and render
// their sections with Core's own form rules, as Company's workflows do. The
// methods work on a template's text and change nothing.
//
// A form's sections are parts that different people complete in turn: a
// line holding only {{section id=... title="..."}} starts each one, and every
// field belongs to the section it follows. Core leaves the section lines out
// of a filed copy and otherwise fills in a form with sections whole.
type Forms interface {
	// ReadForm reads a template. An error is a *server.Error saying what
	// is wrong with it.
	ReadForm(text string) (Form, error)
	// CheckSection checks the answers to one section's fields, as the
	// submissions resource checks a whole form: defaults filled in,
	// questions a show-if doesn't ask left out. earlier holds the answers
	// already given in other sections, which a show-if may look at. It
	// returns the section's checked answers and every field's problem; err
	// is set only when the template can't be read.
	CheckSection(text, section string, answers map[string]json.RawMessage, earlier map[string]any, sender FormSender) (map[string]any, []FormFieldError, error)
	// RenderForm is the filed copy, with front matter, of the template
	// filled in with answers, keeping only the sections in show (every
	// section when show is nil).
	RenderForm(text string, answers map[string]any, show []string, copy FormCopy) (string, error)
}

// Form is a template as ReadForm reads it. Keys are its front matter keys,
// such as workflow.
type Form struct {
	Name, Title, SubmitTo string
	Keys                  map[string]string
	Sections              []FormSection
}

// FormSection is one section and the names of its fields, in order.
type FormSection struct {
	ID, Title string
	Fields    []FormField
}

// FormField is one field of a section.
type FormField struct {
	Name, Type, Label string
	Required          bool
}

// FormSender is who answers: defaults such as @name and @today come from it.
// Today (YYYY-MM-DD) and Now (HH:MM) are in the sender's time zone.
type FormSender struct {
	Name, Email, Today, Now string
}

// FormFieldError is one field's problem.
type FormFieldError struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// FormCopy is what a filed copy's front matter says about it. Template is
// owner/slug/path; Status is submitted when empty.
type FormCopy struct {
	Template, Revision, By, Status string
	At                             time.Time
}

// SpaceAccess is implemented by the Host (Core 0.108.0): a module asks what
// an account may do in a space, decided as the website decides it
// (ownership, acting for the owner, membership and its permission, an
// extension's SpaceLevels and SpaceGate, readable on the web).
type SpaceAccess interface {
	// SpaceAccessFor answers for the space named owner/slug (an old
	// address still names a moved space). A space the account can't open
	// answers a *server.Error, 404 or 403.
	SpaceAccessFor(ctx context.Context, userID, space string) (SpaceGrant, error)
}

// SpaceGrant is SpaceAccessFor's answer: the space's ID, canonical
// owner/slug and owner account, and "read_only" or "read_write".
type SpaceGrant struct {
	ID, Space, OwnerID, Access string
}
