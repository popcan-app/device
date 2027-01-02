package proto

import (
	"maps"
	"slices"
)

var Methods = []string{
	"ping",
	"ime.state", "ime.setInset", "ime.commit", "ime.compose", "ime.finishCompose", "ime.delete", "ime.select", "ime.key", "ime.action", "ime.text", "ime.hide",
	"biometric.status", "biometric.enroll", "biometric.remove", "biometric.respond",
	"recents.show",
	"apps.list", "apps.icon", "apps.launch", "apps.stop", "apps.clearData", "apps.clearCache", "apps.running", "apps.freeze", "apps.close",
	"profiles.list", "profiles.ensure", "profiles.remove", "profiles.stop", "profiles.policy", "profiles.install",
	"contacts.push", "contacts.pull", "contacts.ack", "contacts.list", "contacts.reset", "contacts.visibility.set", "contacts.visibility.list",
	"calendar.pushCalendars", "calendar.calendars", "calendar.push", "calendar.pull", "calendar.ack", "calendar.list", "calendar.reset", "calendar.accounts", "calendar.events",
	"notifications.list", "notifications.icon", "notifications.open", "notifications.action", "notifications.dismiss", "notifications.snooze", "notifications.settings",
	"passkeys.sync", "passkeys.list", "passkey.respond",
	"autofill.offer", "autofill.respond", "autofill.take", "autofill.fill",
	"compose.list", "compose.attachment", "compose.respond",
	"display.create", "display.list", "display.remove", "display.launch", "display.screenshot", "display.keyframe", "display.streams",
	"browser.open", "browser.close", "browser.list", "browser.sessions.list", "browser.sessions.clear", "browser.sessions.remove", "tasks.list",
	"camera.image", "camera.clear", "camera.status", "microphone.status",
	"sensors.list", "sensors.set", "location.set", "location.clear",
	"device.state", "device.rotation", "device.battery", "device.batteryReset", "device.locale", "device.time", "device.theme", "device.network", "device.animations", "device.sim", "device.gcm",
	"nfc.state", "nfc.enable", "nfc.tag", "nfc.card", "nfc.respond", "nfc.reader", "nfc.transceive", "nfc.remove",
	"ui.tree", "ui.find", "ui.act", "ui.wait", "ui.scrollTo", "ui.watch", "ui.capture", "ui.views", "ui.subscribe", "ui.global",
	"a11y.state", "a11y.set",
	"input.tap", "input.swipe", "input.touch", "input.key",
	"net.state", "net.log", "net.routes.set", "net.default.set", "net.apps.set", "net.apps.clear", "net.reset", "net.owner", "net.uids", "net.downloads.retry", "net.mitm.window", "net.dns.set",
	"net.isolation.state", "net.isolation.set",
	"ca.list", "ca.add", "ca.remove",
	"packages.install", "packages.info", "packages.list", "packages.uninstall", "packages.uploads", "packages.discard",
	"packages.dexopt", "packages.dexopt.state", "packages.dexopt.cancel",
	"services.state", "services.configure",
	"accounts.google.list", "accounts.google.add", "accounts.google.remove",
	"store.auth.status", "store.auth.select", "store.search", "store.details", "store.reviews", "store.updates", "store.install", "store.cancel", "store.installs",
	"clipboard.get", "clipboard.set", "clipboard.clear",
	"files.list", "files.stat", "files.mkdir", "files.move", "files.delete", "files.recent",
	"logs.read",
	"appdata.databases", "appdata.query",
	"appdata.list", "appdata.stat", "appdata.mkdir", "appdata.move", "appdata.delete",
	"web.pages", "web.snapshot", "web.html", "web.markdown", "web.text", "web.links", "web.images", "web.dom", "web.forms", "web.navigate", "web.fetch",
	"web.cookies", "web.cookies.clear", "web.storage", "web.storage.clear",
	"apps.permissions", "apps.permissions.set", "apps.enabled.set", "apps.sizes", "apps.access", "apps.access.set",
	"packages.export", "ime.suppress", "device.storage", "apps.colors",
	"permissions.policy.get", "permissions.policy.set",
}

