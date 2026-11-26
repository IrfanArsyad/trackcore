package identity

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

// TC-02-003: Argon2id PHC hashing with parameter upgrade detection.
func TestArgon2idHashAndVerify(t *testing.T) {
	h := NewHasher(1024, 1, 1)
	hash, err := h.Hash("s3cret-password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected PHC string %q", hash)
	}
	if ok, rehash := h.Verify("s3cret-password", hash, ""); !ok || rehash {
		t.Fatalf("verify: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := h.Verify("wrong", hash, ""); ok {
		t.Fatal("wrong password accepted")
	}
	other, _ := h.Hash("s3cret-password")
	if other == hash {
		t.Fatal("salt not random")
	}
	stronger := NewHasher(2048, 2, 1)
	if ok, rehash := stronger.Verify("s3cret-password", hash, ""); !ok || !rehash {
		t.Fatalf("parameter change must request rehash: ok=%v rehash=%v", ok, rehash)
	}
	for _, bad := range []string{"", "$argon2id$", "$argon2id$v=18$m=1024,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=0,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA", "$argon2i$v=19$m=1024,t=1,p=1$c2FsdHNhbHQ$aGFzaA",
		"$argon2id$v=19$m=1024,t=1,p=1,x=3$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA", "$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2hoYXNoaGFzaA",
		"plaintext"} {
		if ok, _ := h.Verify("x", bad, ""); ok {
			t.Fatalf("malformed hash %q accepted", bad)
		}
	}
}

