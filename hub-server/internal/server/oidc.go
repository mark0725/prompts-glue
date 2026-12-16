package server

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"hub-server/internal/api"
	"hub-server/internal/auth"
	"hub-server/internal/config"
	"hub-server/internal/model"
	"hub-server/internal/oidc"
)

type oidcDomainSpec struct {
	realm         string
	rawMethods    []string
	loginURL      string
	callbackPath  string
	configRedir   string
	cookieName    string
	cookiePath    string
	auditAction   string
}

func (s *Server) webOIDCSpec() oidcDomainSpec {
	return oidcDomainSpec{
		realm:        model.RealmWeb,
		rawMethods:   s.cfg.Web.AuthMethods,
		loginURL:     "/api/registry/auth/oidc/login",
		callbackPath: "/api/registry/auth/oidc/callback",
		configRedir:  s.cfg.OIDC.WebRedirectURI,
		cookieName:   "hub_web_oidc_state",
		cookiePath:   "/api/registry/auth/oidc",
		auditAction:  "LOGIN",
	}
}

func (s *Server) managerOIDCSpec() oidcDomainSpec {
	return oidcDomainSpec{
		realm:        model.RealmManager,
		rawMethods:   s.cfg.Manager.AuthMethods,
		loginURL:     "/api/admin/auth/oidc/login",
		callbackPath: "/api/admin/auth/oidc/callback",
		configRedir:  s.cfg.OIDC.ManagerRedirectURI,
		cookieName:   "hub_manager_oidc_state",
		cookiePath:   "/api/admin/auth/oidc",
		auditAction:  "LOGIN",
	}
}

func (s *Server) webAuthMethods(w http.ResponseWriter, r *http.Request) {
	s.handleAuthMethods(w, r, s.webOIDCSpec())
}

func (s *Server) managerAuthMethods(w http.ResponseWriter, r *http.Request) {
	s.handleAuthMethods(w, r, s.managerOIDCSpec())
}

func (s *Server) handleAuthMethods(w http.ResponseWriter, r *http.Request, spec oidcDomainSpec) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "INVALID_REQUEST", errors.New("method not allowed"))
		return
	}
	methods := s.cfg.EffectiveAuthMethods(spec.rawMethods)
	oidcEnabled := config.HasAuthMethod(methods, config.AuthMethodOIDC) && s.oidcSvc != nil && s.oidcSvc.Configured()
	displayName := "OIDC"
	if s.oidcSvc != nil {
		displayName = s.oidcSvc.DisplayName()
	}
	api.WriteJSON(w, r, http.StatusOK, map[string]any{
		"methods": methods,
		"oidc": map[string]any{
			"enabled":      oidcEnabled,
			"display_name": displayName,
			"login_url":    spec.loginURL,
		},
	})
}

func (s *Server) webOIDCLogin(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCLogin(w, r, s.webOIDCSpec())
}

func (s *Server) managerOIDCLogin(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCLogin(w, r, s.managerOIDCSpec())
}

func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request, spec oidcDomainSpec) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "INVALID_REQUEST", errors.New("method not allowed"))
		return
	}
	methods := s.cfg.EffectiveAuthMethods(spec.rawMethods)
	if !config.HasAuthMethod(methods, config.AuthMethodOIDC) || s.oidcSvc == nil || !s.oidcSvc.Configured() {
		http.Redirect(w, r, "/login?oidc_error=oidc_not_enabled", http.StatusFound)
		return
	}
	returnTo := sanitizeReturnTo(r.URL.Query().Get("redirect"))
	redirectURI := resolveOIDCRedirectURI(r, spec.configRedir, spec.callbackPath)
	authURL, state, err := s.oidcSvc.BeginAuth(r.Context(), spec.realm, redirectURI, returnTo)
	if err != nil {
		s.logger.Warn("oidc begin auth failed", "realm", spec.realm, "error", err)
		http.Redirect(w, r, "/login?oidc_error=oidc_unavailable", http.StatusFound)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     spec.cookieName,
		Value:    state,
		Path:     spec.cookiePath,
		MaxAge:   600,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) webOIDCCallback(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCCallback(w, r, s.webOIDCSpec())
}

