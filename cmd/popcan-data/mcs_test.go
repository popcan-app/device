package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestParseMCSCreds(t *testing.T) {
	c, aid, err := parseMCSCreds([]byte(`{"version":1,"androidId":"-42","securityToken":"12345","lastPersistentId":"p1|p2"}`))
	if err != nil {
		t.Fatalf("parseMCSCreds: %v", err)
	}
	if aid != ^uint64(42)+1 || c.SecurityToken != "12345" {
		t.Fatalf("unexpected creds: %+v aid=%d", c, aid)
	}
	for _, bad := range []string{
		`{}`,
		`{"version":2,"androidId":"1","securityToken":"2"}`,
		`{"version":1,"androidId":"0","securityToken":"2"}`,
		`{"version":1,"androidId":"1","securityToken":"0"}`,
		`{"version":1,"androidId":"abc","securityToken":"2"}`,
	} {
		if _, _, err := parseMCSCreds([]byte(bad)); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestWatchMCSSessionLoopback(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "mtalk.google.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"mtalk.google.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srvCert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	roots := x509.NewCertPool()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots.AddCert(cert)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{srvCert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srvErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		defer conn.Close()
		var ver [1]byte
		if _, err := io.ReadFull(conn, ver[:]); err != nil {
			srvErr <- err
			return
		}
		if ver[0] != mcsVersion {
			srvErr <- io.ErrUnexpectedEOF
			return
		}
		tag, loginPayload, err := readMCSFrame(conn)
		if err != nil || tag != mcsTagLoginRequest || !strings.Contains(string(loginPayload), "mcs.android.com") {
			srvErr <- err
			return
		}
		if _, err := conn.Write(append([]byte{mcsVersion}, wrapMCSFrame(mcsTagLoginResponse, appendProtoString(nil, 1, "id"))...)); err != nil {
			srvErr <- err
			return
		}
		if _, err := conn.Write(wrapMCSFrame(mcsTagHeartbeatPing, appendProtoVarint(nil, 3, 5))); err != nil {
			srvErr <- err
			return
		}
		ackTag, ackPayload, err := readMCSFrame(conn)
		if err != nil || ackTag != mcsTagHeartbeatAck || len(ackPayload) == 0 {
			srvErr <- err
			return
		}
		var data []byte
		data = appendProtoString(data, 3, "sender")
		data = appendProtoString(data, 5, "org.telegram.messenger")
		if _, err := conn.Write(wrapMCSFrame(mcsTagDataMessageStanza, data)); err != nil {
			srvErr <- err
			return
		}
		var tail [1]byte
		n, err := conn.Read(tail[:])
		if n != 0 || err != io.EOF {
			srvErr <- io.ErrShortWrite
			return
		}
		srvErr <- nil
	}()

	clientConn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: roots, ServerName: "mtalk.google.com"})
	if err != nil {
		t.Fatal(err)
	}
	creds, aid, err := parseMCSCreds([]byte(`{"version":1,"androidId":"999","securityToken":"777","lastPersistentId":"a|b"}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cat, authFailed, err := watchMCSSession(ctx, clientConn, creds, aid, time.Minute)
	if err != nil || authFailed || cat != "org.telegram.messenger" {
		t.Fatalf("watchMCSSession = (%q, %v, %v)", cat, authFailed, err)
	}
	if err := <-srvErr; err != nil {
		t.Fatalf("server error: %v", err)
	}
}

func FuzzDecodeMCSFrame(f *testing.F) {
	creds := mcsCreds{Version: 1, AndroidID: "123", SecurityToken: "456", LastPersistentID: "p1"}
	f.Add(encodeMCSLoginFrame(creds, 123)[1:])
	f.Add(wrapMCSFrame(mcsTagDataMessageStanza, appendProtoString(nil, 5, "com.example.app")))
	f.Fuzz(func(t *testing.T, data []byte) {
		tag, payload, _, err := decodeMCSFrame(data)
		if err != nil {
			return
		}
		switch tag {
		case mcsTagLoginResponse:
			_, _ = parseMCSLoginResponseError(payload)
		case mcsTagHeartbeatPing:
			_, _, _ = parseMCSHeartbeatPingStatus(payload)
		case mcsTagDataMessageStanza:
			_, _ = parseMCSDataCategory(payload)
		}
	})
}

var _ = net.ErrClosed
