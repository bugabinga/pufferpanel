package services

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	webauthnProto "github.com/go-webauthn/webauthn/protocol"
	webauthn "github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/totp"
	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/config"
	"github.com/pufferpanel/pufferpanel/v3/models"
	"github.com/stretchr/testify/assert"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUserWebAuthnRelyingPartyConfig(t *testing.T) {
	originalMasterURL := config.MasterUrl.Value()
	originalCompanyName := config.CompanyName.Value()
	t.Cleanup(func() {
		_ = config.MasterUrl.Set(originalMasterURL, false)
		_ = config.CompanyName.Set(originalCompanyName, false)
	})
	if err := config.CompanyName.Set("PufferPanel test", false); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		masterURL string
		wantRPID  string
		wantErr   bool
	}{
		{name: "https default port", masterURL: "https://panel.example.test", wantRPID: "panel.example.test"},
		{name: "https non-default port", masterURL: "https://panel.example.test:8443", wantRPID: "panel.example.test"},
		{name: "localhost", masterURL: "https://localhost:8443", wantRPID: "localhost"},
		{name: "invalid URL", masterURL: "://invalid", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := config.MasterUrl.Set(tt.masterURL, false); err != nil {
				t.Fatal(err)
			}

			webAuthn, err := (&User{}).webAuthn()
			if tt.wantErr {
				if err == nil {
					t.Fatal("webAuthn() error = nil, want parse error")
				}
				return
			}
			if err != nil {
				t.Fatalf("webAuthn() error = %v", err)
			}

			if got := webAuthn.Config.RPID; got != tt.wantRPID {
				t.Errorf("RPID = %q, want %q", got, tt.wantRPID)
			}
			if got := webAuthn.Config.RPOrigins; len(got) != 1 || got[0] != tt.masterURL {
				t.Errorf("RPOrigins = %q, want [%q]", got, tt.masterURL)
			}
			if got := webAuthn.Config.RPDisplayName; got != "PufferPanel test" {
				t.Errorf("RPDisplayName = %q, want %q", got, "PufferPanel test")
			}
		})
	}
}

