package proto

import "context"

type App struct {
	Package  string `json:"package"`
	Activity string `json:"activity"`
	Label    string `json:"label"`
	System   bool   `json:"system"`
	Hidden   bool   `json:"hidden,omitempty"`
	Running  bool   `json:"running,omitempty"`
}

type AppsList struct {
	IncludeHidden bool `json:"includeHidden,omitempty"`
	User          int  `json:"user,omitempty"`
}

type Apps struct {
	Apps []App `json:"apps"`
	User int   `json:"user,omitempty"`
}

// AppStarted says that an app Popcan started has run for a second.
type AppStarted struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Display int    `json:"display"`
}

// AppEnded says that an app ended within 15 seconds of its start and did not come back.
type AppEnded struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Display int    `json:"display"`
	// Kind is crash, missing, memory, silent, quit or ended.
	Kind string `json:"kind"`
	// Error is the class of the exception. Own says that it is neither Android's nor a common library's.
	Error string `json:"error,omitempty"`
	Own   bool   `json:"own,omitempty"`
	// Status is the exit code or the signal, as Android has it.
	Status  int   `json:"status"`
	AfterMs int64 `json:"afterMs"`
	// Cleared says that its empty window was still on the screen and was taken away.
	Cleared bool `json:"cleared"`
}

type PackageRef struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
}

type AppIcon struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	PNG     []byte `json:"png"`
}

type AppColors struct {
	Package    string `json:"package"`
	User       int    `json:"user,omitempty"`
	Primary    string `json:"primary,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Background string `json:"background,omitempty"`
}

type AppLaunch struct {
	Package  string `json:"package"`
	Display  int    `json:"display"`
	User     int    `json:"user,omitempty"`
	Activity string `json:"activity,omitempty"`
	NewTask  bool   `json:"newTask,omitempty"`
	URL      string `json:"url,omitempty"`
}

type AppLaunched struct {
	Component string `json:"component"`
	Package   string `json:"package"`
	Display   int    `json:"display"`
	User      int    `json:"user,omitempty"`
}

type AppsRunning struct {
	Package string `json:"package,omitempty"`
	User    *int   `json:"user,omitempty"`
}

type AppFreeze struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Frozen  *bool  `json:"frozen,omitempty"`
}

type AppFrozen struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Frozen  bool   `json:"frozen"`
	PIDs    []int  `json:"pids"`
}

// AppClose asks for what a swipe in the recent apps does. An app in front on a display of Watched stays.
type AppClose struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Watched []int  `json:"watched,omitempty"`
}

const (
	KeptFront    = "front"
	KeptCall     = "call"
	KeptPlaying  = "playing"
	KeptService  = "service"
	KeptHome     = "home"
	KeptKeyboard = "keyboard"
)

type AppClosed struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Closed  bool   `json:"closed"`
	Tasks   int    `json:"tasks"`
	Running bool   `json:"running"`
	Kept    string `json:"kept,omitempty"`
}

type Profile struct {
	User    int    `json:"user"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Storage bool   `json:"storage"`
	Created bool   `json:"created,omitempty"`
}

type Profiles struct {
	Profiles []Profile `json:"profiles"`
}

type ProfileEnsure struct {
	User  int    `json:"user,omitempty"`
	Name  string `json:"name,omitempty"`
	Fresh bool   `json:"fresh,omitempty"`
}

type ProfileRef struct {
	User int `json:"user"`
}

type ProfileRemoved struct {
	User    int  `json:"user"`
	Removed bool `json:"removed"`
}

type ProfileStop struct {
	User int  `json:"user,omitempty"`
	Idle bool `json:"idle,omitempty"`
}

type ProfileStopped struct {
	User         int   `json:"user,omitempty"`
	Stopped      bool  `json:"stopped"`
	StoppedUsers []int `json:"stoppedUsers"`
}

