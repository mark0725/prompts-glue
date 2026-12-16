package auth

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"hub-server/internal/config"
	"hub-server/internal/database"
	"hub-server/internal/model"
	"hub-server/internal/oidc"
)

type stubVerifier struct {
	failDN string
	err    error
}

func (s *stubVerifier) BindVerify(ctx context.Context, dn, password string) error {
	if s.err != nil {
		return s.err
	}
	if dn == s.failDN {
		return errors.New("invalid credentials")
	}
	return nil
}

func newAuthDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	database.BeforeCreate(db)
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// LOCAL 来源走本地 bcrypt 校验。
func TestManagerLoginLocalSource(t *testing.T) {
	db := newAuthDB(t)
	cfg := config.Default()
	svc := NewService(db, cfg, &stubVerifier{}, nil)

	hash, _ := HashPassword("pass123")
	mu := model.ManagerUser{Username: "ops", PasswordHash: hash, Status: "ACTIVE", Source: model.SourceLocal, Role: model.RoleAdmin}
	if err := db.Create(&mu).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ManagerLogin(context.Background(), "ops", "wrong", "test"); err == nil {
		t.Fatal("expected error for wrong password")
	}
	if _, p, err := svc.ManagerLogin(context.Background(), "ops", "pass123", "test"); err != nil {
		t.Fatalf("expected login success: %v", err)
	} else if p.Realm != model.RealmManager || p.Role != model.RoleAdmin {
		t.Fatalf("unexpected principal: %+v", p)
	}
}

// LDAP 来源走 BindVerify；验证成功与失败两条路径。
func TestManagerLoginLDAPSource(t *testing.T) {
	db := newAuthDB(t)
	cfg := config.Default()
	verifier := &stubVerifier{failDN: "uid=blocked,dc=test,dc=com"}
	svc := NewService(db, cfg, verifier, nil)

	mu := model.ManagerUser{Username: "ldapu", Source: model.SourceLDAP, ExternalID: "uid=ldapu,dc=test,dc=com", Status: "ACTIVE", Role: model.RoleAdmin}
	if err := db.Create(&mu).Error; err != nil {
		t.Fatal(err)
	}
	blocked := model.ManagerUser{Username: "ldapa", Source: model.SourceLDAP, ExternalID: "uid=blocked,dc=test,dc=com", Status: "ACTIVE", Role: model.RoleAdmin}
	if err := db.Create(&blocked).Error; err != nil {
		t.Fatal(err)
	}
	// 正常 LDAP 用户：BindVerify 成功 → 登录成功。
	if _, p, err := svc.ManagerLogin(context.Background(), "ldapu", "anything", "test"); err != nil {
		t.Fatalf("expected ldap login success: %v", err)
	} else if p.Source != model.SourceLDAP {
		t.Fatalf("expected source LDAP, got %q", p.Source)
	}
	// 被拒绝的 DN：BindVerify 失败 → 登录失败。
	if _, _, err := svc.ManagerLogin(context.Background(), "ldapa", "x", "test"); err == nil {
		t.Fatal("expected login failure when bind verify fails")
	}
}

// Authenticate 按令牌 realm 回查对应表。
func TestAuthenticateRealmDispatch(t *testing.T) {
	db := newAuthDB(t)
	cfg := config.Default()
	svc := NewService(db, cfg, &stubVerifier{}, nil)

	hash, _ := HashPassword("p")
	wu := model.User{Username: "webu", PasswordHash: hash, Status: "ACTIVE", Source: model.SourceLocal}
	if err := db.Create(&wu).Error; err != nil {
		t.Fatal(err)
	}
	mu := model.ManagerUser{Username: "ops", PasswordHash: hash, Status: "ACTIVE", Source: model.SourceLocal, Role: model.RoleAdmin}
	if err := db.Create(&mu).Error; err != nil {
		t.Fatal(err)
	}

	webToken, _, err := svc.WebLogin(context.Background(), "webu", "p", "test")
	if err != nil {
		t.Fatal(err)
	}
	mgrToken, _, err := svc.ManagerLogin(context.Background(), "ops", "p", "test")
	if err != nil {
		t.Fatal(err)
	}

	wp, err := svc.Authenticate(webToken)
	if err != nil || wp.Realm != model.RealmWeb || wp.ID != wu.ID {
		t.Fatalf("web token auth mismatch: %+v %v", wp, err)
	}
	mp, err := svc.Authenticate(mgrToken)
	if err != nil || mp.Realm != model.RealmManager || mp.ID != mu.ID {
		t.Fatalf("manager token auth mismatch: %+v %v", mp, err)
	}
}

type stubRoleChecker struct {
	allowed map[string]bool
}

func (s *stubRoleChecker) HasAnyRole(userID string) bool {
	return s.allowed[userID]
}