func TestUserDeletePasskeyIsScopedToOwner(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.AutoMigrate(&models.User{}, &models.WebauthnCredential{}); err != nil {
		t.Fatal(err)
	}

	owner := &models.User{Username: "passkey_owner", Email: "owner@example.test", HashedPassword: "notarealhash"}
	other := &models.User{Username: "passkey_victim", Email: "victim@example.test", HashedPassword: "notarealhash"}
	for _, u := range []*models.User{owner, other} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}

	rawID := []byte("credential-id-one")
	stored := &models.WebauthnCredential{
		ID:         webauthnProto.URLEncodedBase64(rawID),
		Name:       "victim key",
		UserId:     other.ID,
		Credential: webauthn.Credential{ID: rawID, PublicKey: []byte("pk"), AttestationType: "none"},
	}
	if err := db.Create(stored).Error; err != nil {
		t.Fatal(err)
	}

	us := &User{DB: db}
	encodedID := base64.RawURLEncoding.EncodeToString(rawID)

	// a different user attempting to delete the credential must not remove it
	if err := us.DeletePasskey(owner.ID, encodedID); err != nil {
		t.Fatalf("DeletePasskey by non-owner returned error: %v", err)
	}
	var count int64
	if err := db.Model(&models.WebauthnCredential{}).Where("user_id = ?", other.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if !assert.EqualValues(t, 1, count, "non-owner delete removed the victim credential") {
		return
	}

	// the actual owner can delete it
	if err := us.DeletePasskey(other.ID, encodedID); err != nil {
		t.Fatalf("DeletePasskey by owner returned error: %v", err)
	}
	if err := db.Model(&models.WebauthnCredential{}).Where("user_id = ?", other.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	assert.EqualValues(t, 0, count, "owner delete did not remove the credential")
}

func TestValidOtp(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.AutoMigrate(&models.User{}, &models.RecoveryCode{}); err != nil {
		t.Fatal(err)
	}

	// a TOTP code is only valid for one 30 second step, so a test that
	// straddles a rollover would look like a replay failure; wait for a
	// fresh step if we are at the edge of one
	if seconds := time.Now().UTC().Unix() % 30; seconds >= 29 {
		time.Sleep(time.Duration(31-seconds) * time.Second)
	}

	us := &User{DB: db}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "pufferpanel", AccountName: "otp@example.test"})
	if err != nil {
		t.Fatal(err)
	}

	createOtpUser := func(name string) *models.User {
		t.Helper()
		user := &models.User{
			Username:       name,
			Email:          name + "@example.test",
			HashedPassword: "notarealhash",
			OtpSecret:      key.Secret(),
			OtpActive:      true,
		}
		if err := db.Create(user).Error; err != nil {
			t.Fatal(err)
		}
		return user
	}

	currentCode := func() string {
		t.Helper()
		code, err := totp.GenerateCode(key.Secret(), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return code
	}

	t.Run("inactive otp is rejected even with a valid code", func(t *testing.T) {
		user := createOtpUser("otp_inactive")
		user.OtpActive = false
		if err := db.Save(user).Error; err != nil {
			t.Fatal(err)
		}

		_, err := us.ValidOtp(user.Email, currentCode(), false)
		if !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("ValidOtp for user without otp enabled = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}
		if user.OtpLastValid != 0 {
			t.Errorf("rejected login wrote OtpLastValid = %d, want 0", user.OtpLastValid)
		}
	})

	t.Run("a code cannot be replayed in the same step", func(t *testing.T) {
		user := createOtpUser("otp_replay")
		code := currentCode()

		if _, err := us.ValidOtp(user.Email, code, false); err != nil {
			t.Fatalf("ValidOtp with fresh code = %v, want nil", err)
		}
		if _, err := us.ValidOtp(user.Email, code, false); !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("replayed code = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}

		loaded := &models.User{}
		if err := db.Where("email = ?", user.Email).First(loaded).Error; err != nil {
			t.Fatal(err)
		}
		if loaded.OtpLastValid != otpTimeStepCount(time.Now()) {
			t.Errorf("OtpLastValid = %d, want %d", loaded.OtpLastValid, otpTimeStepCount(time.Now()))
		}
	})

	t.Run("lockout burns the current code on a wrong guess", func(t *testing.T) {
		user := createOtpUser("otp_lockout")

		if _, err := us.ValidOtp(user.Email, "000000", true); !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("wrong code under lockout = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}
		// the correct code for this step must now fail too, because the
		// failed guess marked the step as consumed
		if _, err := us.ValidOtp(user.Email, currentCode(), true); !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("correct code after lockout burn = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}
	})

	t.Run("a wrong guess without lockout keeps the step usable", func(t *testing.T) {
		user := createOtpUser("otp_no_lockout")

		if _, err := us.ValidOtp(user.Email, "000000", false); !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("wrong code without lockout = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}
		loaded := &models.User{}
		if err := db.Where("email = ?", user.Email).First(loaded).Error; err != nil {
			t.Fatal(err)
		}
		if loaded.OtpLastValid != 0 {
			t.Fatalf("wrong guess without lockout burned the step: OtpLastValid = %d, want 0", loaded.OtpLastValid)
		}
		if _, err := us.ValidOtp(user.Email, currentCode(), false); err != nil {
			t.Fatalf("correct code after unlocked wrong guess = %v, want nil", err)
		}
	})

	t.Run("recovery codes are single use", func(t *testing.T) {
		user := createOtpUser("otp_recovery")
		recoveryCode := &models.RecoveryCode{UserId: user.ID}
		if err := recoveryCode.SetCode("recovery-code-one"); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(recoveryCode).Error; err != nil {
			t.Fatal(err)
		}

		if _, err := us.ValidOtp(user.Email, "recovery-code-one", false); err != nil {
			t.Fatalf("ValidOtp with recovery code = %v, want nil", err)
		}
		if _, err := us.ValidOtp(user.Email, "recovery-code-one", false); !errors.Is(err, pufferpanel.ErrInvalidCredentials) {
			t.Fatalf("reused recovery code = %v, want %v", err, pufferpanel.ErrInvalidCredentials)
		}
	})
}
