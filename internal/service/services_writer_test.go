package service

import (
	"context"
	"strings"
	"testing"
)

// Only the space owner (or someone acting for them) connects a folder to a
// GitHub repository or changes which one, its branch or push setting: the
// folder reaches GitHub through the owner's installation (security audit
// 2026-12-03, F-02). Members may change the rest of the file, and may remove a
// GitHub service.
func TestGitHubServicesOwnerOnly(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	ctx := context.Background()
	owner := asOwner(ctx, owned)
	member := context.WithValue(context.WithValue(ctx, personWriteKey{}, true), mcpIdentityKey{}, mcpIdentity{oauth: &oauthIdentity{UserID: strings.Repeat("f", 32)}})
	membersAgent := context.WithValue(ctx, mcpIdentityKey{}, mcpIdentity{oauth: &oauthIdentity{UserID: strings.Repeat("f", 32)}})
	ownersAgent := context.WithValue(ctx, mcpIdentityKey{}, mcpIdentity{oauth: &oauthIdentity{UserID: owned.owner}})
	write := func(c context.Context, text, code string) {
		t.Helper()
		do(c, "write", Input{Path: "site/.metatrash.json", Text: &text}, code)
	}
	site := `{"inherit":true,"services":[{"type":"github","repo":"alice-org/site"}]}`
	// The audit's proof path: a member points a folder at another repository.
	write(member, `{"inherit":true,"services":[{"type":"github","repo":"alice-org/payments-service"}]}`, "forbidden")
	write(membersAgent, site, "forbidden")
	write(owner, site, "")
	// Changing the repository, branch or push setting is the owner's too.
	for _, text := range []string{
		`{"inherit":true,"services":[{"type":"github","repo":"alice-org/payments-service"}]}`,
		`{"inherit":true,"services":[{"type":"github","repo":"alice-org/site","branch":"main"}]}`,
		`{"inherit":true,"services":[{"type":"github","repo":"alice-org/site","push":"auto"}]}`,
	} {
		write(member, text, "forbidden")
	}
	// The rest of the file is anyone's the locks allow; the same repository in
	// other capitals is no change.
	write(member, `{"inherit":true,"purpose":"The website","services":[{"type":"github","repo":"alice-org/site"}]}`, "")
	write(member, `{"inherit":true,"purpose":"The website","services":[{"type":"github","repo":"Alice-Org/Site"}]}`, "")
	// Another folder: a member can't add one there either; the owner's agent can.
	other := `{"inherit":true,"services":[{"type":"github","repo":"alice-org/infra"}]}`
	do(member, "write", Input{Path: "infra/.metatrash.json", Text: &other}, "forbidden")
	do(ownersAgent, "write", Input{Path: "infra/.metatrash.json", Text: &other}, "")
	// Removing takes access away: a member may.
	write(member, `{"inherit":true,"purpose":"The website"}`, "")
	write(member, site, "forbidden")
}

func TestGitHubServiceKeys(t *testing.T) {
	a := githubServiceKeys(`{"services":[{"type":"github","repo":"A/B"},{"type":"email","allow":["x@y.z"]}]}`)
	b := githubServiceKeys(`{"services":[{"repo":"a/b","type":"github"}]}`)
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("%v %v", a, b)
	}
	for k := range a {
		if !b[k] {
			t.Errorf("%q differs from %v", k, b)
		}
	}
	if len(githubServiceKeys(`not json`)) != 0 || len(githubServiceKeys(`{"services":[{"type":"github","repo":"a/b","branch":"x"}]}`)) != 1 {
		t.Error("unexpected keys")
	}
}
