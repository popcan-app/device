package proto

import "context"

type Route struct {
	ID    string `json:"id"`
	TCP   int    `json:"tcp"`
	UDP   int    `json:"udp,omitempty"`
	DNS   int    `json:"dns,omitempty"`
	Proxy string `json:"proxy,omitempty"`
}

type Mitm struct {
	TCP   int    `json:"tcp"`
	Ports []int  `json:"ports,omitempty"`
	QUIC  string `json:"quic,omitempty"`
}

type NetAvailable struct {
	Redirect bool `json:"redirect"`
	TProxy   bool `json:"tproxy"`
	IPv6     bool `json:"ipv6"`
	DNS      bool `json:"dns,omitempty"`
}

type NetHelper struct {
	Connected bool   `json:"connected"`
	Applied   bool   `json:"applied"`
	Error     string `json:"error,omitempty"`
}

type NetChoice struct {
	Route string `json:"route"`
	Mitm  bool   `json:"mitm"`
}

type NetApp struct {
	Package      string   `json:"package,omitempty"`
	SharedUserID string   `json:"sharedUserId,omitempty"`
	User         int      `json:"user,omitempty"`
	UID          *int     `json:"uid,omitempty"`
	Packages     []string `json:"packages,omitempty"`
	Route        string   `json:"route"`
	Mitm         bool     `json:"mitm"`
	DNS          bool     `json:"dns,omitempty"`
	Decrypt      string   `json:"decrypt,omitempty"`
	Decrypting   bool     `json:"decrypting,omitempty"`
	MitmUntil    int64    `json:"mitmUntil,omitempty"`
	WindowUntil  int64    `json:"windowUntil,omitempty"`
}

type NetDNS struct {
	Port int  `json:"port"`
	All  bool `json:"all"`
}

type NetDNSSet struct {
	Port Opt[int]  `json:"port,omitzero"`
	All  Opt[bool] `json:"all,omitzero"`
}

type MitmWindow struct {
	UID      int      `json:"uid"`
	Packages []string `json:"packages,omitempty"`
	Until    int64    `json:"until"`
}

type NetState struct {
	Available  NetAvailable `json:"available"`
	Helper     NetHelper    `json:"helper"`
	Routes     []Route      `json:"routes"`
	Mitm       *Mitm        `json:"mitm"`
	Default    NetChoice    `json:"default"`
	NewApps    string       `json:"newApps,omitempty"`
	DNS        *NetDNS      `json:"dns,omitempty"`
	Apps       []NetApp     `json:"apps"`
	Windows    []MitmWindow `json:"windows,omitempty"`
	Degraded   []string     `json:"degraded"`
	PrivateDNS *string      `json:"privateDns"`
}

type NetRoutesSet struct {
	Routes []Route   `json:"routes"`
	Mitm   Opt[Mitm] `json:"mitm,omitzero"`
}

type NetDefault struct {
	Route string `json:"route"`
	Mitm  bool   `json:"mitm,omitempty"`
}

type NetAppChoice struct {
	Package   string      `json:"package,omitempty"`
	User      int         `json:"user,omitempty"`
	UID       *int        `json:"uid,omitempty"`
	Route     Opt[string] `json:"route,omitzero"`
	Mitm      Opt[bool]   `json:"mitm,omitzero"`
	Decrypt   Opt[string] `json:"decrypt,omitzero"`
	MitmUntil Opt[int64]  `json:"mitmUntil,omitzero"`
	DNS       Opt[bool]   `json:"dns,omitzero"`
}

type NetAppsSet struct {
	Apps []NetAppChoice `json:"apps"`
}

type NetOwnerRequest struct {
	Proto   string `json:"proto"`
	Src     string `json:"src"`
	SrcPort int    `json:"srcPort"`
	Dst     string `json:"dst"`
	DstPort int    `json:"dstPort"`
}

type NetOwner struct {
	UID          int      `json:"uid"`
	Packages     []string `json:"packages"`
	SharedUserID string   `json:"sharedUserId,omitempty"`
	Route        string   `json:"route"`
	Mitm         bool     `json:"mitm"`
	DNS          bool     `json:"dns,omitempty"`
	Decrypt      string   `json:"decrypt,omitempty"`
	Decrypting   bool     `json:"decrypting,omitempty"`
	MitmUntil    int64    `json:"mitmUntil,omitempty"`
	WindowUntil  int64    `json:"windowUntil,omitempty"`
}

type AppUID struct {
	UID          int      `json:"uid"`
	Packages     []string `json:"packages"`
	SharedUserID string   `json:"sharedUserId,omitempty"`
}

