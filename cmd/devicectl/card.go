package main

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type cardScript map[string][]byte

func openCardScript(path string) (cardScript, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseCardScript(raw)
}

func parseCardScript(raw []byte) (cardScript, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	s := cardScript{}
	for k, v := range m {
		k = strings.ToUpper(strings.ReplaceAll(k, " ", ""))
		if _, err := hex.DecodeString(k); err != nil {
			return nil, fmt.Errorf("APDU %q is not hex", k)
		}
		resp, err := hex.DecodeString(strings.ReplaceAll(v, " ", ""))
		if err != nil || len(resp) < 2 {
			return nil, fmt.Errorf("response to %s: hex ending in a status word", k)
		}
		s[k] = resp
	}
	return s, nil
}

func (s cardScript) answer(apdu []byte) []byte {
	h := strings.ToUpper(hex.EncodeToString(apdu))
	best := -1
	var resp []byte
	for k, v := range s {
		if len(k) > best && strings.HasPrefix(h, k) {
			best, resp = len(k), v
		}
	}
	if resp == nil {
		return []byte{0x6A, 0x82}
	}
	return resp
}

type apduEvent struct {
	ID   string `json:"id"`
	Seq  int64  `json:"seq"`
	Data []byte `json:"data"`
}

func decodeAPDU(data []byte) (apduEvent, error) {
	var e apduEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return e, err
	}
	if e.ID == "" || e.Seq <= 0 {
		return e, errors.New("nfc.apdu without id or seq")
	}
	return e, nil
}

func emulateCard(send func(method string, params any) error, next func() (message, error), script cardScript, params map[string]any) error {
	if err := send("nfc.card", params); err != nil {
		return err
	}
	card := ""
	for {
		m, err := next()
		if err != nil {
			return err
		}
		if m.ID != nil {
			if m.OK == nil || !*m.OK {
				return fmt.Errorf("call failed: %s", m.Result)
			}
			if card == "" {
				var r struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(m.Result, &r); err != nil || r.ID == "" {
					return errors.New("nfc.card returned no id")
				}
				card = r.ID
			}
			continue
		}
		switch m.Event {
		case "nfc.apdu":
			e, err := decodeAPDU(m.Data)
			if err != nil || e.ID != card {
				continue
			}
			resp := script.answer(e.Data)
			fmt.Printf("> %X\n< %X\n", e.Data, resp)
			if err := send("nfc.respond", map[string]any{"id": card, "seq": e.Seq, "data": base64.StdEncoding.EncodeToString(resp)}); err != nil {
				return err
			}
		case "nfc.removed":
			var r struct {
				ID     string `json:"id"`
				Reason string `json:"reason"`
			}
			if json.Unmarshal(m.Data, &r) == nil && r.ID == card {
				return fmt.Errorf("card removed: %s", r.Reason)
			}
		case "":
		default:
			fmt.Printf("%s %s\n", m.Event, m.Data)
		}
	}
}
