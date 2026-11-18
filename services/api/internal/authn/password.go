package authn

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// 参数偏保守但足够：64 MiB 内存、2 轮迭代，单次约 60–120ms。
// 调参前先测本机耗时，别把登录做成 DoS 入口。
const (
	defaultMemory  uint32 = 64 * 1024
	defaultTime    uint32 = 2
	defaultThreads uint8  = 2
	defaultSaltLen        = 16
	defaultKeyLen  uint32 = 32
)

var ErrInvalidHash = errors.New("authn: 无法解析的密码哈希")

type argonParams struct {
	memory  uint32
	time    uint32
	threads uint8
	keyLen  uint32
}

var defaultParams = argonParams{
	memory:  defaultMemory,
	time:    defaultTime,
	threads: defaultThreads,
	keyLen:  defaultKeyLen,
}

// HashPassword 输出 PHC 字符串：参数随哈希一起存，将来调参不需要迁移脚本。
func HashPassword(password string) (string, error) {
	salt := make([]byte, defaultSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, defaultTime, defaultMemory, defaultThreads, defaultKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		defaultMemory, defaultTime, defaultThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword 返回 (是否匹配, 是否需要按当前参数重算)。
func VerifyPassword(encoded, password string) (bool, bool, error) {
	params, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, false, err
	}
	got := argon2.IDKey([]byte(password), salt, params.time, params.memory, params.threads, params.keyLen)
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	needsRehash := params.memory != defaultParams.memory ||
		params.time != defaultParams.time ||
		params.threads != defaultParams.threads ||
		params.keyLen != defaultParams.keyLen
	return true, needsRehash, nil
}

func decodeHash(encoded string) (argonParams, []byte, []byte, error) {
	var p argonParams
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return p, nil, nil, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, nil, nil, ErrInvalidHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &p.threads); err != nil {
		return p, nil, nil, ErrInvalidHash
	}
	// 参数必须落在合理区间：既能挡住畸形哈希，也能挡住“m=100GB”这种把内存打爆的输入
	if p.memory < 8*1024 || p.memory > 1024*1024 || p.time < 1 || p.time > 10 || p.threads < 1 || p.threads > 16 {
		return p, nil, nil, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return p, nil, nil, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return p, nil, nil, ErrInvalidHash
	}
	if len(salt) < 8 || len(salt) > 64 || len(key) < 16 || len(key) > 64 {
		return p, nil, nil, ErrInvalidHash
	}
	p.keyLen = uint32(len(key))
	return p, salt, key, nil
}

// dummyHash 用于“账号不存在”时也真跑一次 argon2，避免响应时间泄露邮箱是否存在。
var dummyHash = sync.OnceValue(func() string {
	h, err := HashPassword("mars-timing-equalizer")
	if err != nil {
		panic(err)
	}
	return h
})

func VerifyDummy(password string) {
	_, _, _ = VerifyPassword(dummyHash(), password)
}

// WarmPasswordHashing 在启动时预热一次，避免首个登录请求承担初始化开销。
func WarmPasswordHashing() { _ = dummyHash() }
