package service

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"caddy-proxy-ui/internal/store"
)

func newTestAuth(t *testing.T) *AuthService {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	a := NewAuthService(st)
	if err := a.Setup("admin", "password123"); err != nil {
		t.Fatal(err)
	}
	return a
}

func currentCode(t *testing.T, secret string, offset time.Duration) string {
	t.Helper()
	key, err := totpEncoding.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return totpCode(key, uint64(time.Now().Add(offset).Unix())/totpPeriod)
}

func enableTOTP(t *testing.T, a *AuthService) string {
	t.Helper()
	secret, _, err := a.BeginTOTPSetup("password123")
	if err != nil {
		t.Fatal(err)
	}
	// Use the previous step's code so the next "current" code is still
	// spendable afterwards.
	if err := a.EnableTOTP(currentCode(t, secret, -totpPeriod*time.Second), ""); err != nil {
		t.Fatal(err)
	}
	return secret
}

func TestLoginWithoutTOTPIssuesSession(t *testing.T) {
	a := newTestAuth(t)
	res, err := a.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if res.Token == "" || res.TOTPChallenge != "" {
		t.Fatalf("want token and no challenge, got %+v", res)
	}
	if !a.ValidateSession(res.Token) {
		t.Fatal("session should be valid")
	}
}

func TestTOTPSetupRequiresValidCode(t *testing.T) {
	a := newTestAuth(t)
	if _, _, err := a.BeginTOTPSetup("wrong-password"); !errors.Is(err, ErrCurrentPasswordIncorrect) {
		t.Fatalf("want ErrCurrentPasswordIncorrect, got %v", err)
	}
	if _, _, err := a.BeginTOTPSetup("password123"); err != nil {
		t.Fatal(err)
	}
	if err := a.EnableTOTP("000000", ""); !errors.Is(err, ErrInvalidTOTPCode) {
		t.Fatalf("want ErrInvalidTOTPCode, got %v", err)
	}
	if on, _ := a.TOTPEnabled(); on {
		t.Fatal("a failed confirmation must not enable two-factor")
	}
}

func TestLoginWithTOTP(t *testing.T) {
	a := newTestAuth(t)
	secret := enableTOTP(t, a)

	res, err := a.Login("admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if res.Token != "" || res.TOTPChallenge == "" {
		t.Fatalf("want challenge and no token, got %+v", res)
	}

	if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, "000000"); !errors.Is(err, ErrInvalidTOTPCode) {
		t.Fatalf("want ErrInvalidTOTPCode, got %v", err)
	}

	code := currentCode(t, secret, 0)
	token, err := a.CompleteTOTPLogin(res.TOTPChallenge, code)
	if err != nil {
		t.Fatal(err)
	}
	if !a.ValidateSession(token) {
		t.Fatal("session should be valid")
	}

	// The challenge is single-use, and so is the code.
	if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, code); !errors.Is(err, ErrTOTPChallengeInvalid) {
		t.Fatalf("want ErrTOTPChallengeInvalid for reused challenge, got %v", err)
	}
	res2, _ := a.Login("admin", "password123")
	if _, err := a.CompleteTOTPLogin(res2.TOTPChallenge, code); !errors.Is(err, ErrInvalidTOTPCode) {
		t.Fatalf("want ErrInvalidTOTPCode for replayed code, got %v", err)
	}
}

func TestTOTPChallengeAttemptCap(t *testing.T) {
	a := newTestAuth(t)
	secret := enableTOTP(t, a)
	res, _ := a.Login("admin", "password123")

	for i := 0; i < totpChallengeMaxAttempts-1; i++ {
		if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, "000000"); !errors.Is(err, ErrInvalidTOTPCode) {
			t.Fatalf("attempt %d: want ErrInvalidTOTPCode, got %v", i, err)
		}
	}
	if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, "000000"); !errors.Is(err, ErrTOTPChallengeInvalid) {
		t.Fatalf("want challenge burned after %d attempts, got %v", totpChallengeMaxAttempts, err)
	}
	if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, currentCode(t, secret, 0)); !errors.Is(err, ErrTOTPChallengeInvalid) {
		t.Fatalf("a burned challenge must not accept even a correct code, got %v", err)
	}
}

