package proto

import (
	"context"
	"encoding/json"
)

const (
	WebHTMLClean = "html-clean"
	WebMarkdown  = "markdown"
	WebText      = "text"
	WebLinks     = "links"
	WebImages    = "images"
)

type WebPage struct {
	Page     string `json:"page"`
	Kind     string `json:"kind"`
	Browser  string `json:"browser"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Package  string `json:"package,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Display  *int   `json:"display,omitempty"`
	Displays []int  `json:"displays,omitempty"`
	WindowID int64  `json:"windowId,omitempty"`
	Slot     string `json:"slot,omitempty"`
	Attached *bool  `json:"attached,omitempty"`
	Visible  *bool  `json:"visible,omitempty"`
}

type WebPagesRequest struct {
	Display *int `json:"display,omitempty"`
}

type WebPages struct {
	Pages       []WebPage `json:"pages"`
	Unreachable []string  `json:"unreachable"`
	WebViews    string    `json:"webviews"`
}

type WebLink struct {
	URL     string `json:"url"`
	Text    string `json:"text"`
	Title   string `json:"title,omitempty"`
	Rel     string `json:"rel,omitempty"`
	Visible bool   `json:"visible"`
	Frame   string `json:"frame,omitempty"`
}

type WebImage struct {
	URL     string `json:"url,omitempty"`
	Inline  bool   `json:"inline,omitempty"`
	Alt     string `json:"alt"`
	Title   string `json:"title,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Visible bool   `json:"visible"`
	Frame   string `json:"frame,omitempty"`
}

type WebSnapshotRequest struct {
	Page      string `json:"page"`
	Format    string `json:"format,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	Main      *bool  `json:"main,omitempty"`
	Max       int    `json:"max,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebSnapshot struct {
	Page      string     `json:"page"`
	URL       string     `json:"url"`
	Title     string     `json:"title"`
	Format    string     `json:"format"`
	Content   string     `json:"content,omitempty"`
	Bytes     int        `json:"bytes,omitempty"`
	Truncated bool       `json:"truncated"`
	Links     []WebLink  `json:"links,omitempty"`
	Images    []WebImage `json:"images,omitempty"`
}

type WebHTMLRequest struct {
	Page      string `json:"page"`
	Clean     *bool  `json:"clean,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type DomNode struct {
	Tag      string            `json:"tag,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Text     string            `json:"text,omitempty"`
	Value    *string           `json:"value,omitempty"`
	Checked  bool              `json:"checked,omitempty"`
	Box      []int             `json:"box,omitempty"`
	Hidden   bool              `json:"hidden,omitempty"`
	Frame    string            `json:"frame,omitempty"`
	Children []*DomNode        `json:"children,omitempty"`
}

type WebDOMRequest struct {
	Page      string `json:"page"`
	MaxNodes  int    `json:"maxNodes,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebDOM struct {
	Page      string   `json:"page"`
	URL       string   `json:"url"`
	Title     string   `json:"title"`
	Root      *DomNode `json:"root"`
	Nodes     int      `json:"nodes"`
	Truncated bool     `json:"truncated"`
}

type FieldOption struct {
	Value    string `json:"value"`
	Text     string `json:"text"`
	Selected bool   `json:"selected,omitempty"`
}

type FormField struct {
	Tag          string        `json:"tag"`
	Type         string        `json:"type,omitempty"`
	Name         string        `json:"name,omitempty"`
	ID           string        `json:"id,omitempty"`
	Label        string        `json:"label,omitempty"`
	Placeholder  string        `json:"placeholder,omitempty"`
	Value        *string       `json:"value,omitempty"`
	ValueOmitted bool          `json:"valueOmitted,omitempty"`
	Checked      *bool         `json:"checked,omitempty"`
	Required     bool          `json:"required,omitempty"`
	Disabled     bool          `json:"disabled,omitempty"`
	ReadOnly     bool          `json:"readOnly,omitempty"`
	Multiple     bool          `json:"multiple,omitempty"`
	Autocomplete string        `json:"autocomplete,omitempty"`
	Options      []FieldOption `json:"options,omitempty"`
	Visible      bool          `json:"visible"`
}

