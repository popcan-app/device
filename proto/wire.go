package proto

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

const (
	Protocol       = "popcan.device"
	Version        = 1
	DefaultMaxLine = 32 << 20
	maxMessage     = 512
	maxName        = 128
)

var (
	ErrClosed   = errors.New("proto: connection closed")
	ErrProtocol = errors.New("proto: protocol error")
	ErrVersion  = errors.New("proto: unsupported protocol or version")
	ErrTooLarge = errors.New("proto: line too large")
	ErrInvalid  = errors.New("proto: invalid request")
	ErrFeature  = errors.New("proto: feature not offered by the device")
)

const (
	CodeBadRequest        = "bad_request"
	CodeUnknownMethod     = "unknown_method"
	CodeBadParams         = "bad_params"
	CodeNoEditor          = "no_editor"
	CodeRejected          = "rejected"
	CodeTimeout           = "timeout"
	CodeTooManyWindows    = "too_many_windows"
	CodeNothingPending    = "nothing_pending"
	CodeHalUnavailable    = "hal_unavailable"
	CodeEnrollFailed      = "enroll_failed"
	CodeRemoveFailed      = "remove_failed"
	CodeNotFound          = "not_found"
	CodeNotReady          = "not_ready"
	CodeBusy              = "busy"
	CodeHelperUnavailable = "helper_unavailable"
	CodeDisabled          = "disabled"
	CodeUnreachable       = "unreachable"
	CodeDevtools          = "devtools"
	CodeTooLarge          = "too_large"
	CodeUnsupported       = "unsupported"
	CodeInternal          = "internal"
	CodeInvalid           = "invalid"
	CodeIncompatible      = "incompatible"
	CodeSignature         = "signature"
	CodeDowngrade         = "downgrade"
	CodeConflict          = "conflict"
	CodeStorage           = "storage"
	CodeBlocked           = "blocked"
	CodeAborted           = "aborted"
	CodeFailed            = "failed"
	CodeCancelled         = "cancelled"
	CodeOutdated          = "outdated"
	CodeIntegrity         = "integrity"
	CodeNetwork           = "network"
	CodeRateLimited       = "rate_limited"
	CodeUpstream          = "upstream"
	CodeModeRequired      = "mode_required"
	CodeAccountRequired   = "account_required"
	CodeAccountUnknown    = "account_unknown"
	CodeConsentRequired   = "consent_required"
	CodeSignInRequired    = "sign_in_required"
	CodeSignInFailed      = "sign_in_failed"
	CodeNotSupported      = "not_supported"
	CodeNotOwned          = "not_owned"
	CodeExcluded          = "excluded"
	CodeReadingOff        = "reading_off"
	CodeNoSlot            = "no_slot"
	CodeHostRefused       = "host_refused"
)

type Error struct {
	Code     string
	Message  string
	Obscured *Obscured
}

type Obscured struct {
	UID     int    `json:"uid"`
	Package string `json:"package"`
	Window  string `json:"window"`
}

func (e *Error) Error() string { return "proto: device error " + e.Code }

func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func Code(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}

func IsCode(err error, code string) bool { return Code(err) == code }

type Message struct {
	ID     uint64
	Reply  bool
	OK     bool
	Result json.RawMessage
	Err    *Error
	Event  string
	Data   json.RawMessage
}

type wireError struct {
	Code     string          `json:"code"`
	Message  string          `json:"message"`
	Obscured json.RawMessage `json:"obscured"`
}

type wireMessage struct {
	ID     json.RawMessage `json:"id"`
	OK     *bool           `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *wireError      `json:"error"`
	Event  string          `json:"event"`
	Data   json.RawMessage `json:"data"`
}

func Decode(line []byte) (Message, error) {
	line = bytes.TrimRight(line, "\r\n")
	if !utf8.Valid(line) {
		return Message{}, ErrProtocol
	}
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Message{}, ErrProtocol
	}
	var w wireMessage
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return Message{}, ErrProtocol
	}
	if w.Event != "" {
		if !validName(w.Event) || w.OK != nil {
			return Message{}, ErrProtocol
		}
		return Message{Event: w.Event, Data: nullable(w.Data)}, nil
	}
	if w.OK == nil {
		return Message{}, ErrProtocol
	}
	m := Message{Reply: true, OK: *w.OK}
	if len(w.ID) > 0 && string(w.ID) != "null" {
		id, err := strconv.ParseUint(string(w.ID), 10, 64)
		if err != nil {
			return Message{}, ErrProtocol
		}
		m.ID = id
	}
	if m.OK {
		m.Result = nullable(w.Result)
		return m, nil
	}
	m.Err = &Error{Code: CodeInternal}
	if w.Error != nil {
		if validCode(w.Error.Code) {
			m.Err.Code = w.Error.Code
		}
		m.Err.Message = truncate(w.Error.Message, maxMessage)
		var o Obscured
		if m.Err.Code == CodeRejected && len(w.Error.Obscured) > 0 && json.Unmarshal(w.Error.Obscured, &o) == nil {
			m.Err.Obscured = &Obscured{UID: o.UID, Package: truncate(o.Package, maxName), Window: truncate(o.Window, maxName)}
		}
	}
	return m, nil
}

func nullable(r json.RawMessage) json.RawMessage {
	if len(r) == 0 || string(r) == "null" {
		return json.RawMessage("{}")
	}
	return r
}

func validName(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func validCode(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > max {
			return nil, ErrTooLarge
		}
		buf = append(buf, chunk...)
		switch {
		case err == nil:
			return buf, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(buf) > 0:
			return nil, io.ErrUnexpectedEOF
		default:
			return nil, err
		}
	}
}

type agentKey struct{}

// AsAgent marks the calls made with ctx as an agent's or a skill's (feature agentCalls): the
// device refuses the apps in A11yConfig.ExcludePackages and withholds what apps mark as sensitive.
func AsAgent(ctx context.Context) context.Context { return context.WithValue(ctx, agentKey{}, "agent") }

func encodeRequest(ctx context.Context, id uint64, method string, params any) ([]byte, error) {
	if !validName(method) {
		return nil, ErrInvalid
	}
	as, _ := ctx.Value(agentKey{}).(string)
	req := struct {
		ID     uint64 `json:"id"`
		Method string `json:"method"`
		As     string `json:"as,omitempty"`
		Params any    `json:"params,omitempty"`
	}{id, method, as, params}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, ErrInvalid
	}
	return append(b, '\n'), nil
}
