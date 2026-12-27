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

func TestGiteaReferenceMigration(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	path := t.TempDir() + "/key"
	v, err := Open(ctx, db, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO users(username,password_hash) VALUES ('admin','test');
 UPDATE pilot_setup SET settings='{"PILOT_GITEA_URL":"https://git.example.org"}'`); err != nil {
		t.Fatal(err)
	}
	id, err := v.Apply(ctx, 1, "", "create", Change{Ref: legacyGiteaRef, Value: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		v, err = Open(ctx, db, path)
		if err != nil {
			t.Fatal(err)
		}
		token, err := v.GiteaToken(ctx)
		if err != nil || string(token) != "test-token" {
			t.Fatal("Gitea credential unavailable after migration", err)
		}
		clear(token)
		var preserved bool
		if err = db.QueryRow(`SELECT EXISTS(SELECT FROM secrets WHERE id=$1 AND ref=$2 AND version=1 AND revision=2)`, id, GiteaRef).Scan(&preserved); err != nil || !preserved {
			t.Fatal("unexpected identity or revision", err)
		}
	}
	if _, err = v.Apply(ctx, 1, id, "bind", Change{Revision: 2, Binding: &Binding{Env: 1, Stack: "test", Variable: "TOKEN"}}); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
}

func TestOpenAIReferenceMigration(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	path := t.TempDir() + "/key"
	v, err := Open(ctx, db, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(username,password_hash) VALUES ('admin','test')"); err != nil {
		t.Fatal(err)
	}
	const id = "openai-test"
	encrypted := v.aead.Seal(nil, nil, []byte("fixture"), aad(id, legacyOpenAIRef, 3))
	if _, err = db.Exec("INSERT INTO secrets(id,ref,ciphertext,version) VALUES($1,$2,$3,3)", id, legacyOpenAIRef, encrypted); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		v, err = Open(ctx, db, path)
		if err != nil {
			t.Fatal(err)
		}
		key, err := v.AssistantKey(ctx)
		if err != nil || string(key) != "fixture" {
			t.Fatal("OpenAI credential unavailable", err)
		}
		clear(key)
		var preserved bool
		if err = db.QueryRow("SELECT ref=$1 AND version=3 AND revision=2 FROM secrets WHERE id=$2", OpenAIRef, id).Scan(&preserved); err != nil || !preserved {
			t.Fatal("unexpected identity or revision", err)
		}
	}
	if _, err = v.Apply(ctx, 1, id, "bind", Change{Revision: 2, Binding: &Binding{Env: 1, Stack: "test", Variable: "TOKEN"}}); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err = v.Apply(ctx, 1, "", "create", Change{Ref: legacyOpenAIRef, Value: "fixture"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
