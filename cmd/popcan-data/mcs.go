package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	mcsVersion              = byte(41)
	mcsMaxCredBytes         = 16 << 10
	mcsMaxFrameBytes        = 256 << 10
	mcsTagHeartbeatPing     = byte(0)
	mcsTagHeartbeatAck      = byte(1)
	mcsTagLoginRequest      = byte(2)
	mcsTagLoginResponse     = byte(3)
	mcsTagClose             = byte(4)
	mcsTagIqStanza          = byte(7)
	mcsTagDataMessageStanza = byte(8)
	mcsDefaultPingInterval  = 4 * time.Minute
	mcsSelfCategory         = "com.google.android.gsf.gtalkservice"
)

type mcsCreds struct {
	Version          int    `json:"version"`
	AndroidID        string `json:"androidId"`
	SecurityToken    string `json:"securityToken"`
	LastPersistentID string `json:"lastPersistentId,omitempty"`
}

func parseMCSCreds(b []byte) (mcsCreds, uint64, error) {
	if len(b) == 0 || len(b) > mcsMaxCredBytes {
		return mcsCreds{}, 0, fmt.Errorf("mcs creds size %d out of range", len(b))
	}
	var c mcsCreds
	if err := json.Unmarshal(b, &c); err != nil {
		return mcsCreds{}, 0, fmt.Errorf("decode mcs creds: %w", err)
	}
	if c.Version != 1 {
		return mcsCreds{}, 0, fmt.Errorf("unsupported mcs creds version %d", c.Version)
	}
	aid, err := parseMCSID(c.AndroidID)
	if err != nil || aid == 0 {
		return mcsCreds{}, 0, errors.New("invalid mcs androidId")
	}
	tok, err := parseMCSID(c.SecurityToken)
	if err != nil || tok == 0 {
		return mcsCreds{}, 0, errors.New("invalid mcs securityToken")
	}
	return c, aid, nil
}

func parseMCSID(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty id")
	}
	if strings.HasPrefix(s, "-") {
		v, err := strconv.ParseInt(s, 10, 64)
		return uint64(v), err
	}
	return strconv.ParseUint(s, 10, 64)
}

func encodeMCSLoginFrame(c mcsCreds, androidID uint64) []byte {
	var payload []byte
	payload = appendProtoString(payload, 1, "android-36")
	payload = appendProtoString(payload, 2, "mcs.android.com")
	payload = appendProtoString(payload, 3, c.AndroidID)
	payload = appendProtoString(payload, 4, c.AndroidID)
	payload = appendProtoString(payload, 5, c.SecurityToken)
	payload = appendProtoString(payload, 6, "android-"+strconv.FormatUint(androidID, 16))
	var setting []byte
	setting = appendProtoString(setting, 1, "new_vc")
	setting = appendProtoString(setting, 2, "1")
	payload = appendProtoBytes(payload, 8, setting)
	for id := range strings.SplitSeq(c.LastPersistentID, "|") {
		if id != "" {
			payload = appendProtoString(payload, 10, id)
		}
	}
	payload = appendProtoVarint(payload, 12, 0)
	payload = appendProtoVarint(payload, 14, 1)
	payload = appendProtoVarint(payload, 16, 2)
	payload = appendProtoVarint(payload, 17, 1)

	out := make([]byte, 0, 2+binary.MaxVarintLen64+len(payload))
	out = append(out, mcsVersion, mcsTagLoginRequest)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	out = append(out, payload...)
	return out
}

func encodeMCSHeartbeatPing(lastStreamID int) []byte {
	var payload []byte
	if lastStreamID > 0 {
		payload = appendProtoVarint(payload, 2, uint64(lastStreamID))
	}
	return wrapMCSFrame(mcsTagHeartbeatPing, payload)
}

func encodeMCSHeartbeatAck(lastStreamID int, status uint64, hasStatus bool) []byte {
	var payload []byte
	if lastStreamID > 0 {
		payload = appendProtoVarint(payload, 2, uint64(lastStreamID))
	}
	if hasStatus {
		payload = appendProtoVarint(payload, 3, status)
	}
	return wrapMCSFrame(mcsTagHeartbeatAck, payload)
}

func wrapMCSFrame(tag byte, payload []byte) []byte {
	out := make([]byte, 0, 1+binary.MaxVarintLen64+len(payload))
	out = append(out, tag)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	out = append(out, payload...)
	return out
}

