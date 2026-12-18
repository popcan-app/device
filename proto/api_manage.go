package proto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
)

const SystemApp = "app.popcan.device"

const (
	PermissionAllow   = "allow"
	PermissionUse     = "use"
	PermissionAsk     = "ask"
	PermissionDeny    = "deny"
	PermissionDefault = "default"

	OriginPopcan = "popcan"
	OriginOwner  = "owner"
	OriginApp    = "app"

	PolicyAll  = "all"
	PolicyOff  = "off"
	PolicyNone = "none"

	SpecialExactAlarm    = "exactAlarm"
	SpecialNoHibernation = "noHibernation"
	SpecialBattery       = "battery"

	BatteryUnrestricted = "unrestricted"
	BatteryOptimized    = "optimized"
	BatteryRestricted   = "restricted"
)

var PermissionGroups = []string{"contacts", "phone", "sms", "calendar", "camera", "mic", "location", "files", "notifications", "nearby", "activity", "sensors"}

var PermissionSpecials = []string{SpecialExactAlarm, SpecialNoHibernation, SpecialBattery}

type PermissionLevel struct {
	Group   string   `json:"group"`
	Level   string   `json:"level"`
	Levels  []string `json:"levels"`
	Fixed   bool     `json:"fixed,omitempty"`
	Origin  string   `json:"origin,omitempty"`
	Refused bool     `json:"refused,omitempty"`
}

type AppPermissions struct {
	Package      string            `json:"package"`
	User         int               `json:"user,omitempty"`
	Permissions  []PermissionLevel `json:"permissions"`
	NotRequested []string          `json:"notRequested"`
}

type AppPermissionSet struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Group   string `json:"group"`
	Level   string `json:"level"`
}

type AppEnabled struct {
	Package string `json:"package"`
	User    int    `json:"user,omitempty"`
	Enabled bool   `json:"enabled"`
}

type AppsSizes struct {
	Packages []string `json:"packages,omitempty"`
	User     int      `json:"user,omitempty"`
}

type AppSize struct {
	Package string `json:"package"`
	App     int64  `json:"app"`
	Data    int64  `json:"data"`
	Cache   int64  `json:"cache"`
}

type AppSizes struct {
	Sizes []AppSize `json:"sizes"`
	User  int       `json:"user,omitempty"`
}

type AppAccess struct {
	Package                 string   `json:"package"`
	User                    int      `json:"user,omitempty"`
	Battery                 string   `json:"battery"`
	BackgroundData          bool     `json:"backgroundData"`
	Overlay                 bool     `json:"overlay"`
	InstallUnknown          bool     `json:"installUnknown"`
	OpenLinks               bool     `json:"openLinks"`
	VerifiedDomains         []string `json:"verifiedDomains"`
	OverlayRequested        bool     `json:"overlayRequested"`
	InstallUnknownRequested bool     `json:"installUnknownRequested"`
	ExactAlarm              bool     `json:"exactAlarm"`
	ExactAlarmRequested     bool     `json:"exactAlarmRequested"`
	Hibernation             bool     `json:"hibernation"`
	FullScreen              bool     `json:"fullScreen"`
	FullScreenRequested     bool     `json:"fullScreenRequested"`
	AllFiles                bool     `json:"allFiles"`
	AllFilesRequested       bool     `json:"allFilesRequested"`
	Links                   bool     `json:"links"`
	Domains                 []string `json:"domains"`
	SelectedDomains         []string `json:"selectedDomains"`
	TakenDomains            []string `json:"takenDomains"`
}

type AppAccessSet struct {
	Package        string `json:"package"`
	User           int    `json:"user,omitempty"`
	Battery        string `json:"battery,omitempty"`
	BackgroundData *bool  `json:"backgroundData,omitempty"`
	Overlay        *bool  `json:"overlay,omitempty"`
	InstallUnknown *bool  `json:"installUnknown,omitempty"`
	OpenLinks      *bool  `json:"openLinks,omitempty"`
	ExactAlarm     *bool  `json:"exactAlarm,omitempty"`
	Hibernation    *bool  `json:"hibernation,omitempty"`
	FullScreen     *bool  `json:"fullScreen,omitempty"`
	AllFiles       *bool  `json:"allFiles,omitempty"`
	Links          *bool  `json:"links,omitempty"`
}

