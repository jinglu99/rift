// Package discovery finds the devices this riftd may use: tailnet members that rift-server lists as ours.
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
	Devices(ctx context.Context) ([]protocol.ServerDevice, error)
}

type Discoverer struct {
	Net    tailnet.Network
	Server Server
	// Client reaches other riftds over the tailnet with this device's identity token.
	Client    *http.Client
	Dir       *devices.Directory
	Heartbeat time.Duration

	mu    sync.Mutex
	cache []protocol.ServerDevice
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
func (d *Discoverer) serverDevices(ctx context.Context) []protocol.ServerDevice {
	list, err := d.Server.Devices(ctx)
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
		if sd.DeviceID == self {
			continue
		}
		keep[sd.DeviceID] = true
		fallback := protocol.Info{DeviceID: sd.DeviceID, Name: sd.Name, Owner: sd.OwnerID, Platform: sd.Platform}
		p, ok := byID[sd.DeviceID]
		if !ok || !p.Online || !p.HasTag(protocol.TagDevice) {
			d.Dir.Offline(fallback, "")
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := d.handshake(ctx, sd.DeviceID)
			if err != nil {
				d.Dir.Offline(fallback, err.Error())
				return
			}
			info.DeviceID = sd.DeviceID
			d.Dir.Online(info)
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
