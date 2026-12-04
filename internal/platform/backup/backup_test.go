package backup

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

func seal(t *testing.T, plain, key []byte) []byte {
	t.Helper()
	r, err := Encrypt(bytes.NewReader(plain), key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func open(sealed, key []byte) ([]byte, error) {
	r, err := Decrypt(bytes.NewReader(sealed), key)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestRoundTripAndExactSize(t *testing.T) {
	key := testKey(t)
	for _, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 2*chunkSize + 17} {
		plain := make([]byte, n)
		rand.Read(plain)
		sealed := seal(t, plain, key)
		if int64(len(sealed)) != EncryptedSize(int64(n)) {
			t.Fatalf("size %d: sealed %d, predicted %d", n, len(sealed), EncryptedSize(int64(n)))
		}
		got, err := open(sealed, key)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("size %d: round trip failed: %v", n, err)
		}
	}
}

func TestSameInputProducesDifferentCiphertext(t *testing.T) {
	key := testKey(t)
	plain := []byte("same dump")
	if bytes.Equal(seal(t, plain, key), seal(t, plain, key)) {
		t.Fatal("ciphertext must use a fresh salt and nonce prefix")
	}
}

func TestRejectsTamperingTruncationReorderAndWrongKey(t *testing.T) {
	key := testKey(t)
	plain := make([]byte, 3*chunkSize+100)
	rand.Read(plain)
	sealed := seal(t, plain, key)
	first := headerSize
	second := first + sealedChunk
	third := second + sealedChunk

	flipped := bytes.Clone(sealed)
	flipped[len(flipped)/2] ^= 1
	swapped := bytes.Clone(sealed)
	copy(swapped[first:second], sealed[second:third])
	copy(swapped[second:third], sealed[first:second])
	header := bytes.Clone(sealed)
	header[len(magic)] ^= 1

	cases := map[string][]byte{
		"flipped byte":        flipped,
		"swapped chunks":      swapped,
		"header changed":      header,
		"last chunk dropped":  sealed[:third+sealedChunk],
		"cut inside chunk":    sealed[:second+100],
		"cut at chunk border": sealed[:second],
		"appended bytes":      append(bytes.Clone(sealed), 0),
		"header only":         sealed[:headerSize],
		"empty":               nil,
	}
	for name, input := range cases {
		if _, err := open(input, key); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: got %v, want ErrCorrupt", name, err)
		}
	}
	if _, err := open(sealed, testKey(t)); !errors.Is(err, ErrCorrupt) {
		t.Errorf("wrong key: got %v", err)
	}
}

func TestEncryptRejectsBadKey(t *testing.T) {
	if _, err := Encrypt(strings.NewReader("x"), make([]byte, 16)); err == nil {
		t.Fatal("short key accepted")
	}
}

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func validEnv() map[string]string {
	return map[string]string{
		"BACKUP_S3_REGION":      "ap-southeast-1",
		"BACKUP_S3_BUCKET":      "estude-backups",
		"BACKUP_S3_ACCESS_KEY":  "access",
		"BACKUP_S3_SECRET_KEY":  "secret",
		"BACKUP_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
	}
}

func TestConfigDefaults(t *testing.T) {
	c, err := parseConfig(env(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Endpoint != "https://s3.ap-southeast-1.amazonaws.com" || c.Prefix != "estude-saas/postgres/" || c.Mode != ModeCompliance || c.RetentionDays != 35 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestConfigRejectsUnsafeValues(t *testing.T) {
	for name, override := range map[string]map[string]string{
		"missing bucket":     {"BACKUP_S3_BUCKET": ""},
		"endpoint path":      {"BACKUP_S3_ENDPOINT": "https://s3.example.com/bucket"},
		"endpoint userinfo":  {"BACKUP_S3_ENDPOINT": "https://a:b@s3.example.com"},
		"absolute prefix":    {"BACKUP_S3_PREFIX": "/backups/"},
		"prefix traversal":   {"BACKUP_S3_PREFIX": "backups/../tenants/"},
		"prefix no slash":    {"BACKUP_S3_PREFIX": "backups"},
		"unknown mode":       {"BACKUP_LOCK_MODE": "LEGAL"},
		"zero retention":     {"BACKUP_RETENTION_DAYS": "0"},
		"too long retention": {"BACKUP_RETENTION_DAYS": "3651"},
		"short key":          {"BACKUP_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 16))},
		"key not base64":     {"BACKUP_ENCRYPTION_KEY": "not-base64!"},
	} {
		values := validEnv()
		for k, v := range override {
			values[k] = v
		}
		if _, err := parseConfig(env(values)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRetainUntilRoundsUpToSecond(t *testing.T) {
	now := time.Date(2026, 12, 4, 2, 0, 0, 500, time.FixedZone("ICT", 7*3600))
	want := time.Date(2027, 1, 7, 19, 0, 1, 0, time.UTC)
	if got := RetainUntil(now, 35); !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestObjectKeyStaysUnderPrefix(t *testing.T) {
	s := &Store{cfg: Config{Prefix: "estude-saas/postgres/"}}
	key, err := s.objectKey("database", time.Date(2026, 12, 4, 2, 15, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "estude-saas/postgres/2026/12/04/database-20261204T021500Z-") || !strings.HasSuffix(key, objectSuffix) {
		t.Fatalf("unexpected key %q", key)
	}
}
