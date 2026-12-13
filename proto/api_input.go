package proto

import (
	"context"
	"encoding/json"
)

type Editor struct {
	Package        string `json:"package,omitempty"`
	FieldID        int    `json:"fieldId,omitempty"`
	InputType      int    `json:"inputType,omitempty"`
	Class          string `json:"class,omitempty"`
	Variation      int    `json:"variation"`
	Flags          int    `json:"flags"`
	MultiLine      bool   `json:"multiLine,omitempty"`
	Password       bool   `json:"password,omitempty"`
	ImeOptions     int    `json:"imeOptions,omitempty"`
	ActionID       int    `json:"actionId,omitempty"`
	Action         string `json:"action,omitempty"`
	NoEnterAction  bool   `json:"noEnterAction,omitempty"`
	ActionLabel    string `json:"actionLabel,omitempty"`
	Hint           string `json:"hint,omitempty"`
	Label          string `json:"label,omitempty"`
	Locales        string `json:"locales,omitempty"`
	SelectionStart int    `json:"selectionStart"`
	SelectionEnd   int    `json:"selectionEnd"`
	Restarting     bool   `json:"restarting,omitempty"`
}

type ImeState struct {
	Active     bool    `json:"active"`
	Shown      bool    `json:"shown"`
	Editor     *Editor `json:"editor,omitempty"`
	InsetPx    int     `json:"insetPx"`
	Suppressed bool    `json:"suppressed"`
	Density    float64 `json:"density"`
}

type ImeInset struct {
	Px *int `json:"px,omitempty"`
	Dp *int `json:"dp,omitempty"`
}

type ImeInsetResult struct {
	InsetPx int `json:"insetPx"`
}

type ImeText struct {
	Text    string `json:"text"`
	Cursor  *int   `json:"cursor,omitempty"`
	Display *int   `json:"display,omitempty"`
}

type ImeDelete struct {
	Before *int `json:"before,omitempty"`
	After  *int `json:"after,omitempty"`
}

type ImeSelect struct {
	Start int  `json:"start"`
	End   *int `json:"end,omitempty"`
}

type ImeKey struct {
	Code   int    `json:"code"`
	Meta   int    `json:"meta,omitempty"`
	Action string `json:"action,omitempty"`
	Repeat int    `json:"repeat,omitempty"`
}

type ImeAction struct {
	Action string `json:"action,omitempty"`
}

type ImeTextRequest struct {
	Max int `json:"max,omitempty"`
}

type ImeTextResult struct {
	Text           *string `json:"text,omitempty"`
	SelectionStart int     `json:"selectionStart"`
	SelectionEnd   int     `json:"selectionEnd"`
	Before         *string `json:"before,omitempty"`
	After          *string `json:"after,omitempty"`
}

func (a API) ImeState(ctx context.Context) (ImeState, error) {
	return call[ImeState](ctx, a, "ime.state", nil)
}

func (a API) ImeSetInset(ctx context.Context, p ImeInset) (ImeInsetResult, error) {
	return call[ImeInsetResult](ctx, a, "ime.setInset", p)
}

func (a API) ImeCommit(ctx context.Context, p ImeText) error {
	_, err := call[Empty](ctx, a, "ime.commit", p)
	return err
}

func (a API) ImeCompose(ctx context.Context, p ImeText) error {
	_, err := call[Empty](ctx, a, "ime.compose", p)
	return err
}

func (a API) ImeFinishCompose(ctx context.Context) error {
	_, err := call[Empty](ctx, a, "ime.finishCompose", nil)
	return err
}

func (a API) ImeDelete(ctx context.Context, p ImeDelete) error {
	_, err := call[Empty](ctx, a, "ime.delete", p)
	return err
}

func (a API) ImeSelect(ctx context.Context, p ImeSelect) error {
	_, err := call[Empty](ctx, a, "ime.select", p)
	return err
}

func (a API) ImeKey(ctx context.Context, p ImeKey) error {
	_, err := call[Empty](ctx, a, "ime.key", p)
	return err
}

