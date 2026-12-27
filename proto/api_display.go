package proto

import (
	"context"
	"encoding/json"
	"strconv"
)

type Display struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	DPI    int    `json:"dpi"`
	State  int    `json:"state"`
	Popcan bool   `json:"popcan"`
}

type DisplayCreate struct {
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	DPI         int    `json:"dpi,omitempty"`
	Name        string `json:"name,omitempty"`
	Decorations bool   `json:"decorations,omitempty"`
}

type Displays struct {
	Displays []Display `json:"displays"`
}

type DisplayRef struct {
	ID int `json:"id"`
}

type DisplayLaunch struct {
	Display  int    `json:"display"`
	Package  string `json:"package,omitempty"`
	User     int    `json:"user,omitempty"`
	Activity string `json:"activity,omitempty"`
	NewTask  bool   `json:"newTask,omitempty"`
	URL      string `json:"url,omitempty"`
	URI      string `json:"uri,omitempty"`
	Action   string `json:"action,omitempty"`
	Type     string `json:"type,omitempty"`
}

type DisplayLaunched struct {
	Component string `json:"component"`
	User      int    `json:"user,omitempty"`
	Chooser   bool   `json:"chooser,omitempty"`
	Display   *int   `json:"display,omitempty"`
	TaskID    int    `json:"taskId,omitempty"`
	Created   bool   `json:"created,omitempty"`
}

type Screenshot struct {
	ID      int    `json:"id"`
	Format  string `json:"format,omitempty"`
	Quality int    `json:"quality,omitempty"`
	MaxSide int    `json:"maxSide,omitempty"`
}

