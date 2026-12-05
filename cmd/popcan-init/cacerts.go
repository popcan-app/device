package main

import (
	"crypto/md5"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	popid "github.com/popcan-app/device/proto/identity"
)

const (
	caCertsVar = popid.CACertsVar
	caDir      = "/dev/.popcan-ca"
	maxCACerts = 32
)

type caFile struct {
	name string
	pem  []byte
}

// caCerts parses the PEM certificates in POPCAN_CA_CERTS into files named
// like Android's cacerts entries: the OpenSSL subject_hash_old of the
// certificate, as /vendor/bin/popcan-cacerts.sh expects.
func caCerts(env []string) ([]caFile, error) {
	var raw string
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, caCertsVar+"="); ok {
			raw = v
		}
	}
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out []caFile
	rest := []byte(strings.ReplaceAll(raw, `\n`, "\n"))
	for {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("%s: unexpected PEM block %q", caCertsVar, b.Type)
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s: certificate %d: %w", caCertsVar, len(out)+1, err)
		}
		if !c.IsCA {
			return nil, fmt.Errorf("%s: certificate %d (%s) is not a CA", caCertsVar, len(out)+1, c.Subject)
		}
		out = append(out, caFile{name: subjectHashOld(c), pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})})
		if len(out) > maxCACerts {
			return nil, fmt.Errorf("%s: more than %d certificates", caCertsVar, maxCACerts)
		}
	}
	if strings.TrimSpace(string(rest)) != "" {
		return nil, fmt.Errorf("%s: trailing data after the last certificate", caCertsVar)
	}
	if len(out) == 0 {
		return nil, errors.New(caCertsVar + ": no PEM certificate")
	}
	return out, nil
}

func subjectHashOld(c *x509.Certificate) string {
	sum := md5.Sum(c.RawSubject)
	return fmt.Sprintf("%08x", binary.LittleEndian.Uint32(sum[:4]))
}
