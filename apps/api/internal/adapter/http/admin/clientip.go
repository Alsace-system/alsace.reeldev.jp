package admin

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ClientIP は接続元の IP を返す。
//
// hops は、手前にある信頼できるプロキシの段数。
//   - 0: X-Forwarded-For は信用せず、接続元(RemoteAddr)をそのまま使う
//   - n: X-Forwarded-For の右から n 番目を使う。各プロキシが接続元を右に追記する前提で、
//     クライアントが偽装した左側の値は無視される
//
// ヘッダが不足・不正なときは RemoteAddr に戻す(ログイン制限は、その Proxy 単位でかかる)。
func ClientIP(r *http.Request, hops int) string {
	if hops > 0 {
		var parts []string
		for _, v := range r.Header.Values("X-Forwarded-For") {
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
		}
		if len(parts) >= hops {
			if ip := net.ParseIP(parts[len(parts)-hops]); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sameOrigin は、リクエストが自分のサイト上のページから送られたものか。
// ブラウザが付ける Sec-Fetch-Site を優先し、無ければ Origin を Host と比べる。
// どちらも無いリクエストは拒否する(ブラウザ以外の POST を想定していない)。
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}