type ProfilePolicy struct {
	MaxClones      *int `json:"maxClones,omitempty"`
	IdleTimeoutSec *int `json:"idleTimeoutSec,omitempty"`
	ActiveClones   int  `json:"activeClones,omitempty"`
	TotalClones    int  `json:"totalClones,omitempty"`
}

type ProfileInstall struct {
	Package string `json:"package"`
	User    int    `json:"user"`
}

type ProfileInstalled struct {
	Package string `json:"package"`
	User    int    `json:"user"`
}

type Process struct {
	Process    string   `json:"process"`
	PID        int      `json:"pid"`
	UID        int      `json:"uid"`
	Packages   []string `json:"packages"`
	Importance int      `json:"importance"`
	User       int      `json:"user,omitempty"`
	Frozen     bool     `json:"frozen,omitempty"`
}

type Processes struct {
	Processes []Process `json:"processes"`
}

func (a API) AppsList(ctx context.Context, p AppsList) (Apps, error) {
	return call[Apps](ctx, a, "apps.list", p)
}

func (a API) AppsIcon(ctx context.Context, p PackageRef) (AppIcon, error) {
	return call[AppIcon](ctx, a, "apps.icon", p)
}

func (a API) AppsColors(ctx context.Context, p PackageRef) (AppColors, error) {
	return call[AppColors](ctx, a, "apps.colors", p)
}

func (a API) AppsLaunch(ctx context.Context, p AppLaunch) (AppLaunched, error) {
	return call[AppLaunched](ctx, a, "apps.launch", p)
}

func (a API) AppsStop(ctx context.Context, p PackageRef) (PackageRef, error) {
	return call[PackageRef](ctx, a, "apps.stop", p)
}

func (a API) AppsClearData(ctx context.Context, p PackageRef) (PackageRef, error) {
	return call[PackageRef](ctx, a, "apps.clearData", p)
}

func (a API) AppsClearCache(ctx context.Context, p PackageRef) (PackageRef, error) {
	return call[PackageRef](ctx, a, "apps.clearCache", p)
}

func (a API) AppsRunning(ctx context.Context, p AppsRunning) (Processes, error) {
	return call[Processes](ctx, a, "apps.running", p)
}

func (a API) AppsFreeze(ctx context.Context, p AppFreeze) (AppFrozen, error) {
	return call[AppFrozen](ctx, a, "apps.freeze", p)
}

func (a API) AppsClose(ctx context.Context, p AppClose) (AppClosed, error) {
	return call[AppClosed](ctx, a, "apps.close", p)
}

func (a API) ProfilesList(ctx context.Context) (Profiles, error) {
	return call[Profiles](ctx, a, "profiles.list", nil)
}

func (a API) ProfilesEnsure(ctx context.Context, p ProfileEnsure) (Profile, error) {
	return call[Profile](ctx, a, "profiles.ensure", p)
}

func (a API) ProfilesRemove(ctx context.Context, p ProfileRef) (ProfileRemoved, error) {
	return call[ProfileRemoved](ctx, a, "profiles.remove", p)
}

func (a API) ProfilesStop(ctx context.Context, p ProfileStop) (ProfileStopped, error) {
	return call[ProfileStopped](ctx, a, "profiles.stop", p)
}

func (a API) ProfilesPolicy(ctx context.Context, p ProfilePolicy) (ProfilePolicy, error) {
	return call[ProfilePolicy](ctx, a, "profiles.policy", p)
}

func (a API) ProfilesInstall(ctx context.Context, p ProfileInstall) (ProfileInstalled, error) {
	return call[ProfileInstalled](ctx, a, "profiles.install", p)
}

type ContactName struct {
	Display string `json:"display,omitempty"`
	Given   string `json:"given,omitempty"`
	Family  string `json:"family,omitempty"`
	Middle  string `json:"middle,omitempty"`
	Prefix  string `json:"prefix,omitempty"`
	Suffix  string `json:"suffix,omitempty"`
}