func TestDisableTOTPAndResetPassword(t *testing.T) {
	a := newTestAuth(t)
	secret := enableTOTP(t, a)

	if err := a.DisableTOTP("wrong-password", currentCode(t, secret, 0)); !errors.Is(err, ErrCurrentPasswordIncorrect) {
		t.Fatalf("want ErrCurrentPasswordIncorrect, got %v", err)
	}
	if err := a.DisableTOTP("password123", currentCode(t, secret, 0)); err != nil {
		t.Fatal(err)
	}
	if on, _ := a.TOTPEnabled(); on {
		t.Fatal("two-factor should be off")
	}

	enableTOTP(t, a)
	if err := a.ResetPassword("newpassword123"); err != nil {
		t.Fatal(err)
	}
	if on, _ := a.TOTPEnabled(); on {
		t.Fatal("reset-password should turn two-factor off")
	}
}

// Fresh challenges don't reset the count of wrong codes.
func TestTOTPAccountLockout(t *testing.T) {
	a := newTestAuth(t)
	secret := enableTOTP(t, a)

	for i := 0; i < totpMaxFailures; i++ {
		res, _ := a.Login("admin", "password123")
		if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, "000000"); !errors.Is(err, ErrInvalidTOTPCode) {
			t.Fatalf("attempt %d: want ErrInvalidTOTPCode, got %v", i, err)
		}
	}
	res, _ := a.Login("admin", "password123")
	if _, err := a.CompleteTOTPLogin(res.TOTPChallenge, currentCode(t, secret, 0)); !errors.Is(err, ErrTOTPLocked) {
		t.Fatalf("want ErrTOTPLocked even for a correct code, got %v", err)
	}
}

func TestEnableTOTPSignsOutOtherSessions(t *testing.T) {
	a := newTestAuth(t)
	mine, _ := a.Login("admin", "password123")
	other, _ := a.Login("admin", "password123")

	secret, _, err := a.BeginTOTPSetup("password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.EnableTOTP(currentCode(t, secret, 0), mine.Token); err != nil {
		t.Fatal(err)
	}
	if !a.ValidateSession(mine.Token) {
		t.Error("the enabling session should stay signed in")
	}
	if a.ValidateSession(other.Token) {
		t.Error("other sessions should be signed out")
	}
}

// The password step is the factor worth guessing, so it gets the same
// account-wide cap the two-factor step already had.
func TestLoginLockoutAfterRepeatedWrongPasswords(t *testing.T) {
	a := newTestAuth(t)

	for i := range loginMaxFailures {
		if _, err := a.Login("admin", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: want ErrInvalidCredentials, got %v", i, err)
		}
	}
	// Even the correct password is refused once the cap is hit — the point
	// is to stop the guessing, not to grade each attempt on its own.
	if _, err := a.Login("admin", "password123"); !errors.Is(err, ErrLoginLocked) {
		t.Fatalf("want ErrLoginLocked, got %v", err)
	}
}

// A wrong username must count too, or the cap is dodged by varying it.
func TestLoginLockoutCountsWrongUsernames(t *testing.T) {
	a := newTestAuth(t)

	for i := range loginMaxFailures {
		if _, err := a.Login("nobody", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: want ErrInvalidCredentials, got %v", i, err)
		}
	}
	if _, err := a.Login("admin", "password123"); !errors.Is(err, ErrLoginLocked) {
		t.Fatalf("want ErrLoginLocked, got %v", err)
	}
}

// The cap has to hold against requests arriving together, not just one
// after another: a failure is recorded only once its bcrypt compare
// returns, so a check that read the count before the compare and wrote it
// after would let a whole burst through at once — and each of those
// compares is ~70ms of CPU on a box with two cores.
func TestLoginSlotsAreReservedBeforeTheCompare(t *testing.T) {
	a := newTestAuth(t)

	for i := range loginMaxFailures {
		if !a.beginLogin() {
			t.Fatalf("attempt %d was refused while %d should still be free", i+1, loginMaxFailures)
		}
	}
	if a.beginLogin() {
		t.Error("an attempt past the cap must be refused before bcrypt runs, not after")
	}

	// Giving a slot back makes room again — a signed-in admin must not
	// spend one for longer than their own request takes.
	a.endLogin()
	if !a.beginLogin() {
		t.Error("a released slot must be reusable")
	}
}
