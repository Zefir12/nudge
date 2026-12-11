package icons

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		data    []byte
		want    string
		wantErr string
	}{
		{name: "png", data: pngOf(t, 64, 64), want: PNG},
		{name: "svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M0 0h24v24z"/></svg>`), want: SVG},
		{name: "svg with prolog", data: []byte("<?xml version=\"1.0\"?>\n<!-- logo -->\n<svg xmlns=\"http://www.w3.org/2000/svg\"><use href=\"#a\"/></svg>"), want: SVG},
		{name: "empty", data: nil, wantErr: "empty"},
		{name: "too large", data: bytes.Repeat([]byte(" "), MaxSize+1), wantErr: "larger than 256 KiB"},
		{name: "huge png", data: pngOf(t, maxSide+1, 1), wantErr: "pixels"},
		{name: "broken png", data: []byte("\x89PNG\r\n\x1a\nnope"), wantErr: "can't be read"},
		{name: "html", data: []byte(`<html><body>hi</body></html>`), wantErr: "PNG or an SVG"},
		{name: "text", data: []byte(`hello`), wantErr: "PNG or an SVG"},
		{name: "unclosed", data: []byte(`<svg><g></svg>`), wantErr: "PNG or an SVG"},
		{name: "script", data: []byte(`<svg><script>alert(1)</script></svg>`), wantErr: "<script>"},
		{name: "foreign object", data: []byte(`<svg><foreignObject><div/></foreignObject></svg>`), wantErr: "<foreignObject>"},
		{name: "event handler", data: []byte(`<svg onload="alert(1)"/>`), wantErr: "event handlers"},
		{name: "javascript link", data: []byte(`<svg><a href=" JavaScript:alert(1)"><rect/></a></svg>`), wantErr: "scripts"},
		{name: "javascript with whitespace", data: []byte("<svg><a href=\"java\tscript&#10;:x\"><rect/></a></svg>"), wantErr: "scripts"},
		{name: "animated javascript", data: []byte(`<svg><a><set attributeName="href" to="javascript:x"/></a></svg>`), wantErr: "scripts"},
		{name: "xlink javascript", data: []byte(`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:x"/></svg>`), wantErr: "scripts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Check(tt.data)
			if tt.wantErr != "" {
				var inv *InvalidError
				if !errors.As(err, &inv) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Check() error = %v, want InvalidError with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("Check() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	db := st.DB()
	if _, err := db.ExecContext(ctx, `INSERT INTO environments (id, name, kind, created_at) VALUES (1, 'local', 'local', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO deployments (id, name, environment_id, stack, created_at, updated_at) VALUES (7, 'shop', 1, 'web', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	s := New(db)
	svg := []byte(`<svg/>`)

	if _, err := s.Stack(ctx, 1, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stack() before set: %v, want ErrNotFound", err)
	}
	if _, err := s.SetStack(ctx, 1, "web", []byte("nope")); err == nil {
		t.Fatal("SetStack() took an invalid icon")
	}
	first, err := s.SetStack(ctx, 1, "web", svg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.SetStack(ctx, 1, "web", pngOf(t, 8, 8))
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash == second.Hash {
		t.Fatal("hash didn't change with the content")
	}
	got, err := s.Stack(ctx, 1, "web")
	if err != nil || got.ContentType != PNG || got.Hash != second.Hash {
		t.Fatalf("Stack() = %+v, %v, want the PNG", got, err)
	}
	hashes, err := s.StackHashes(ctx, 1)
	if err != nil || len(hashes) != 1 || hashes["web"] != second.Hash {
		t.Fatalf("StackHashes() = %v, %v", hashes, err)
	}
	if err := s.RemoveStack(ctx, 1, "web"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveStack(ctx, 1, "web"); err != nil {
		t.Fatalf("RemoveStack() of none: %v", err)
	}
	if _, err := s.Stack(ctx, 1, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stack() after remove: %v", err)
	}

	d, err := s.SetDeployment(ctx, 7, svg)
	if err != nil || d.ContentType != SVG {
		t.Fatalf("SetDeployment() = %+v, %v", d, err)
	}
	dh, err := s.DeploymentHashes(ctx)
	if err != nil || dh[7] != d.Hash {
		t.Fatalf("DeploymentHashes() = %v, %v", dh, err)
	}
	// The icon goes with its deployment.
	if _, err := db.ExecContext(ctx, `DELETE FROM deployments WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deployment(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Deployment() after its deployment went: %v", err)
	}
	if _, err := s.SetStack(ctx, 1, "web", svg); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM environments WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if hashes, err := s.StackHashes(ctx, 1); err != nil || len(hashes) != 0 {
		t.Fatalf("StackHashes() after the environment went: %v, %v", hashes, err)
	}
}
