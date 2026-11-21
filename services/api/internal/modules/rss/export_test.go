package rss

import "time"

// export_test.go 只在测试构建里编译：生产二进制里既没有这个文件，
// 也就不存在任何能被置位的「关闭 SSRF 拦截」入口。
// httptest 服务器监听在 127.0.0.1，打开这个开关才能测正常抓取路径。

// EnableLoopbackForTest 让指定的 Fetcher 放行回环地址。
func EnableLoopbackForTest(f *Fetcher) {
	f.allowLoopback = true
}

// NewFetcherForTest 返回一个按正式参数构造的 Fetcher；
// allowLoopback 为 true 时放行回环，否则维持生产同款的严格拦截。
func NewFetcherForTest(timeout time.Duration, allowLoopback bool) *Fetcher {
	f := NewFetcher(timeout)
	f.allowLoopback = allowLoopback
	return f
}
