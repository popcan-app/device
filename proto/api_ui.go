package proto

import "context"

type Node struct {
	Ref           string `json:"ref,omitempty"`
	NodeID        string `json:"nodeId,omitempty"`
	Role          string `json:"role"`
	Class         string `json:"class,omitempty"`
	Name          string `json:"name,omitempty"`
	Text          string `json:"text,omitempty"`
	Desc          string `json:"desc,omitempty"`
	Hint          string `json:"hint,omitempty"`
	ID            string `json:"id,omitempty"`
	Package       string `json:"package,omitempty"`
	Display       *int   `json:"display,omitempty"`
	Bounds        [4]int `json:"bounds"`
	Clickable     bool   `json:"clickable,omitempty"`
	LongClickable bool   `json:"longClickable,omitempty"`
	Checked       *bool  `json:"checked,omitempty"`
	Enabled       *bool  `json:"enabled,omitempty"`
	Focused       bool   `json:"focused,omitempty"`
	Selected      bool   `json:"selected,omitempty"`
	Scrollable    bool   `json:"scrollable,omitempty"`
	Editable      bool   `json:"editable,omitempty"`
	Password      bool   `json:"password,omitempty"`
	Sensitive     bool   `json:"sensitive,omitempty"`
	Visible       *bool  `json:"visible,omitempty"`
	Children      []Node `json:"children,omitempty"`
	NodeSemantics
}

type NodeSemantics struct {
	WindowID                *int              `json:"windowId,omitempty"`
	Parent                  string            `json:"parent,omitempty"`
	ChildIDs                []string          `json:"childIds,omitempty"`
	TextLength              *int              `json:"textLength,omitempty"`
	Actions                 []string          `json:"actions,omitempty"`
	ActionLabels            map[string]string `json:"actionLabels,omitempty"`
	CustomActions           []CustomAction    `json:"customActions,omitempty"`
	StateDescription        string            `json:"stateDescription,omitempty"`
	SupplementalDescription string            `json:"supplementalDescription,omitempty"`
	Tooltip                 string            `json:"tooltip,omitempty"`
	ContainerTitle          string            `json:"containerTitle,omitempty"`
	Heading                 bool              `json:"heading,omitempty"`
	PaneTitle               string            `json:"paneTitle,omitempty"`
	Invalid                 bool              `json:"invalid,omitempty"`
	Error                   string            `json:"error,omitempty"`
	LiveRegion              string            `json:"liveRegion,omitempty"`
	InputType               string            `json:"inputType,omitempty"`
	MultiLine               bool              `json:"multiLine,omitempty"`
	Required                bool              `json:"required,omitempty"`
	Expanded                *bool             `json:"expanded,omitempty"`
	CheckedState            string            `json:"checkedState,omitempty"`
	AccessibilityFocused    bool              `json:"accessibilityFocused,omitempty"`
	Important               *bool             `json:"important,omitempty"`
	Selection               *[2]int           `json:"selection,omitempty"`
	Range                   *Range            `json:"range,omitempty"`
	Collection              *Collection       `json:"collection,omitempty"`
	CollectionItem          *CollectionItem   `json:"collectionItem,omitempty"`
	LabeledBy               []string          `json:"labeledBy,omitempty"`
	TraversalBefore         string            `json:"traversalBefore,omitempty"`
	TraversalAfter          string            `json:"traversalAfter,omitempty"`
}

type CustomAction struct {
	ID    int    `json:"id"`
	Label string `json:"label,omitempty"`
}

type Range struct {
	Type    string   `json:"type"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Current *float64 `json:"current,omitempty"`
}

type Collection struct {
	Rows          int    `json:"rows"`
	Columns       int    `json:"columns"`
	SelectionMode string `json:"selectionMode"`
	Hierarchical  bool   `json:"hierarchical,omitempty"`
	ItemCount     *int   `json:"itemCount,omitempty"`
}

type CollectionItem struct {
	Row         int    `json:"row"`
	RowSpan     int    `json:"rowSpan"`
	Column      int    `json:"column"`
	ColumnSpan  int    `json:"columnSpan"`
	Heading     bool   `json:"heading,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
	RowTitle    string `json:"rowTitle,omitempty"`
	ColumnTitle string `json:"columnTitle,omitempty"`
}

