package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	keystoreDB       = "/data/misc/keystore/persistent.sqlite"
	maxKeystoreBytes = 4 << 20
)

type ksValue struct {
	Type  string `json:"type"`
	Value string `json:"value,omitempty"`
}

type ksMeta struct {
	Tag  int64   `json:"tag"`
	Data ksValue `json:"data"`
}

type ksParam struct {
	Tag           int64   `json:"tag"`
	Data          ksValue `json:"data"`
	SecurityLevel int64   `json:"security_level"`
}

type ksBlob struct {
	SubcomponentType int64    `json:"subcomponent_type"`
	Blob             ksValue  `json:"blob"`
	State            int64    `json:"state"`
	Meta             []ksMeta `json:"meta,omitempty"`
}

type ksEntry struct {
	KeyType int64     `json:"key_type"`
	Domain  int64     `json:"domain"`
	Alias   ksValue   `json:"alias"`
	State   int64     `json:"state"`
	KmUUID  ksValue   `json:"km_uuid"`
	Blobs   []ksBlob  `json:"blobs,omitempty"`
	Params  []ksParam `json:"params,omitempty"`
	Meta    []ksMeta  `json:"meta,omitempty"`
}

type ksExport struct {
	Version int       `json:"version"`
	UID     int       `json:"uid"`
	Entries []ksEntry `json:"entries"`
}

func (v ksValue) validate() error {
	switch v.Type {
	case "null":
		return nil
	case "integer":
		_, err := strconv.ParseInt(v.Value, 10, 64)
		return err
	case "real":
		f, err := strconv.ParseFloat(v.Value, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return errors.New("invalid real value")
		}
		return nil
	case "text":
		if !utf8.ValidString(v.Value) {
			return errors.New("invalid utf-8 text")
		}
		return nil
	case "blob":
		if len(v.Value)%2 != 0 {
			return errors.New("odd blob hex length")
		}
		_, err := hex.DecodeString(v.Value)
		return err
	default:
		return fmt.Errorf("unknown value type %q", v.Type)
	}
}

func (v ksValue) sql() (string, error) {
	if err := v.validate(); err != nil {
		return "", err
	}
	switch v.Type {
	case "null":
		return "NULL", nil
	case "integer", "real":
		return v.Value, nil
	case "text":
		return "CAST(X'" + strings.ToUpper(hex.EncodeToString([]byte(v.Value))) + "' AS TEXT)", nil
	case "blob":
		return "X'" + strings.ToUpper(v.Value) + "'", nil
	default:
		return "", fmt.Errorf("unknown value type %q", v.Type)
	}
}

func decodeKSValue(typ string, raw json.RawMessage) (ksValue, error) {
	switch typ {
	case "null", "":
		return ksValue{Type: "null"}, nil
	case "integer", "real":
		s := strings.TrimSpace(string(raw))
		v := ksValue{Type: typ, Value: s}
		if err := v.validate(); err != nil {
			var asStr string
			if json.Unmarshal(raw, &asStr) == nil {
				v.Value = asStr
				if v.validate() == nil {
					return v, nil
				}
			}
			return ksValue{}, err
		}
		return v, nil
	case "text", "blob":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ksValue{}, err
		}
		v := ksValue{Type: typ, Value: s}
		return v, v.validate()
	default:
		return ksValue{}, fmt.Errorf("unexpected sqlite type %q", typ)
	}
}

var setKeystoreCred func(cmd *exec.Cmd, dbFile string)

func ksQueryJSON(ctx context.Context, dbFile, sql string, dst any) error {
	target := dbFile
	for attempt := range 2 {
		args := []string{"-safe", "-readonly", "-bail", "-batch", "-json", "-cmd", ".timeout 5000", target, " " + sql}
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, sqlite3, args...)
		cmd.Env = childEnv()
		if setKeystoreCred != nil {
			setKeystoreCred(cmd, dbFile)
		}
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if attempt == 0 && (strings.Contains(msg, "readonly database") && !exists(dbFile+"-shm") || strings.Contains(msg, "database is locked")) {
				target = immutableURI(dbFile)
				continue
			}
			if msg == "" {
				msg = err.Error()
			}
			return errors.New(msg)
		}
		raw := bytes.TrimSpace(stdout.Bytes())
		if len(raw) == 0 {
			return nil
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		return dec.Decode(dst)
	}
	return nil
}

