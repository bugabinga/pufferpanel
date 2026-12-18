package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/pquerna/otp/totp"
	"github.com/pufferpanel/pufferpanel/v3/models"
	"github.com/pufferpanel/pufferpanel/v3/scopes"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const otpTestPassword = "correct horse battery staple"

func otpTestDB(t *testing.T) *gorm.DB {
	t.Helper()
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
	if err := db.AutoMigrate(&models.User{}, &models.Permissions{}, &models.Session{}, &models.RecoveryCode{}, &models.WebauthnCredential{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// otpTestUser returns a user that logs in with a password and has OTP enabled,
// like a panel user that set up two factor auth.
func otpTestUser(t *testing.T, db *gorm.DB, name string) (*models.User, string) {
	t.Helper()
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "pufferpanel", AccountName: name + "@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(otpTestPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	user := &models.User{
		Username:       name,
		Email:          name + "@example.test",
		HashedPassword: string(hashed),
		OtpSecret:      key.Secret(),
		OtpActive:      true,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	permission := &models.Permissions{UserId: &user.ID, Scopes: []*scopes.Scope{scopes.ScopeLogin}}
	if err := db.Create(permission).Error; err != nil {
		t.Fatal(err)
	}
	return user, key.Secret()
}

// otpTestRouter mirrors the session wiring from cmd/run.go so OtpPost sees a
// real session store, plus a route that fabricates the session shapes older
// panel versions and PasskeyStart write.
func otpTestRouter(t *testing.T, db *gorm.DB, email string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store := cookie.NewStore([]byte("pufferpanel-auth-otp-test-key-00"))
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(sessions.Sessions("session", store))
	router.Use(func(c *gin.Context) {
		c.Set("db", db)
		c.Next()
	})
	router.POST("/login", LoginPost)
	router.POST("/otp", OtpPost)
	router.POST("/fabricate-session", func(c *gin.Context) {
		session := sessions.Default(c)
		session.Set("user", email)
		if c.Query("time") == "1" {
			session.Set("time", time.Now().Unix())
		}
		if err := session.Save(); err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return router
}

func otpRequest(t *testing.T, router *gin.Engine, path string, body interface{}, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	for _, c := range cookies {
		request.AddCookie(c)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func otpLatestCookie(t *testing.T, recorder *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	var latest *http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == name {
			latest = cookie
		}
	}
	if latest == nil {
		t.Fatalf("response did not set %q cookie: %v", name, recorder.Header().Values("Set-Cookie"))
	}
	return latest
}

func otpCurrentCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestOtpPost(t *testing.T) {
	// a TOTP code is only valid for one 30 second step, so a test that
	// straddles a rollover would look like a replay failure; wait for a
	// fresh step if we are at the edge of one
	if seconds := time.Now().UTC().Unix() % 30; seconds >= 29 {
		time.Sleep(time.Duration(31-seconds) * time.Second)
	}

	t.Run("a valid code logs in and cannot be replayed", func(t *testing.T) {
		db := otpTestDB(t)
		user, secret := otpTestUser(t, db, "otp_http_replay")
		router := otpTestRouter(t, db, user.Email)

		login := otpRequest(t, router, "/login", LoginRequestData{Email: user.Email, Password: otpTestPassword}, nil)
		if login.Code != http.StatusOK {
			t.Fatalf("login status = %d, want %d", login.Code, http.StatusOK)
		}
		result := &LoginResponse{}
		if err := json.NewDecoder(login.Body).Decode(result); err != nil {
			t.Fatal(err)
		}
		if !result.NeedsSecondFactor {
			t.Fatal("login response did not request the OTP second factor")
		}
		session := otpLatestCookie(t, login, "session")

		otp := otpRequest(t, router, "/otp", OtpRequestData{Token: otpCurrentCode(t, secret)}, []*http.Cookie{session})
		if otp.Code != http.StatusOK {
			t.Fatalf("otp status = %d, want %d", otp.Code, http.StatusOK)
		}
		if otpLatestCookie(t, otp, "puffer_auth").Value == "" {
			t.Fatal("successful otp login did not issue a session token")
		}

		replay := otpRequest(t, router, "/otp", OtpRequestData{Token: otpCurrentCode(t, secret)}, []*http.Cookie{session})
		if replay.Code != http.StatusBadRequest {
			t.Fatalf("replayed otp status = %d, want %d", replay.Code, http.StatusBadRequest)
		}
	})

	t.Run("wrong guesses below the threshold do not punish the right code", func(t *testing.T) {
		db := otpTestDB(t)
		user, secret := otpTestUser(t, db, "otp_http_threshold")
		router := otpTestRouter(t, db, user.Email)

		login := otpRequest(t, router, "/login", LoginRequestData{Email: user.Email, Password: otpTestPassword}, nil)
		if login.Code != http.StatusOK {
			t.Fatalf("login status = %d, want %d", login.Code, http.StatusOK)
		}
		session := otpLatestCookie(t, login, "session")

		for i := 0; i < 4; i++ {
			wrong := otpRequest(t, router, "/otp", OtpRequestData{Token: fmt.Sprintf("00000%d", i)}, []*http.Cookie{session})
			if wrong.Code != http.StatusBadRequest {
				t.Fatalf("wrong attempt %d status = %d, want %d", i, wrong.Code, http.StatusBadRequest)
			}
			session = otpLatestCookie(t, wrong, "session")
		}

		// attempts below the lockout threshold do not burn the step, so the
		// legitimate user still gets in with the right code
		recovered := otpRequest(t, router, "/otp", OtpRequestData{Token: otpCurrentCode(t, secret)}, []*http.Cookie{session})
		if recovered.Code != http.StatusOK {
			t.Fatalf("correct code after four wrong attempts status = %d, want %d", recovered.Code, http.StatusOK)
		}
	})

	t.Run("a wrong guess at the threshold burns the code until rollover", func(t *testing.T) {
		db := otpTestDB(t)
		user, secret := otpTestUser(t, db, "otp_http_lockout")
		router := otpTestRouter(t, db, user.Email)

		login := otpRequest(t, router, "/login", LoginRequestData{Email: user.Email, Password: otpTestPassword}, nil)
		if login.Code != http.StatusOK {
			t.Fatalf("login status = %d, want %d", login.Code, http.StatusOK)
		}
		session := otpLatestCookie(t, login, "session")

		for i := 0; i < 5; i++ {
			wrong := otpRequest(t, router, "/otp", OtpRequestData{Token: fmt.Sprintf("00000%d", i)}, []*http.Cookie{session})
			if wrong.Code != http.StatusBadRequest {
				t.Fatalf("wrong attempt %d status = %d, want %d", i, wrong.Code, http.StatusBadRequest)
			}
			session = otpLatestCookie(t, wrong, "session")
		}

		// the sixth wrong guess trips the lockout and marks the current step
		// as consumed, so even the right code cannot be used for it anymore
		burned := otpRequest(t, router, "/otp", OtpRequestData{Token: "000005"}, []*http.Cookie{session})
		if burned.Code != http.StatusBadRequest {
			t.Fatalf("sixth wrong guess status = %d, want %d", burned.Code, http.StatusBadRequest)
		}

		// a brand new login session must stay locked out too: the burn is on
		// the account, not the cookie
		relogin := otpRequest(t, router, "/login", LoginRequestData{Email: user.Email, Password: otpTestPassword}, nil)
		if relogin.Code != http.StatusOK {
			t.Fatalf("relogin status = %d, want %d", relogin.Code, http.StatusOK)
		}
		freshSession := otpLatestCookie(t, relogin, "session")
		stillLocked := otpRequest(t, router, "/otp", OtpRequestData{Token: otpCurrentCode(t, secret)}, []*http.Cookie{freshSession})
		if stillLocked.Code != http.StatusBadRequest {
			t.Fatalf("otp status on fresh session after lockout = %d, want %d", stillLocked.Code, http.StatusBadRequest)
		}
	})

	t.Run("sessions without attempt counts do not panic", func(t *testing.T) {
		db := otpTestDB(t)
		user, secret := otpTestUser(t, db, "otp_http_legacy")
		router := otpTestRouter(t, db, user.Email)

		// a session written by a panel version without attempt tracking has
		// the user and timestamp, but no otpAttempts value
		fabricated := otpRequest(t, router, "/fabricate-session?time=1", nil, nil)
		if fabricated.Code != http.StatusNoContent {
			t.Fatalf("fabricate status = %d, want %d", fabricated.Code, http.StatusNoContent)
		}
		session := otpLatestCookie(t, fabricated, "session")

		wrong := otpRequest(t, router, "/otp", OtpRequestData{Token: "000000"}, []*http.Cookie{session})
		if wrong.Code != http.StatusBadRequest {
			t.Fatalf("wrong code on legacy session status = %d, want %d (a panic answers 500)", wrong.Code, http.StatusBadRequest)
		}
		updated := otpLatestCookie(t, wrong, "session")

		correct := otpRequest(t, router, "/otp", OtpRequestData{Token: otpCurrentCode(t, secret)}, []*http.Cookie{updated})
		if correct.Code != http.StatusOK {
			t.Fatalf("correct code on legacy session status = %d, want %d", correct.Code, http.StatusOK)
		}
	})

	t.Run("sessions without a timestamp answer expired, not a panic", func(t *testing.T) {
		db := otpTestDB(t)
		user, _ := otpTestUser(t, db, "otp_http_passkey_shape")
		router := otpTestRouter(t, db, user.Email)

		// PasskeyStart writes the user without a timestamp, and OtpPost must
		// reject that session instead of panicking on the missing value
		fabricated := otpRequest(t, router, "/fabricate-session", nil, nil)
		if fabricated.Code != http.StatusNoContent {
			t.Fatalf("fabricate status = %d, want %d", fabricated.Code, http.StatusNoContent)
		}
		session := otpLatestCookie(t, fabricated, "session")

		response := otpRequest(t, router, "/otp", OtpRequestData{Token: "000000"}, []*http.Cookie{session})
		if response.Code != http.StatusBadRequest {
			t.Fatalf("otp status on timestamp-less session = %d, want %d (a panic answers 500)", response.Code, http.StatusBadRequest)
		}
	})
}