type Window struct {
	WindowID int    `json:"windowId"`
	Display  int    `json:"display"`
	Type     string `json:"type"`
	Layer    int    `json:"layer"`
	Bounds   [4]int `json:"bounds"`
	Title    string `json:"title,omitempty"`
	Package  string `json:"package,omitempty"`
	Focused  bool   `json:"focused,omitempty"`
	Active   bool   `json:"active,omitempty"`
	Nodes    []Node `json:"nodes"`
}

type UITree struct {
	Display *int `json:"display,omitempty"`
	Compact bool `json:"compact,omitempty"`
	// Brief leaves NodeID and NodeSemantics out of every node.
	Brief bool `json:"brief,omitempty"`
}

type Tree struct {
	Windows   []Window `json:"windows"`
	Truncated bool     `json:"truncated"`
	Moving    bool     `json:"moving,omitempty"`
}

type Selector struct {
	Role        string    `json:"role,omitempty"`
	Name        string    `json:"name,omitempty"`
	Text        string    `json:"text,omitempty"`
	Desc        string    `json:"desc,omitempty"`
	ID          string    `json:"id,omitempty"`
	Class       string    `json:"class,omitempty"`
	Package     string    `json:"package,omitempty"`
	Clickable   *bool     `json:"clickable,omitempty"`
	Checked     *bool     `json:"checked,omitempty"`
	Editable    *bool     `json:"editable,omitempty"`
	Display     *int      `json:"display,omitempty"`
	Index       *int      `json:"index,omitempty"`
	Exact       bool      `json:"exact,omitempty"`
	VisibleOnly *bool     `json:"visibleOnly,omitempty"`
	Has         *Selector `json:"has,omitempty"`
	Inside      *Selector `json:"inside,omitempty"`
	Near        *Selector `json:"near,omitempty"`
	Above       *Selector `json:"above,omitempty"`
	Below       *Selector `json:"below,omitempty"`
	LeftOf      *Selector `json:"leftOf,omitempty"`
	RightOf     *Selector `json:"rightOf,omitempty"`
	MaxDistance int       `json:"maxDistance,omitempty"`
}

func (s *Selector) Validate() error { return s.validate(0) }

func (s *Selector) validate(depth int) error {
	if s == nil {
		return nil
	}
	if depth > 3 {
		return ErrInvalid
	}
	positional := 0
	for _, p := range []*Selector{s.Near, s.Above, s.Below, s.LeftOf, s.RightOf} {
		if p != nil {
			positional++
		}
	}
	if positional > 1 {
		return ErrInvalid
	}
	for _, n := range []*Selector{s.Has, s.Inside, s.Near, s.Above, s.Below, s.LeftOf, s.RightOf} {
		if err := n.validate(depth + 1); err != nil {
			return err
		}
	}
	return nil
}

type UIFind struct {
	Selector
	Limit int `json:"limit,omitempty"`
}

type Matches struct {
	Matches []Node `json:"matches"`
	Moving  bool   `json:"moving,omitempty"`
}

type UIAct struct {
	Selector
	Ref             string   `json:"ref,omitempty"`
	NodeID          string   `json:"nodeId,omitempty"`
	Action          string   `json:"action,omitempty"`
	Value           string   `json:"value,omitempty"`
	Progress        *float64 `json:"progress,omitempty"`
	Start           *int     `json:"start,omitempty"`
	End             *int     `json:"end,omitempty"`
	Granularity     string   `json:"granularity,omitempty"`
	ExtendSelection bool     `json:"extendSelection,omitempty"`
	CustomID        *int     `json:"customId,omitempty"`
	TimeoutMs       int      `json:"timeoutMs,omitempty"`
}

