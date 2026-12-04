# Device control protocol, version 1

The Popcan system app (`app.popcan.device`, `apps/device`) serves one local
protocol for everything the portal drives inside Android: the keyboard, the
biometric sensors and recents. `cmd/devicectl` is a reference client.

## Transport

- Abstract unix socket `@popcan.device` inside Android. From the host:
  `adb forward tcp:7100 localabstract:popcan.device`, then TCP to
  `127.0.0.1:7100`. Holtdroid's agent can reach it the same way.
- Only peers whose uid is root (0), shell (2000) or system (1000) are
  accepted; any other app's connection is closed at once. adbd's forward
  connects as shell. This is the channel's authentication (RULES SEC-7):
  whoever can reach adb already controls the device.
- UTF-8 JSON, one object per line (`\n`). Several clients may be connected;
  events go to all of them.

## Hello

The first line the server sends on every connection:

```json
{"event":"hello","data":{"protocol":"popcan.device","version":1,"features":["ime","biometric","recents"]}}
```

A client checks `protocol` and `version` before sending anything. A
compatible change adds methods, fields or features and keeps `version`; an
incompatible one raises it.

## Requests and replies

```json
{"id":7,"method":"ime.commit","params":{"text":"привет"}}
{"id":7,"ok":true,"result":{}}
{"id":8,"ok":false,"error":{"code":"no_editor","message":"no text field has focus"}}
```

`id` is any JSON value and is echoed back; replies to one connection come in
request order. `params` may be omitted. Error codes: `bad_request` (not a
JSON object), `unknown_method`, `bad_params`, `no_editor`, `rejected` (the
editor refused the call), `timeout`, `nothing_pending`, `hal_unavailable`,
`enroll_failed`, `remove_failed`, `internal`. Messages are for logs only and
may change.

## Methods

| Method | Params | Result |
|---|---|---|
| `ping` | | `{version}` |
| `ime.state` | | `{active, shown, editor?, insetPx, density}` |
| `ime.setInset` | `{px}` or `{dp}` | `{insetPx}`: height the keyboard reserves, kept across restarts; 0 by default |
| `ime.commit` | `{text, cursor?=1}` | `InputConnection.commitText` |
| `ime.compose` | `{text, cursor?=1}` | `setComposingText` |
| `ime.finishCompose` | | `finishComposingText` |
| `ime.delete` | `{before?=1, after?=0}` | `deleteSurroundingTextInCodePoints` |
| `ime.select` | `{start, end?=start}` | `setSelection` |
| `ime.key` | `{code, meta?=0, action?="press"\|"down"\|"up", repeat?=1}` | `KeyEvent` keycodes through `sendKeyEvent` |
| `ime.action` | `{action?}` | `performEditorAction`, the editor's own action by default |
| `ime.text` | `{max?=4096}` | `{text, selectionStart, selectionEnd}` or `{before, after}` |
| `ime.hide` | | hides the keyboard |
| `biometric.status` | | `{fingerprint, face}`, each `{connected, hardware, enrolled:[ids], pending?}` |
| `biometric.enroll` | `{modality?="fingerprint"\|"face", user?=0}` | the modality's status after enrolment |
| `biometric.remove` | `{modality?, user?=0}` | removes every template of the user |
| `biometric.respond` | `{result:"match"\|"no_match", modality?}` | `{modality, answered}`: answers the waiting authentication |
| `recents.show` | | opens the recents screen |

`ime.*` calls that act on text need a focused editor and the Popcan keyboard
as the current input method; otherwise they fail with `no_editor`.

## Events

| Event | Data |
|---|---|
| `ime.start` | the focused editor: `package, fieldId, inputType, class, variation, flags, multiLine, password, imeOptions, actionId, action, noEnterAction, actionLabel?, hint?, label?, locales?, selectionStart, selectionEnd, restarting` |
| `ime.finish` | `{}`: the editor lost focus |
| `ime.shown`, `ime.hidden` | `{}`: the keyboard window was shown or hidden |
| `ime.selection` | `{start, end, composingStart, composingEnd}` |
| `biometric.prompt` | `{modality, kind:"authenticate"\|"detect", user, operationId?}`: an app asked for authentication; answer with `biometric.respond` |
| `biometric.cancel` | `{modality}`: the app or the framework cancelled it |
| `biometric.answered` | `{modality, result}` |
| `biometric.enrolled` | `{modality, user, id}` |

Editor fields such as `hint` and `label` come from the app in focus and are
untrusted display text.

## Biometric flow

1. `biometric.enroll` once per modality (or the user enrols in Settings;
   the fake sensor finishes an enrolment at once).
2. An app calls `BiometricPrompt.authenticate`; the HAL reports it and the
   server sends `biometric.prompt`.
3. The portal shows its own prompt and sends `biometric.respond` with
   `match` or `no_match`. `match` authenticates with the first enrolled
   template; `no_match` is a rejected attempt, and the prompt stays open
   for another try as on a real phone.

Between the app and the HALs the socket is internal:
`@popcan.biometrics.fingerprint` and `@popcan.biometrics.face`, served by the
HALs, line-based (`auth <user> <operationId>`, `detect <user>`, `cancel`,
`ok match|nomatch`, `enrolled <user> <id>` towards the app; `match`,
`nomatch` from it), not part of this protocol.
