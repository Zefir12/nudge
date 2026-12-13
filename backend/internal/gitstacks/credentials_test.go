package gitstacks_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"git.zefirlabs.net/zefir/nudge/backend/internal/gitstacks"
	"git.zefirlabs.net/zefir/nudge/backend/internal/gitstacks/gitstackstest"
)

// addUser stores a user for credentials to belong to.
func (f fixture) addUser(t *testing.T, name string) int64 {
	t.Helper()
	res, err := f.st.DB().Exec(`INSERT INTO users (username, password_hash, created_at, updated_at) VALUES (?, 'x', 0, 0)`, name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestNewSecretIsSavedAsTheUsersCredential(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	bob, alice := f.addUser(t, "bob"), f.addUser(t, "alice")
	const plain = "s3cret-token-value"
	secret := plain
	in := gitstacks.Input{RepoURL: "https://git.example.com/a.git", ComposePath: "c.yaml", Auth: gitstacks.AuthToken, Username: "bot", Secret: &secret, User: bob}
	if err := f.svc.Save(ctx, f.prepare(t, in), "abc"); err != nil {
		t.Fatal(err)
	}
	named := in
	named.CredentialName = "  deploy key  "
	if _, err := f.svc.Prepare(ctx, f.env, "other", named); err != nil {
		t.Fatal(err) // prepared, never saved: no credential
	}
	list, err := f.svc.Credentials(ctx, bob)
	if err != nil || len(list) != 1 {
		t.Fatalf("bob's credentials = %+v, %v", list, err)
	}
	c := list[0]
	if c.Name != "git.example.com bot" || c.Auth != gitstacks.AuthToken || c.Username != "bot" {
		t.Fatalf("credential = %+v", c)
	}
	src, err := f.svc.Get(ctx, f.env, "web")
	if err != nil || src.CredentialID != c.ID {
		t.Fatalf("source = %+v, %v", src, err)
	}
	var stored []byte
	if err := f.st.DB().QueryRow(`SELECT secret_enc FROM git_credentials`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte(plain)) {
		t.Fatalf("secret stored as %q", stored)
	}
	if list, err := f.svc.Credentials(ctx, alice); err != nil || len(list) != 0 {
		t.Fatalf("alice's credentials = %+v, %v", list, err)
	}
	// A custom name, trimmed.
	if err := f.svc.Save(ctx, mustPrepare(t, f, "named", named), "abc"); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.svc.Credentials(ctx, bob); len(list) != 2 || list[0].Name != "deploy key" {
		t.Fatalf("after a named save = %+v", list)
	}
}

func mustPrepare(t *testing.T, f fixture, stack string, in gitstacks.Input) gitstacks.Source {
	t.Helper()
	src, err := f.svc.Prepare(context.Background(), f.env, stack, in)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestPickingASavedCredential(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	bob, alice := f.addUser(t, "bob"), f.addUser(t, "alice")
	secret := "tok"
	in := gitstacks.Input{RepoURL: "https://git.example.com/a.git", ComposePath: "c.yaml", Auth: gitstacks.AuthToken, Username: "bot", Secret: &secret, User: bob}
	if err := f.svc.Save(ctx, f.prepare(t, in), "abc"); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.Credentials(ctx, bob)
	if err != nil || len(list) != 1 {
		t.Fatalf("credentials = %+v, %v", list, err)
	}
	id := list[0].ID
	pick := gitstacks.Input{RepoURL: "https://git.example.com/b.git", ComposePath: "c.yaml", Auth: gitstacks.AuthToken, Username: "ignored", CredentialID: id, User: bob}
	src := mustPrepare(t, f, "api", pick)
	if src.CredentialID != id || src.Username != "bot" {
		t.Fatalf("picked = %+v", src)
	}
	if err := f.svc.Save(ctx, src, "abc"); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.svc.Credentials(ctx, bob); len(list) != 1 {
		t.Fatalf("picking saved another credential: %+v", list)
	}
	refused := []struct {
		name string
		mod  func(*gitstacks.Input)
	}{
		{"someone else's", func(i *gitstacks.Input) { i.User = alice }},
		{"unknown", func(i *gitstacks.Input) { i.CredentialID = id + 100 }},
		{"another kind", func(i *gitstacks.Input) {
			i.RepoURL, i.Auth, i.KnownHosts = "git@git.example.com:a.git", gitstacks.AuthSSH, "git.example.com "+string(ssh.MarshalAuthorizedKey(newKey(t).signer.PublicKey()))
		}},
	}
	for _, tt := range refused {
		changed := pick
		tt.mod(&changed)
		_, err := f.svc.Prepare(ctx, f.env, "new", changed)
		var ie *gitstacks.InputError
		if !errors.As(err, &ie) {
			t.Fatalf("%s: err = %v", tt.name, err)
		}
	}
	// Another admin editing the stack keeps the credential it uses, for the same target.
	keep := pick
	keep.User, keep.Username = alice, "bot"
	if src := mustPrepare(t, f, "api", keep); src.CredentialID != id {
		t.Fatalf("kept = %+v", src)
	}
	keep.RepoURL = "https://evil.example.com/b.git"
	if _, err := f.svc.Prepare(ctx, f.env, "api", keep); err == nil {
		t.Fatal("kept someone else's credential for another repository")
	}
	// The user goes, so do their credentials; the stacks keep working.
	if _, err := f.st.DB().Exec(`DELETE FROM users WHERE id = ?`, bob); err != nil {
		t.Fatal(err)
	}
	src, err = f.svc.Get(ctx, f.env, "api")
	if err != nil || src.CredentialID != 0 {
		t.Fatalf("after the user went: %+v, %v", src, err)
	}
	keep.RepoURL, keep.CredentialID = "https://git.example.com/b.git", 0
	if _, err := f.svc.Prepare(ctx, f.env, "api", keep); err != nil {
		t.Fatalf("stored secret after the user went: %v", err)
	}
}

func TestTryWithASavedSSHKey(t *testing.T) {
	t.Parallel()
	repo := gitstackstest.New(t)
	commit := repo.Commit(map[string]string{"compose.yaml": composeText})
	client := newKey(t)
	srv := startSSHGit(t, client)
	_, port, err := net.SplitHostPort(srv.addr)
	if err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("ssh://git@127.0.0.1:%s%s", port, repo.Dir)
	known := fmt.Sprintf("[127.0.0.1]:%s %s", port, ssh.MarshalAuthorizedKey(srv.host.signer.PublicKey()))
	f := newFixture(t)
	bob := f.addUser(t, "bob")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	in := gitstacks.Input{RepoURL: url, ComposePath: "compose.yaml", Auth: gitstacks.AuthSSH, Secret: &client.pem, KnownHosts: known, User: bob}
	if got, err := f.svc.Try(ctx, f.env, "", in); err != nil || got != commit {
		t.Fatalf("try a new key = %q, %v", got, err)
	}
	if list, _ := f.svc.Credentials(ctx, bob); len(list) != 0 {
		t.Fatalf("a try saved a credential: %+v", list)
	}
	if err := f.svc.Save(ctx, f.prepare(t, in), commit); err != nil {
		t.Fatal(err)
	}
	list, err := f.svc.Credentials(ctx, bob)
	if err != nil || len(list) != 1 {
		t.Fatalf("credentials = %+v, %v", list, err)
	}
	pick := in
	pick.Secret, pick.CredentialID = nil, list[0].ID
	if got, err := f.svc.Try(ctx, f.env, "", pick); err != nil || got != commit {
		t.Fatalf("try the saved key = %q, %v", got, err)
	}
	other := newKey(t)
	pick.Secret = &other.pem
	var ge *gitstacks.Error
	if _, err := f.svc.Try(ctx, f.env, "", pick); !errors.As(err, &ge) {
		t.Fatalf("try a refused key: %v", err)
	}
}