const (
	EventHello                 = "hello"
	EventImeStart              = "ime.start"
	EventImeFinish             = "ime.finish"
	EventImeShown              = "ime.shown"
	EventImeHidden             = "ime.hidden"
	EventImeSelection          = "ime.selection"
	EventBiometricPrompt       = "biometric.prompt"
	EventBiometricCancel       = "biometric.cancel"
	EventBiometricAnswered     = "biometric.answered"
	EventBiometricEnrolled     = "biometric.enrolled"
	EventNotificationPosted    = "notification.posted"
	EventNotificationRemoved   = "notification.removed"
	EventNotificationReady     = "notification.ready"
	EventPasskeyCreate         = "passkey.create"
	EventPasskeyGet            = "passkey.get"
	EventPasskeyCancel         = "passkey.cancel"
	EventAutofillQuery         = "autofill.query"
	EventAutofillGet           = "autofill.get"
	EventAutofillCancel        = "autofill.cancel"
	EventAutofillDone          = "autofill.done"
	EventAutofillSave          = "autofill.save"
	EventComposeRequest        = "compose.request"
	EventComposeCancel         = "compose.cancel"
	EventCameraOpened          = "camera.opened"
	EventCameraClosed          = "camera.closed"
	EventMicrophoneStarted     = "microphone.started"
	EventMicrophoneStopped     = "microphone.stopped"
	EventSensorsActive         = "sensors.active"
	EventNetChanged            = "net.changed"
	EventNetUids               = "net.uids"
	EventNetHelper             = "net.helper"
	EventNfcState              = "nfc.state"
	EventNfcActivated          = "nfc.activated"
	EventNfcDeactivated        = "nfc.deactivated"
	EventNfcRemoved            = "nfc.removed"
	EventNfcAPDU               = "nfc.apdu"
	EventNfcTagWritten         = "nfc.tag.written"
	EventUIChanged             = "ui.changed"
	EventBrowserOpened         = "browser.opened"
	EventBrowserClosed         = "browser.closed"
	EventClipboardChanged      = "clipboard.changed"
	EventPackagesProgress      = "packages.progress"
	EventPackagesInstalled     = "packages.installed"
	EventPackagesFailed        = "packages.failed"
	EventServicesChanged       = "services.changed"
	EventStoreProgress         = "store.progress"
	EventStoreInstalled        = "store.installed"
	EventStoreFailed           = "store.failed"
	EventContactsChanged       = "contacts.changed"
	EventCalendarChanged       = "calendar.changed"
	EventAppDataAudit          = "appdata.audit"
	EventDeviceReady           = "device.ready"
	EventPermissionsReconciled = "permissions.reconciled"
	EventUISnapshot            = "ui.snapshot"
	EventUIDelta               = "ui.delta"
	EventUIAnnounce            = "ui.announce"
	EventUIFocus               = "ui.focus"
	EventUIScrolled            = "ui.scrolled"
	EventUIPaneTitle           = "ui.paneTitle"
	EventA11yChanged           = "a11y.changed"
	EventFilesSaved            = "files.saved"
	EventAppStarted            = "apps.started"
	EventAppEnded              = "apps.ended"
)

type ImeSelection struct {
	Start          int `json:"start"`
	End            int `json:"end"`
	ComposingStart int `json:"composingStart"`
	ComposingEnd   int `json:"composingEnd"`
}

type BiometricPrompt struct {
	Modality    string `json:"modality"`
	Kind        string `json:"kind"`
	User        int    `json:"user"`
	OperationID int64  `json:"operationId,omitempty"`
}

type BiometricEvent struct {
	Modality string `json:"modality"`
	Result   string `json:"result,omitempty"`
	User     int    `json:"user,omitempty"`
	ID       int    `json:"id,omitempty"`
}

type NotificationRemoved struct {
	Key    string `json:"key"`
	User   int    `json:"user,omitempty"`
	Reason int    `json:"reason"`
}

type RelyingParty struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type PasskeyUser struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

type CredentialParam struct {
	Type string `json:"type"`
	Alg  int    `json:"alg"`
}

type CredentialDescriptor struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Transports []string `json:"transports,omitempty"`
}