type ContactPhone struct {
	Number string `json:"number"`
	Type   string `json:"type,omitempty"`
	Label  string `json:"label,omitempty"`
}

type ContactEmail struct {
	Address string `json:"address"`
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
}

type ContactAddress struct {
	Formatted string `json:"formatted"`
	Type      string `json:"type,omitempty"`
	Label     string `json:"label,omitempty"`
}

type ContactOrganization struct {
	Company string `json:"company,omitempty"`
	Title   string `json:"title,omitempty"`
}

type Contact struct {
	ID           string               `json:"id,omitempty"`
	Version      string               `json:"version,omitempty"`
	Deleted      bool                 `json:"deleted,omitempty"`
	Starred      bool                 `json:"starred,omitempty"`
	Name         *ContactName         `json:"name,omitempty"`
	Phones       []ContactPhone       `json:"phones,omitempty"`
	Emails       []ContactEmail       `json:"emails,omitempty"`
	Addresses    []ContactAddress     `json:"addresses,omitempty"`
	Organization *ContactOrganization `json:"organization,omitempty"`
	Note         string               `json:"note,omitempty"`
	Photo        []byte               `json:"photo,omitempty"`
	Groups       []string             `json:"groups,omitempty"`
}

type CalendarEvent struct {
	ID              string `json:"id,omitempty"`
	Version         string `json:"version,omitempty"`
	Deleted         bool   `json:"deleted,omitempty"`
	Calendar        string `json:"calendar,omitempty"`
	LocalCalendarID int64  `json:"localCalendarId,omitempty"`
	Title           string `json:"title,omitempty"`
	Description     string `json:"description,omitempty"`
	Location        string `json:"location,omitempty"`
	Start           int64  `json:"start"`
	End             int64  `json:"end,omitempty"`
	AllDay          bool   `json:"allDay,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	RRule           string `json:"rrule,omitempty"`
	Duration        string `json:"duration,omitempty"`
	ExDate          string `json:"exdate,omitempty"`
	RDate           string `json:"rdate,omitempty"`
	Free            bool   `json:"free,omitempty"`
	Status          string `json:"status,omitempty"`
	Reminders       []int  `json:"reminders,omitempty"`
	// OriginalID and OriginalStart name the series and the start of its occurrence that this event replaces.
	OriginalID    int64 `json:"originalId,omitempty"`
	OriginalStart int64 `json:"originalStart,omitempty"`
}

type SyncItem struct {
	ID      string `json:"id"`
	LocalID int64  `json:"localId,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
}

type ContactsPush struct {
	Contacts []Contact `json:"contacts"`
}

type PushResult struct {
	Upserted int        `json:"upserted"`
	Deleted  int        `json:"deleted"`
	Items    []SyncItem `json:"items"`
}

type Pull struct {
	Limit int `json:"limit,omitempty"`
}

type ContactChange struct {
	LocalID      int64    `json:"localId"`
	ID           string   `json:"id,omitempty"`
	Version      string   `json:"version,omitempty"`
	LocalVersion int64    `json:"localVersion"`
	Deleted      bool     `json:"deleted"`
	Contact      *Contact `json:"contact,omitempty"`
	CreatedBy    []string `json:"createdBy,omitempty"`
}

type ContactChanges struct {
	Changes []ContactChange `json:"changes"`
	More    bool            `json:"more"`
}

type AckItem struct {
	LocalID      int64  `json:"localId"`
	LocalVersion int64  `json:"localVersion"`
	ID           string `json:"id,omitempty"`
	Version      string `json:"version,omitempty"`
}

type Ack struct {
	Items []AckItem `json:"items"`
}

type AckResult struct {
	Acked int     `json:"acked"`
	Stale []int64 `json:"stale"`
}

