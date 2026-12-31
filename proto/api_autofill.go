package proto

import "context"

type AutofillEntry struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Username string `json:"username,omitempty"`
}

type AutofillOffer struct {
	RequestID string          `json:"requestId"`
	Entries   []AutofillEntry `json:"entries"`
	Save      bool            `json:"save,omitempty"`
}

type AutofillSave struct {
	RequestID string   `json:"requestId"`
	Package   string   `json:"package"`
	Signers   []string `json:"signers"`
	User      int      `json:"user,omitempty"`
	WebDomain string   `json:"webDomain,omitempty"`
}

type AutofillTyped struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password"`
}

type AutofillResponse struct {
	RequestID string `json:"requestId"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	OTP       string `json:"otp,omitempty"`
	Error     string `json:"error,omitempty"`
}

type AutofillFill struct {
	Display int    `json:"display"`
	EntryID string `json:"entryId"`
	User    int    `json:"user,omitempty"`
}

type AutofillFilled struct {
	Filled bool `json:"filled"`
}

type AutofillField struct {
	Hint  string `json:"hint,omitempty"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
}

type AutofillQuery struct {
	RequestID string          `json:"requestId"`
	Package   string          `json:"package"`
	Signers   []string        `json:"signers"`
	User      int             `json:"user,omitempty"`
	WebDomain string          `json:"webDomain,omitempty"`
	Fields    []AutofillField `json:"fields"`
}

type AutofillGet struct {
	RequestID string `json:"requestId"`
	EntryID   string `json:"entryId"`
}

type AutofillDone struct {
	RequestID string `json:"requestId"`
	EntryID   string `json:"entryId"`
	Filled    bool   `json:"filled"`
	Reason    string `json:"reason,omitempty"`
}

func (a API) AutofillOffer(ctx context.Context, p AutofillOffer) (Empty, error) {
	return call[Empty](ctx, a, "autofill.offer", p)
}

func (a API) AutofillRespond(ctx context.Context, p AutofillResponse) (Answered, error) {
	return call[Answered](ctx, a, "autofill.respond", p)
}

func (a API) AutofillTake(ctx context.Context, p RequestRef) (AutofillTyped, error) {
	return call[AutofillTyped](ctx, a, "autofill.take", p)
}

func (a API) AutofillFill(ctx context.Context, p AutofillFill) (AutofillFilled, error) {
	return call[AutofillFilled](ctx, a, "autofill.fill", p)
}
