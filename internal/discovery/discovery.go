// Package discovery finds the devices this riftd may use: tailnet members that rift-server lists as accessible.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

type Server interface {
	AccessibleDevices(ctx context.Context) ([]protocol.AccessibleDevice, error)
}

type Discoverer struct {
	Net    tailnet.Network
	Server Server
	// Client reaches other riftds over the tailnet with this device's identity token.
	Client    *http.Client
	Dir       *devices.Directory
	Heartbeat time.Duration

	mu    sync.Mutex
	cache []protocol.AccessibleDevice
}

// Run refreshes on every tailnet change and on each heartbeat until ctx ends.
func (d *Discoverer) Run(ctx context.Context) {
	hb := d.Heartbeat
	if hb == 0 {
		hb = 60 * time.Second
	}
	t := time.NewTicker(hb)
	defer t.Stop()
	for {
		d.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-d.Net.Changes():
		case <-t.C:
		}
	}
}

// serverDevices falls back to the last good list so a server outage does not empty the directory.
func (d *Discoverer) serverDevices(ctx context.Context) []protocol.AccessibleDevice {
	list, err := d.Server.AccessibleDevices(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		log.Printf("读取服务端设备列表失败，沿用上次的结果：%v", err)
		return d.cache
	}
	d.cache = list
	return list
}

func (d *Discoverer) Refresh(ctx context.Context) {
	peers, err := d.Net.Peers(ctx)
	if err != nil {
		log.Printf("读取 tailnet 成员失败：%v", err)
		return
	}
	byID := map[string]tailnet.Peer{}
	for _, p := range peers {
		byID[p.NodeID] = p
	}
	self := d.Net.Self().NodeID
	keep := map[string]bool{}
	var wg sync.WaitGroup
	for _, sd := range d.serverDevices(ctx) {
		// The directory is keyed by tailnet node ID: that is what other devices are dialled by.
		if sd.NodeID == "" || sd.NodeID == self {
			continue
		}
		keep[sd.NodeID] = true
		fallback := protocol.Info{DeviceID: sd.NodeID, Name: sd.Name, Owner: sd.OwnerName, Platform: sd.Platform}
		meta := devices.Meta{Kind: sd.Kind, OwnerName: sd.OwnerName, Mine: sd.Mine}
		p, ok := byID[sd.NodeID]
		if !ok || !p.Online || !p.HasTag(protocol.TagDevice) {
			d.Dir.Offline(fallback, meta, "")
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := d.handshake(ctx, sd.NodeID)
			if err != nil {
				d.Dir.Offline(fallback, meta, err.Error())
				return
			}
			info.DeviceID = sd.NodeID
			d.Dir.Online(info, meta)
		}()
	}
	wg.Wait()
	d.Dir.Retain(keep)
}

func (d *Discoverer) handshake(ctx context.Context, nodeID string) (protocol.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s:%d/v1/info", nodeID, protocol.Port), nil)
	if err != nil {
		return protocol.Info{}, fmt.Errorf("handshake request: %w", err)
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return protocol.Info{}, fmt.Errorf("连不上：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return protocol.Info{}, fmt.Errorf("对方拒绝了请求（%d）", resp.StatusCode)
	}
	var info protocol.Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return protocol.Info{}, fmt.Errorf("对方返回的信息无法解析：%w", err)
	}
	return info, nil
}