type PermissionPolicy struct {
	Version  string                       `json:"version"`
	Mode     string                       `json:"mode"`
	Special  []string                     `json:"special"`
	Exclude  []string                     `json:"exclude"`
	Apps     map[string]map[string]string `json:"apps"`
	Access   map[string]AccessChoice      `json:"access"`
	Users    map[int]UserChoices          `json:"users"`
	LastPass *PolicyPass                  `json:"lastPass,omitempty"`
}

type UserChoices struct {
	Apps   map[string]map[string]string `json:"apps"`
	Access map[string]AccessChoice      `json:"access"`
}

type AccessChoice struct {
	ExactAlarm  *bool  `json:"exactAlarm,omitempty"`
	Hibernation *bool  `json:"hibernation,omitempty"`
	FullScreen  *bool  `json:"fullScreen,omitempty"`
	AllFiles    *bool  `json:"allFiles,omitempty"`
	Battery     string `json:"battery,omitempty"`
}

type PolicyPass struct {
	Version string   `json:"version"`
	At      int64    `json:"at"`
	Changed []string `json:"changed"`
}

type PermissionChoice struct {
	Group string `json:"group"`
	Level string `json:"level"`
}

type PermissionSkip struct {
	Permission string `json:"permission"`
	Reason     string `json:"reason"`
}

type PermissionsReconciled struct {
	Package string             `json:"package"`
	User    int                `json:"user,omitempty"`
	Granted []string           `json:"granted"`
	Special []string           `json:"special"`
	Applied []PermissionChoice `json:"applied"`
	Skipped []PermissionSkip   `json:"skipped"`
}

type ExportFile struct {
	Name  string `json:"name"`
	Split string `json:"split,omitempty"`
	Size  int64  `json:"size"`
}

type PackageExport struct {
	Package       string       `json:"package"`
	VersionCode   int64        `json:"versionCode"`
	VersionName   string       `json:"versionName,omitempty"`
	Signers       []string     `json:"signers"`
	SignerLineage []string     `json:"signerLineage,omitempty"`
	Files         []ExportFile `json:"files"`
	Bytes         int64        `json:"bytes"`
}

type ImeSuppress struct {
	On bool `json:"on"`
}

type ImeSuppressed struct {
	Suppressed bool `json:"suppressed"`
}

type DeviceStorage struct {
	DataBytes int64 `json:"dataBytes"`
	DataTotal int64 `json:"dataTotal"`
	DataFree  int64 `json:"dataFree"`
}

func (a API) AppsPermissions(ctx context.Context, p PackageRef) (AppPermissions, error) {
	return call[AppPermissions](ctx, a, "apps.permissions", p)
}

func (a API) AppsPermissionsSet(ctx context.Context, p AppPermissionSet) (AppPermissions, error) {
	return call[AppPermissions](ctx, a, "apps.permissions.set", p)
}

func (a API) PermissionsPolicyGet(ctx context.Context) (PermissionPolicy, error) {
	return call[PermissionPolicy](ctx, a, "permissions.policy.get", Empty{})
}

func (a API) PermissionsPolicySet(ctx context.Context, p PermissionPolicy) (PermissionPolicy, error) {
	return call[PermissionPolicy](ctx, a, "permissions.policy.set", p)
}

func (a API) AppsEnabledSet(ctx context.Context, p AppEnabled) (AppEnabled, error) {
	return call[AppEnabled](ctx, a, "apps.enabled.set", p)
}

func (a API) AppsSizes(ctx context.Context, p AppsSizes) (AppSizes, error) {
	return callWait[AppSizes](ctx, a, "apps.sizes", p, 120000)
}

