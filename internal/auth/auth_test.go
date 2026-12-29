package auth

import (
	"strings"
	"testing"
	"time"
)

func TestHashRoundTrip(t *testing.T) {
	h, err := Hash(t.Context(), "správne heslo 1")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := Verify(t.Context(), "správne heslo 1", h); !ok || err != nil {
		t.Errorf("right password: %v, %v", ok, err)
	}
	if ok, _ := Verify(t.Context(), "zlé heslo 12345", h); ok {
		t.Error("wrong password accepted")
	}
	for _, bad := range []string{"", "x", "$argon2id$v=19$m=0,t=0,p=0$AAAA$AAAA", strings.Replace(h, "argon2id", "argon2i", 1), h[:40]} {
		if ok, err := Verify(t.Context(), "správne heslo 1", bad); ok || err == nil {
			t.Errorf("malformed hash %q: %v, %v", bad, ok, err)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, want := range map[string]bool{
		"kratke":                  false,
		"aaaaaaaaaaaaaaaa":        false,
		"password1234":            false,
		"martinmartin12":          false,
		"zelený traktor na lúke":  true,
		"mT9#kfP2vQx7":            true,
		strings.Repeat("ab", 600): false,
	} {
		if got := CheckPassword(pw, "martin") == nil; got != want {
			t.Errorf("CheckPassword(%.20q) ok = %v, want %v", pw, got, want)
		}
	}
}

func TestTOTPVectors(t *testing.T) { // RFC 6238 appendix B, last six digits
	secret := []byte("12345678901234567890")
	for unix, code := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		step, ok := CheckTOTP(secret, code, 0, time.Unix(unix, 0))
		if !ok {
			t.Errorf("code %s at %d refused", code, unix)
			continue
		}
		if _, ok := CheckTOTP(secret, code, step, time.Unix(unix, 0)); ok {
			t.Errorf("code %s was accepted twice", code)
		}
	}
	if _, ok := CheckTOTP(secret, "287082", 0, time.Unix(59+120, 0)); ok {
		t.Error("old code accepted")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(3, 10*time.Second)
	l.now = func() time.Time { return now }
	for range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatal("blocked too early")
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait <= 0 || wait > 10*time.Second {
		t.Fatalf("fourth attempt: %v, wait %v", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("another key is affected")
	}
	now = now.Add(11 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Error("did not recover")
	}
}

func TestIPKey(t *testing.T) {
	if IPKey("2001:db8:1:2:3::1") != IPKey("2001:db8:1:2:ffff::9") {
		t.Error("one /64 gives two keys")
	}
	if IPKey("::ffff:10.0.0.1") != "10.0.0.1" {
		t.Error("mapped IPv4 not unwrapped")
	}
}

func TestIDs(t *testing.T) {
	if !ValidID(NewID()) || ValidID("../../etc/passwd") || ValidID(NewID()[:31]+"G") {
		t.Error("id validation")
	}
	c := NewRecoveryCodes()
	if len(c) != 10 || len(NormalizeRecovery(c[0])) != 16 || c[0] == c[1] {
		t.Errorf("codes %v", c)
	}
}