type ScreenshotResult struct {
	ID     int    `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Format string `json:"format"`
	PNG    []byte `json:"png,omitempty"`
	JPEG   []byte `json:"jpeg,omitempty"`
}

func (s ScreenshotResult) Image() []byte {
	if s.Format == "jpeg" {
		return s.JPEG
	}
	return s.PNG
}

type DisplayKeyframe struct {
	Display int `json:"display"`
}

type DisplayKeyframeResult struct {
	Display int `json:"display"`
	Streams int `json:"streams"`
}

type StreamInfo struct {
	Display int   `json:"display"`
	Width   int   `json:"width"`
	Height  int   `json:"height"`
	BitRate int   `json:"bitRate"`
	MaxFps  int   `json:"maxFps"`
	Frames  int64 `json:"frames"`
	Bytes   int64 `json:"bytes"`
	Since   int64 `json:"since"`
}

type Streams struct {
	Streams []StreamInfo `json:"streams"`
}

func (a API) DisplayCreate(ctx context.Context, p DisplayCreate) (Display, error) {
	return call[Display](ctx, a, "display.create", p)
}

func (a API) DisplayList(ctx context.Context) (Displays, error) {
	return call[Displays](ctx, a, "display.list", nil)
}

func (a API) DisplayRemove(ctx context.Context, p DisplayRef) error {
	_, err := call[Empty](ctx, a, "display.remove", p)
	return err
}

func (a API) DisplayLaunch(ctx context.Context, p DisplayLaunch) (DisplayLaunched, error) {
	return call[DisplayLaunched](ctx, a, "display.launch", p)
}

func (a API) DisplayScreenshot(ctx context.Context, p Screenshot) (ScreenshotResult, error) {
	return call[ScreenshotResult](ctx, a, "display.screenshot", p)
}

func (a API) DisplayKeyframe(ctx context.Context, p DisplayKeyframe) (DisplayKeyframeResult, error) {
	return call[DisplayKeyframeResult](ctx, a, "display.keyframe", p)
}

func (a API) DisplayStreams(ctx context.Context) (Streams, error) {
	return call[Streams](ctx, a, "display.streams", nil)
}

type BrowserOpen struct {
	Display   int    `json:"display"`
	URL       string `json:"url,omitempty"`
	NewWindow bool   `json:"newWindow,omitempty"`
	Session   string `json:"session,omitempty"`
}

type BrowserOpened struct {
	Display int    `json:"display"`
	TaskID  int    `json:"taskId"`
	Created bool   `json:"created"`
	URL     string `json:"url,omitempty"`
	From    string `json:"from,omitempty"`
	Session string `json:"session,omitempty"`
}

type BrowserClosed struct {
	Display int    `json:"display"`
	TaskID  int    `json:"taskId"`
	Reason  string `json:"reason"`
}

type BrowserClose struct {
	Display int `json:"display"`
}

// BrowserSession is a separate session of the browser, or the shared one with an empty name.
type BrowserSession struct {
	Name  string               `json:"name"`
	Bytes int64                `json:"bytes"`
	Sites []string             `json:"sites"`
	Pages []BrowserSessionPage `json:"pages"`
}

type BrowserSessionPage struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Display *int   `json:"display,omitempty"`
}

type BrowserSessionClear struct {
	Name string `json:"name"`
	Site string `json:"site,omitempty"`
}

type BrowserSessionCleared struct {
	Cookies int `json:"cookies"`
}

type BrowserSessionsRemove struct {
	Names []string `json:"names"`
}

type BrowserWindow struct {
	Display int  `json:"display"`
	TaskID  int  `json:"taskId"`
	Routed  bool `json:"routed"`
}

type BrowserWindows struct {
	Windows []BrowserWindow `json:"windows"`
}

type TasksList struct {
	Display *int `json:"display,omitempty"`
}

type Task struct {
	TaskID    int    `json:"taskId"`
	Display   int    `json:"display"`
	User      int    `json:"user,omitempty"`
	Package   string `json:"package,omitempty"`
	Component string `json:"component,omitempty"`
	Top       string `json:"top,omitempty"`
}

type Tasks struct {
	Tasks []Task `json:"tasks"`
}

func (a API) BrowserOpen(ctx context.Context, p BrowserOpen) (BrowserOpened, error) {
	return call[BrowserOpened](ctx, a, "browser.open", p)
}

func (a API) BrowserClose(ctx context.Context, p BrowserClose) error {
	_, err := call[Empty](ctx, a, "browser.close", p)
	return err
}

func (a API) BrowserList(ctx context.Context) (BrowserWindows, error) {
	return call[BrowserWindows](ctx, a, "browser.list", nil)
}

const sessionsWait = 120000

func (a API) BrowserSessionsList(ctx context.Context) ([]BrowserSession, error) {
	return callWait[[]BrowserSession](ctx, a, "browser.sessions.list", nil, sessionsWait)
}

func (a API) BrowserSessionsClear(ctx context.Context, p BrowserSessionClear) (BrowserSessionCleared, error) {
	return callWait[BrowserSessionCleared](ctx, a, "browser.sessions.clear", p, sessionsWait)
}

func (a API) BrowserSessionsRemove(ctx context.Context, p BrowserSessionsRemove) ([]string, error) {
	return callWait[[]string](ctx, a, "browser.sessions.remove", p, sessionsWait)
}

func (a API) TasksList(ctx context.Context, p TasksList) (Tasks, error) {
	return call[Tasks](ctx, a, "tasks.list", p)
}

type CameraImage struct {
	Camera string `json:"camera,omitempty"`
	Data   []byte `json:"data"`
}

type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type CameraRef struct {
	Camera string `json:"camera,omitempty"`
}

type CameraState struct {
	Camera string `json:"camera"`
	Open   bool   `json:"open"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Fps    int    `json:"fps,omitempty"`
	Source string `json:"source"`
}

type CameraStatus struct {
	Cameras []CameraState `json:"cameras"`
}

type MicrophoneStatus struct {
	Available bool     `json:"available"`
	Streaming bool     `json:"streaming"`
	Recording bool     `json:"recording"`
	Packages  []string `json:"packages"`
}

