// Package buildinfo 承载构建期注入的版本信息。
//
// 本地 `go run` 时是 "dev"；发布构建由 -ldflags 注入：
//
//	go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=v0.1.0" ./services/api/cmd/api
package buildinfo

// Version 是当前构建的版本号，唯一真相源是 git tag。
var Version = "dev"
