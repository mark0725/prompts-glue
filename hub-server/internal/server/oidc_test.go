package server

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	jose "github.com/go-jose/go-jose/v4"
	"gorm.io/gorm"

	"hub-server/internal/config"
	"hub-server/internal/database"
	"hub-server/internal/model"
)

type mockOIDCProvider struct {
	srv     *httptest.Server
	privKey *rsa.PrivateKey
	kid     string

	mu       sync.Mutex
	sessions map[string]mockOIDCSession
	nextUser mockOIDCUser
}

type mockOIDCSession struct {
	nonce         string
	codeChallenge string
	user          mockOIDCUser
}

type mockOIDCUser struct {
	sub      string
	username string
	name     string
	email    string
}

func newMockOIDCProvider(t *testing.T, clientID string) *mockOIDCProvider {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	m := &mockOIDCProvider{
		privKey:  priv,
		kid:      "test-key-1",
		sessions: map[string]mockOIDCSession{},
		nextUser: mockOIDCUser{sub: "sub-alice", username: "alice", name: "Alice", email: "alice@example.com"},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                m.srv.URL,
			"authorization_endpoint":                m.srv.URL + "/authorize",
			"token_endpoint":                        m.srv.URL + "/token",
			"jwks_uri":                              m.srv.URL + "/jwks",
			"userinfo_endpoint":                     m.srv.URL + "/userinfo",
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		jwk := jose.JSONWebKey{Key: &m.privKey.PublicKey, KeyID: m.kid, Algorithm: string(jose.RS256), Use: "sig"}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := "auth-code-" + q.Get("state")
		m.mu.Lock()
		m.sessions[code] = mockOIDCSession{
			nonce:         q.Get("nonce"),
			codeChallenge: q.Get("code_challenge"),
			user:          m.nextUser,
		}
		m.mu.Unlock()
		redir, _ := url.Parse(q.Get("redirect_uri"))
		rq := redir.Query()
		rq.Set("code", code)
		rq.Set("state", q.Get("state"))
		redir.RawQuery = rq.Encode()
		http.Redirect(w, r, redir.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		code := r.FormValue("code")
		verifier := r.FormValue("code_verifier")
		m.mu.Lock()
		sess, ok := m.sessions[code]
		delete(m.sessions, code)
		m.mu.Unlock()
		if !ok {
			http.Error(w, "invalid code", http.StatusBadRequest)
			return
		}
		// 校验 PKCE S256
		sum := sha256.Sum256([]byte(verifier))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != sess.codeChallenge {
			http.Error(w, "pkce mismatch", http.StatusBadRequest)
			return
		}
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: m.privKey}, (&jose.SignerOptions{}).WithHeader(jose.HeaderKey("kid"), m.kid))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		now := time.Now().UTC()
		payload, _ := json.Marshal(map[string]any{
			"iss":                m.srv.URL,
			"sub":                sess.user.sub,
			"aud":                clientID,
			"exp":                now.Add(5 * time.Minute).Unix(),
			"iat":                now.Unix(),
			"nonce":              sess.nonce,
			"preferred_username": sess.user.username,
			"name":               sess.user.name,
			"email":              sess.user.email,
		})
		jws, err := signer.Sign(payload)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		idToken, _ := jws.CompactSerialize()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "idp-access-token",
			"token_type":   "Bearer",
			"expires_in":   300,
			"id_token":     idToken,
		})
	})

	m.srv = httptest.NewServer(mux)
	t.Cleanup(m.srv.Close)
	return m
}

