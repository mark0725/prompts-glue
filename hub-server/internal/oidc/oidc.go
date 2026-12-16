// Package oidc 提供基于 OpenID Connect（授权码 + PKCE S256）的身份认证与短期一次性交换码能力。
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"hub-server/internal/config"
)

const (
	defaultStateTTL    = 10 * time.Minute
	defaultExchangeTTL = 60 * time.Second
	maxStoreEntries    = 4096
)

var (
	ErrNotConfigured  = errors.New("oidc is not configured")
	ErrInvalidState   = errors.New("invalid or expired oidc state")
	ErrInvalidCode    = errors.New("invalid or expired oidc exchange code")
	ErrInvalidIDToken = errors.New("invalid oidc id_token")
)

// Identity 表示 OIDC 认证通过后从 id_token / userinfo 提取的用户身份信息。
type Identity struct {
	Issuer      string
	Subject     string
	Username    string
	DisplayName string
	Email       string
}

type authState struct {
	Realm       string
	Nonce       string
	Verifier    string
	RedirectURI string
	ReturnTo    string
	ExpiresAt   time.Time
}

type exchangeEntry struct {
	Realm       string
	AccessToken string
	User        any
	ExpiresAt   time.Time
}

// Service 封装 OIDC Discovery、授权发起、回调验签与一次性交换码管理。
type Service struct {
	cfg         config.OIDCConfig
	log         *slog.Logger
	httpClient  *http.Client
	stateTTL    time.Duration
	exchangeTTL time.Duration

	providerMu sync.Mutex
	provider   *gooidc.Provider

	storeMu   sync.Mutex
	states    map[string]authState
	exchanges map[string]exchangeEntry
}

// NewService 构造 OIDC 服务。未配置 issuer/client_id 时仍可构造，实际调用前通过 Configured 判断。
func NewService(cfg config.OIDCConfig, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	timeout := time.Duration(cfg.Timeout)
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 由管理员显式配置用于自签名内网 IdP
	}
	return &Service{
		cfg:         cfg,
		log:         log,
		httpClient:  &http.Client{Timeout: timeout, Transport: transport},
		stateTTL:    defaultStateTTL,
		exchangeTTL: defaultExchangeTTL,
		states:      make(map[string]authState),
		exchanges:   make(map[string]exchangeEntry),
	}
}

// Configured 返回 OIDC 基础参数（issuer 与 client_id）是否已配置。
func (s *Service) Configured() bool {
	return strings.TrimSpace(s.cfg.Issuer) != "" && strings.TrimSpace(s.cfg.ClientID) != ""
}

// DisplayName 返回前端展示的 OIDC 提供方名称。
func (s *Service) DisplayName() string {
	if name := strings.TrimSpace(s.cfg.DisplayName); name != "" {
		return name
	}
	return "OIDC"
}

// BeginAuth 生成 state、nonce 与 PKCE S256 参数，返回应重定向的 IdP 授权地址和 state 值。
func (s *Service) BeginAuth(ctx context.Context, realm, redirectURI, returnTo string) (string, string, error) {
	if !s.Configured() {
		return "", "", ErrNotConfigured
	}
	provider, err := s.getProvider(ctx)
	if err != nil {
		return "", "", err
	}
	state, err := randomString(32)
	if err != nil {
		return "", "", fmt.Errorf("generate state: %w", err)
	}
	nonce, err := randomString(32)
	if err != nil {
		return "", "", fmt.Errorf("generate nonce: %w", err)
	}
	verifier := oauth2.GenerateVerifier()

	s.putState(state, authState{
		Realm:       realm,
		Nonce:       nonce,
		Verifier:    verifier,
		RedirectURI: redirectURI,
		ReturnTo:    returnTo,
		ExpiresAt:   time.Now().UTC().Add(s.stateTTL),
	})

	oauthCfg := s.oauthConfig(provider, redirectURI)
	authURL := oauthCfg.AuthCodeURL(
		state,
		oauth2.S256ChallengeOption(verifier),
		gooidc.Nonce(nonce),
	)
	s.log.Debug("oidc begin auth", "realm", realm, "redirect_uri", redirectURI, "return_to", returnTo)
	return authURL, state, nil
}