func (s *Server) managerOIDCCallback(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCCallback(w, r, s.managerOIDCSpec())
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request, spec oidcDomainSpec) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "INVALID_REQUEST", errors.New("method not allowed"))
		return
	}
	clearStateCookie := func() {
		http.SetCookie(w, &http.Cookie{
			Name:     spec.cookieName,
			Value:    "",
			Path:     spec.cookiePath,
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   isHTTPS(r),
			SameSite: http.SameSiteLaxMode,
		})
	}
	defer clearStateCookie()

	methods := s.cfg.EffectiveAuthMethods(spec.rawMethods)
	if !config.HasAuthMethod(methods, config.AuthMethodOIDC) || s.oidcSvc == nil || !s.oidcSvc.Configured() {
		http.Redirect(w, r, "/login?oidc_error=oidc_not_enabled", http.StatusFound)
		return
	}
	if idpErr := strings.TrimSpace(r.URL.Query().Get("error")); idpErr != "" {
		s.logger.Warn("oidc callback returned provider error", "realm", spec.realm, "idp_error", idpErr)
		http.Redirect(w, r, "/login?oidc_error=oidc_provider_error", http.StatusFound)
		return
	}
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	cookie, err := r.Cookie(spec.cookieName)
	if err != nil || cookie.Value == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		s.logger.Warn("oidc state cookie mismatch", "realm", spec.realm)
		http.Redirect(w, r, "/login?oidc_error=oidc_state_invalid", http.StatusFound)
		return
	}

	identity, returnTo, err := s.oidcSvc.CompleteAuth(r.Context(), spec.realm, state, code)
	if err != nil {
		s.logger.Warn("oidc complete auth failed", "realm", spec.realm, "error", err)
		errCode := "oidc_auth_failed"
		if errors.Is(err, oidc.ErrInvalidState) {
			errCode = "oidc_state_invalid"
		}
		http.Redirect(w, r, "/login?oidc_error="+errCode, http.StatusFound)
		return
	}

	var (
		accessToken string
		principal   *model.Principal
		pubUser     any
	)
	if spec.realm == model.RealmManager {
		accessToken, principal, err = s.auth.ManagerOIDCLogin(r.Context(), identity)
		if err == nil {
			pubUser = publicManagerUser(principal)
		}
	} else {
		accessToken, principal, err = s.auth.WebOIDCLogin(r.Context(), identity)
		if err == nil {
			pubUser = publicUser(principal)
		}
	}
	if err != nil {
		s.logger.Warn("oidc local login failed", "realm", spec.realm, "username", identity.Username, "error", err)
		errCode := "oidc_auth_failed"
		switch {
		case errors.Is(err, auth.ErrRoleRequired):
			errCode = "role_required"
		case errors.Is(err, auth.ErrUserDisabled):
			errCode = "user_disabled"
		case errors.Is(err, auth.ErrAuthMethodDisabled):
			errCode = "oidc_not_enabled"
		}
		s.recordAudit(r, nil, spec.auditAction, "user", identity.Username, "FAILURE", "oidc login failed: "+errCode)
		http.Redirect(w, r, "/login?oidc_error="+errCode, http.StatusFound)
		return
	}

	exchangeCode, err := s.oidcSvc.CreateExchange(spec.realm, accessToken, pubUser)
	if err != nil {
		s.logger.Error("oidc create exchange code failed", "realm", spec.realm, "error", err)
		http.Redirect(w, r, "/login?oidc_error=oidc_auth_failed", http.StatusFound)
		return
	}
	s.recordAudit(r, principal, spec.auditAction, "user", principal.ID, "SUCCESS", "oidc login")

	q := url.Values{}
	q.Set("oidc_code", exchangeCode)
	if safeReturn := sanitizeReturnTo(returnTo); safeReturn != "/" {
		q.Set("redirect", safeReturn)
	}
	http.Redirect(w, r, "/login?"+q.Encode(), http.StatusFound)
}

func (s *Server) webOIDCExchange(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCExchange(w, r, s.webOIDCSpec())
}

func (s *Server) managerOIDCExchange(w http.ResponseWriter, r *http.Request) {
	s.handleOIDCExchange(w, r, s.managerOIDCSpec())
}

func (s *Server) handleOIDCExchange(w http.ResponseWriter, r *http.Request, spec oidcDomainSpec) {
	if r.Method != http.MethodPost {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "INVALID_REQUEST", errors.New("method not allowed"))
		return
	}
	if s.oidcSvc == nil {
		api.WriteError(w, r, http.StatusBadRequest, "INVALID_REQUEST", oidc.ErrNotConfigured)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := api.DecodeJSON(r, &req); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err)
		return
	}
	token, user, err := s.oidcSvc.ConsumeExchange(spec.realm, strings.TrimSpace(req.Code))
	if err != nil {
		api.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", err)
		return
	}
	api.WriteJSON(w, r, http.StatusOK, map[string]any{
		"access_token": token,
		"user":         user,
	})
}

func resolveOIDCRedirectURI(r *http.Request, configured, callbackPath string) string {
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		return trimmed
	}
	return requestOrigin(r) + callbackPath
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	host := firstHeaderValue(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host
}

func isHTTPS(r *http.Request) bool {
	if proto := strings.ToLower(firstHeaderValue(r.Header.Get("X-Forwarded-Proto"))); proto != "" {
		return proto == "https"
	}
	return r.TLS != nil
}

func firstHeaderValue(v string) string {
	if v == "" {
		return ""
	}
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// sanitizeReturnTo 限制登录回跳目标只能为站内相对路径，防止开放重定向。
func sanitizeReturnTo(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	if strings.ContainsAny(raw, "\\\r\n") {
		return "/"
	}
	return raw
}