type Page struct {
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`
}

type ContactEntry struct {
	LocalID int64   `json:"localId"`
	ID      string  `json:"id,omitempty"`
	Version string  `json:"version,omitempty"`
	Contact Contact `json:"contact"`
}

type ContactList struct {
	Contacts []ContactEntry `json:"contacts"`
	Total    int            `json:"total"`
}

type DeletedCount struct {
	Deleted int `json:"deleted"`
}

func (a API) ContactsPush(ctx context.Context, p ContactsPush) (PushResult, error) {
	return call[PushResult](ctx, a, "contacts.push", p)
}

func (a API) ContactsPull(ctx context.Context, p Pull) (ContactChanges, error) {
	return call[ContactChanges](ctx, a, "contacts.pull", p)
}

func (a API) ContactsAck(ctx context.Context, p Ack) (AckResult, error) {
	return call[AckResult](ctx, a, "contacts.ack", p)
}

func (a API) ContactsList(ctx context.Context, p Page) (ContactList, error) {
	return call[ContactList](ctx, a, "contacts.list", p)
}

func (a API) ContactsReset(ctx context.Context) (DeletedCount, error) {
	return call[DeletedCount](ctx, a, "contacts.reset", nil)
}

const (
	VisibilityAll  = "all"
	VisibilityNone = "none"
	VisibilitySome = "some"
)

type ContactsVisibility struct {
	Package       string   `json:"package"`
	Mode          string   `json:"mode"`
	Contacts      []string `json:"contacts,omitempty"`
	Groups        []string `json:"groups,omitempty"`
	ForgetCreated bool     `json:"forgetCreated,omitempty"`
}

type ContactsVisibilityRule struct {
	Package   string   `json:"package"`
	Mode      string   `json:"mode"`
	Contacts  []string `json:"contacts,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	Installed bool     `json:"installed"`
	Visible   *int     `json:"visible,omitempty"`
	Created   *int     `json:"created,omitempty"`
}

type ContactsVisibilityList struct {
	Apps  []ContactsVisibilityRule `json:"apps"`
	Ready bool                     `json:"ready"`
}

func (a API) ContactsVisibilitySet(ctx context.Context, p ContactsVisibility) (ContactsVisibilityRule, error) {
	return call[ContactsVisibilityRule](ctx, a, "contacts.visibility.set", p)
}

func (a API) ContactsVisibilityList(ctx context.Context) (ContactsVisibilityList, error) {
	return call[ContactsVisibilityList](ctx, a, "contacts.visibility.list", nil)
}

type Calendar struct {
	LocalID  int64  `json:"localId,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Color    string `json:"color,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Visible  *bool  `json:"visible,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty"`
	Deleted  bool   `json:"deleted,omitempty"`
}

type CalendarsPush struct {
	Calendars []Calendar `json:"calendars"`
}

type CalendarsPushResult struct {
	Items []SyncItem `json:"items"`
}

type Calendars struct {
	Calendars []Calendar `json:"calendars"`
}

type CalendarPush struct {
	Events []CalendarEvent `json:"events"`
}

type CalendarChange struct {
	LocalID      int64          `json:"localId"`
	ID           string         `json:"id,omitempty"`
	Version      string         `json:"version,omitempty"`
	LocalVersion string         `json:"localVersion"`
	Deleted      bool           `json:"deleted"`
	Event        *CalendarEvent `json:"event,omitempty"`
	CreatedBy    string         `json:"createdBy,omitempty"`
	User         *int           `json:"user,omitempty"`
}

type CalendarChanges struct {
	Changes []CalendarChange `json:"changes"`
	More    bool             `json:"more"`
}

type CalendarAckItem struct {
	LocalID      int64  `json:"localId"`
	LocalVersion string `json:"localVersion"`
	ID           string `json:"id,omitempty"`
	Version      string `json:"version,omitempty"`
}

type CalendarAck struct {
	Items []CalendarAckItem `json:"items"`
}