type AuthenticatorSelection struct {
	AuthenticatorAttachment string `json:"authenticatorAttachment,omitempty"`
	ResidentKey             string `json:"residentKey,omitempty"`
	RequireResidentKey      bool   `json:"requireResidentKey,omitempty"`
	UserVerification        string `json:"userVerification,omitempty"`
}

type PasskeyCreate struct {
	RequestID              string                 `json:"requestId"`
	RP                     RelyingParty           `json:"rp"`
	User                   PasskeyUser            `json:"user"`
	Origin                 string                 `json:"origin"`
	Package                string                 `json:"package"`
	ClientDataHash         string                 `json:"clientDataHash"`
	PubKeyCredParams       []CredentialParam      `json:"pubKeyCredParams"`
	ExcludeCredentials     []CredentialDescriptor `json:"excludeCredentials"`
	AuthenticatorSelection AuthenticatorSelection `json:"authenticatorSelection"`
	Attestation            string                 `json:"attestation"`
	AndroidUser            int                    `json:"androidUser,omitempty"`
}

type PasskeyGet struct {
	RequestID        string `json:"requestId"`
	CredentialID     string `json:"credentialId"`
	RPID             string `json:"rpId"`
	Origin           string `json:"origin"`
	Package          string `json:"package"`
	ClientDataHash   string `json:"clientDataHash"`
	UserVerification string `json:"userVerification"`
	AndroidUser      int    `json:"androidUser,omitempty"`
}

type RequestRef struct {
	RequestID string `json:"requestId"`
}

type CameraOpened struct {
	Camera string `json:"camera"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Fps    int    `json:"fps"`
}

type PackagesEvent struct {
	Packages []string `json:"packages"`
}

type SensorActive struct {
	Sensor   string `json:"sensor"`
	Active   bool   `json:"active"`
	PeriodUs int64  `json:"periodUs"`
}

type UidsChanged struct {
	Added   []AppUID `json:"added"`
	Removed []int    `json:"removed"`
}

type HelperEvent struct {
	Connected bool `json:"connected"`
}

type NfcStateChanged struct {
	Enabled   bool     `json:"enabled"`
	Polling   []string `json:"polling"`
	Listening []string `json:"listening"`
}

type NfcEvent struct {
	ID     string `json:"id"`
	Kind   string `json:"kind,omitempty"`
	Type   string `json:"type,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type NfcAPDUEvent struct {
	ID   string `json:"id"`
	Seq  int64  `json:"seq"`
	Data []byte `json:"data"`
}

type NfcTagWritten struct {
	ID      string       `json:"id"`
	NDEF    []byte       `json:"ndef"`
	Records []NdefRecord `json:"records"`
}

type UIChanged struct {
	Display  int    `json:"display"`
	WindowID int    `json:"windowId"`
	Package  string `json:"package,omitempty"`
	Kind     string `json:"kind"`
}

type PackagesProgress struct {
	ID    string `json:"id"`
	Stage string `json:"stage"`
	Bytes int64  `json:"bytes,omitempty"`
	Total int64  `json:"total,omitempty"`
}

type PackagesInstalled struct {
	ID          string   `json:"id"`
	Package     string   `json:"package"`
	Format      string   `json:"format"`
	VersionCode int64    `json:"versionCode"`
	VersionName string   `json:"versionName,omitempty"`
	Splits      []string `json:"splits"`
	Obb         int      `json:"obb,omitempty"`
	Ms          int64    `json:"ms"`
}