// CompleteAuth 校验并消费 state，向 IdP 换取并验证 id_token，返回用户身份与登录前目标路径。
func (s *Service) CompleteAuth(ctx context.Context, realm, state, code string) (Identity, string, error) {
	if !s.Configured() {
		return Identity{}, "", ErrNotConfigured
	}
	entry, ok := s.popState(state)
	if !ok || entry.Realm != realm {
		return Identity{}, "", ErrInvalidState
	}
	if strings.TrimSpace(code) == "" {
		return Identity{}, entry.ReturnTo, errors.New("missing authorization code")
	}
	provider, err := s.getProvider(ctx)
	if err != nil {
		return Identity{}, entry.ReturnTo, err
	}

	oidcCtx := gooidc.ClientContext(ctx, s.httpClient)
	oauthCfg := s.oauthConfig(provider, entry.RedirectURI)
	token, err := oauthCfg.Exchange(oidcCtx, code, oauth2.VerifierOption(entry.Verifier))
	if err != nil {
		s.log.Debug("oidc token exchange failed", "realm", realm, "error", err)
		return Identity{}, entry.ReturnTo, fmt.Errorf("exchange authorization code: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawIDToken) == "" {
		return Identity{}, entry.ReturnTo, fmt.Errorf("%w: missing id_token", ErrInvalidIDToken)
	}
	verifier := provider.Verifier(&gooidc.Config{ClientID: s.cfg.ClientID})
	idToken, err := verifier.Verify(oidcCtx, rawIDToken)
	if err != nil {
		s.log.Debug("oidc id_token verify failed", "realm", realm, "error", err)
		return Identity{}, entry.ReturnTo, fmt.Errorf("%w: %v", ErrInvalidIDToken, err)
	}
	if idToken.Nonce != entry.Nonce {
		return Identity{}, entry.ReturnTo, fmt.Errorf("%w: nonce mismatch", ErrInvalidIDToken)
	}

	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, entry.ReturnTo, fmt.Errorf("parse id_token claims: %w", err)
	}

	identity := s.extractIdentity(idToken.Issuer, idToken.Subject, claims)
	if identity.Username == "" || identity.Email == "" || identity.DisplayName == "" {
		s.enrichFromUserInfo(oidcCtx, provider, token, &identity)
	}
	finalizeIdentity(&identity)

	s.log.Debug("oidc complete auth", "realm", realm, "issuer", identity.Issuer, "subject", identity.Subject, "username", identity.Username)
	return identity, entry.ReturnTo, nil
}

