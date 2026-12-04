package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
)

const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40
	es256  = -7
)

var b64 = base64.RawURLEncoding

type storedKey struct {
	ID          string `json:"id"`
	RPID        string `json:"rpId"`
	UserHandle  string `json:"userHandle"`
	UserName    string `json:"userName"`
	DisplayName string `json:"userDisplayName,omitempty"`
	PKCS8       []byte `json:"pkcs8"`
	Counter     uint32 `json:"counter"`
}

type keyFile struct {
	path string
	keys []storedKey
}

func openKeys(path string) (*keyFile, error) {
	k := &keyFile{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return nil, err
	}
	return k, json.Unmarshal(b, &k.keys)
}

func (k *keyFile) save() error {
	b, err := json.MarshalIndent(k.keys, "", "  ")
	if err != nil {
		return err
	}
	tmp := k.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, k.path)
}

func (k *keyFile) find(id string) *storedKey {
	for i := range k.keys {
		if k.keys[i].ID == id {
			return &k.keys[i]
		}
	}
	return nil
}

func (k *keyFile) metadata() []map[string]string {
	out := make([]map[string]string, 0, len(k.keys))
	for _, s := range k.keys {
		m := map[string]string{"id": s.ID, "rpId": s.RPID, "userName": s.UserName, "userHandle": s.UserHandle}
		if s.DisplayName != "" {
			m["userDisplayName"] = s.DisplayName
		}
		out = append(out, m)
	}
	return out
}

type createRequest struct {
	RequestID string `json:"requestId"`
	RP        struct {
		ID string `json:"id"`
	} `json:"rp"`
	User struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	} `json:"user"`
	ClientDataHash string `json:"clientDataHash"`
	Params         []struct {
		Alg int `json:"alg"`
	} `json:"pubKeyCredParams"`
	Exclude []struct {
		ID string `json:"id"`
	} `json:"excludeCredentials"`
}

type getRequest struct {
	RequestID      string `json:"requestId"`
	CredentialID   string `json:"credentialId"`
	RPID           string `json:"rpId"`
	ClientDataHash string `json:"clientDataHash"`
}

func authData(rpID string, flags byte, counter uint32, attested []byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	out := append(h[:], flags)
	out = binary.BigEndian.AppendUint32(out, counter)
	return append(out, attested...)
}

func coseKey(pub *ecdsa.PublicKey) []byte {
	raw, _ := pub.Bytes()
	x, y := raw[1:33], raw[33:65]
	var b []byte
	b = cborHead(b, 5, 5)
	b = cborInt(b, 1)
	b = cborInt(b, 2)
	b = cborInt(b, 3)
	b = cborInt(b, es256)
	b = cborInt(b, -1)
	b = cborInt(b, 1)
	b = cborInt(b, -2)
	b = cborBytes(b, x)
	b = cborInt(b, -3)
	return cborBytes(b, y)
}

func noneAttestation(auth []byte) []byte {
	var b []byte
	b = cborHead(b, 5, 3)
	b = cborText(b, "fmt")
	b = cborText(b, "none")
	b = cborText(b, "attStmt")
	b = cborHead(b, 5, 0)
	b = cborText(b, "authData")
	return cborBytes(b, auth)
}

func cborHead(b []byte, major byte, n uint64) []byte {
	m := major << 5
	switch {
	case n < 24:
		return append(b, m|byte(n))
	case n < 1<<8:
		return append(b, m|24, byte(n))
	case n < 1<<16:
		return binary.BigEndian.AppendUint16(append(b, m|25), uint16(n))
	default:
		return binary.BigEndian.AppendUint32(append(b, m|26), uint32(n))
	}
}

func cborInt(b []byte, v int) []byte {
	if v >= 0 {
		return cborHead(b, 0, uint64(v))
	}
	return cborHead(b, 1, uint64(-1-v))
}

func cborBytes(b, v []byte) []byte { return append(cborHead(b, 2, uint64(len(v))), v...) }

func cborText(b []byte, v string) []byte { return append(cborHead(b, 3, uint64(len(v))), v...) }