type CalendarEntry struct {
	LocalID   int64         `json:"localId"`
	ID        string        `json:"id,omitempty"`
	Version   string        `json:"version,omitempty"`
	Event     CalendarEvent `json:"event"`
	CreatedBy string        `json:"createdBy,omitempty"`
	User      *int          `json:"user,omitempty"`
}

type CalendarList struct {
	Events []CalendarEntry `json:"events"`
	Total  int             `json:"total"`
}

func (a API) CalendarPushCalendars(ctx context.Context, p CalendarsPush) (CalendarsPushResult, error) {
	return call[CalendarsPushResult](ctx, a, "calendar.pushCalendars", p)
}

func (a API) CalendarCalendars(ctx context.Context) (Calendars, error) {
	return call[Calendars](ctx, a, "calendar.calendars", nil)
}

func (a API) CalendarPush(ctx context.Context, p CalendarPush) (PushResult, error) {
	return call[PushResult](ctx, a, "calendar.push", p)
}

func (a API) CalendarPull(ctx context.Context, p Pull) (CalendarChanges, error) {
	return call[CalendarChanges](ctx, a, "calendar.pull", p)
}

func (a API) CalendarAck(ctx context.Context, p CalendarAck) (AckResult, error) {
	return call[AckResult](ctx, a, "calendar.ack", p)
}

func (a API) CalendarList(ctx context.Context, p Page) (CalendarList, error) {
	return call[CalendarList](ctx, a, "calendar.list", p)
}

func (a API) CalendarReset(ctx context.Context) (DeletedCount, error) {
	return call[DeletedCount](ctx, a, "calendar.reset", nil)
}