func (a API) AppsAccess(ctx context.Context, p PackageRef) (AppAccess, error) {
	return call[AppAccess](ctx, a, "apps.access", p)
}

func (a API) AppsAccessSet(ctx context.Context, p AppAccessSet) (AppAccess, error) {
	return call[AppAccess](ctx, a, "apps.access.set", p)
}

func (a API) PackagesExport(ctx context.Context, p PackageRef) (PackageExport, error) {
	return call[PackageExport](ctx, a, "packages.export", p)
}

func (a API) ImeSuppress(ctx context.Context, p ImeSuppress) (ImeSuppressed, error) {
	return call[ImeSuppressed](ctx, a, "ime.suppress", p)
}

func (a API) DeviceStorage(ctx context.Context) (DeviceStorage, error) {
	return call[DeviceStorage](ctx, a, "device.storage", nil)
}

const maxExportFiles = 512

type PackageExportStream struct {
	Header PackageExport
	s      *sideConn
	next   int
	cur    *io.LimitedReader
	sum    hash.Hash
	sums   []string
	err    error
}

func validExportName(n string) bool {
	if n == "" || len(n) > 256 {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func ExportPackage(ctx context.Context, d Dialer, p PackageRef) (*PackageExportStream, error) {
	if p.Package == "" || len(p.Package) > 256 {
		return nil, ErrInvalid
	}
	e := &PackageExportStream{}
	s, err := openSide(ctx, d, SocketPackages, struct {
		Op      string `json:"op"`
		Package string `json:"package"`
		User    int    `json:"user,omitempty"`
	}{"export", p.Package, p.User}, &e.Header)
	if err != nil {
		return nil, err
	}
	e.s = s
	var total int64
	ok := len(e.Header.Files) > 0 && len(e.Header.Files) <= maxExportFiles
	for _, f := range e.Header.Files {
		ok = ok && validExportName(f.Name) && f.Size >= 0 && f.Size <= MaxUploadSize
		total += f.Size
	}
	if !ok || total != e.Header.Bytes {
		_ = s.Close()
		return nil, ErrProtocol
	}
	return e, nil
}

func (e *PackageExportStream) finish() error {
	if e.cur == nil {
		return nil
	}
	if _, err := io.Copy(e.sum, e.cur); err != nil || e.cur.N != 0 {
		return ErrClosed
	}
	e.sums = append(e.sums, hex.EncodeToString(e.sum.Sum(nil)))
	e.cur = nil
	return nil
}

func (e *PackageExportStream) Next() (ExportFile, io.Reader, error) {
	if e.err != nil {
		return ExportFile{}, nil, e.err
	}
	if e.err = e.finish(); e.err != nil {
		return ExportFile{}, nil, e.err
	}
	if e.next == len(e.Header.Files) {
		var t struct {
			SHA256 []string `json:"sha256"`
		}
		if err := e.s.readReply(context.Background(), &t); err != nil {
			e.err = err
			return ExportFile{}, nil, err
		}
		if len(t.SHA256) != len(e.sums) {
			e.err = ErrProtocol
			return ExportFile{}, nil, e.err
		}
		for i := range t.SHA256 {
			if t.SHA256[i] != e.sums[i] {
				e.err = ErrProtocol
				return ExportFile{}, nil, e.err
			}
		}
		e.err = io.EOF
		return ExportFile{}, nil, io.EOF
	}
	f := e.Header.Files[e.next]
	e.next++
	e.sum = sha256.New()
	e.cur = &io.LimitedReader{R: e.s, N: f.Size}
	return f, io.TeeReader(e.cur, e.sum), nil
}

func (e *PackageExportStream) Close() error { return e.s.Close() }

func (c *Client) ExportPackage(ctx context.Context, p PackageRef) (*PackageExportStream, error) {
	return ExportPackage(ctx, c.d, p)
}
