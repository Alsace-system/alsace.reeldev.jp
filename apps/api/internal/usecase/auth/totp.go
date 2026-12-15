package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 の標準アルゴリズム。認証アプリとの互換のために SHA-1 を使う
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30
	totpDigits = 6
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret は 160 ビットの共有鍵を base32(パディングなし)で返す。
func NewTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

func decodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(secret))
	key, err := b32.DecodeString(s)
	if err != nil || len(key) < 10 {
		return nil, fmt.Errorf("TOTP の共有鍵が不正です")
	}
	return key, nil
}

// hotp は RFC 4226。
func hotp(key []byte, counter uint64, digits int) string {
	mac := hmac.New(sha1.New, key)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac.Write(buf[:])
	sum := mac.Sum(nil)

	off := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[off])&0x7f)<<24 |
		uint32(sum[off+1])<<16 |
		uint32(sum[off+2])<<8 |
		uint32(sum[off+3])

	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, bin%mod)
}

func stepOf(t time.Time) int64 { return t.Unix() / totpPeriod }

// TOTPCode は時刻 t の 6 桁コード。
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}
	return hotp(key, uint64(stepOf(t)), totpDigits), nil
}

// VerifyTOTP は前後 1 ステップ(±30 秒)の時刻ずれを許して検証する。
// 一致したステップが lastStep より新しい場合だけ成功とし、同じコードの再利用(リプレイ)を拒否する。
// 成功したら一致したステップを返す。呼び出し側はそれを次回の lastStep にする。
func VerifyTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	key, err := decodeSecret(secret)
	if err != nil {
		return 0, false
	}
	code = strings.ReplaceAll(code, " ", "")
	if len(code) != totpDigits {
		return 0, false
	}

	cur := stepOf(now)
	var matched int64
	found := 0
	// 早期 return せず全ステップを比較する。
	for d := int64(-1); d <= 1; d++ {
		step := cur + d
		want := hotp(key, uint64(step), totpDigits)
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			matched = step
			found = 1
		}
	}
	if found == 0 || matched <= lastStep {
		return 0, false
	}
	return matched, true
}

// ProvisioningURI は認証アプリに登録するための otpauth:// URI。
func ProvisioningURI(issuer, account, secret string) string {
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(totpDigits))
	q.Set("period", fmt.Sprint(totpPeriod))
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + q.Encode()
}