type PackagesFailed struct {
	ID        string `json:"id"`
	Package   string `json:"package,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Installed bool   `json:"installed,omitempty"`
}

type Dirty struct {
	Dirty int `json:"dirty"`
}

var eventTypes = map[string]func() any{
	EventHello:                 func() any { return new(Hello) },
	EventImeStart:              func() any { return new(Editor) },
	EventImeFinish:             func() any { return new(Empty) },
	EventImeShown:              func() any { return new(Empty) },
	EventImeHidden:             func() any { return new(Empty) },
	EventImeSelection:          func() any { return new(ImeSelection) },
	EventBiometricPrompt:       func() any { return new(BiometricPrompt) },
	EventBiometricCancel:       func() any { return new(BiometricEvent) },
	EventBiometricAnswered:     func() any { return new(BiometricEvent) },
	EventBiometricEnrolled:     func() any { return new(BiometricEvent) },
	EventNotificationPosted:    func() any { return new(Notification) },
	EventNotificationRemoved:   func() any { return new(NotificationRemoved) },
	EventNotificationReady:     func() any { return new(Empty) },
	EventPasskeyCreate:         func() any { return new(PasskeyCreate) },
	EventPasskeyGet:            func() any { return new(PasskeyGet) },
	EventPasskeyCancel:         func() any { return new(RequestRef) },
	EventAutofillQuery:         func() any { return new(AutofillQuery) },
	EventAutofillGet:           func() any { return new(AutofillGet) },
	EventAutofillCancel:        func() any { return new(RequestRef) },
	EventAutofillDone:          func() any { return new(AutofillDone) },
	EventAutofillSave:          func() any { return new(AutofillSave) },
	EventComposeRequest:        func() any { return new(ComposeRequest) },
	EventComposeCancel:         func() any { return new(RequestRef) },
	EventCameraOpened:          func() any { return new(CameraOpened) },
	EventCameraClosed:          func() any { return new(CameraRef) },
	EventMicrophoneStarted:     func() any { return new(PackagesEvent) },
	EventMicrophoneStopped:     func() any { return new(Empty) },
	EventSensorsActive:         func() any { return new(SensorActive) },
	EventNetChanged:            func() any { return new(NetState) },
	EventNetUids:               func() any { return new(UidsChanged) },
	EventNetHelper:             func() any { return new(HelperEvent) },
	EventNfcState:              func() any { return new(NfcStateChanged) },
	EventNfcActivated:          func() any { return new(NfcEvent) },
	EventNfcDeactivated:        func() any { return new(NfcEvent) },
	EventNfcRemoved:            func() any { return new(NfcEvent) },
	EventNfcAPDU:               func() any { return new(NfcAPDUEvent) },
	EventNfcTagWritten:         func() any { return new(NfcTagWritten) },
	EventUIChanged:             func() any { return new(UIChanged) },
	EventBrowserOpened:         func() any { return new(BrowserOpened) },
	EventBrowserClosed:         func() any { return new(BrowserClosed) },
	EventAppStarted:            func() any { return new(AppStarted) },
	EventAppEnded:              func() any { return new(AppEnded) },
	EventClipboardChanged:      func() any { return new(Clip) },
	EventPackagesProgress:      func() any { return new(PackagesProgress) },
	EventPackagesInstalled:     func() any { return new(PackagesInstalled) },
	EventPackagesFailed:        func() any { return new(PackagesFailed) },
	EventServicesChanged:       func() any { return new(ServicesState) },
	EventStoreProgress:         func() any { return new(StoreProgress) },
	EventStoreInstalled:        func() any { return new(StoreInstalled) },
	EventStoreFailed:           func() any { return new(StoreFailed) },
	EventContactsChanged:       func() any { return new(Dirty) },
	EventCalendarChanged:       func() any { return new(Dirty) },
	EventAppDataAudit:          func() any { return new(AppDataAudit) },
	EventDeviceReady:           func() any { return new(Empty) },
	EventPermissionsReconciled: func() any { return new(PermissionsReconciled) },
	EventUISnapshot:            func() any { return new(UISnapshot) },
	EventUIDelta:               func() any { return new(UIDelta) },
	EventUIAnnounce:            func() any { return new(UIAnnounce) },
	EventUIFocus:               func() any { return new(UIFocus) },
	EventUIScrolled:            func() any { return new(UIScrollEvent) },
	EventUIPaneTitle:           func() any { return new(UIPaneTitle) },
	EventA11yChanged:           func() any { return new(A11yMode) },
	EventFilesSaved:            func() any { return new(FilesSaved) },
}

func Events() []string { return slices.Sorted(maps.Keys(eventTypes)) }

func (e Event) Typed() (any, error) {
	f, ok := eventTypes[e.Name]
	if !ok {
		return nil, ErrProtocol
	}
	v := f()
	if err := e.Decode(v); err != nil {
		return nil, err
	}
	return v, nil
}