type UIActed struct {
	Ref    string `json:"ref,omitempty"`
	NodeID string `json:"nodeId,omitempty"`
	Via    string `json:"via"`
}

type UIWait struct {
	Selector
	Gone      bool `json:"gone,omitempty"`
	TimeoutMs int  `json:"timeoutMs,omitempty"`
}

type UIWaited struct {
	Match  *Node `json:"match,omitempty"`
	Moving bool  `json:"moving,omitempty"`
}

type UIScrollTo struct {
	Selector
	Container  string `json:"container,omitempty"`
	MaxScrolls int    `json:"maxScrolls,omitempty"`
}

type UIScrolled struct {
	Match   Node `json:"match"`
	Scrolls int  `json:"scrolls"`
	Moving  bool `json:"moving,omitempty"`
}

type UIWatch struct {
	On      *bool `json:"on,omitempty"`
	Display *int  `json:"display,omitempty"`
}

type UIWatching struct {
	Watching bool  `json:"watching"`
	Displays []int `json:"displays,omitempty"`
	LeaseMs  int   `json:"leaseMs,omitempty"`
}

type UICapture struct {
	Selector
	Ref       string `json:"ref,omitempty"`
	NodeID    string `json:"nodeId,omitempty"`
	Pad       int    `json:"pad,omitempty"`
	MaxSize   int    `json:"maxSize,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type UICaptured struct {
	Ref     string `json:"ref,omitempty"`
	Display int    `json:"display"`
	Bounds  [4]int `json:"bounds"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	PNG     []byte `json:"png"`
}

type UISubscribe struct {
	Display    int   `json:"display"`
	On         *bool `json:"on,omitempty"`
	Renew      bool  `json:"renew,omitempty"`
	ThrottleMs int   `json:"throttleMs,omitempty"`
}

type UISubscribed struct {
	Displays   []int    `json:"displays"`
	ThrottleMs int      `json:"throttleMs,omitempty"`
	LeaseMs    int      `json:"leaseMs,omitempty"`
	Paused     *UIPause `json:"paused,omitempty"`
}

const UILeaseMs = 30000

type UIPause struct {
	Reason  string `json:"reason"`
	Package string `json:"package,omitempty"`
}

type UISnapshot struct {
	Display   int      `json:"display"`
	Seq       int64    `json:"seq"`
	Windows   []Window `json:"windows"`
	Nodes     []Node   `json:"nodes"`
	Truncated bool     `json:"truncated"`
	Paused    *UIPause `json:"paused,omitempty"`
}

type UIDelta struct {
	Display   int      `json:"display"`
	Seq       int64    `json:"seq"`
	Windows   []Window `json:"windows,omitempty"`
	Added     []Node   `json:"added"`
	Removed   []string `json:"removed"`
	Changed   []Node   `json:"changed"`
	Truncated bool     `json:"truncated"`
}