// AccountCalendar is a calendar of any account on the phone. Synced is false when the phone does not keep its events.
type AccountCalendar struct {
	LocalID     int64  `json:"localId"`
	Account     string `json:"account"`
	AccountType string `json:"accountType"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	Visible     bool   `json:"visible"`
	ReadOnly    bool   `json:"readOnly"`
	Synced      bool   `json:"synced"`
}

type CalendarAccounts struct {
	Calendars []AccountCalendar `json:"calendars"`
	Truncated bool              `json:"truncated"`
}

type CalendarEventsQuery struct {
	Calendar int64 `json:"calendar"`
	After    int64 `json:"after,omitempty"`
	Limit    int   `json:"limit,omitempty"`
}

type CalendarEvents struct {
	Events []CalendarEntry `json:"events"`
	More   bool            `json:"more"`
}

func (a API) CalendarAccounts(ctx context.Context) (CalendarAccounts, error) {
	return call[CalendarAccounts](ctx, a, "calendar.accounts", nil)
}

func (a API) CalendarEvents(ctx context.Context, p CalendarEventsQuery) (CalendarEvents, error) {
	return call[CalendarEvents](ctx, a, "calendar.events", p)
}

type NotificationChannel struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Importance int    `json:"importance"`
}

type NotificationMessage struct {
	Time   int64  `json:"time"`
	Sender string `json:"sender,omitempty"`
	Text   string `json:"text,omitempty"`
}

type NotificationProgress struct {
	Max           int  `json:"max"`
	Current       int  `json:"current"`
	Indeterminate bool `json:"indeterminate"`
}

type NotificationInput struct {
	Key      string   `json:"key"`
	Label    string   `json:"label,omitempty"`
	FreeForm bool     `json:"freeForm"`
	Choices  []string `json:"choices,omitempty"`
}

type NotificationAction struct {
	Index      int                 `json:"index"`
	Title      string              `json:"title,omitempty"`
	Semantic   int                 `json:"semantic"`
	Contextual bool                `json:"contextual"`
	Inputs     []NotificationInput `json:"inputs,omitempty"`
}

type Notification struct {
	Key               string                `json:"key"`
	Package           string                `json:"package"`
	User              int                   `json:"user,omitempty"`
	AppLabel          string                `json:"appLabel,omitempty"`
	ID                int                   `json:"id"`
	Tag               string                `json:"tag,omitempty"`
	PostTime          int64                 `json:"postTime"`
	When              int64                 `json:"when,omitempty"`
	Channel           *NotificationChannel  `json:"channel,omitempty"`
	Importance        int                   `json:"importance,omitempty"`
	Category          string                `json:"category,omitempty"`
	Group             string                `json:"group,omitempty"`
	GroupSummary      bool                  `json:"groupSummary"`
	Ongoing           bool                  `json:"ongoing"`
	Clearable         bool                  `json:"clearable"`
	ForegroundService bool                  `json:"foregroundService"`
	FullScreen        bool                  `json:"fullScreen"`
	Visibility        int                   `json:"visibility"`
	Color             string                `json:"color,omitempty"`
	Style             string                `json:"style,omitempty"`
	Title             string                `json:"title,omitempty"`
	Text              string                `json:"text,omitempty"`
	BigText           string                `json:"bigText,omitempty"`
	SubText           string                `json:"subText,omitempty"`
	InfoText          string                `json:"infoText,omitempty"`
	SummaryText       string                `json:"summaryText,omitempty"`
	Lines             []string              `json:"lines,omitempty"`
	Messages          []NotificationMessage `json:"messages,omitempty"`
	ConversationTitle string                `json:"conversationTitle,omitempty"`
	Progress          *NotificationProgress `json:"progress,omitempty"`
	HasContentIntent  bool                  `json:"hasContentIntent"`
	HasLargeIcon      bool                  `json:"hasLargeIcon"`
	HasPicture        bool                  `json:"hasPicture"`
	CustomView        bool                  `json:"customView"`
	Actions           []NotificationAction  `json:"actions,omitempty"`
}

type Notifications struct {
	Notifications []Notification `json:"notifications"`
}

type NotificationIconRequest struct {
	Key   string `json:"key"`
	User  int    `json:"user,omitempty"`
	Which string `json:"which,omitempty"`
}

type NotificationIcon struct {
	Key   string `json:"key"`
	User  int    `json:"user,omitempty"`
	Which string `json:"which"`
	PNG   []byte `json:"png"`
}

type NotificationKey struct {
	Key  string `json:"key"`
	User int    `json:"user,omitempty"`
}

type NotificationActionRequest struct {
	Key    string            `json:"key"`
	User   int               `json:"user,omitempty"`
	Index  int               `json:"index"`
	Inputs map[string]string `json:"inputs,omitempty"`
}

type NotificationDismiss struct {
	Key  string `json:"key,omitempty"`
	All  bool   `json:"all,omitempty"`
	User int    `json:"user,omitempty"`
}

type NotificationSnooze struct {
	Key  string `json:"key"`
	User int    `json:"user,omitempty"`
	Ms   int64  `json:"ms"`
}

type NotificationSettingsRequest struct {
	HideOnDevice *bool `json:"hideOnDevice,omitempty"`
}

type NotificationSettings struct {
	HideOnDevice bool `json:"hideOnDevice"`
	Connected    bool `json:"connected"`
}

func (a API) NotificationsList(ctx context.Context) (Notifications, error) {
	return call[Notifications](ctx, a, "notifications.list", nil)
}

func (a API) NotificationsIcon(ctx context.Context, p NotificationIconRequest) (NotificationIcon, error) {
	return call[NotificationIcon](ctx, a, "notifications.icon", p)
}

func (a API) NotificationsOpen(ctx context.Context, p NotificationKey) error {
	_, err := call[Empty](ctx, a, "notifications.open", p)
	return err
}

func (a API) NotificationsAction(ctx context.Context, p NotificationActionRequest) error {
	_, err := call[Empty](ctx, a, "notifications.action", p)
	return err
}

func (a API) NotificationsDismiss(ctx context.Context, p NotificationDismiss) error {
	_, err := call[Empty](ctx, a, "notifications.dismiss", p)
	return err
}

func (a API) NotificationsSnooze(ctx context.Context, p NotificationSnooze) error {
	_, err := call[Empty](ctx, a, "notifications.snooze", p)
	return err
}

func (a API) NotificationsSettings(ctx context.Context, p NotificationSettingsRequest) (NotificationSettings, error) {
	return call[NotificationSettings](ctx, a, "notifications.settings", p)
}

type Passkey struct {
	ID              string `json:"id"`
	RPID            string `json:"rpId"`
	UserName        string `json:"userName"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	UserHandle      string `json:"userHandle"`
	LastUsed        int64  `json:"lastUsed,omitempty"`
	Users           []int  `json:"users,omitempty"`
}

