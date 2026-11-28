package service

import (
	"errors"
	"strings"
	"testing"
	"zeroone/model"
	"zeroone/pkg/testutil"
	"zeroone/pkg/util"
	"zeroone/utils"
)

func TestAdminPasswordChangesInvalidateSessions(t *testing.T) {
	testDB := testutil.AdminDB(t)
	t.Setenv("JWT_SECRET", "admin-service-test-secret")
	if err := util.InitJWTSecret(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	admin := model.Admin{Username: "admin", PasswordHash: utils.HashPassword("old-password"), Status: 1}
	if err := testDB.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	svc := NewAdminService(testDB)
	token, err := svc.Login(model.LoginReq{Username: "admin", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := util.ParseToken(token)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, new string }{
		{"wrong", "new-password"}, {"old-password", "short"}, {"old-password", "old-password"}, {"old-password", strings.Repeat("x", 73)},
	} {
		if err := svc.ChangePassword(&admin, tc.old, tc.new); err == nil {
			t.Fatal("invalid password change accepted")
		}
	}
	if err := svc.ChangePassword(&admin, "old-password", "new-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateSession(claims); !errors.Is(err, ErrAdminSessionExpired) {
		t.Fatal("old session still valid")
	}
	if err := svc.ChangePassword(&admin, "old-password", "other-password"); !errors.Is(err, ErrAdminSessionExpired) {
		t.Fatal("stale update accepted")
	}
	if _, err := svc.Login(model.LoginReq{Username: "admin", Password: "old-password"}); err == nil {
		t.Fatal("old password accepted")
	}
	if _, err := svc.Login(model.LoginReq{Username: "admin", Password: "new-password"}); err != nil {
		t.Fatal(err)
	}
	if err := testDB.Model(&admin).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(model.LoginReq{Username: "admin", Password: "new-password"}); err == nil {
		t.Fatal("disabled account accepted")
	}
}