func (a API) CameraImage(ctx context.Context, p CameraImage) (Size, error) {
	return call[Size](ctx, a, "camera.image", p)
}

func (a API) CameraClear(ctx context.Context, p CameraRef) error {
	_, err := call[Empty](ctx, a, "camera.clear", p)
	return err
}

func (a API) CameraStatus(ctx context.Context) (CameraStatus, error) {
	return call[CameraStatus](ctx, a, "camera.status", nil)
}

func (a API) MicrophoneStatus(ctx context.Context) (MicrophoneStatus, error) {
	return call[MicrophoneStatus](ctx, a, "microphone.status", nil)
}

type Sensor struct {
	Sensor   string    `json:"sensor"`
	Active   bool      `json:"active"`
	PeriodUs int64     `json:"periodUs"`
	Values   []float64 `json:"values"`
}

type Sensors struct {
	Sensors []Sensor `json:"sensors"`
}

type SensorSet struct {
	Sensor string    `json:"sensor"`
	Values []float64 `json:"values"`
}

type Location struct {
	Latitude  float64  `json:"latitude"`
	Longitude float64  `json:"longitude"`
	Accuracy  float64  `json:"accuracy,omitempty"`
	Altitude  *float64 `json:"altitude,omitempty"`
	Speed     *float64 `json:"speed,omitempty"`
	Bearing   *float64 `json:"bearing,omitempty"`
	Package   string   `json:"package,omitempty"`
	User      int      `json:"user,omitempty"`
	UID       *int     `json:"uid,omitempty"`
}

type LocationClearTarget struct {
	Package string `json:"package,omitempty"`
	User    int    `json:"user,omitempty"`
	UID     *int   `json:"uid,omitempty"`
}

func (a API) SensorsList(ctx context.Context) (Sensors, error) {
	return call[Sensors](ctx, a, "sensors.list", nil)
}

func (a API) SensorsSet(ctx context.Context, p SensorSet) (Sensor, error) {
	return call[Sensor](ctx, a, "sensors.set", p)
}

func (a API) LocationSet(ctx context.Context, p Location) (Location, error) {
	return call[Location](ctx, a, "location.set", p)
}

func (a API) LocationClear(ctx context.Context) error {
	_, err := call[Empty](ctx, a, "location.clear", nil)
	return err
}

func (a API) LocationClearFor(ctx context.Context, p LocationClearTarget) error {
	_, err := call[Empty](ctx, a, "location.clear", p)
	return err
}

type Rotation struct {
	Auto     bool
	Quarters int
}

func (r Rotation) MarshalJSON() ([]byte, error) {
	if r.Auto {
		return []byte(`"auto"`), nil
	}
	if r.Quarters < 0 || r.Quarters > 3 {
		return nil, ErrInvalid
	}
	return []byte(strconv.Itoa(r.Quarters)), nil
}