type UIAnnounce struct {
	Display    int    `json:"display"`
	Kind       string `json:"kind"`
	Politeness string `json:"politeness"`
	Text       string `json:"text"`
	WindowID   *int   `json:"windowId,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	Package    string `json:"package,omitempty"`
}

type UIFocus struct {
	Display  int    `json:"display"`
	Kind     string `json:"kind"`
	WindowID int    `json:"windowId"`
	NodeID   string `json:"nodeId"`
	Node     Node   `json:"node"`
}

type UIScrollEvent struct {
	Display   int    `json:"display"`
	WindowID  int    `json:"windowId"`
	NodeID    string `json:"nodeId"`
	ScrollX   int    `json:"scrollX"`
	ScrollY   int    `json:"scrollY"`
	DeltaX    int    `json:"deltaX"`
	DeltaY    int    `json:"deltaY"`
	ItemCount *int   `json:"itemCount,omitempty"`
	From      *int   `json:"from,omitempty"`
	To        *int   `json:"to,omitempty"`
}

type UIPaneTitle struct {
	Display  int    `json:"display"`
	WindowID int    `json:"windowId"`
	NodeID   string `json:"nodeId,omitempty"`
	Change   string `json:"change"`
	Title    string `json:"title"`
	Package  string `json:"package,omitempty"`
}

type UIGlobal struct {
	Action  string `json:"action"`
	Display *int   `json:"display,omitempty"`
}

type UIGlobalDone struct {
	Via string `json:"via"`
}

// The three answers to who may read the screen (feature readingModes).
const (
	ReadingHidden  = "hidden"
	ReadingVisible = "visible"
	ReadingOff     = "off"
)

type A11yMode struct {
	Mode            string   `json:"mode"`
	ExcludePackages []string `json:"excludePackages"`
	Bridge          bool     `json:"bridge"`
	Service         bool     `json:"service"`
	Reason          string   `json:"reason,omitempty"`
	Package         string   `json:"package,omitempty"`
}

type A11yConfig struct {
	Mode            string    `json:"mode,omitempty"`
	ExcludePackages *[]string `json:"excludePackages,omitempty"`
}

type Text struct {
	Text string `json:"text"`
}

func timeoutOr(ms, def int) int {
	if ms <= 0 {
		return def
	}
	return ms
}

func (a API) UiTree(ctx context.Context, p UITree) (Tree, error) {
	return call[Tree](ctx, a, "ui.tree", p)
}

func (a API) UiFind(ctx context.Context, p UIFind) (Matches, error) {
	if err := p.Validate(); err != nil {
		return Matches{}, err
	}
	return call[Matches](ctx, a, "ui.find", p)
}

func (a API) UiAct(ctx context.Context, p UIAct) (UIActed, error) {
	if err := p.Validate(); err != nil {
		return UIActed{}, err
	}
	return callWait[UIActed](ctx, a, "ui.act", p, timeoutOr(p.TimeoutMs, 5000))
}

func (a API) UiWait(ctx context.Context, p UIWait) (UIWaited, error) {
	if err := p.Validate(); err != nil {
		return UIWaited{}, err
	}
	return callWait[UIWaited](ctx, a, "ui.wait", p, timeoutOr(p.TimeoutMs, 5000))
}

func (a API) UiScrollTo(ctx context.Context, p UIScrollTo) (UIScrolled, error) {
	if err := p.Validate(); err != nil {
		return UIScrolled{}, err
	}
	return callWait[UIScrolled](ctx, a, "ui.scrollTo", p, 60000)
}

func (a API) UiWatch(ctx context.Context, p UIWatch) (UIWatching, error) {
	return call[UIWatching](ctx, a, "ui.watch", p)
}

func (a API) UiCapture(ctx context.Context, p UICapture) (UICaptured, error) {
	if err := p.Validate(); err != nil {
		return UICaptured{}, err
	}
	return callWait[UICaptured](ctx, a, "ui.capture", p, timeoutOr(p.TimeoutMs, 5000))
}

func (a API) UiViews(ctx context.Context) (Text, error) {
	return call[Text](ctx, a, "ui.views", nil)
}

func (a API) UiSubscribe(ctx context.Context, p UISubscribe) (UISubscribed, error) {
	if p.Display < 0 {
		return UISubscribed{}, ErrInvalid
	}
	return call[UISubscribed](ctx, a, "ui.subscribe", p)
}

func (a API) UiGlobal(ctx context.Context, p UIGlobal) (UIGlobalDone, error) {
	return call[UIGlobalDone](ctx, a, "ui.global", p)
}

func (a API) A11yState(ctx context.Context) (A11yMode, error) {
	return call[A11yMode](ctx, a, "a11y.state", nil)
}

func (a API) A11ySet(ctx context.Context, p A11yConfig) (A11yMode, error) {
	return call[A11yMode](ctx, a, "a11y.set", p)
}

type NdefRecord struct {
	URI      string `json:"uri,omitempty"`
	Text     string `json:"text,omitempty"`
	Lang     string `json:"lang,omitempty"`
	Mime     string `json:"mime,omitempty"`
	TNF      *int   `json:"tnf,omitempty"`
	Type     string `json:"type,omitempty"`
	RecordID string `json:"recordId,omitempty"`
	Payload  []byte `json:"payload,omitempty"`
}

type HCEService struct {
	Package    string   `json:"package"`
	Service    string   `json:"service"`
	Label      string   `json:"label"`
	AIDs       []string `json:"aids"`
	Categories []string `json:"categories"`
}

type NfcRemote struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
}

type NfcState struct {
	Available bool         `json:"available"`
	Enabled   bool         `json:"enabled"`
	RF        string       `json:"rf,omitempty"`
	Polling   []string     `json:"polling,omitempty"`
	Listening []string     `json:"listening,omitempty"`
	Remote    *NfcRemote   `json:"remote,omitempty"`
	HCE       []HCEService `json:"hce"`
}

type NfcEnable struct {
	On bool `json:"on"`
}

type NfcEnabled struct {
	Enabled bool `json:"enabled"`
}

type NfcTag struct {
	Type     int          `json:"type"`
	Chip     string       `json:"chip,omitempty"`
	UID      string       `json:"uid,omitempty"`
	Records  []NdefRecord `json:"records,omitempty"`
	NDEF     []byte       `json:"ndef,omitempty"`
	Memory   []byte       `json:"memory,omitempty"`
	ReadOnly bool         `json:"readOnly,omitempty"`
}

type NfcCard struct {
	UID        string `json:"uid,omitempty"`
	ATQA       string `json:"atqa,omitempty"`
	SAK        string `json:"sak,omitempty"`
	ATS        string `json:"ats,omitempty"`
	Historical string `json:"historical,omitempty"`
	TimeoutMs  int    `json:"timeoutMs,omitempty"`
}

type NfcID struct {
	ID string `json:"id"`
}

type NfcReader struct {
	ID        string `json:"id"`
	Listening bool   `json:"listening"`
}

type NfcRespond struct {
	ID   string `json:"id"`
	Seq  int64  `json:"seq"`
	Data []byte `json:"data"`
}

type NfcTransceive struct {
	ID        string `json:"id,omitempty"`
	Data      []byte `json:"data"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type NfcAPDU struct {
	Seq  int64  `json:"seq"`
	Data []byte `json:"data"`
}

type NfcRemove struct {
	ID string `json:"id,omitempty"`
}

func (a API) NfcState(ctx context.Context) (NfcState, error) {
	return call[NfcState](ctx, a, "nfc.state", nil)
}

func (a API) NfcEnable(ctx context.Context, p NfcEnable) (NfcEnabled, error) {
	return call[NfcEnabled](ctx, a, "nfc.enable", p)
}

func (a API) NfcTag(ctx context.Context, p NfcTag) (NfcID, error) {
	return call[NfcID](ctx, a, "nfc.tag", p)
}

func (a API) NfcCard(ctx context.Context, p NfcCard) (NfcID, error) {
	return call[NfcID](ctx, a, "nfc.card", p)
}

func (a API) NfcRespond(ctx context.Context, p NfcRespond) error {
	_, err := call[Empty](ctx, a, "nfc.respond", p)
	return err
}

func (a API) NfcReader(ctx context.Context) (NfcReader, error) {
	return call[NfcReader](ctx, a, "nfc.reader", nil)
}

func (a API) NfcTransceive(ctx context.Context, p NfcTransceive) (NfcAPDU, error) {
	return callWait[NfcAPDU](ctx, a, "nfc.transceive", p, timeoutOr(p.TimeoutMs, 5000))
}

func (a API) NfcRemove(ctx context.Context, p NfcRemove) error {
	_, err := call[Empty](ctx, a, "nfc.remove", p)
	return err
}
