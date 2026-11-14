// Package version хранит номер версии игры.
package version

// Version — номер версии. Сборка может подставить свой:
//
//	go build -ldflags "-X github.com/exrise/droneebla/internal/version.Version=1.0.0" ./cmd/droneebla
var Version = "0.9.0"