// CreateExchange 为回调签发的访问令牌生成短期一次性交换码，避免令牌暴露在 URL 中。
func (s *Service) CreateExchange(realm, accessToken string, user any) (string, error) {
	code, err := randomString(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	s.storeMu.Lock()
	defer s.storeMu.Unlock()
	s.pruneExchangesLocked(now)
	s.exchanges[code] = exchangeEntry{
		Realm:       realm,
		AccessToken: accessToken,
		User:        user,
		ExpiresAt:   now.Add(s.exchangeTTL),
	}
	return code, nil
}

// ConsumeExchange 一次性消费交换码并校验所属域，返回访问令牌与公开用户信息。
func (s *Service) ConsumeExchange(realm, code string) (string, any, error) {
	now := time.Now().UTC()
	s.storeMu.Lock()
	entry, ok := s.exchanges[code]
	if ok {
		delete(s.exchanges, code)
	}
	s.storeMu.Unlock()
	if !ok || now.After(entry.ExpiresAt) || entry.Realm != realm {
		return "", nil, ErrInvalidCode
	}
	return entry.AccessToken, entry.User, nil
}

func (s *Service) getProvider(ctx context.Context) (*gooidc.Provider, error) {
	s.providerMu.Lock()
	defer s.providerMu.Unlock()
	if s.provider != nil {
		return s.provider, nil
	}
	issuer := strings.TrimSpace(s.cfg.Issuer)
	s.log.Debug("oidc discovering provider", "issuer", issuer)
	oidcCtx := gooidc.ClientContext(ctx, s.httpClient)
	p, err := gooidc.NewProvider(oidcCtx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover oidc provider %q: %w", issuer, err)
	}
	s.provider = p
	return p, nil
}

func (s *Service) oauthConfig(provider *gooidc.Provider, redirectURI string) oauth2.Config {
	scopes := make([]string, 0, len(s.cfg.Scopes)+1)
	hasOpenID := false
	for _, sc := range s.cfg.Scopes {
		sc = strings.TrimSpace(sc)
		if sc == "" {
			continue
		}
		if sc == gooidc.ScopeOpenID {
			hasOpenID = true
		}
		scopes = append(scopes, sc)
	}
	if !hasOpenID {
		scopes = append([]string{gooidc.ScopeOpenID}, scopes...)
	}
	if len(scopes) == 1 {
		scopes = append(scopes, "profile", "email")
	}
	return oauth2.Config{
		ClientID:     strings.TrimSpace(s.cfg.ClientID),
		ClientSecret: s.cfg.ClientSecret,
		RedirectURL:  redirectURI,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}
}

func (s *Service) extractIdentity(issuer, subject string, claims map[string]any) Identity {
	usernameKey := strings.TrimSpace(s.cfg.UsernameClaim)
	if usernameKey == "" {
		usernameKey = "preferred_username"
	}
	displayKey := strings.TrimSpace(s.cfg.DisplayNameClaim)
	if displayKey == "" {
		displayKey = "name"
	}
	emailKey := strings.TrimSpace(s.cfg.EmailClaim)
	if emailKey == "" {
		emailKey = "email"
	}

	username := claimString(claims, usernameKey)
	if username == "" && usernameKey != "preferred_username" {
		username = claimString(claims, "preferred_username")
	}
	displayName := claimString(claims, displayKey)
	if displayName == "" {
		displayName = claimString(claims, "given_name")
	}
	email := claimString(claims, emailKey)

	return Identity{
		Issuer:      strings.TrimSpace(issuer),
		Subject:     strings.TrimSpace(subject),
		Username:    username,
		DisplayName: displayName,
		Email:       email,
	}
}

func (s *Service) enrichFromUserInfo(ctx context.Context, provider *gooidc.Provider, token *oauth2.Token, id *Identity) {
	if token == nil || token.AccessToken == "" {
		return
	}
	ui, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		s.log.Debug("oidc userinfo fallback skipped", "error", err)
		return
	}
	claims := map[string]any{}
	if err := ui.Claims(&claims); err != nil {
		s.log.Debug("oidc userinfo claims parse failed", "error", err)
		return
	}
	extra := s.extractIdentity(id.Issuer, id.Subject, claims)
	if id.Username == "" {
		id.Username = extra.Username
	}
	if id.DisplayName == "" {
		id.DisplayName = extra.DisplayName
	}
	if id.Email == "" {
		id.Email = extra.Email
	}
}

func finalizeIdentity(id *Identity) {
	if id.Username == "" {
		id.Username = id.Email
	}
	if id.Username == "" {
		id.Username = id.Subject
	}
	if id.DisplayName == "" {
		id.DisplayName = id.Username
	}
}

func claimString(claims map[string]any, key string) string {
	v, ok := claims[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func (s *Service) putState(state string, entry authState) {
	now := time.Now().UTC()
	s.storeMu.Lock()
	defer s.storeMu.Unlock()
	s.pruneStatesLocked(now)
	s.states[state] = entry
}

func (s *Service) popState(state string) (authState, bool) {
	now := time.Now().UTC()
	s.storeMu.Lock()
	entry, ok := s.states[state]
	if ok {
		delete(s.states, state)
	}
	s.storeMu.Unlock()
	if !ok || now.After(entry.ExpiresAt) {
		return authState{}, false
	}
	return entry, true
}

func (s *Service) pruneStatesLocked(now time.Time) {
	for k, v := range s.states {
		if now.After(v.ExpiresAt) {
			delete(s.states, k)
		}
	}
	if len(s.states) >= maxStoreEntries {
		// 达到容量上限时驱逐最早到期的一项。
		var oldestKey string
		var oldestTime time.Time
		for k, v := range s.states {
			if oldestKey == "" || v.ExpiresAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.states, oldestKey)
		}
	}
}

func (s *Service) pruneExchangesLocked(now time.Time) {
	for k, v := range s.exchanges {
		if now.After(v.ExpiresAt) {
			delete(s.exchanges, k)
		}
	}
	if len(s.exchanges) >= maxStoreEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range s.exchanges {
			if oldestKey == "" || v.ExpiresAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(s.exchanges, oldestKey)
		}
	}
}

func randomString(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