func newOIDCTestServer(t *testing.T, idp *mockOIDCProvider, webMethods, mgrMethods []string) *Server {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	database.BeforeCreate(db)
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Auth.AdminUsername = "admin"
	cfg.Auth.AdminPassword = "secret"
	cfg.Web.AuthMethods = webMethods
	cfg.Manager.AuthMethods = mgrMethods
	cfg.OIDC.Issuer = idp.srv.URL
	cfg.OIDC.ClientID = "glue-client"
	cfg.OIDC.ClientSecret = "glue-secret"
	cfg.OIDC.DisplayName = "企业 SSO"
	s := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOIDCWebAndManagerEndToEnd(t *testing.T) {
	idp := newMockOIDCProvider(t, "glue-client")
	s := newOIDCTestServer(t, idp, []string{"oidc"}, []string{"local", "oidc"})

	// 1. 查询各自认证方式：web 仅 oidc，manager 包含 local 与 oidc。
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/registry/auth/methods", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("web methods status=%d body=%s", w.Code, w.Body.String())
	}
	var webMethodsResp struct {
		Data struct {
			Methods []string `json:"methods"`
			OIDC    struct {
				Enabled     bool   `json:"enabled"`
				DisplayName string `json:"display_name"`
				LoginURL    string `json:"login_url"`
			} `json:"oidc"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &webMethodsResp)
	if len(webMethodsResp.Data.Methods) != 1 || webMethodsResp.Data.Methods[0] != "oidc" || !webMethodsResp.Data.OIDC.Enabled || webMethodsResp.Data.OIDC.DisplayName != "企业 SSO" {
		t.Fatalf("unexpected web methods resp: %+v", webMethodsResp.Data)
	}

	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/admin/auth/methods", nil))
	var mgrMethodsResp struct {
		Data struct {
			Methods []string `json:"methods"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &mgrMethodsResp)
	if len(mgrMethodsResp.Data.Methods) != 2 || mgrMethodsResp.Data.Methods[0] != "local" || mgrMethodsResp.Data.Methods[1] != "oidc" {
		t.Fatalf("unexpected manager methods resp: %+v", mgrMethodsResp.Data)
	}

	// 2. Web 仅 oidc 时，账密登录被禁止（403）。
	body := bytes.NewBufferString(`{"username":"alice","password":"any"}`)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/registry/auth/login", body))
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled web password login, got %d", w.Code)
	}

	// 3. Web 完整 OIDC 登录流（含 PKCE + state cookie + 一次性 exchange code）。
	loginReq := httptest.NewRequest(http.MethodGet, "http://portal.local:8081/api/registry/auth/oidc/login?redirect=/workbench", nil)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, loginReq)
	if w.Code != http.StatusFound {
		t.Fatalf("expected 302 to IdP, got %d", w.Code)
	}
	stateCookies := w.Result().Cookies()
	if len(stateCookies) == 0 {
		t.Fatal("expected oidc state cookie")
	}
	idpAuthURL := w.Header().Get("Location")

	// 访问 mock IdP /authorize，获取回调地址。
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	idpResp, err := noRedirect.Get(idpAuthURL)
	if err != nil {
		t.Fatal(err)
	}
	idpResp.Body.Close()
	callbackURL := idpResp.Header.Get("Location")

	// 请求服务端 callback（携带 state cookie）。
	cbReq := httptest.NewRequest(http.MethodGet, callbackURL, nil)
	for _, c := range stateCookies {
		cbReq.AddCookie(c)
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, cbReq)
	if w.Code != http.StatusFound {
		t.Fatalf("expected 302 back to /login, got %d body=%s", w.Code, w.Body.String())
	}
	frontLoc, _ := url.Parse(w.Header().Get("Location"))
	if frontLoc.Path != "/login" {
		t.Fatalf("unexpected callback redirect: %s", frontLoc.String())
	}
	if frontLoc.Query().Get("access_token") != "" {
		t.Fatal("access_token must not appear in URL")
	}
	oidcCode := frontLoc.Query().Get("oidc_code")
	if oidcCode == "" || frontLoc.Query().Get("redirect") != "/workbench" {
		t.Fatalf("unexpected callback query: %s", frontLoc.RawQuery)
	}

	// 跨 realm 用 web oidc_code 调 manager exchange 应被拒绝（并一次性销毁，测试先换一个）。
	// 正常调 web exchange 换取 access_token。
	exReq := httptest.NewRequest(http.MethodPost, "/api/registry/auth/oidc/exchange", bytes.NewBufferString(`{"code":"`+oidcCode+`"}`))
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, exReq)
	if w.Code != http.StatusOK {
		t.Fatalf("exchange failed: %d %s", w.Code, w.Body.String())
	}
	var exResp struct {
		Data struct {
			AccessToken string `json:"access_token"`
			User        struct {
				Username string `json:"username"`
				Source   string `json:"source"`
			} `json:"user"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &exResp)
	if exResp.Data.AccessToken == "" || exResp.Data.User.Username != "alice" || exResp.Data.User.Source != model.SourceOIDC {
		t.Fatalf("unexpected exchange data: %+v", exResp.Data)
	}

	// 重复消费同一个 oidc_code 必须失败。
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/registry/auth/oidc/exchange", bytes.NewBufferString(`{"code":"`+oidcCode+`"}`)))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on exchange replay, got %d", w.Code)
	}

	// 用换取到的 token 访问 /api/registry/auth/me 成功。
	meReq := httptest.NewRequest(http.MethodGet, "/api/registry/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+exResp.Data.AccessToken)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, meReq)
	if w.Code != http.StatusOK {
		t.Fatalf("/api/registry/auth/me failed: %d %s", w.Code, w.Body.String())
	}

	// 4. Manager OIDC 登录：无角色时被拦截返回 oidc_error=role_required，且已自动建号。
	idp.mu.Lock()
	idp.nextUser = mockOIDCUser{sub: "sub-ops", username: "ops_oidc", name: "Ops OIDC", email: "ops@example.com"}
	idp.mu.Unlock()

	runManagerOIDC := func() string {
		mLogin := httptest.NewRequest(http.MethodGet, "http://mgr.local:8082/api/admin/auth/oidc/login?redirect=https://evil.example.com", nil)
		mw := httptest.NewRecorder()
		s.Handler().ServeHTTP(mw, mLogin)
		if mw.Code != http.StatusFound {
			t.Fatalf("manager oidc login status=%d", mw.Code)
		}
		cookies := mw.Result().Cookies()
		resp, err := noRedirect.Get(mw.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		cb := httptest.NewRequest(http.MethodGet, resp.Header.Get("Location"), nil)
		for _, c := range cookies {
			cb.AddCookie(c)
		}
		cw := httptest.NewRecorder()
		s.Handler().ServeHTTP(cw, cb)
		if cw.Code != http.StatusFound {
			t.Fatalf("manager oidc callback status=%d", cw.Code)
		}
		return cw.Header().Get("Location")
	}

	loc1 := runManagerOIDC()
	if !strings.Contains(loc1, "oidc_error=role_required") {
		t.Fatalf("expected role_required redirect, got %s", loc1)
	}
	var mu model.ManagerUser
	if err := s.db.Where("username = ?", "ops_oidc").First(&mu).Error; err != nil {
		t.Fatalf("expected manager user created: %v", err)
	}
	// 为该 OIDC 用户分配 admin 角色后重新登录，并验证开放重定向被净化为 /（无 redirect query）。
	var adminRole model.Role
	if err := s.db.Where("code = ?", "admin").First(&adminRole).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Create(&model.RoleMember{RoleID: adminRole.ID, UserID: mu.ID}).Error; err != nil {
		t.Fatal(err)
	}
	loc2 := runManagerOIDC()
	u2, _ := url.Parse(loc2)
	mgrCode := u2.Query().Get("oidc_code")
	if mgrCode == "" || u2.Query().Get("redirect") != "" {
		t.Fatalf("expected clean manager oidc_code without external redirect, got %s", loc2)
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/admin/auth/oidc/exchange", bytes.NewBufferString(`{"code":"`+mgrCode+`"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("manager exchange failed: %d %s", w.Code, w.Body.String())
	}
}