type Passkeys struct {
	Passkeys []Passkey `json:"passkeys"`
}

type Count struct {
	Count int `json:"count"`
}

type PasskeyResponse struct {
	RequestID          string `json:"requestId"`
	Error              string `json:"error,omitempty"`
	AuthenticatorData  string `json:"authenticatorData,omitempty"`
	Signature          string `json:"signature,omitempty"`
	UserHandle         string `json:"userHandle,omitempty"`
	CredentialID       string `json:"credentialId,omitempty"`
	AttestationObject  string `json:"attestationObject,omitempty"`
	PublicKey          string `json:"publicKey,omitempty"`
	PublicKeyAlgorithm int    `json:"publicKeyAlgorithm,omitempty"`
}

type Answered struct {
	Answered bool `json:"answered"`
}

func (a API) PasskeysSync(ctx context.Context, p Passkeys) (Count, error) {
	return call[Count](ctx, a, "passkeys.sync", p)
}

func (a API) PasskeysList(ctx context.Context) (Passkeys, error) {
	return call[Passkeys](ctx, a, "passkeys.list", nil)
}

func (a API) PasskeyRespond(ctx context.Context, p PasskeyResponse) (Answered, error) {
	return call[Answered](ctx, a, "passkey.respond", p)
}

type ComposeAttachment struct {
	Index   int    `json:"index"`
	Type    string `json:"type,omitempty"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Skipped string `json:"skipped,omitempty"`
}

type ComposeRequest struct {
	RequestID   string              `json:"requestId"`
	Kind        string              `json:"kind"`
	Action      string              `json:"action"`
	URI         string              `json:"uri,omitempty"`
	Caller      string              `json:"caller,omitempty"`
	ForResult   bool                `json:"forResult"`
	To          []string            `json:"to,omitempty"`
	Cc          []string            `json:"cc,omitempty"`
	Bcc         []string            `json:"bcc,omitempty"`
	Subject     string              `json:"subject,omitempty"`
	Body        string              `json:"body,omitempty"`
	HTML        string              `json:"html,omitempty"`
	Number      string              `json:"number,omitempty"`
	Attachments []ComposeAttachment `json:"attachments,omitempty"`
}

type ComposeRequests struct {
	Requests []ComposeRequest `json:"requests"`
}

type ComposeAttachmentRequest struct {
	RequestID string `json:"requestId"`
	Index     int    `json:"index"`
}

type ComposeAttachmentData struct {
	RequestID string `json:"requestId"`
	Index     int    `json:"index"`
	Size      int64  `json:"size"`
	Data      []byte `json:"data"`
}

type ComposeRespond struct {
	RequestID string `json:"requestId"`
	Result    string `json:"result,omitempty"`
}

func (a API) ComposeList(ctx context.Context) (ComposeRequests, error) {
	return call[ComposeRequests](ctx, a, "compose.list", nil)
}

func (a API) ComposeAttachment(ctx context.Context, p ComposeAttachmentRequest) (ComposeAttachmentData, error) {
	return call[ComposeAttachmentData](ctx, a, "compose.attachment", p)
}

func (a API) ComposeRespond(ctx context.Context, p ComposeRespond) (Answered, error) {
	return call[Answered](ctx, a, "compose.respond", p)
}
