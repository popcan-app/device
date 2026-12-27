//go:build it && linux

package it

import (
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestBiometricPrompts(t *testing.T) {
	phase(t, "")
	for modality, results := range map[string][]string{"fingerprint": {"no_match", "match"}, "face": {"match"}} {
		t.Run(modality, func(t *testing.T) {
			ctx := ctxFor(t, 2*time.Minute)
			if m, err := dev.BiometricEnroll(ctx, proto.BiometricEnroll{Modality: modality}); err != nil || !m.Connected || !m.Hardware {
				t.Fatalf("biometric.enroll: %+v %v", m, err)
			}
			t.Cleanup(func() {
				if t.Failed() {
					_, _ = dev.InputKey(ctxFor(t, 20*time.Second), proto.Key{Code: 4})
				}
				if err := dev.BiometricRemove(ctxFor(t, 20*time.Second), proto.BiometricEnroll{Modality: modality}); err != nil {
					t.Errorf("biometric.remove: %v", err)
				}
			})
			sub := dev.Subscribe(64, "biometric.*")
			defer sub.Close()
			since := time.Now().UnixMilli() - 1000
			probe(t, 0, url.Values{"auth": {"1"}})
			if p, ok := nextEvent[proto.BiometricPrompt](t, sub, proto.EventBiometricPrompt, 20*time.Second); !ok || p.Modality != modality {
				t.Fatalf("biometric.prompt: %+v %v", p, ok)
			}
			if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: "Prove it is you", Package: "com.android.systemui"}, TimeoutMs: 15000}); err != nil {
				t.Fatalf("no prompt on the screen: %v", err)
			}
			for _, result := range results {
				if err := dev.Call(ctx, "biometric.respond", proto.BiometricRespond{Result: result, Modality: modality}, nil); err != nil {
					t.Fatalf("biometric.respond %s: %v", result, err)
				}
				if e, ok := nextEvent[proto.BiometricEvent](t, sub, proto.EventBiometricAnswered, 10*time.Second); !ok || e.Result != result {
					t.Fatalf("biometric.answered: %+v %v", e, ok)
				}
				want := "PROBE auth failed"
				if result == "match" {
					want = "PROBE auth succeeded type=2"
					if modality == "face" {
						if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{Text: "Confirm", Package: "com.android.systemui"}, Action: "click", TimeoutMs: 10000}); err != nil {
							t.Fatalf("confirm: %v", err)
						}
					}
				}
				probeLog(t, since, func(s string) bool { return s == want }, 20*time.Second)
			}
		})
	}
}