func readMCSFrame(r io.Reader) (byte, []byte, error) {
	var tagBuf [1]byte
	if _, err := io.ReadFull(r, tagBuf[:]); err != nil {
		return 0, nil, err
	}
	var size uint64
	var shift uint
	for range 5 {
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, nil, err
		}
		size |= uint64(b[0]&0x7f) << shift
		if b[0]&0x80 == 0 {
			break
		}
		shift += 7
		if shift >= 35 {
			return 0, nil, errors.New("mcs varint overflow")
		}
	}
	if size > mcsMaxFrameBytes {
		return 0, nil, fmt.Errorf("mcs frame size %d exceeds limit", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return tagBuf[0], payload, nil
}

func decodeMCSFrame(b []byte) (byte, []byte, []byte, error) {
	if len(b) < 2 {
		return 0, nil, nil, io.ErrUnexpectedEOF
	}
	tag := b[0]
	size, n := binary.Uvarint(b[1:])
	if n <= 0 || size > mcsMaxFrameBytes {
		return 0, nil, nil, errors.New("invalid mcs frame length")
	}
	rest := b[1+n:]
	if uint64(len(rest)) < size {
		return 0, nil, nil, io.ErrUnexpectedEOF
	}
	return tag, rest[:size], rest[size:], nil
}

func parseMCSLoginResponseError(payload []byte) (bool, error) {
	var hasErr bool
	err := walkProto(payload, func(num uint64, wt int, val uint64, raw []byte) error {
		if num == 3 && wt == 2 && len(raw) > 0 {
			hasErr = true
		}
		return nil
	})
	return hasErr, err
}

func parseMCSHeartbeatPingStatus(payload []byte) (uint64, bool, error) {
	var status uint64
	var hasStatus bool
	err := walkProto(payload, func(num uint64, wt int, val uint64, raw []byte) error {
		if num == 3 && wt == 0 {
			status = val
			hasStatus = true
		}
		return nil
	})
	return status, hasStatus, err
}

func parseMCSDataCategory(payload []byte) (string, error) {
	var cat string
	err := walkProto(payload, func(num uint64, wt int, val uint64, raw []byte) error {
		if num == 5 && wt == 2 {
			cat = string(raw)
		}
		return nil
	})
	return cat, err
}

func watchMCSSession(ctx context.Context, conn net.Conn, creds mcsCreds, androidID uint64, pingEvery time.Duration) (string, bool, error) {
	defer func() { _ = conn.Close() }()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	var writeMu sync.Mutex
	writeFrame := func(b []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		_, err := conn.Write(b)
		return err
	}

	if err := writeFrame(encodeMCSLoginFrame(creds, androidID)); err != nil {
		return "", false, err
	}

	var ver [1]byte
	if _, err := io.ReadFull(conn, ver[:]); err != nil {
		return "", false, err
	}
	if ver[0] != mcsVersion {
		return "", false, fmt.Errorf("unexpected mcs version %d", ver[0])
	}

	if pingEvery <= 0 {
		pingEvery = mcsDefaultPingInterval
	}
	var lastStream atomic.Int32
	pingErr := make(chan error, 1)
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				if err := writeFrame(encodeMCSHeartbeatPing(int(lastStream.Load()))); err != nil {
					select {
					case pingErr <- err:
					default:
					}
					_ = conn.Close()
					return
				}
			}
		}
	}()

	var streamID int32
	for {
		tag, payload, err := readMCSFrame(conn)
		if err != nil {
			select {
			case perr := <-pingErr:
				return "", false, perr
			default:
				return "", false, err
			}
		}
		streamID++
		lastStream.Store(streamID)

		switch tag {
		case mcsTagLoginResponse:
			hasErr, err := parseMCSLoginResponseError(payload)
			if err != nil {
				return "", false, err
			}
			if hasErr {
				return "", true, errors.New("mcs login rejected")
			}
		case mcsTagHeartbeatPing:
			status, hasStatus, err := parseMCSHeartbeatPingStatus(payload)
			if err != nil {
				return "", false, err
			}
			if err := writeFrame(encodeMCSHeartbeatAck(int(streamID), status, hasStatus)); err != nil {
				return "", false, err
			}
		case mcsTagClose:
			return "", false, io.EOF
		case mcsTagDataMessageStanza:
			cat, err := parseMCSDataCategory(payload)
			if err != nil {
				return "", false, err
			}
			if cat != "" && cat != mcsSelfCategory {
				return cat, false, nil
			}
		}
	}
}

func appendProtoVarint(b []byte, field uint64, v uint64) []byte {
	b = binary.AppendUvarint(b, field<<3)
	return binary.AppendUvarint(b, v)
}

func appendProtoString(b []byte, field uint64, s string) []byte {
	return appendProtoBytes(b, field, []byte(s))
}

func appendProtoBytes(b []byte, field uint64, raw []byte) []byte {
	b = binary.AppendUvarint(b, (field<<3)|2)
	b = binary.AppendUvarint(b, uint64(len(raw)))
	return append(b, raw...)
}

func walkProto(b []byte, fn func(num uint64, wt int, val uint64, raw []byte) error) error {
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New("bad proto key")
		}
		b = b[n:]
		num := key >> 3
		wt := int(key & 7)
		switch wt {
		case 0:
			v, vn := binary.Uvarint(b)
			if vn <= 0 {
				return errors.New("bad proto varint")
			}
			b = b[vn:]
			if err := fn(num, wt, v, nil); err != nil {
				return err
			}
		case 1:
			if len(b) < 8 {
				return io.ErrUnexpectedEOF
			}
			v := binary.LittleEndian.Uint64(b[:8])
			b = b[8:]
			if err := fn(num, wt, v, nil); err != nil {
				return err
			}
		case 2:
			l, ln := binary.Uvarint(b)
			if ln <= 0 || l > uint64(len(b[ln:])) {
				return io.ErrUnexpectedEOF
			}
			b = b[ln:]
			raw := b[:l]
			b = b[l:]
			if err := fn(num, wt, 0, raw); err != nil {
				return err
			}
		case 5:
			if len(b) < 4 {
				return io.ErrUnexpectedEOF
			}
			v := uint64(binary.LittleEndian.Uint32(b[:4]))
			b = b[4:]
			if err := fn(num, wt, v, nil); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported proto wire type %d", wt)
		}
	}
	return nil
}
