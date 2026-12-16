package secrets

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"pilot/internal/testdb"
)

func TestVault(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES ('admin','test'),('reader','test');
 INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now());
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),
 '[{"labels":{"com.docker.compose.project":"studio","com.docker.compose.service":"web"}}]')`)
	check(err)
	path := t.TempDir() + "/key"
	v, err := Open(ctx, db, path)
	check(err)
	c := Change{Ref: "secret://studio/db", Value: "FIRST_TEST_VALUE"}
	if _, err = v.Apply(ctx, 2, "", "create", c); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	id, err := v.Apply(ctx, 1, "", "create", c)
	check(err)
	if _, err = v.Apply(ctx, 1, "", "create", c); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	b := Binding{Env: 1, Stack: "studio", Service: "web", Variable: "DB_PASSWORD"}
	bind := Change{Revision: 1, Binding: &b}
	_, err = v.Apply(ctx, 1, id, "bind", bind)
	check(err)
	plain, err := v.Resolve(ctx, 1, id, 1, b)
	check(err)
	if string(plain) != c.Value {
		t.Fatal("wrong value")
	}
	if _, err = v.Resolve(ctx, 2, id, 1, b); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	wrong := b
	wrong.Service = "unknown"
	if _, err = v.Resolve(ctx, 1, id, 1, wrong); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err = v.Apply(ctx, 1, id, "bind", Change{Revision: 2, Binding: &wrong}); !errors.Is(err, ErrTarget) {
		t.Fatal(err)
	}
	if _, err = v.Apply(ctx, 1, id, "delete", Change{Revision: 2}); !errors.Is(err, ErrBound) {
		t.Fatal(err)
	}
	next := Change{Revision: 2, Value: "SECOND_TEST_VALUE"}
	_, err = v.Apply(ctx, 1, id, "rotate", next)
	check(err)
	if _, err = v.Apply(ctx, 1, id, "rotate", next); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	v, err = Open(ctx, db, path)
	check(err)
	if _, err = v.Resolve(ctx, 1, id, 1, b); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	plain, err = v.Resolve(ctx, 1, id, 2, b)
	check(err)
	if string(plain) != next.Value {
		t.Fatal("rotation failed")
	}
	rows, err := v.List(ctx, 1, false)
	check(err)
	if !bytes.Contains(rows, []byte(b.Variable)) {
		t.Fatal("binding lost")
	}
	var encrypted, audit []byte
	check(db.QueryRow("SELECT ciphertext,(SELECT json_agg(e) FROM secret_events e) FROM secrets WHERE id=$1", id).Scan(&encrypted, &audit))
	for _, data := range [][]byte{rows, encrypted, audit} {
		for _, val := range []string{c.Value, next.Value} {
			if bytes.Contains(data, []byte(val)) {
				t.Fatal("plaintext leak")
			}
		}
	}
	_, err = db.Exec("UPDATE secrets SET ciphertext=set_byte(ciphertext,0,get_byte(ciphertext,0)#1)")
	check(err)
	if _, err = v.Resolve(ctx, 1, id, 2, b); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	bind.Revision = 3
	_, err = v.Apply(ctx, 1, id, "unbind", bind)
	check(err)
	_, err = v.Apply(ctx, 1, id, "delete", Change{Revision: 4})
	check(err)
	check(os.WriteFile(path, make([]byte, 32), 0600))
	if _, err = Open(ctx, db, path); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err = Open(ctx, db, path+".missing"); err == nil {
		t.Fatal("missing key replaced")
	}
}
