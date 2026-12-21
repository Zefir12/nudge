package npm

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.zefirlabs.net/zefir/nudge/backend/internal/secretbox"
	"git.zefirlabs.net/zefir/nudge/backend/internal/store"
)

func TestPasswordBinding(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db := st.DB()
	if _, err := db.ExecContext(ctx, `INSERT INTO environments(id,name,kind,created_at) VALUES (1,'one','local',0),(2,'two','agent',0)`); err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/" {
			fmt.Fprint(w, `{"status":"OK","version":{"major":2,"minor":17,"revision":1}}`)
			return
		}
		fmt.Fprint(w, `{"token":"temporary","expires":"2099-01-01T00:00:00Z"}`)
	}))
	defer srv.Close()
	svc := New(db, box)
	in := Input{Settings: Settings{URL: srv.URL, Identity: "test@example.org"}, Password: "private-password"}
	if _, err := svc.Connect(ctx, 1, in, true); err != nil {
		t.Fatal(err)
	}
	var blob []byte
	if err := db.QueryRowContext(ctx, "SELECT password_enc FROM npm_connections WHERE environment_id=1").Scan(&blob); err != nil {
		t.Fatal(err)
	}
	if len(blob) == 0 || bytes.Contains(blob, []byte(in.Password)) {
		t.Fatal("expected sealed password")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO npm_connections SELECT 2,url,identity,password_enc FROM npm_connections WHERE environment_id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Client(ctx, 2, in.Settings); !errors.Is(err, ErrPassword) {
		t.Fatal("ciphertext reused in another environment")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM environments WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Get(ctx, 1); err != nil || got != (Settings{}) {
		t.Fatal("orphaned connection")
	}
}
