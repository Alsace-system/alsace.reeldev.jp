package auth

import (
	"sync"
	"time"
)

const maxTrackedKeys = 10_000

// LoginLimiter は、キー(IP)ごとのログイン失敗を window の間だけ数え、
// max 回に達したら Allow を false にする。メモリ上の実装で、再起動で消える。
//
// 全体での制限はあえて持たない。持つと、攻撃者が失敗を送り続けるだけで
// 管理者を締め出せてしまうため。分散した総当たりへの対策は Ingress 側の
// レート制限と、導入後はパスワード + TOTP の二要素で行う。
// TOTP 未導入の間はこの制限とパスワードの強さが主な防御になる(ADR-0010)。
type LoginLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{max: max, window: window, fails: map[string][]time.Time{}}
}

// prune は期限切れの記録を落として、残りを返す。呼び出し側がロックを持つこと。
func (l *LoginLimiter) prune(key string, now time.Time) []time.Time {
	cutoff := now.Add(-l.window)
	times := l.fails[key]
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	times = times[i:]
	if len(times) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = times
	return times
}

// Allow は、いまログインを試行してよいか。
func (l *LoginLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(key, now)) < l.max
}

// Fail は失敗を 1 回記録する。
func (l *LoginLimiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.fails) >= maxTrackedKeys {
		l.fails = map[string][]time.Time{} // メモリの上限。無制限に増やさない
	}
	l.prune(key, now)
	l.fails[key] = append(l.fails[key], now)
}

// Reset はログイン成功時にそのキーの記録を消す。
func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