type AppUIDs struct {
	UIDs []AppUID `json:"uids"`
}

type MitmWindowOpen struct {
	Packages   []string `json:"packages,omitempty"`
	User       int      `json:"user,omitempty"`
	UIDs       []int    `json:"uids,omitempty"`
	DurationMs int64    `json:"durationMs"`
}

type Isolation struct {
	Applied      bool     `json:"applied"`
	Error        string   `json:"error,omitempty"`
	Ports        []int    `json:"ports"`
	ExtraPorts   []int    `json:"extraPorts"`
	ExtraSubnets []string `json:"extraSubnets,omitempty"`
	Interfaces   []string `json:"interfaces"`
	Subnets      []string `json:"subnets"`
	DNS          []string `json:"dns"`
	Binds        bool     `json:"binds,omitempty"`
}

type IsolationSet struct {
	Ports   []int    `json:"ports"`
	Subnets []string `json:"subnets,omitempty"`
}

type CaCert struct {
	SHA256    string `json:"sha256"`
	Subject   string `json:"subject"`
	Issuer    string `json:"issuer"`
	NotBefore int64  `json:"notBefore"`
	NotAfter  int64  `json:"notAfter"`
	Hash      string `json:"hash"`
	Source    string `json:"source"`
}

type CaCerts struct {
	Certificates []CaCert `json:"certificates"`
}

type CaAdd struct {
	PEM string `json:"pem"`
}

type CaRemove struct {
	SHA256 string `json:"sha256"`
}

func (a API) NetState(ctx context.Context) (NetState, error) {
	return call[NetState](ctx, a, "net.state", nil)
}

func (a API) NetRoutesSet(ctx context.Context, p NetRoutesSet) (NetState, error) {
	return call[NetState](ctx, a, "net.routes.set", p)
}

func (a API) NetDefaultSet(ctx context.Context, p NetDefault) (NetState, error) {
	return call[NetState](ctx, a, "net.default.set", p)
}

func (a API) NetAppsSet(ctx context.Context, p NetAppsSet) (NetState, error) {
	return call[NetState](ctx, a, "net.apps.set", p)
}

func (a API) NetAppsClear(ctx context.Context) (NetState, error) {
	return call[NetState](ctx, a, "net.apps.clear", nil)
}

func (a API) NetReset(ctx context.Context) (NetState, error) {
	return call[NetState](ctx, a, "net.reset", nil)
}

func (a API) NetOwner(ctx context.Context, p NetOwnerRequest) (NetOwner, error) {
	return call[NetOwner](ctx, a, "net.owner", p)
}

func (a API) NetUids(ctx context.Context) (AppUIDs, error) {
	return call[AppUIDs](ctx, a, "net.uids", nil)
}

func (a API) NetMitmWindow(ctx context.Context, p MitmWindowOpen) (NetState, error) {
	return call[NetState](ctx, a, "net.mitm.window", p)
}

func (a API) NetDnsSet(ctx context.Context, p NetDNSSet) (NetState, error) {
	return call[NetState](ctx, a, "net.dns.set", p)
}

func (a API) NetIsolationState(ctx context.Context) (Isolation, error) {
	return call[Isolation](ctx, a, "net.isolation.state", nil)
}

func (a API) NetIsolationSet(ctx context.Context, p IsolationSet) (Isolation, error) {
	return call[Isolation](ctx, a, "net.isolation.set", p)
}

func (a API) CaList(ctx context.Context) (CaCerts, error) {
	return call[CaCerts](ctx, a, "ca.list", nil)
}

func (a API) CaAdd(ctx context.Context, p CaAdd) (CaCert, error) {
	return call[CaCert](ctx, a, "ca.add", p)
}

func (a API) CaRemove(ctx context.Context, p CaRemove) (CaCert, error) {
	return call[CaCert](ctx, a, "ca.remove", p)
}