func TestAuthMethodsEnforcement(t *testing.T) {
	db := newAuthDB(t)
	cfg := config.Default()
	cfg.Web.AuthMethods = []string{config.AuthMethodOIDC}
	cfg.Manager.AuthMethods = []string{config.AuthMethodLocal}
	svc := NewService(db, cfg, &stubVerifier{}, nil)

	hash, _ := HashPassword("pass123")
	if err := db.Create(&model.User{Username: "webu", PasswordHash: hash, Status: "ACTIVE", Source: model.SourceLocal}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ManagerUser{Username: "mgrlocal", PasswordHash: hash, Status: "ACTIVE", Source: model.SourceLocal, Role: model.RoleAdmin}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ManagerUser{Username: "mgrldap", Status: "ACTIVE", Source: model.SourceLDAP, ExternalID: "uid=mgrldap,dc=test", Role: model.RoleAdmin}).Error; err != nil {
		t.Fatal(err)
	}

	// Web 仅启用 oidc：local 账密登录被拒。
	if _, _, err := svc.WebLogin(context.Background(), "webu", "pass123", "web"); !errors.Is(err, ErrAuthMethodDisabled) {
		t.Fatalf("expected ErrAuthMethodDisabled, got %v", err)
	}
	// Manager 仅启用 local：local 成功，ldap 被拒。
	if _, _, err := svc.ManagerLogin(context.Background(), "mgrlocal", "pass123", "manager"); err != nil {
		t.Fatalf("expected local manager login success, got %v", err)
	}
	if _, _, err := svc.ManagerLogin(context.Background(), "mgrldap", "any", "manager"); !errors.Is(err, ErrAuthMethodDisabled) {
		t.Fatalf("expected ErrAuthMethodDisabled for ldap manager, got %v", err)
	}
}

func TestWebAndManagerOIDCLogin(t *testing.T) {
	db := newAuthDB(t)
	cfg := config.Default()
	cfg.Web.AuthMethods = []string{config.AuthMethodOIDC}
	cfg.Manager.AuthMethods = []string{config.AuthMethodLocal, config.AuthMethodOIDC}
	roles := &stubRoleChecker{allowed: map[string]bool{}}
	svc := NewService(db, cfg, &stubVerifier{}, roles)

	// 1. Web 首次 OIDC 登录自动创建 source=OIDC 账号。
	id := oidc.Identity{Issuer: "https://idp.example.com", Subject: "sub-1", Username: "alice", DisplayName: "Alice", Email: "alice@example.com"}
	tok, p, err := svc.WebOIDCLogin(context.Background(), id)
	if err != nil {
		t.Fatalf("WebOIDCLogin failed: %v", err)
	}
	if tok == "" || p.Source != model.SourceOIDC || p.Username != "alice" {
		t.Fatalf("unexpected principal: %+v", p)
	}
	// 二次登录复用同一用户。
	_, p2, err := svc.WebOIDCLogin(context.Background(), id)
	if err != nil || p2.ID != p.ID {
		t.Fatalf("expected same user id %s, got %+v err=%v", p.ID, p2, err)
	}

	// 2. Web OIDC 匹配已有 LDAP 账号，保留 LDAP source 与 external_id。
	ldapEmail := "bob@example.com"
	ldapUser := model.User{Username: "bob", Email: &ldapEmail, Status: "ACTIVE", Source: model.SourceLDAP, ExternalID: "uid=bob,dc=test"}
	if err := db.Create(&ldapUser).Error; err != nil {
		t.Fatal(err)
	}
	_, pbob, err := svc.WebOIDCLogin(context.Background(), oidc.Identity{
		Issuer: "https://idp.example.com", Subject: "sub-bob", Username: "bob", DisplayName: "Bob", Email: ldapEmail,
	})
	if err != nil {
		t.Fatalf("expected existing ldap user match: %v", err)
	}
	if pbob.ID != ldapUser.ID || pbob.Source != model.SourceLDAP {
		t.Fatalf("expected existing LDAP user %s, got %+v", ldapUser.ID, pbob)
	}

	// 3. Manager 首次 OIDC 登录自动建号但无 RBAC 角色时被门禁拦截。
	mgrID := oidc.Identity{Issuer: "https://idp.example.com", Subject: "sub-mgr", Username: "carol", DisplayName: "Carol", Email: "carol@example.com"}
	if _, _, err := svc.ManagerOIDCLogin(context.Background(), mgrID); !errors.Is(err, ErrRoleRequired) {
		t.Fatalf("expected ErrRoleRequired, got %v", err)
	}
	var created model.ManagerUser
	if err := db.Where("username = ?", "carol").First(&created).Error; err != nil {
		t.Fatalf("expected manager user auto-created: %v", err)
	}
	if created.Source != model.SourceOIDC {
		t.Fatalf("expected source OIDC, got %s", created.Source)
	}
	// 分配角色后 OIDC 登录成功。
	roles.allowed[created.ID] = true
	mtok, mp, err := svc.ManagerOIDCLogin(context.Background(), mgrID)
	if err != nil || mtok == "" || mp.ID != created.ID {
		t.Fatalf("expected manager oidc login success after role grant, got %+v %v", mp, err)
	}
}

func init() { slog.SetDefault(slog.Default()) }