type WebForm struct {
	Action     string      `json:"action,omitempty"`
	Method     string      `json:"method,omitempty"`
	Name       string      `json:"name,omitempty"`
	ID         string      `json:"id,omitempty"`
	Standalone bool        `json:"standalone,omitempty"`
	Frame      string      `json:"frame,omitempty"`
	Fields     []FormField `json:"fields"`
}

type WebFormsRequest struct {
	Page      string `json:"page"`
	Max       int    `json:"max,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebForms struct {
	Page      string    `json:"page"`
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Forms     []WebForm `json:"forms"`
	Truncated bool      `json:"truncated"`
}

type WebNavigate struct {
	Page      string `json:"page"`
	URL       string `json:"url"`
	Wait      *bool  `json:"wait,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebNavigated struct {
	Page   string `json:"page"`
	URL    string `json:"url"`
	Loaded bool   `json:"loaded"`
}

type WebSite struct {
	Page      string `json:"page,omitempty"`
	Site      string `json:"site,omitempty"`
	Browser   string `json:"browser,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type WebCookiesRequest struct {
	WebSite
	Values *bool  `json:"values,omitempty"`
	Name   string `json:"name,omitempty"`
}

type Cookie struct {
	Name        string  `json:"name"`
	Value       *string `json:"value,omitempty"`
	Domain      string  `json:"domain"`
	Path        string  `json:"path"`
	Expires     int64   `json:"expires,omitempty"`
	Session     bool    `json:"session"`
	HTTPOnly    bool    `json:"httpOnly"`
	Secure      bool    `json:"secure"`
	SameSite    string  `json:"sameSite,omitempty"`
	Size        int     `json:"size"`
	Partitioned bool    `json:"partitioned,omitempty"`
}

type WebCookies struct {
	Origin    string   `json:"origin"`
	Cookies   []Cookie `json:"cookies"`
	Truncated bool     `json:"truncated"`
}

type WebCookiesCleared struct {
	Origin  string `json:"origin"`
	Deleted int    `json:"deleted"`
}

type WebStorageRequest struct {
	WebSite
	ValueMax int `json:"valueMax,omitempty"`
}

type StorageItem struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Truncated bool   `json:"truncated,omitempty"`
}

type IndexedDB struct {
	Name    string   `json:"name"`
	Version float64  `json:"version"`
	Stores  []string `json:"stores"`
}

type StorageUsage struct {
	Bytes  int64            `json:"bytes"`
	Quota  int64            `json:"quota"`
	ByType map[string]int64 `json:"byType"`
}

type WebStorage struct {
	Origin         string        `json:"origin"`
	LocalStorage   []StorageItem `json:"localStorage"`
	SessionStorage []StorageItem `json:"sessionStorage,omitempty"`
	IndexedDB      []IndexedDB   `json:"indexedDB"`
	CacheStorage   []string      `json:"cacheStorage"`
	Usage          *StorageUsage `json:"usage,omitempty"`
	Truncated      bool          `json:"truncated"`
}

type WebStorageClear struct {
	WebSite
	Types []string `json:"types,omitempty"`
}

type WebStorageCleared struct {
	Origin  string   `json:"origin"`
	Cleared []string `json:"cleared"`
}

type WebEval struct {
	Page       string `json:"page"`
	Expression string `json:"expression"`
	Caller     string `json:"caller"`
	MaxBytes   int    `json:"maxBytes,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"`
}

type EvalException struct {
	Text   string `json:"text"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type WebEvalResult struct {
	Page        string          `json:"page"`
	URL         string          `json:"url"`
	Type        string          `json:"type"`
	Subtype     string          `json:"subtype,omitempty"`
	Value       json.RawMessage `json:"value,omitempty"`
	Description string          `json:"description,omitempty"`
	Exception   *EvalException  `json:"exception,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
	ValueBytes  int             `json:"valueBytes,omitempty"`
}

type WebEvalEnable struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
	Caller  string `json:"caller,omitempty"`
}

type EvalState struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
	Caller  string `json:"caller,omitempty"`
	Since   int64  `json:"since,omitempty"`
}

type WebEvaluated struct {
	Page      string `json:"page"`
	Caller    string `json:"caller"`
	Length    int    `json:"length"`
	SHA256    string `json:"sha256"`
	At        int64  `json:"at"`
	URL       string `json:"url,omitempty"`
	Origin    string `json:"origin,omitempty"`
	OK        bool   `json:"ok"`
	Exception bool   `json:"exception,omitempty"`
	Error     string `json:"error,omitempty"`
}

func webWait(ms int) int { return timeoutOr(ms, 10000) }

func (a API) WebPages(ctx context.Context, p WebPagesRequest) (WebPages, error) {
	return callWait[WebPages](ctx, a, "web.pages", p, 15000)
}

func (a API) WebSnapshot(ctx context.Context, p WebSnapshotRequest) (WebSnapshot, error) {
	return callWait[WebSnapshot](ctx, a, "web.snapshot", p, webWait(p.TimeoutMs))
}

func (a API) WebHtml(ctx context.Context, p WebHTMLRequest) (WebSnapshot, error) {
	return callWait[WebSnapshot](ctx, a, "web.html", p, webWait(p.TimeoutMs))
}

func (a API) webFormat(ctx context.Context, method string, p WebSnapshotRequest) (WebSnapshot, error) {
	p.Format = ""
	return callWait[WebSnapshot](ctx, a, method, p, webWait(p.TimeoutMs))
}

func (a API) WebMarkdown(ctx context.Context, p WebSnapshotRequest) (WebSnapshot, error) {
	return a.webFormat(ctx, "web.markdown", p)
}

func (a API) WebText(ctx context.Context, p WebSnapshotRequest) (WebSnapshot, error) {
	return a.webFormat(ctx, "web.text", p)
}

func (a API) WebLinks(ctx context.Context, p WebSnapshotRequest) (WebSnapshot, error) {
	return a.webFormat(ctx, "web.links", p)
}

func (a API) WebImages(ctx context.Context, p WebSnapshotRequest) (WebSnapshot, error) {
	return a.webFormat(ctx, "web.images", p)
}

func (a API) WebDom(ctx context.Context, p WebDOMRequest) (WebDOM, error) {
	return callWait[WebDOM](ctx, a, "web.dom", p, webWait(p.TimeoutMs))
}

func (a API) WebForms(ctx context.Context, p WebFormsRequest) (WebForms, error) {
	return callWait[WebForms](ctx, a, "web.forms", p, webWait(p.TimeoutMs))
}

func (a API) WebNavigate(ctx context.Context, p WebNavigate) (WebNavigated, error) {
	return callWait[WebNavigated](ctx, a, "web.navigate", p, webWait(p.TimeoutMs))
}

func (a API) WebCookies(ctx context.Context, p WebCookiesRequest) (WebCookies, error) {
	return callWait[WebCookies](ctx, a, "web.cookies", p, webWait(p.TimeoutMs))
}

func (a API) WebCookiesClear(ctx context.Context, p WebCookiesRequest) (WebCookiesCleared, error) {
	return callWait[WebCookiesCleared](ctx, a, "web.cookies.clear", p, webWait(p.TimeoutMs))
}

func (a API) WebStorage(ctx context.Context, p WebStorageRequest) (WebStorage, error) {
	return callWait[WebStorage](ctx, a, "web.storage", p, webWait(p.TimeoutMs))
}

func (a API) WebStorageClear(ctx context.Context, p WebStorageClear) (WebStorageCleared, error) {
	return callWait[WebStorageCleared](ctx, a, "web.storage.clear", p, webWait(p.TimeoutMs))
}

func (a API) WebEval(ctx context.Context, p WebEval) (WebEvalResult, error) {
	return callWait[WebEvalResult](ctx, a, "web.eval", p, webWait(p.TimeoutMs))
}

func (a API) WebEvalEnable(ctx context.Context, p WebEvalEnable) (EvalState, error) {
	return call[EvalState](ctx, a, "web.eval.enable", p)
}

func (a API) WebEvalState(ctx context.Context) (EvalState, error) {
	return call[EvalState](ctx, a, "web.eval.state", nil)
}