type Clip struct {
	User      int      `json:"user,omitempty"`
	Empty     bool     `json:"empty"`
	MimeTypes []string `json:"mimeTypes,omitempty"`
	Label     string   `json:"label,omitempty"`
	Sensitive bool     `json:"sensitive,omitempty"`
	Text      string   `json:"text,omitempty"`
	HTML      string   `json:"html,omitempty"`
	URI       string   `json:"uri,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	Items     int      `json:"items,omitempty"`
	Source    string   `json:"source,omitempty"`
}

type ClipSet struct {
	User      int    `json:"user,omitempty"`
	Text      string `json:"text"`
	HTML      string `json:"html,omitempty"`
	Label     string `json:"label,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

type UserRef struct {
	User int `json:"user"`
}

func (a API) ClipboardGet(ctx context.Context) (Clip, error) {
	return call[Clip](ctx, a, "clipboard.get", nil)
}

func (a API) ClipboardGetFor(ctx context.Context, p UserRef) (Clip, error) {
	return call[Clip](ctx, a, "clipboard.get", p)
}

func (a API) ClipboardSet(ctx context.Context, p ClipSet) (Clip, error) {
	return call[Clip](ctx, a, "clipboard.set", p)
}

func (a API) ClipboardClear(ctx context.Context) (Clip, error) {
	return call[Clip](ctx, a, "clipboard.clear", nil)
}

func (a API) ClipboardClearFor(ctx context.Context, p UserRef) (Clip, error) {
	return call[Clip](ctx, a, "clipboard.clear", p)
}

type InstallRequest struct {
	Upload    string   `json:"upload,omitempty"`
	Uploads   []string `json:"uploads,omitempty"`
	Splits    string   `json:"splits,omitempty"`
	Replace   *bool    `json:"replace,omitempty"`
	Grant     *bool    `json:"grant,omitempty"`
	Downgrade bool     `json:"downgrade,omitempty"`
	Target    string   `json:"target,omitempty"`
}

type InstallQueued struct {
	ID     string `json:"id"`
	Queued int    `json:"queued"`
}

type PackagesInfo struct {
	Upload  string   `json:"upload,omitempty"`
	Uploads []string `json:"uploads,omitempty"`
	Splits  string   `json:"splits,omitempty"`
}

type SplitFile struct {
	Name    string `json:"name"`
	Split   string `json:"split,omitempty"`
	Feature bool   `json:"feature,omitempty"`
	Size    int64  `json:"size"`
	Reason  string `json:"reason,omitempty"`
}

type ObbFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type InstalledVersion struct {
	VersionCode    int64  `json:"versionCode"`
	VersionName    string `json:"versionName,omitempty"`
	SignatureMatch *bool  `json:"signatureMatch,omitempty"`
}

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PackageInfo struct {
	Format      string   `json:"format"`
	Package     string   `json:"package"`
	Label       string   `json:"label,omitempty"`
	VersionName string   `json:"versionName,omitempty"`
	VersionCode int64    `json:"versionCode"`
	MinSDK      int      `json:"minSdk,omitempty"`
	TargetSDK   int      `json:"targetSdk,omitempty"`
	ABIs        []string `json:"abis"`
	Permissions []string `json:"permissions,omitempty"`
	Bytes       int64    `json:"bytes"`
	Splits      struct {
		Chosen  []SplitFile `json:"chosen"`
		Skipped []SplitFile `json:"skipped"`
	} `json:"splits"`
	Obb           []ObbFile         `json:"obb"`
	Installed     *InstalledVersion `json:"installed,omitempty"`
	Problems      []Problem         `json:"problems"`
	Signers       []string          `json:"signers,omitempty"`
	SignerLineage []string          `json:"signerLineage,omitempty"`
}

type PackagesList struct {
	ThirdParty *bool `json:"thirdParty,omitempty"`
	AllUsers   bool  `json:"allUsers,omitempty"`
}

type InstalledPackage struct {
	Package       string   `json:"package"`
	VersionName   string   `json:"versionName,omitempty"`
	VersionCode   int64    `json:"versionCode"`
	Splits        []string `json:"splits"`
	Installer     string   `json:"installer,omitempty"`
	System        bool     `json:"system"`
	Enabled       bool     `json:"enabled"`
	FirstInstall  int64    `json:"firstInstall"`
	LastUpdate    int64    `json:"lastUpdate"`
	Users         []int    `json:"users,omitempty"`
	DisabledUsers []int    `json:"disabledUsers,omitempty"`
	Signers       []string `json:"signers,omitempty"`
	SignerLineage []string `json:"signerLineage,omitempty"`
}

type InstalledPackages struct {
	Packages []InstalledPackage `json:"packages"`
}

type Uninstall struct {
	Package  string `json:"package"`
	KeepData bool   `json:"keepData,omitempty"`
	User     int    `json:"user,omitempty"`
}

type Uninstalled struct {
	Package  string `json:"package"`
	KeptData bool   `json:"keptData"`
	User     int    `json:"user,omitempty"`
}

type UploadEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Size      int64  `json:"size"`
	Complete  bool   `json:"complete"`
	Busy      bool   `json:"busy"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

type UploadEntries struct {
	Uploads []UploadEntry `json:"uploads"`
}

type UploadRef struct {
	Upload string `json:"upload"`
}

type SystemPackage struct {
	ID            string `json:"id"`
	Package       string `json:"package"`
	State         string `json:"state"`
	VersionCode   int64  `json:"versionCode"`
	VersionName   string `json:"versionName,omitempty"`
	Label         string `json:"label,omitempty"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
	UpdatedOnData bool   `json:"updatedOnData,omitempty"`
	Privileged    bool   `json:"privileged,omitempty"`
}

