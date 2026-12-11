// Package icons keeps the icons set on stacks and deployments (stack_icons,
// deployment_icons): a PNG or an SVG of at most MaxSize bytes. Check decides what an
// upload is from its bytes, never from what the client says; an SVG with scripts, event
// handlers or embedded HTML is refused, though the API also serves icons under a
// sandboxing policy and the UI shows them only through <img>, where scripts never run.
package icons

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"image/png"
	"io"
	"strings"
)

// MaxSize bounds an icon's bytes.
const MaxSize = 256 << 10

// maxSide bounds a PNG's width and height.
const maxSide = 2048

// The content types an icon may have.
const (
	PNG = "image/png"
	SVG = "image/svg+xml"
)

// ErrNotFound means no icon is set.
var ErrNotFound = errors.New("no icon")

// InvalidError is an upload Check refused; its message is safe to show.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalid(msg string) error { return &InvalidError{msg: msg} }

// Icon is a stored icon. Hash names its content.
type Icon struct {
	ContentType string
	Data        []byte
	Hash        string
}

// Check returns the content type of data: a PNG, or an SVG without active content.
func Check(data []byte) (string, error) {
	switch {
	case len(data) == 0:
		return "", invalid("the icon is empty")
	case len(data) > MaxSize:
		return "", invalid(fmt.Sprintf("the icon is larger than %d KiB", MaxSize>>10))
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return "", invalid("the PNG can't be read")
		}
		if cfg.Width > maxSide || cfg.Height > maxSide {
			return "", invalid(fmt.Sprintf("the PNG is larger than %d×%d pixels", maxSide, maxSide))
		}
		return PNG, nil
	default:
		if err := checkSVG(data); err != nil {
			return "", err
		}
		return SVG, nil
	}
}

// forbidden are SVG elements that run scripts or embed other documents.
var forbidden = map[string]bool{"script": true, "foreignobject": true, "iframe": true, "embed": true, "object": true}

// checkSVG accepts well-formed XML whose root is <svg>, with no forbidden element, no
// event handler attribute and no javascript: URL in any attribute (an href, or the value
// an <animate> or <set> gives one).
func checkSVG(data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	root := true
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			if root {
				return invalid("the icon must be a PNG or an SVG")
			}
			return nil
		}
		if err != nil {
			return invalid("the icon must be a PNG or an SVG")
		}
		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		name := strings.ToLower(el.Name.Local)
		if root && name != "svg" {
			return invalid("the icon must be a PNG or an SVG")
		}
		root = false
		if forbidden[name] {
			return invalid(fmt.Sprintf("the SVG may not contain <%s>", el.Name.Local))
		}
		for _, a := range el.Attr {
			attr := strings.ToLower(a.Name.Local)
			if strings.HasPrefix(attr, "on") {
				return invalid("the SVG may not have event handlers")
			}
			if isScriptURL(a.Value) {
				return invalid("the SVG may not link to scripts")
			}
		}
	}
}

// isScriptURL reports whether v is a javascript: URL as a browser reads it: ASCII
// whitespace and control characters anywhere in it are ignored, and case doesn't matter.
func isScriptURL(v string) bool {
	var b strings.Builder
	for _, r := range v {
		if r > ' ' && r != 0x7f {
			b.WriteRune(r)
		}
	}
	return strings.HasPrefix(strings.ToLower(b.String()), "javascript:")
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// Service reads and writes icons.
type Service struct{ db *sql.DB }

// New returns a Service on db.
func New(db *sql.DB) *Service { return &Service{db: db} }

// Stack returns the icon of env's stack, ErrNotFound if none is set.
func (s *Service) Stack(ctx context.Context, env int64, stack string) (Icon, error) {
	return s.get(ctx, `SELECT content_type, data, hash FROM stack_icons WHERE environment_id = ? AND stack = ?`, env, stack)
}

// SetStack checks data and sets it as the icon of env's stack.
func (s *Service) SetStack(ctx context.Context, env int64, stack string, data []byte) (Icon, error) {
	ic, err := newIcon(data)
	if err != nil {
		return Icon{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO stack_icons (environment_id, stack, content_type, data, hash) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (environment_id, stack) DO UPDATE SET content_type = excluded.content_type, data = excluded.data, hash = excluded.hash`,
		env, stack, ic.ContentType, ic.Data, ic.Hash)
	if err != nil {
		return Icon{}, fmt.Errorf("set stack icon: %w", err)
	}
	return ic, nil
}

// RemoveStack removes the icon of env's stack; none set is no error.
func (s *Service) RemoveStack(ctx context.Context, env int64, stack string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM stack_icons WHERE environment_id = ? AND stack = ?`, env, stack); err != nil {
		return fmt.Errorf("remove stack icon: %w", err)
	}
	return nil
}

// StackHashes returns the hash of each of env's stacks that has an icon.
func (s *Service) StackHashes(ctx context.Context, env int64) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT stack, hash FROM stack_icons WHERE environment_id = ?`, env)
	if err != nil {
		return nil, fmt.Errorf("list stack icons: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var name, h string
		if err := rows.Scan(&name, &h); err != nil {
			return nil, fmt.Errorf("list stack icons: %w", err)
		}
		out[name] = h
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list stack icons: %w", err)
	}
	return out, nil
}

// Deployment returns the icon of a deployment, ErrNotFound if none is set.
func (s *Service) Deployment(ctx context.Context, id int64) (Icon, error) {
	return s.get(ctx, `SELECT content_type, data, hash FROM deployment_icons WHERE deployment_id = ?`, id)
}

// SetDeployment checks data and sets it as a deployment's icon.
func (s *Service) SetDeployment(ctx context.Context, id int64, data []byte) (Icon, error) {
	ic, err := newIcon(data)
	if err != nil {
		return Icon{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO deployment_icons (deployment_id, content_type, data, hash) VALUES (?, ?, ?, ?)
		ON CONFLICT (deployment_id) DO UPDATE SET content_type = excluded.content_type, data = excluded.data, hash = excluded.hash`,
		id, ic.ContentType, ic.Data, ic.Hash)
	if err != nil {
		return Icon{}, fmt.Errorf("set deployment icon: %w", err)
	}
	return ic, nil
}

// RemoveDeployment removes a deployment's icon; none set is no error.
func (s *Service) RemoveDeployment(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM deployment_icons WHERE deployment_id = ?`, id); err != nil {
		return fmt.Errorf("remove deployment icon: %w", err)
	}
	return nil
}

// DeploymentHashes returns the hash of each deployment that has an icon, by ID.
func (s *Service) DeploymentHashes(ctx context.Context) (map[int64]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT deployment_id, hash FROM deployment_icons`)
	if err != nil {
		return nil, fmt.Errorf("list deployment icons: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var h string
		if err := rows.Scan(&id, &h); err != nil {
			return nil, fmt.Errorf("list deployment icons: %w", err)
		}
		out[id] = h
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list deployment icons: %w", err)
	}
	return out, nil
}

func newIcon(data []byte) (Icon, error) {
	ct, err := Check(data)
	if err != nil {
		return Icon{}, err
	}
	return Icon{ContentType: ct, Data: data, Hash: hash(data)}, nil
}

func (s *Service) get(ctx context.Context, query string, args ...any) (Icon, error) {
	var ic Icon
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&ic.ContentType, &ic.Data, &ic.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Icon{}, ErrNotFound
	}
	if err != nil {
		return Icon{}, fmt.Errorf("get icon: %w", err)
	}
	return ic, nil
}
