package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

const testKeystoreSchema = `
CREATE TABLE keyentry (
	id INTEGER UNIQUE,
	key_type INTEGER,
	domain INTEGER,
	namespace INTEGER,
	alias BLOB,
	state INTEGER,
	km_uuid BLOB
);
CREATE TABLE blobentry (
	id INTEGER PRIMARY KEY,
	subcomponent_type INTEGER,
	keyentryid INTEGER,
	blob BLOB,
	state INTEGER DEFAULT 0
);
CREATE TABLE blobmetadata (
	id INTEGER PRIMARY KEY,
	blobentryid INTEGER,
	tag INTEGER,
	data ANY,
	UNIQUE (blobentryid, tag)
);
CREATE TABLE keyparameter (
	keyentryid INTEGER,
	tag INTEGER,
	data ANY,
	security_level INTEGER
);
CREATE TABLE keymetadata (
	keyentryid INTEGER,
	tag INTEGER,
	data ANY,
	UNIQUE (keyentryid, tag)
);
CREATE TABLE grant (
	id INTEGER UNIQUE,
	grantee INTEGER,
	keyentryid INTEGER,
	access_vector INTEGER
);
`

func setupTestSQLite(t *testing.T) {
	t.Helper()
	p, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 not installed on host")
	}
	orig := sqlite3
	sqlite3 = p
	t.Cleanup(func() { sqlite3 = orig })
}

func execTestSQL(t *testing.T, dbFile, sql string) {
	t.Helper()
	cmd := exec.Command(sqlite3, "-bail", "-batch", dbFile)
	cmd.Stdin = bytes.NewBufferString(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 %s: %v\n%s", sql, err, out)
	}
}

func TestKeystoreExportCloneImport(t *testing.T) {
	setupTestSQLite(t)
	ctx := context.Background()
	srcDB := filepath.Join(t.TempDir(), "persistent.sqlite")
	dstDB := filepath.Join(t.TempDir(), "dst.sqlite")

	execTestSQL(t, srcDB, testKeystoreSchema+`
		INSERT INTO keyentry (id, key_type, domain, namespace, alias, state, km_uuid)
		VALUES (777001, 0, 0, 10075, 'auth_aes', 1, X'0102030405060708090A0B0C0D0E0F10');
		INSERT INTO blobentry (id, subcomponent_type, keyentryid, blob, state)
		VALUES (11, 0, 777001, X'DEADBEEFCAFEBABE', 2);
		INSERT INTO blobmetadata (blobentryid, tag, data) VALUES (11, 1, X'AABBCCDD');
		INSERT INTO keyparameter (keyentryid, tag, data, security_level) VALUES (777001, 268435458, 32, 1);
		INSERT INTO keyparameter (keyentryid, tag, data, security_level) VALUES (777001, -1879047192, X'CAFE', 2);
		INSERT INTO keymetadata (keyentryid, tag, data) VALUES (777001, 100, 1700000000000);
		INSERT INTO keyentry (id, key_type, domain, namespace, alias, state, km_uuid)
		VALUES (777002, 0, 0, 10076, 'other_app', 1, X'0102030405060708090A0B0C0D0E0F10');
	`)
	execTestSQL(t, dstDB, testKeystoreSchema)

	none, err := exportKeystore(ctx, srcDB, 10999)
	if err != nil || len(none) != 0 {
		t.Fatalf("expected empty export for unused uid: len=%d err=%v", len(none), err)
	}

	raw, err := exportKeystore(ctx, srcDB, 10075)
	if err != nil || len(raw) == 0 {
		t.Fatalf("exportKeystore: len=%d err=%v", len(raw), err)
	}

	var parsed ksExport
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if len(parsed.Entries) != 1 || parsed.Entries[0].Alias.Value != "auth_aes" || len(parsed.Entries[0].Blobs) != 1 {
		t.Fatalf("unexpected export: %+v", parsed)
	}

	if err := importKeystore(ctx, srcDB, 1010075, raw); err != nil {
		t.Fatalf("same-db clone import: %v", err)
	}
	cloned, err := exportKeystore(ctx, srcDB, 1010075)
	if err != nil || len(cloned) == 0 {
		t.Fatalf("export cloned uid: err=%v len=%d", err, len(cloned))
	}
	var clonedParsed ksExport
	if err := json.Unmarshal(cloned, &clonedParsed); err != nil {
		t.Fatal(err)
	}
	if len(clonedParsed.Entries) != 1 || clonedParsed.Entries[0].Blobs[0].Blob.Value != "DEADBEEFCAFEBABE" ||
		len(clonedParsed.Entries[0].Blobs[0].Meta) != 1 || len(clonedParsed.Entries[0].Params) != 2 || len(clonedParsed.Entries[0].Meta) != 1 {
		t.Fatalf("cloned mismatch: %+v", clonedParsed)
	}

	srcAgain, err := exportKeystore(ctx, srcDB, 10075)
	if err != nil || len(srcAgain) == 0 {
		t.Fatalf("source keys lost after clone: %v", err)
	}

	if err := importKeystore(ctx, dstDB, 10210, raw); err != nil {
		t.Fatalf("cross-db import: %v", err)
	}
	reexported, err := exportKeystore(ctx, dstDB, 10210)
	if err != nil || len(reexported) == 0 {
		t.Fatalf("re-export from dstDB: %v", err)
	}

	if err := importKeystore(ctx, dstDB, 10210, nil); err != nil {
		t.Fatalf("empty wipe import: %v", err)
	}
	afterWipe, err := exportKeystore(ctx, dstDB, 10210)
	if err != nil || len(afterWipe) != 0 {
		t.Fatalf("expected empty after nil import: len=%d err=%v", len(afterWipe), err)
	}
}

func TestTarKeystorePartRoundTrip(t *testing.T) {
	src, dst := testLayout(t), testLayout(t)
	pkg := "com.example.app"
	ks := []byte(`{"version":1,"uid":10075,"entries":[]}`)
	var buf bytes.Buffer
	st, err := exportTar(&buf, src, pkg, []string{"data", "keystore"}, false, ks)
	if err != nil {
		t.Fatal(err)
	}
	if st.Bytes != int64(len(ks)) {
		t.Fatalf("bytes=%d want %d", st.Bytes, len(ks))
	}
	_, gotKS, err := importTar(bytes.NewReader(buf.Bytes()), dst, pkg, []string{"data", "keystore"}, testOwner())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotKS, ks) {
		t.Fatalf("keystore roundtrip mismatch: %q", gotKS)
	}

	bad := tarOf(t, &tar.Header{Name: "keystore/extra", Typeflag: tar.TypeReg, Mode: 0o600})
	if _, _, err := importTar(bytes.NewReader(bad), dst, pkg, []string{"keystore"}, testOwner()); err == nil {
		t.Fatal("accepted unexpected keystore entry")
	}
}