// TC-02-003: legacy upstream PBKDF2 hashes verify and request a rehash.
func TestLegacyUpstreamHashes(t *testing.T) {
	h := NewHasher(1024, 1, 1)
	hashed, salt, err := LegacyHash("legacy-pass", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hashed, "PBKDF2WithHmacSHA256$1000$") || len(salt) != 48 {
		t.Fatalf("unexpected legacy format %q / %q", hashed, salt)
	}
	if ok, rehash := h.Verify("legacy-pass", hashed, salt); !ok || !rehash {
		t.Fatalf("legacy sha256: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := h.Verify("nope", hashed, salt); ok {
		t.Fatal("legacy wrong password accepted")
	}
	sha1Hash, sha1Salt, _ := LegacySHA1Hash("old-school")
	if ok, rehash := h.Verify("old-school", sha1Hash, sha1Salt); !ok || !rehash {
		t.Fatalf("legacy sha1: ok=%v rehash=%v", ok, rehash)
	}
	for _, c := range []struct{ hash, salt string }{
		{hashed, "zz"}, {hashed, ""}, {"PBKDF2WithHmacSHA512$1000$00", salt}, {"PBKDF2WithHmacSHA256$x$00", salt},
		{"PBKDF2WithHmacSHA256$0$00", salt}, {"nothex", salt},
	} {
		if ok, _ := h.Verify("legacy-pass", c.hash, c.salt); ok {
			t.Fatalf("invalid legacy input accepted: %+v", c)
		}
	}
}

// Independent vector: PBKDF2-HMAC-SHA256("password", "salt", c=1) from
// RFC 7914 §11, truncated to upstream's 24-byte output, in the upstream
// "PBKDF2WithHmacSHA256$<iterations>$<hex>" + hex salt storage format.
func TestLegacyFixedVector(t *testing.T) {
	const salt = "73616c74" // "salt"
	const key = "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc3548"
	h := NewHasher(1024, 1, 1)
	if ok, rehash := h.Verify("password", "PBKDF2WithHmacSHA256$1$"+key, salt); !ok || !rehash {
		t.Fatalf("RFC vector rejected: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := h.Verify("password", "PBKDF2WithHmacSHA256$1$"+strings.ToUpper(key), salt); !ok {
		t.Fatal("upper-case hex rejected")
	}
	if ok, _ := h.Verify("Password", "PBKDF2WithHmacSHA256$1$"+key, salt); ok {
		t.Fatal("case-changed password accepted")
	}
}

func TestPreferencesValidation(t *testing.T) {
	good := Preferences{Language: "id", Timezone: "Asia/Jakarta", SpeedUnit: "kn", DistanceUnit: "nmi", VolumeUnit: "impGal",
		CoordinateFormat: "dms", MapLayer: "osm", Theme: "dark"}
	var v httpx.Validation
	good.Validate(&v, "preferences.")
	if err := v.Err(); err != nil {
		t.Fatalf("valid preferences rejected: %v", err)
	}
	cases := map[string]Preferences{
		"preferences.language":         {Language: "fr"},
		"preferences.timezone":         {Timezone: "Mars/Olympus"},
		"preferences.speedUnit":        {SpeedUnit: "mps"},
		"preferences.distanceUnit":     {DistanceUnit: "ft"},
		"preferences.volumeUnit":       {VolumeUnit: "barrel"},
		"preferences.coordinateFormat": {CoordinateFormat: "utm"},
		"preferences.mapLayer":         {MapLayer: "<script>"},
		"preferences.theme":            {Theme: "neon"},
	}
	for field, p := range cases {
		var v httpx.Validation
		p.Validate(&v, "preferences.")
		if len(v.Fields) != 1 || v.Fields[0].Field != field {
			t.Fatalf("%s: got %+v", field, v.Fields)
		}
	}
	if m := good.Map(); m["timezone"] != "Asia/Jakarta" || m["theme"] != "dark" {
		t.Fatalf("map: %v", m)
	}
}

func TestUserInputValidation(t *testing.T) {
	in := UserInput{Email: Some("not-an-email"), Name: Some(""), Role: Some(auth.Role("root")), Password: Some("short"),
		DeviceLimit: Some(-5), UserLimit: Some(-2)}
	err := in.Validate(true, 10)
	if !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("want validation error, got %v", err)
	}
	fields := map[string]bool{}
	for _, f := range httpx.AsError(err).Details.([]httpx.FieldError) {
		fields[f.Field] = true
	}
	for _, f := range []string{"email", "name", "role", "password", "deviceLimit", "userLimit"} {
		if !fields[f] {
			t.Fatalf("missing field error %s in %v", f, fields)
		}
	}
	ok := UserInput{Email: Some("Driver@Example.org"), Name: Some("Driver")}
	if err := ok.Validate(true, 10); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	for _, e := range []string{"a@b", "x y@example.org", "<a@example.org>", "Name <a@example.org>", strings.Repeat("a", 250) + "@example.org"} {
		if validEmail(normalizeEmail(e)) {
			t.Fatalf("email %q accepted", e)
		}
	}
}

func TestSafeReturn(t *testing.T) {
	for in, want := range map[string]string{"": "/", "/": "/", "/map?x=1": "/map?x=1", "//evil.example": "/",
		"https://evil.example/": "/", "/\\evil": "/", "map": "/", "/a\r\nb": "/"} {
		if got := safeReturn(in); got != want {
			t.Fatalf("safeReturn(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVerifyTOTPWindowAndReplay(t *testing.T) {
	secret := "JBSWY3DPEHPK3PXP"
	now := time.Date(2026, 1, 1, 0, 0, 15, 0, time.UTC)
	code, _ := totp.GenerateCode(secret, now)
	step, ok := verifyTOTP(secret, code, 0, now)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("current code: %d %v", step, ok)
	}
	if _, ok := verifyTOTP(secret, code, step, now); ok {
		t.Fatal("replayed code accepted")
	}
	prev, _ := totp.GenerateCode(secret, now.Add(-30*time.Second))
	if _, ok := verifyTOTP(secret, prev, 0, now); !ok {
		t.Fatal("previous step rejected")
	}
	old, _ := totp.GenerateCode(secret, now.Add(-90*time.Second))
	if _, ok := verifyTOTP(secret, old, 0, now); ok {
		t.Fatal("stale code accepted")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := verifyTOTP(secret, bad, 0, now); ok {
			t.Fatalf("bad code %q accepted", bad)
		}
	}
}

func TestDiffUserRevocationRules(t *testing.T) {
	a := &User{Role: auth.RoleOperator}
	b := *a
	b.Readonly = true
	if c := diffUser(a, &b, false); c.revoke || !c.privilege {
		t.Fatalf("readonly flag: %+v", c)
	}
	b = *a
	b.Role = auth.RoleViewer
	if c := diffUser(a, &b, false); !c.revoke || !c.permissions {
		t.Fatalf("role change: %+v", c)
	}
	b = *a
	b.Disabled = true
	if c := diffUser(a, &b, false); !c.revoke {
		t.Fatalf("disable: %+v", c)
	}
	if c := diffUser(a, a, true); !c.revoke || len(c.fields) != 1 {
		t.Fatalf("password: %+v", c)
	}
}
