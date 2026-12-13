package gitstacks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
)

const maxCredentialName = 255

// Credential is a token or SSH key a user saved, without its secret. Only its owner sees
// or uses it.
type Credential struct {
	ID        int64
	Name      string
	Auth      AuthKind
	Username  string
	CreatedAt time.Time
}

// newCredential is a credential Save stores with the source that brought it.
type newCredential struct {
	user     int64
	name     string
	auth     AuthKind
	username string
	sealed   []byte
}

// credentialPurpose binds a saved secret to its owner, so a row moved to another user
// doesn't open.
func credentialPurpose(user int64) string {
	return fmt.Sprintf("git credential of user %d", user)
}

// Credentials returns the credentials user saved, newest first.
func (s *Service) Credentials(ctx context.Context, user int64) ([]Credential, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, auth_kind, username, created_at FROM git_credentials
		WHERE user_id = ? ORDER BY id DESC`, user)
	if err != nil {
		return nil, fmt.Errorf("list git credentials: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list := []Credential{}
	for rows.Next() {
		var c Credential
		var created int64
		if err := rows.Scan(&c.ID, &c.Name, &c.Auth, &c.Username, &created); err != nil {
			return nil, fmt.Errorf("list git credentials: %w", err)
		}
		c.CreatedAt = time.Unix(created, 0)
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list git credentials: %w", err)
	}
	return list, nil
}

// openCredential returns user's credential id with its secret opened.
func (s *Service) openCredential(ctx context.Context, user, id int64) (Credential, []byte, error) {
	var c Credential
	var created int64
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, name, auth_kind, username, created_at, secret_enc FROM git_credentials
		WHERE id = ? AND user_id = ?`, id, user).Scan(&c.ID, &c.Name, &c.Auth, &c.Username, &created, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Credential{}, nil, &InputError{Msg: "the saved credential was not found"}
	}
	if err != nil {
		return Credential{}, nil, fmt.Errorf("get git credential: %w", err)
	}
	c.CreatedAt = time.Unix(created, 0)
	secret, err := s.box.Open(sealed, credentialPurpose(user))
	if err != nil {
		return Credential{}, nil, fmt.Errorf("open git credential %d: %w", id, err)
	}
	return c, secret, nil
}

// credentialName is the name a new credential is saved under: the one given, else the
// repository's host and the username.
func credentialName(in Input) (string, error) {
	name := strings.TrimSpace(in.CredentialName)
	if len(name) > maxCredentialName || strings.ContainsAny(name, "\n\r\x00") {
		return "", &InputError{Msg: "the credential name is invalid"}
	}
	if name != "" {
		return name, nil
	}
	user := in.Username
	if user == "" {
		user = "git"
	}
	host := ""
	if ep, err := transport.NewEndpoint(in.RepoURL); err == nil {
		host = ep.Host
	}
	return strings.TrimSpace(host + " " + user), nil
}

// insertCredential stores c in tx and returns its id.
func (s *Service) insertCredential(ctx context.Context, tx *sql.Tx, c *newCredential) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO git_credentials (user_id, name, auth_kind, username, secret_enc, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, c.user, c.name, string(c.auth), c.username, c.sealed, s.now().Unix())
	if err != nil {
		return 0, fmt.Errorf("save git credential: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("save git credential: %w", err)
	}
	return id, nil
}

// Try tries in as stack's source (stack may not exist yet), ls-remote style, without
// saving anything, and returns the commit its ref points at.
func (s *Service) Try(ctx context.Context, env int64, stack string, in Input) (string, error) {
	src, err := s.Prepare(ctx, env, stack, in)
	if err != nil {
		return "", err
	}
	return s.Head(ctx, src)
}
