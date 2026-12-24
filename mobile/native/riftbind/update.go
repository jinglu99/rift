package riftbind

import (
	"log"

	"rift/internal/update"
)

// Set by make mobile-native. Only the release workflow gives an address to look for new versions at; without it the app
// never updates itself.
var version, updateURL, updateKey string

// Network is implemented by the native module.
type Network interface {
	// MayDownload says whether the phone is on a network whose data costs nothing.
	MayDownload() bool
}

// WatchNetwork takes effect with the next Start.
func (b *Node) WatchNetwork(n Network) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.network = n
}

// UpdatePackage is the path of the downloaded app, verified just now.
func (b *Node) UpdatePackage() (string, error) {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	if n == nil {
		return "", update.ErrNotReady
	}
	return n.UpdatePackage()
}

func (b *Node) updates() update.Options {
	opt := update.Options{URL: updateURL, Version: version, AutoDownload: func() bool {
		b.mu.Lock()
		n := b.network
		b.mu.Unlock()
		return n == nil || n.MayDownload()
	}}
	if opt.URL == "" {
		return opt
	}
	key, err := update.PublicKey(updateKey)
	if err != nil {
		log.Printf("不检查更新：%v", err)
		opt.URL = ""
	}
	opt.Key = key
	return opt
}
