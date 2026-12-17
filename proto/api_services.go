package proto

import "context"

type ServicesState struct {
	MicroG   bool              `json:"microg"`
	Store    bool              `json:"store"`
	Push     string            `json:"push"`
	Versions map[string]string `json:"versions"`
}

type ServicesConfigure struct {
	MicroG *bool `json:"microg,omitempty"`
	Store  *bool `json:"store,omitempty"`
}

type GoogleAccount struct {
	Email string `json:"email"`
}

type GoogleAccounts struct {
	Accounts []GoogleAccount `json:"accounts"`
}

type GoogleAccountAdd struct {
	Display int `json:"display"`
}

type GoogleSignIn struct {
	Display   int    `json:"display"`
	Component string `json:"component"`
}

func (a API) ServicesState(ctx context.Context) (ServicesState, error) {
	return call[ServicesState](ctx, a, "services.state", nil)
}

func (a API) ServicesConfigure(ctx context.Context, p ServicesConfigure) (ServicesState, error) {
	return callWait[ServicesState](ctx, a, "services.configure", p, 60000)
}

func (a API) AccountsGoogleList(ctx context.Context) (GoogleAccounts, error) {
	return call[GoogleAccounts](ctx, a, "accounts.google.list", nil)
}

func (a API) AccountsGoogleAdd(ctx context.Context, p GoogleAccountAdd) (GoogleSignIn, error) {
	return callWait[GoogleSignIn](ctx, a, "accounts.google.add", p, 30000)
}

func (a API) AccountsGoogleRemove(ctx context.Context, p GoogleAccount) (GoogleAccounts, error) {
	return callWait[GoogleAccounts](ctx, a, "accounts.google.remove", p, 30000)
}