func (a API) ImeAction(ctx context.Context, p ImeAction) error {
	_, err := call[Empty](ctx, a, "ime.action", p)
	return err
}

func (a API) ImeText(ctx context.Context, p ImeTextRequest) (ImeTextResult, error) {
	return call[ImeTextResult](ctx, a, "ime.text", p)
}

func (a API) ImeHide(ctx context.Context) error {
	_, err := call[Empty](ctx, a, "ime.hide", nil)
	return err
}

type BiometricModality struct {
	Connected bool            `json:"connected"`
	Hardware  bool            `json:"hardware"`
	Enrolled  []int           `json:"enrolled"`
	Pending   json.RawMessage `json:"pending,omitempty"`
}

type BiometricStatus struct {
	Fingerprint BiometricModality `json:"fingerprint"`
	Face        BiometricModality `json:"face"`
}

type BiometricEnroll struct {
	Modality string `json:"modality,omitempty"`
	User     int    `json:"user,omitempty"`
}

type BiometricRespond struct {
	Result   string `json:"result"`
	Modality string `json:"modality,omitempty"`
}

type BiometricRespondResult struct {
	Modality string `json:"modality"`
	Answered bool   `json:"answered"`
}

func (a API) BiometricStatus(ctx context.Context) (BiometricStatus, error) {
	return call[BiometricStatus](ctx, a, "biometric.status", nil)
}

func (a API) BiometricEnroll(ctx context.Context, p BiometricEnroll) (BiometricModality, error) {
	return call[BiometricModality](ctx, a, "biometric.enroll", p)
}

func (a API) BiometricRemove(ctx context.Context, p BiometricEnroll) error {
	_, err := call[Empty](ctx, a, "biometric.remove", p)
	return err
}

func (a API) BiometricRespond(ctx context.Context, p BiometricRespond) (BiometricRespondResult, error) {
	return call[BiometricRespondResult](ctx, a, "biometric.respond", p)
}

func (a API) RecentsShow(ctx context.Context) error {
	_, err := call[Empty](ctx, a, "recents.show", nil)
	return err
}

type Pointer struct {
	ID int     `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
}

type TouchEvent struct {
	Type     string    `json:"type"`
	Pointers []Pointer `json:"pointers"`
	Pointer  *int      `json:"pointer,omitempty"`
	DelayMs  int       `json:"delayMs,omitempty"`
}

type Tap struct {
	Display int     `json:"display"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Ms      int     `json:"ms,omitempty"`
	Wait    *bool   `json:"wait,omitempty"`
}

type Swipe struct {
	Display int     `json:"display"`
	X1      float64 `json:"x1"`
	Y1      float64 `json:"y1"`
	X2      float64 `json:"x2"`
	Y2      float64 `json:"y2"`
	Ms      int     `json:"ms,omitempty"`
	Wait    *bool   `json:"wait,omitempty"`
}

type Touch struct {
	Display int          `json:"display"`
	Events  []TouchEvent `json:"events"`
	Wait    *bool        `json:"wait,omitempty"`
}

type Key struct {
	Display int    `json:"display"`
	Code    int    `json:"code"`
	Meta    int    `json:"meta,omitempty"`
	Action  string `json:"action,omitempty"`
	Wait    *bool  `json:"wait,omitempty"`
}

func gestureWait(ms int) int { return ms + 60000 }

func (a API) InputTap(ctx context.Context, p Tap) (Queued, error) {
	return callWait[Queued](ctx, a, "input.tap", p, gestureWait(p.Ms))
}

func (a API) InputSwipe(ctx context.Context, p Swipe) (Queued, error) {
	return callWait[Queued](ctx, a, "input.swipe", p, gestureWait(p.Ms))
}

func (a API) InputTouch(ctx context.Context, p Touch) (Queued, error) {
	ms := 0
	for _, e := range p.Events {
		ms += e.DelayMs
	}
	return callWait[Queued](ctx, a, "input.touch", p, gestureWait(ms))
}

func (a API) InputKey(ctx context.Context, p Key) (Queued, error) {
	return call[Queued](ctx, a, "input.key", p)
}