type SystemPackages struct {
	Packages       []SystemPackage `json:"packages"`
	RebootRequired bool            `json:"rebootRequired"`
	Disabled       bool            `json:"disabled,omitempty"`
}

type SystemPackageRemoved struct {
	Package        string `json:"package"`
	State          string `json:"state"`
	RebootRequired bool   `json:"rebootRequired"`
}

func (a API) PackagesInstall(ctx context.Context, p InstallRequest) (InstallQueued, error) {
	return call[InstallQueued](ctx, a, "packages.install", p)
}

func (a API) PackagesInfo(ctx context.Context, p PackagesInfo) (PackageInfo, error) {
	return callWait[PackageInfo](ctx, a, "packages.info", p, 120000)
}

func (a API) PackagesList(ctx context.Context, p PackagesList) (InstalledPackages, error) {
	return call[InstalledPackages](ctx, a, "packages.list", p)
}

func (a API) PackagesUninstall(ctx context.Context, p Uninstall) (Uninstalled, error) {
	return callWait[Uninstalled](ctx, a, "packages.uninstall", p, 60000)
}

func (a API) PackagesUploads(ctx context.Context) (UploadEntries, error) {
	return call[UploadEntries](ctx, a, "packages.uploads", nil)
}

type DexoptState struct {
	Running   bool   `json:"running"`
	StartedAt int64  `json:"startedAt,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	Result    string `json:"result,omitempty"`
}

const (
	DexoptDone      = "done"
	DexoptCancelled = "cancelled"
	DexoptFailed    = "failed"
)

type DexoptStarted struct {
	Started bool `json:"started"`
	DexoptState
}

func (a API) PackagesDexopt(ctx context.Context) (DexoptStarted, error) {
	return call[DexoptStarted](ctx, a, "packages.dexopt", nil)
}

func (a API) PackagesDexoptState(ctx context.Context) (DexoptState, error) {
	return call[DexoptState](ctx, a, "packages.dexopt.state", nil)
}

func (a API) PackagesDexoptCancel(ctx context.Context) (DexoptState, error) {
	return call[DexoptState](ctx, a, "packages.dexopt.cancel", nil)
}

func (a API) PackagesDiscard(ctx context.Context, p UploadRef) (UploadRef, error) {
	return call[UploadRef](ctx, a, "packages.discard", p)
}

func (a API) PackagesSystemList(ctx context.Context) (SystemPackages, error) {
	return call[SystemPackages](ctx, a, "packages.system.list", nil)
}

func (a API) PackagesSystemRemove(ctx context.Context, p PackageRef) (SystemPackageRemoved, error) {
	return callWait[SystemPackageRemoved](ctx, a, "packages.system.remove", p, 60000)
}

type SignaturePackage struct {
	Package   string `json:"package"`
	Requested bool   `json:"requested,omitempty"`
	Declared  bool   `json:"declared,omitempty"`
	Granted   bool   `json:"granted,omitempty"`
	Chosen    bool   `json:"chosen"`
	Installed *bool  `json:"installed,omitempty"`
}

type SignatureState struct {
	Available       bool               `json:"available"`
	Enabled         bool               `json:"enabled"`
	Active          bool               `json:"active"`
	RestartRequired bool               `json:"restartRequired"`
	Packages        []SignaturePackage `json:"packages"`
}

type SignaturesSet struct {
	Enabled  bool     `json:"enabled"`
	Packages []string `json:"packages,omitempty"`
}

func (a API) SignaturesState(ctx context.Context) (SignatureState, error) {
	return call[SignatureState](ctx, a, "signatures.state", nil)
}

func (a API) SignaturesSet(ctx context.Context, p SignaturesSet) (SignatureState, error) {
	return call[SignatureState](ctx, a, "signatures.set", p)
}

func (a API) SignaturesGrant(ctx context.Context, p PackageRef) (SignatureState, error) {
	return call[SignatureState](ctx, a, "signatures.grant", p)
}

func (a API) SignaturesRevoke(ctx context.Context, p PackageRef) (SignatureState, error) {
	return call[SignatureState](ctx, a, "signatures.revoke", p)
}