func exportKeystore(ctx context.Context, dbFile string, uid int) ([]byte, error) {
	if dbFile == "" || !exists(dbFile) {
		return nil, nil
	}
	if uid < 0 {
		return nil, fmt.Errorf("invalid uid %d", uid)
	}
	var keyRows []struct {
		ID        int64           `json:"id"`
		KeyType   int64           `json:"key_type"`
		Domain    int64           `json:"domain"`
		State     int64           `json:"state"`
		AliasType string          `json:"alias_type"`
		AliasVal  json.RawMessage `json:"alias_val"`
		KmType    string          `json:"km_type"`
		KmVal     json.RawMessage `json:"km_val"`
	}
	whereKey := fmt.Sprintf("domain = 0 AND key_type = 0 AND namespace = %d", uid)
	err := ksQueryJSON(ctx, dbFile,
		"SELECT id, key_type, domain, state, typeof(alias) AS alias_type, CASE WHEN typeof(alias)='blob' THEN hex(alias) ELSE alias END AS alias_val, typeof(km_uuid) AS km_type, CASE WHEN typeof(km_uuid)='blob' THEN hex(km_uuid) ELSE km_uuid END AS km_val FROM keyentry WHERE "+whereKey+" ORDER BY id;",
		&keyRows)
	if err != nil {
		return nil, err
	}
	if len(keyRows) == 0 {
		return nil, nil
	}
	var blobRows []struct {
		ID               int64           `json:"id"`
		KeyEntryID       int64           `json:"keyentryid"`
		SubcomponentType int64           `json:"subcomponent_type"`
		State            int64           `json:"state"`
		BlobType         string          `json:"blob_type"`
		BlobVal          json.RawMessage `json:"blob_val"`
	}
	err = ksQueryJSON(ctx, dbFile,
		fmt.Sprintf("SELECT b.id, b.keyentryid, b.subcomponent_type, b.state, typeof(b.blob) AS blob_type, CASE WHEN typeof(b.blob)='blob' THEN hex(b.blob) ELSE b.blob END AS blob_val FROM blobentry b JOIN keyentry k ON k.id = b.keyentryid WHERE k.%s ORDER BY b.id;", whereKey),
		&blobRows)
	if err != nil {
		return nil, err
	}
	var blobMetaRows []struct {
		BlobEntryID int64           `json:"blobentryid"`
		Tag         int64           `json:"tag"`
		DataType    string          `json:"data_type"`
		DataVal     json.RawMessage `json:"data_val"`
	}
	err = ksQueryJSON(ctx, dbFile,
		fmt.Sprintf("SELECT m.blobentryid, m.tag, typeof(m.data) AS data_type, CASE WHEN typeof(m.data)='blob' THEN hex(m.data) ELSE m.data END AS data_val FROM blobmetadata m JOIN blobentry b ON b.id = m.blobentryid JOIN keyentry k ON k.id = b.keyentryid WHERE k.%s ORDER BY m.id;", whereKey),
		&blobMetaRows)
	if err != nil {
		return nil, err
	}
	var paramRows []struct {
		KeyEntryID    int64           `json:"keyentryid"`
		Tag           int64           `json:"tag"`
		DataType      string          `json:"data_type"`
		DataVal       json.RawMessage `json:"data_val"`
		SecurityLevel int64           `json:"security_level"`
	}
	err = ksQueryJSON(ctx, dbFile,
		fmt.Sprintf("SELECT p.keyentryid, p.tag, typeof(p.data) AS data_type, CASE WHEN typeof(p.data)='blob' THEN hex(p.data) ELSE p.data END AS data_val, p.security_level FROM keyparameter p JOIN keyentry k ON k.id = p.keyentryid WHERE k.%s ORDER BY p.keyentryid, p.tag, p.security_level;", whereKey),
		&paramRows)
	if err != nil {
		return nil, err
	}
	var keyMetaRows []struct {
		KeyEntryID int64           `json:"keyentryid"`
		Tag        int64           `json:"tag"`
		DataType   string          `json:"data_type"`
		DataVal    json.RawMessage `json:"data_val"`
	}
	err = ksQueryJSON(ctx, dbFile,
		fmt.Sprintf("SELECT m.keyentryid, m.tag, typeof(m.data) AS data_type, CASE WHEN typeof(m.data)='blob' THEN hex(m.data) ELSE m.data END AS data_val FROM keymetadata m JOIN keyentry k ON k.id = m.keyentryid WHERE k.%s ORDER BY m.keyentryid, m.tag;", whereKey),
		&keyMetaRows)
	if err != nil {
		return nil, err
	}

	blobMetaByID := make(map[int64][]ksMeta)
	for _, r := range blobMetaRows {
		v, err := decodeKSValue(r.DataType, r.DataVal)
		if err != nil {
			return nil, err
		}
		blobMetaByID[r.BlobEntryID] = append(blobMetaByID[r.BlobEntryID], ksMeta{Tag: r.Tag, Data: v})
	}
	blobsByKey := make(map[int64][]ksBlob)
	for _, r := range blobRows {
		v, err := decodeKSValue(r.BlobType, r.BlobVal)
		if err != nil {
			return nil, err
		}
		blobsByKey[r.KeyEntryID] = append(blobsByKey[r.KeyEntryID], ksBlob{
			SubcomponentType: r.SubcomponentType,
			Blob:             v,
			State:            r.State,
			Meta:             blobMetaByID[r.ID],
		})
	}
	paramsByKey := make(map[int64][]ksParam)
	for _, r := range paramRows {
		v, err := decodeKSValue(r.DataType, r.DataVal)
		if err != nil {
			return nil, err
		}
		paramsByKey[r.KeyEntryID] = append(paramsByKey[r.KeyEntryID], ksParam{
			Tag:           r.Tag,
			Data:          v,
			SecurityLevel: r.SecurityLevel,
		})
	}
	metaByKey := make(map[int64][]ksMeta)
	for _, r := range keyMetaRows {
		v, err := decodeKSValue(r.DataType, r.DataVal)
		if err != nil {
			return nil, err
		}
		metaByKey[r.KeyEntryID] = append(metaByKey[r.KeyEntryID], ksMeta{Tag: r.Tag, Data: v})
	}

	out := ksExport{Version: 1, UID: uid, Entries: make([]ksEntry, 0, len(keyRows))}
	for _, k := range keyRows {
		alias, err := decodeKSValue(k.AliasType, k.AliasVal)
		if err != nil {
			return nil, err
		}
		km, err := decodeKSValue(k.KmType, k.KmVal)
		if err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, ksEntry{
			KeyType: k.KeyType,
			Domain:  k.Domain,
			Alias:   alias,
			State:   k.State,
			KmUUID:  km,
			Blobs:   blobsByKey[k.ID],
			Params:  paramsByKey[k.ID],
			Meta:    metaByKey[k.ID],
		})
	}
	return json.Marshal(out)
}

