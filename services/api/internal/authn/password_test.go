package authn

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestHashPasswordRoundTrip(t *testing.T) {
	const pw = "correct horse battery staple"
	hash, err := HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Fatalf("unexpected PHC header: %s", hash)
	}
	ok, needsRehash, err := VerifyPassword(hash, pw)
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatal("正确密码未被识别")
	}
	if needsRehash {
		t.Fatal("当前参数不应触发 rehash")
	}

	ok, _, err = VerifyPassword(hash, pw+"x")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if ok {
		t.Fatal("错误密码被放行")
	}
}

func TestHashPasswordIsSalted(t *testing.T) {
	h1, err := HashPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}
	h2, err := HashPassword("same-password")
	if err != nil {
		t.Fatal(err)
	}
	if h1 == h2 {
		t.Fatal("两次哈希结果相同，说明没有随机盐")
	}
}

func TestVerifyPasswordDetectsRehashNeed(t *testing.T) {
	// 模拟一个用旧参数（内存减半）生成的哈希
	old := buildHash(t, "legacy-password", 32*1024, 2, 2)
	ok, needsRehash, err := VerifyPassword(old, "legacy-password")
	if err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if !ok {
		t.Fatal("旧参数哈希校验失败")
	}
	if !needsRehash {
		t.Fatal("旧参数应触发 rehash")
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"plain-text",
		"$argon2id$v=19$m=65536,t=2,p=2$only-five-parts",
		"$argon2i$v=19$m=65536,t=2,p=2$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=0,t=0,p=0$c2FsdA$aGFzaA",
	} {
		if _, _, err := VerifyPassword(bad, "whatever"); err == nil {
			t.Fatalf("畸形哈希未报错: %q", bad)
		}
	}
}

func TestDummyVerifyDoesNotPanic(t *testing.T) {
	VerifyDummy("anything")
	VerifyDummy("")
}

// buildHash 用指定参数生成 PHC 字符串，仅用于测试旧参数兼容路径。
func buildHash(t *testing.T, password string, memory, iterations uint32, threads uint8) string {
	t.Helper()
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	key := argon2.IDKey([]byte(password), salt, iterations, memory, threads, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memory, iterations, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
}
