package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"path/filepath"
	"testing"
)

func TestCreateThenGet(t *testing.T) {
	keys, err := openKeys(filepath.Join(t.TempDir(), "keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	cdh := sha256.Sum256([]byte(`{"type":"webauthn.create"}`))
	var c createRequest
	c.RequestID = "r1"
	c.RP.ID = "example.com"
	c.User.ID = b64.EncodeToString([]byte("user-1"))
	c.User.Name = "ada"
	c.ClientDataHash = b64.EncodeToString(cdh[:])
	created, err := keys.create(c, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth, _ := b64.DecodeString(created["authenticatorData"].(string))
	rp := sha256.Sum256([]byte("example.com"))
	if !bytes.Equal(auth[:32], rp[:]) || auth[32] != flagUP|flagUV|flagBE|flagBS|flagAT {
		t.Fatalf("authenticator data header %x", auth[:33])
	}
	idLen := int(binary.BigEndian.Uint16(auth[53:55]))
	id := auth[55 : 55+idLen]
	if b64.EncodeToString(id) != created["credentialId"] {
		t.Fatal("credential id in authenticator data differs")
	}
	att, _ := b64.DecodeString(created["attestationObject"].(string))
	if !bytes.Contains(att, []byte("none")) || !bytes.HasSuffix(att, auth) {
		t.Fatal("attestation object does not wrap the authenticator data")
	}
	if err := keys.save(); err != nil {
		t.Fatal(err)
	}
	keys, err = openKeys(keys.path)
	if err != nil {
		t.Fatal(err)
	}

	ex := c
	ex.Exclude = append(ex.Exclude, struct {
		ID string `json:"id"`
	}{created["credentialId"].(string)})
	if _, err := keys.create(ex, rand.Reader); err == nil || err.Error() != "excluded" {
		t.Fatalf("excluded credential: %v", err)
	}

	spki, _ := b64.DecodeString(created["publicKey"].(string))
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		t.Fatal(err)
	}
	for want := uint32(1); want <= 2; want++ {
		gh := sha256.Sum256([]byte(`{"type":"webauthn.get"}`))
		got, err := keys.get(getRequest{RequestID: "r2", CredentialID: created["credentialId"].(string), RPID: "example.com",
			ClientDataHash: b64.EncodeToString(gh[:])}, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := b64.DecodeString(got["authenticatorData"].(string))
		sig, _ := b64.DecodeString(got["signature"].(string))
		if binary.BigEndian.Uint32(a[33:37]) != want {
			t.Fatalf("counter %d, want %d", binary.BigEndian.Uint32(a[33:37]), want)
		}
		d := sha256.Sum256(append(a, gh[:]...))
		if !ecdsa.VerifyASN1(pub.(*ecdsa.PublicKey), d[:], sig) {
			t.Fatal("signature does not verify")
		}
		if got["userHandle"] != c.User.ID {
			t.Fatal("user handle differs")
		}
	}
	if _, err := keys.get(getRequest{CredentialID: created["credentialId"].(string), RPID: "evil.example",
		ClientDataHash: b64.EncodeToString(cdh[:])}, rand.Reader); err == nil {
		t.Fatal("a key answered for another relying party")
	}
}

func TestCOSEKeyIsAFiveEntryMap(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	k := coseKey(&priv.PublicKey)
	if k[0] != 0xa5 || len(k) != 1+2+2+2+3+32+3+32 {
		t.Fatalf("cose key % x", k[:4])
	}
}