func importKeystore(ctx context.Context, dbFile string, uid int, raw []byte) error {
	if dbFile == "" || !exists(dbFile) {
		return nil
	}
	if uid < 0 {
		return fmt.Errorf("invalid uid %d", uid)
	}
	var ks ksExport
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &ks); err != nil {
			return fmt.Errorf("keystore json: %w", err)
		}
		if ks.Version != 1 {
			return fmt.Errorf("unsupported keystore version %d", ks.Version)
		}
	}

	var b strings.Builder
	b.WriteString(".bail on\n")
	b.WriteString(".timeout 5000\n")
	b.WriteString("PRAGMA foreign_keys = ON;\n")
	b.WriteString("BEGIN IMMEDIATE;\n")
	fmt.Fprintf(&b, "DELETE FROM blobmetadata WHERE blobentryid IN (SELECT id FROM blobentry WHERE keyentryid IN (SELECT id FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d));\n", uid)
	fmt.Fprintf(&b, "DELETE FROM blobentry WHERE keyentryid IN (SELECT id FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d);\n", uid)
	fmt.Fprintf(&b, "DELETE FROM keyparameter WHERE keyentryid IN (SELECT id FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d);\n", uid)
	fmt.Fprintf(&b, "DELETE FROM keymetadata WHERE keyentryid IN (SELECT id FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d);\n", uid)
	fmt.Fprintf(&b, "DELETE FROM grant WHERE keyentryid IN (SELECT id FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d);\n", uid)
	fmt.Fprintf(&b, "DELETE FROM keyentry WHERE domain = 0 AND key_type = 0 AND namespace = %d;\n", uid)

	usedIDs := make(map[int64]struct{}, len(ks.Entries))
	for _, e := range ks.Entries {
		if e.Domain != 0 || e.KeyType != 0 {
			return fmt.Errorf("unsupported keystore domain=%d key_type=%d", e.Domain, e.KeyType)
		}
		aliasSQL, err := e.Alias.sql()
		if err != nil {
			return fmt.Errorf("keystore alias: %w", err)
		}
		kmSQL, err := e.KmUUID.sql()
		if err != nil {
			return fmt.Errorf("keystore km_uuid: %w", err)
		}
		id, err := newKeyEntryID(usedIDs)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "INSERT INTO keyentry (id, key_type, domain, namespace, alias, state, km_uuid) VALUES (%d, 0, 0, %d, %s, %d, %s);\n",
			id, uid, aliasSQL, e.State, kmSQL)
		for _, blob := range e.Blobs {
			blobSQL, err := blob.Blob.sql()
			if err != nil {
				return fmt.Errorf("keystore blob: %w", err)
			}
			fmt.Fprintf(&b, "INSERT INTO blobentry (subcomponent_type, keyentryid, blob, state) VALUES (%d, %d, %s, %d);\n",
				blob.SubcomponentType, id, blobSQL, blob.State)
			for _, bm := range blob.Meta {
				dataSQL, err := bm.Data.sql()
				if err != nil {
					return fmt.Errorf("keystore blobmetadata: %w", err)
				}
				fmt.Fprintf(&b, "INSERT INTO blobmetadata (blobentryid, tag, data) VALUES (last_insert_rowid(), %d, %s);\n",
					bm.Tag, dataSQL)
			}
		}
		for _, p := range e.Params {
			dataSQL, err := p.Data.sql()
			if err != nil {
				return fmt.Errorf("keystore keyparameter: %w", err)
			}
			fmt.Fprintf(&b, "INSERT INTO keyparameter (keyentryid, tag, data, security_level) VALUES (%d, %d, %s, %d);\n",
				id, p.Tag, dataSQL, p.SecurityLevel)
		}
		for _, km := range e.Meta {
			dataSQL, err := km.Data.sql()
			if err != nil {
				return fmt.Errorf("keystore keymetadata: %w", err)
			}
			fmt.Fprintf(&b, "INSERT INTO keymetadata (keyentryid, tag, data) VALUES (%d, %d, %s);\n",
				id, km.Tag, dataSQL)
		}
	}
	b.WriteString("COMMIT;\n")

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, sqlite3, "-batch", dbFile)
	cmd.Env = childEnv()
	if setKeystoreCred != nil {
		setKeystoreCred(cmd, dbFile)
	}
	cmd.Stdin = strings.NewReader(b.String())
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

func newKeyEntryID(used map[int64]struct{}) (int64, error) {
	var buf [8]byte
	for range 16 {
		if _, err := rand.Read(buf[:]); err != nil {
			return 0, err
		}
		v := int64(binary.BigEndian.Uint64(buf[:]) & ((1 << 62) - 1))
		if v == 0 {
			continue
		}
		if _, dup := used[v]; !dup {
			used[v] = struct{}{}
			return v, nil
		}
	}
	return 0, errors.New("failed to allocate keystore id")
}
