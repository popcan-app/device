package proto

import "context"

const (
	StoreNone      = "none"
	StoreAnonymous = "anonymous"
	StoreMicroG    = "microg"
	StoreManual    = "manual"

	StoreActionConsent = "consent"
	StoreActionSignIn  = "sign_in"

	SignInIdle       = "idle"
	SignInOpen       = "open"
	SignInExchanging = "exchanging"
	SignInDone       = "done"
	SignInFailed     = "failed"

	StageQueued      = "queued"
	StageResolving   = "resolving"
	StageDownloading = "downloading"
	StageCopying     = "copying"
	StageInspecting  = "inspecting"
	StageWriting     = "writing"
	StageCommitting  = "committing"
	StageLinking     = "linking"
	StageObb         = "obb"
	StageInstalled   = "installed"
	StageFailed      = "failed"

	MaxStoreDetails = 50
	MaxStoreUpdates = 500
	MaxStoreSigners = 16
	MaxStoreQuery   = 200

	storeWaitMs   = 120000
	updatesWaitMs = 240000
)

type StoreSignIn struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
}

type StoreAuth struct {
	Mode     string      `json:"mode"`
	Account  string      `json:"account,omitempty"`
	Accounts []string    `json:"accounts"`
	SignIn   StoreSignIn `json:"signIn"`
}

type StoreAuthSelect struct {
	Mode    string `json:"mode"`
	Account string `json:"account,omitempty"`
	SignIn  bool   `json:"signIn,omitempty"`
	Display int    `json:"display,omitempty"`
}

type StoreAuthSelected struct {
	Action  string    `json:"action,omitempty"`
	Display *int      `json:"display,omitempty"`
	Status  StoreAuth `json:"status"`
}

type StoreSearch struct {
	Query string `json:"query"`
	Page  string `json:"page,omitempty"`
}

type StoreLibrary struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
}

type StoreApp struct {
	Package     string         `json:"package"`
	Name        string         `json:"name"`
	Developer   string         `json:"developer"`
	Icon        string         `json:"icon"`
	Rating      float64        `json:"rating"`
	Ratings     int64          `json:"ratings"`
	Free        bool           `json:"free"`
	Price       string         `json:"price"`
	Available   bool           `json:"available"`
	Restriction string         `json:"restriction"`
	VersionCode int64          `json:"versionCode"`
	VersionName string         `json:"versionName"`
	Size        int64          `json:"size"`
	Updated     string         `json:"updated"`
	Category    string         `json:"category"`
	Summary     string         `json:"summary"`
	CertSHA256  []string       `json:"certSha256,omitempty"`
	Libraries   []StoreLibrary `json:"libraries,omitempty"`
	Description string         `json:"description,omitempty"`
	Changes     string         `json:"changes,omitempty"`
	Screenshots []string       `json:"screenshots,omitempty"`
}

type StoreFound struct {
	Apps []StoreApp `json:"apps"`
	Next string     `json:"next,omitempty"`
}

type StorePackages struct {
	Packages []string `json:"packages,omitempty"`
}

type StoreDetails struct {
	Apps    []StoreApp `json:"apps"`
	Missing []string   `json:"missing"`
}

type StoreVersion struct {
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName,omitempty"`
}

type StoreUpdate struct {
	Package     string       `json:"package"`
	Name        string       `json:"name"`
	Icon        string       `json:"icon"`
	VersionCode int64        `json:"versionCode"`
	VersionName string       `json:"versionName"`
	Size        int64        `json:"size"`
	Updated     string       `json:"updated"`
	Free        bool         `json:"free"`
	CertSHA256  []string     `json:"certSha256"`
	Installed   StoreVersion `json:"installed"`
	Users       []int        `json:"users"`
	SignerMatch bool         `json:"signerMatch"`
}

type StoreUpdates struct {
	Updates   []StoreUpdate `json:"updates"`
	Missing   []string      `json:"missing"`
	Checked   int           `json:"checked"`
	Truncated bool          `json:"truncated"`
}

type StoreInstall struct {
	ID              string   `json:"id,omitempty"`
	Package         string   `json:"package"`
	VersionCode     int64    `json:"versionCode"`
	Users           []int    `json:"users,omitempty"`
	ExpectedSigners []string `json:"expectedSigners,omitempty"`
	Grant           *bool    `json:"grant,omitempty"`
}

type StoreInstallRef struct {
	ID string `json:"id"`
}

type StoreInstallState struct {
	ID          string `json:"id"`
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
	Users       []int  `json:"users"`
	Stage       string `json:"stage"`
	Bytes       int64  `json:"bytes,omitempty"`
	Total       int64  `json:"total,omitempty"`
	Code        string `json:"code,omitempty"`
}

type StoreInstalls struct {
	Installs []StoreInstallState `json:"installs"`
}

type StoreProgress struct {
	ID      string `json:"id"`
	Package string `json:"package"`
	Stage   string `json:"stage"`
	Bytes   int64  `json:"bytes,omitempty"`
	Total   int64  `json:"total,omitempty"`
}

type StoreInstalled struct {
	ID          string   `json:"id"`
	Package     string   `json:"package"`
	VersionCode int64    `json:"versionCode"`
	VersionName string   `json:"versionName,omitempty"`
	Previous    int64    `json:"previous,omitempty"`
	Users       []int    `json:"users"`
	Splits      []string `json:"splits,omitempty"`
	Obb         int      `json:"obb,omitempty"`
	Ms          int64    `json:"ms"`
}

type StoreFailed struct {
	ID          string `json:"id"`
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	Installed   bool   `json:"installed,omitempty"`
	Users       []int  `json:"users,omitempty"`
}

func (a API) StoreAuthStatus(ctx context.Context) (StoreAuth, error) {
	return callWait[StoreAuth](ctx, a, "store.auth.status", nil, storeWaitMs)
}

func (a API) StoreAuthSelect(ctx context.Context, p StoreAuthSelect) (StoreAuthSelected, error) {
	return callWait[StoreAuthSelected](ctx, a, "store.auth.select", p, storeWaitMs)
}

func (a API) StoreSearch(ctx context.Context, p StoreSearch) (StoreFound, error) {
	return callWait[StoreFound](ctx, a, "store.search", p, storeWaitMs)
}

func (a API) StoreDetails(ctx context.Context, p StorePackages) (StoreDetails, error) {
	return callWait[StoreDetails](ctx, a, "store.details", p, storeWaitMs)
}

func (a API) StoreUpdates(ctx context.Context, p StorePackages) (StoreUpdates, error) {
	return callWait[StoreUpdates](ctx, a, "store.updates", p, updatesWaitMs)
}

func (a API) StoreInstall(ctx context.Context, p StoreInstall) (InstallQueued, error) {
	return call[InstallQueued](ctx, a, "store.install", p)
}

func (a API) StoreCancel(ctx context.Context, p StoreInstallRef) (StoreInstallRef, error) {
	return call[StoreInstallRef](ctx, a, "store.cancel", p)
}

func (a API) StoreInstalls(ctx context.Context) (StoreInstalls, error) {
	return call[StoreInstalls](ctx, a, "store.installs", nil)
}
