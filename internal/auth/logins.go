package auth

import (
	"context"

	"github.com/amasok/asagao/internal/auth/tokenstore"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/i18n"
)

// The saved login, as the CLI's auth commands use it: they reach the token store only
// through auth (architecture.md, 依存の決まり 4).

// TokenStore is where a login is saved (keychain, 1Password or a file).
type TokenStore = tokenstore.Store

// Credentials is a saved login.
type Credentials = tokenstore.Credentials

// Method is how a saved login authenticates.
type Method = tokenstore.Method

// MethodPAT is a login with a Personal Access Token.
const MethodPAT = tokenstore.MethodPAT

// ErrNoSavedLogin is returned by TokenStore.Load when nothing is saved.
var ErrNoSavedLogin = tokenstore.ErrNotFound

// Provider is the service a login is for (Asana, or GitHub: #104).
type Provider = tokenstore.Provider

// The providers a login can be for.
const (
	ProviderAsana  = tokenstore.ProviderAsana
	ProviderGitHub = tokenstore.ProviderGitHub
)

// ParseProvider reads a provider's name ("" is Asana).
func ParseProvider(s string) (Provider, error) { return tokenstore.ParseProvider(s) }

// OpenTokenStore is the token store cfg names, for Asana's login.
func OpenTokenStore(cfg config.AuthConfig) (TokenStore, error) {
	return tokenstore.New(cfg, tokenstore.ProviderAsana)
}

// StopKeychain ends the programs this process started for the keychain that still run
// (tokenstore.StopKeychain).
func StopKeychain() { tokenstore.StopKeychain() }

// OpenProviderStore is the token store cfg names, for provider p's login.
func OpenProviderStore(cfg config.AuthConfig, p Provider) (TokenStore, error) {
	return tokenstore.New(cfg, p)
}

// MoveLogin moves the saved login from one token store to another, and returns the store
// it was moved to. An access token is not saved where the store does not cache one.
func MoveLogin(ctx context.Context, from TokenStore, cfg config.AuthConfig, to string) (TokenStore, error) {
	cfg.TokenStore = to
	dst, err := tokenstore.New(cfg, tokenstore.ProviderAsana)
	if err != nil {
		return nil, err
	}
	if dst.Name() == from.Name() {
		return nil, i18n.Errorf(tMoveSame, to)
	}
	c, err := from.Load(ctx)
	if err != nil {
		return nil, i18n.Errorf(tMoveLoad, from.Name(), err)
	}
	if !dst.CachesAccessToken() {
		c.AccessToken = ""
	}
	if err := dst.Save(ctx, c); err != nil {
		return nil, i18n.Errorf(tMoveSave, dst.Name(), err)
	}
	if err := from.Delete(ctx); err != nil {
		return nil, i18n.Errorf(tMoveDelete, from.Name(), err)
	}
	return dst, nil
}