func (r *Rotation) UnmarshalJSON(b []byte) error {
	var n int
	if json.Unmarshal(b, &n) == nil && n >= 0 && n <= 3 {
		*r = Rotation{Quarters: n}
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil && s == "auto" {
		*r = Rotation{Auto: true}
		return nil
	}
	return ErrProtocol
}

type Battery struct {
	Level     *int   `json:"level,omitempty"`
	Plugged   string `json:"plugged,omitempty"`
	Charging  *bool  `json:"charging,omitempty"`
	PowerSave *bool  `json:"powerSave,omitempty"`
}

type Animations struct {
	Window     float64 `json:"window"`
	Transition float64 `json:"transition"`
	Animator   float64 `json:"animator"`
}

type DeviceState struct {
	Location   *Location   `json:"location"`
	Battery    Battery     `json:"battery"`
	Rotation   Rotation    `json:"rotation"`
	Locales    string      `json:"locales"`
	Timezone   string      `json:"timezone"`
	Hour24     bool        `json:"hour24"`
	Dark       bool        `json:"dark"`
	Accent     *string     `json:"accent"`
	Style      string      `json:"style"`
	Airplane   bool        `json:"airplane"`
	WiFi       bool        `json:"wifi"`
	Animations *Animations `json:"animations,omitempty"`
	Sim        *SimState   `json:"sim,omitempty"`
	GCM        *GCMState   `json:"gcm,omitempty"`
	Ready      bool        `json:"ready"`
}

type GCMState struct {
	Mode string `json:"mode"`
}

type GCMSet struct {
	Mode string `json:"mode"`
}

type SimState struct {
	Absent      bool   `json:"absent"`
	Country     string `json:"country,omitempty"`
	MCC         string `json:"mcc,omitempty"`
	MNC         string `json:"mnc,omitempty"`
	Operator    string `json:"operator,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
	Override    bool   `json:"override"`
}

type SimSet struct {
	Reset       bool        `json:"reset,omitempty"`
	Absent      *bool       `json:"absent,omitempty"`
	Country     Opt[string] `json:"country,omitzero"`
	MCC         Opt[string] `json:"mcc,omitzero"`
	MNC         Opt[string] `json:"mnc,omitzero"`
	Operator    Opt[string] `json:"operator,omitzero"`
	PhoneNumber Opt[string] `json:"phoneNumber,omitzero"`
}

type RotationSet struct {
	Rotation Rotation `json:"rotation"`
}

type Locales struct {
	Locales string `json:"locales"`
}

type TimeSet struct {
	Timezone string `json:"timezone,omitempty"`
	Hour24   *bool  `json:"hour24,omitempty"`
}

type Theme struct {
	Dark   *bool       `json:"dark,omitempty"`
	Accent Opt[string] `json:"accent,omitzero"`
	Style  string      `json:"style,omitempty"`
}

type NetworkSet struct {
	Airplane *bool `json:"airplane,omitempty"`
	WiFi     *bool `json:"wifi,omitempty"`
}

type AnimationsSet struct {
	All        *float64 `json:"all,omitempty"`
	Window     *float64 `json:"window,omitempty"`
	Transition *float64 `json:"transition,omitempty"`
	Animator   *float64 `json:"animator,omitempty"`
}

func (a API) DeviceState(ctx context.Context) (DeviceState, error) {
	return call[DeviceState](ctx, a, "device.state", nil)
}

func (a API) DeviceGcm(ctx context.Context, p GCMSet) (GCMState, error) {
	return call[GCMState](ctx, a, "device.gcm", p)
}

func (a API) DeviceRotation(ctx context.Context, p RotationSet) error {
	_, err := call[Empty](ctx, a, "device.rotation", p)
	return err
}

func (a API) DeviceBattery(ctx context.Context, p Battery) error {
	_, err := call[Empty](ctx, a, "device.battery", p)
	return err
}

func (a API) DeviceBatteryReset(ctx context.Context) error {
	_, err := call[Empty](ctx, a, "device.batteryReset", nil)
	return err
}

func (a API) DeviceLocale(ctx context.Context, p Locales) (Locales, error) {
	return call[Locales](ctx, a, "device.locale", p)
}

func (a API) DeviceTime(ctx context.Context, p TimeSet) error {
	_, err := call[Empty](ctx, a, "device.time", p)
	return err
}

func (a API) DeviceTheme(ctx context.Context, p Theme) error {
	_, err := call[Empty](ctx, a, "device.theme", p)
	return err
}

func (a API) DeviceNetwork(ctx context.Context, p NetworkSet) error {
	_, err := call[Empty](ctx, a, "device.network", p)
	return err
}

func (a API) DeviceAnimations(ctx context.Context, p AnimationsSet) (Animations, error) {
	return call[Animations](ctx, a, "device.animations", p)
}

func (a API) DeviceSim(ctx context.Context, p SimSet) (SimState, error) {
	return call[SimState](ctx, a, "device.sim", p)
}
