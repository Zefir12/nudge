package npm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
)

// Settings is the public part of a connection.
type Settings struct {
	URL      string `json:"url"`
	Identity string `json:"identity"`
}

// Input adds a write-only password to the public settings.
type Input struct {
	Settings
	Password string `json:"password"`
}

// Validation errors describe which fields an admin must provide.
var (
	ErrInput    = errors.New("enter an HTTP or HTTPS origin and service account email")
	ErrPassword = errors.New("enter the password for this NPM address and account")
)

// Service stores one connection per environment.
type Service struct {
	db  *sql.DB
	box *secretbox.Box
}

// New uses the server database and its existing encryption key.
func New(db *sql.DB, box *secretbox.Box) *Service { return &Service{db: db, box: box} }

// Get returns empty settings for an unconfigured environment.
func (s *Service) Get(ctx context.Context, id int64) (Settings, error) {
	var cfg Settings
	err := s.db.QueryRowContext(ctx, "SELECT url, identity FROM npm_connections WHERE environment_id=?", id).Scan(&cfg.URL, &cfg.Identity)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, nil
	}
	return cfg, err
}

func (cfg Settings) purpose(id int64) string {
	return fmt.Sprintf("npm:%d:%q:%q", id, cfg.URL, cfg.Identity)
}

// Client opens a saved connection only for the expected destination and identity.
// The caller can reuse it across requests within an operation.
func (s *Service) Client(ctx context.Context, id int64, cfg Settings) (*Client, error) {
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `SELECT password_enc FROM npm_connections
 WHERE environment_id=? AND url=? AND identity=?`, id, cfg.URL, cfg.Identity).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPassword
	}
	if err != nil {
		return nil, err
	}
	plain, err := s.box.Open(sealed, cfg.purpose(id))
	if err != nil {
		return nil, ErrPassword
	}
	return &Client{settings: cfg, password: string(plain), now: time.Now}, nil
}

// Connect tests the supplied settings before replacing a working connection.
// A missing password can only use the exact previously saved destination.
func (s *Service) Connect(ctx context.Context, id int64, in Input, save bool) (Settings, error) {
	in.URL = strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
	in.Identity = strings.TrimSpace(in.Identity)
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(in.URL, "#") ||
		!strings.Contains(in.Identity, "@") || len(in.Identity) > 254 || len(in.URL) > 2048 {
		return Settings{}, ErrInput
	}
	client := &Client{settings: in.Settings, password: in.Password, now: time.Now}
	if in.Password == "" {
		client, err = s.Client(ctx, id, in.Settings)
		if err != nil {
			return Settings{}, err
		}
		// A test with saved credentials must not overwrite a concurrent change.
		save = false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := client.Token(ctx); err != nil {
		return Settings{}, err
	}
	if save {
		_, err = s.db.ExecContext(ctx, `INSERT INTO npm_connections(environment_id,url,identity,password_enc) VALUES(?,?,?,?)
 ON CONFLICT(environment_id) DO UPDATE SET url=excluded.url,identity=excluded.identity,password_enc=excluded.password_enc`, id, in.URL, in.Identity, s.box.Seal([]byte(in.Password), in.purpose(id)))
		if err != nil {
			return Settings{}, err
		}
	}
	return in.Settings, nil
}