func (k *keyFile) create(r createRequest, random io.Reader) (map[string]any, error) {
	ok := false
	for _, p := range r.Params {
		ok = ok || p.Alg == es256
	}
	if !ok && len(r.Params) > 0 {
		return nil, errors.New("not_supported")
	}
	for _, e := range r.Exclude {
		if s := k.find(e.ID); s != nil && s.RPID == r.RP.ID {
			return nil, errors.New("excluded")
		}
	}
	if r.RP.ID == "" || r.User.ID == "" {
		return nil, errors.New("not_allowed")
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), random)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 16)
	if _, err := io.ReadFull(random, id); err != nil {
		return nil, err
	}
	attested := make([]byte, 16)
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(id)))
	attested = append(attested, id...)
	attested = append(attested, coseKey(&priv.PublicKey)...)
	auth := authData(r.RP.ID, flagUP|flagUV|flagBE|flagBS|flagAT, 0, attested)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return nil, err
	}
	k.keys = append(k.keys, storedKey{ID: b64.EncodeToString(id), RPID: r.RP.ID, UserHandle: r.User.ID, UserName: r.User.Name,
		DisplayName: r.User.DisplayName, PKCS8: pkcs8})
	sort.SliceStable(k.keys, func(i, j int) bool { return k.keys[i].RPID < k.keys[j].RPID })
	return map[string]any{
		"requestId":          r.RequestID,
		"credentialId":       b64.EncodeToString(id),
		"attestationObject":  b64.EncodeToString(noneAttestation(auth)),
		"authenticatorData":  b64.EncodeToString(auth),
		"publicKey":          b64.EncodeToString(spki),
		"publicKeyAlgorithm": es256,
	}, nil
}

func (k *keyFile) get(r getRequest, random io.Reader) (map[string]any, error) {
	s := k.find(r.CredentialID)
	if s == nil || s.RPID != r.RPID {
		return nil, errors.New("not_allowed")
	}
	hash, err := b64.DecodeString(r.ClientDataHash)
	if err != nil || len(hash) != 32 {
		return nil, errors.New("not_allowed")
	}
	key, err := x509.ParsePKCS8PrivateKey(s.PKCS8)
	if err != nil {
		return nil, err
	}
	priv, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("not_allowed")
	}
	s.Counter++
	auth := authData(s.RPID, flagUP|flagUV|flagBE|flagBS, s.Counter, nil)
	digest := sha256.Sum256(append(append([]byte{}, auth...), hash...))
	sig, err := ecdsa.SignASN1(random, priv, digest[:])
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"requestId":         r.RequestID,
		"authenticatorData": b64.EncodeToString(auth),
		"signature":         b64.EncodeToString(sig),
		"userHandle":        s.UserHandle,
	}, nil
}

func authenticate(send func(method string, params any) error, next func() (message, error), path string, deny bool) error {
	keys, err := openKeys(path)
	if err != nil {
		return err
	}
	if err := send("passkeys.sync", map[string]any{"passkeys": keys.metadata()}); err != nil {
		return err
	}
	for {
		m, err := next()
		if err != nil {
			return err
		}
		if m.ID != nil && (m.OK == nil || !*m.OK) {
			fmt.Fprintln(os.Stderr, "devicectl: call failed:", string(m.Result), m.Error)
			continue
		}
		var reply map[string]any
		var requestID string
		switch m.Event {
		case "passkey.create":
			var r createRequest
			if err := json.Unmarshal(m.Data, &r); err != nil {
				return err
			}
			requestID = r.RequestID
			if !deny {
				reply, err = keys.create(r, rand.Reader)
			}
		case "passkey.get":
			var r getRequest
			if err := json.Unmarshal(m.Data, &r); err != nil {
				return err
			}
			requestID = r.RequestID
			if !deny {
				reply, err = keys.get(r, rand.Reader)
			}
		default:
			if m.Event != "" {
				fmt.Println(string(m.Data))
			}
			continue
		}
		fmt.Printf("%s %s\n", m.Event, string(m.Data))
		if deny {
			err = errors.New("not_allowed")
		}
		if err != nil {
			reply = map[string]any{"requestId": requestID, "error": err.Error()}
		} else if err := keys.save(); err != nil {
			return err
		}
		if err := send("passkey.respond", reply); err != nil {
			return err
		}
		if m.Event == "passkey.create" && err == nil {
			if err := send("passkeys.sync", map[string]any{"passkeys": keys.metadata()}); err != nil {
				return err
			}
		}
	}
}
