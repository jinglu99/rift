// Package discovery finds the devices this riftd may use: devices rift-server lists as accessible,
// reached over tailnet and/or the server relay with mutual TLS 1.3 (decisions 0048, 0051).
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

const incompatibleVersionMsg = "这台设备的 riftd 版本不兼容，请把两边都升级到最新版本"

// A device that is lost is asked for again after retryFirst, then less and less often but at least every retryMost, until
// it has been gone for a heartbeat. One whose connection to rift-server broke is back within a minute (decision 0244),
// and one that logged in again is refused until the others have read that (decision 0159).
const (
	retryFirst = time.Second
	retryMost  = 10 * time.Second
)

type Server interface {
	AccessibleDevices(ctx context.Context) ([]protocol.AccessibleDevice, error)
}

type Discoverer struct {
	// SelfDeviceID is this device's server device ID, excluded from remote discovery.
	SelfDeviceID string
	// Net returns the active tailnet network, or nil when running relay-only.
	Net func() tailnet.Network
	// ServerCapabilities reports whether the server offers tailnet and whether this device tries direct connections.
	ServerCapabilities func() (serverTailnet, tryDirect bool)
	// Changes optionally signals connectivity changes (tailnet attach/detach, relay state).
	Changes <-chan struct{}
	// Refreshed, if set, runs after each refresh, once the directory says which devices are online. Before rift-server was
	// reached for the first time that is unknown, and an empty directory would pass for devices that are gone.
	Refreshed func(ctx context.Context)

	Server Server
	Dialer *peerlink.Dialer
	// Client reaches other riftds over Dialer's TLS 1.3 transport with this device's identity token.
	Client    *http.Client
	Dir       *devices.Directory
	Heartbeat time.Duration

	mu    sync.Mutex
	cache []protocol.AccessibleDevice
	// listed is whether cache was ever read.
	listed bool
	// refreshed is whether Dir was filled from it.
	refreshed bool
	// lost is since when a device that could be reached, or that rift-server says is there, cannot be.
	lost map[string]time.Time
}

func (d *Discoverer) net() tailnet.Network {
	if d.Net == nil {
		return nil
	}
	return d.Net()
}

func (d *Discoverer) capabilities() (serverTailnet, tryDirect bool) {
	if d.ServerCapabilities == nil {
		return d.net() != nil, d.net() != nil
	}
	return d.ServerCapabilities()
}

// Run refreshes on connectivity changes and on each heartbeat until ctx ends, and sooner after a device was lost.
func (d *Discoverer) Run(ctx context.Context) {
	hb := d.Heartbeat
	if hb == 0 {
		hb = 60 * time.Second
	}
	t := time.NewTicker(hb)
	defer t.Stop()
	retry := retryFirst
	for {
		d.Refresh(ctx)
		if d.Refreshed != nil && d.everListed() {
			d.Refreshed(ctx)
		}
		var netCh <-chan struct{}
		if nw := d.net(); nw != nil {
			netCh = nw.Changes()
		}
		var again <-chan time.Time
		if d.lostWithin(hb) {
			// Not all devices ask at the same moment for one that all of them lost.
			again = time.After(time.Duration(float64(retry) * (0.8 + rand.Float64()*0.4)))
			retry = min(retry*2, retryMost)
		} else {
			retry = retryFirst
		}
		select {
		case <-ctx.Done():
			return
		case <-netCh:
			retry = retryFirst
		case <-d.Changes:
			retry = retryFirst
		case <-again:
		case <-t.C:
		}
	}
}

// lose notes that a device cannot be reached. Being told by rift-server that it is away is news only when it was not.
func (d *Discoverer) lose(id string, told bool) {
	if dev, ok := d.Dir.Get(id); told && !(ok && dev.Online) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lost == nil {
		d.lost = map[string]time.Time{}
	}
	if _, ok := d.lost[id]; !ok {
		d.lost[id] = time.Now()
	}
}

func (d *Discoverer) found(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.lost, id)
}

func (d *Discoverer) lostWithin(span time.Duration) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, since := range d.lost {
		if time.Since(since) < span {
			return true
		}
	}
	return false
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
	d.cache, d.listed = list, true
	return list
}

func (d *Discoverer) everListed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.listed
}

// Listed is whether Dir says which devices there are. Until then it is empty, which means nothing.
func (d *Discoverer) Listed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.refreshed
}

// Refresh brings the directory up to date once.
func (d *Discoverer) Refresh(ctx context.Context) {
	byNode := map[string]tailnet.Peer{}
	localTailnet := false
	if nw := d.net(); nw != nil {
		peers, err := nw.Peers(ctx)
		if err != nil {
			log.Printf("读取 tailnet 成员失败：%v", err)
		} else {
			localTailnet = true
			for _, p := range peers {
				byNode[p.NodeID] = p
			}
		}
	}
	serverTailnet, tryDirect := d.capabilities()
	list := d.serverDevices(ctx)
	selfName := ""
	for _, sd := range list {
		if sd.DeviceID != "" && sd.DeviceID == d.SelfDeviceID {
			selfName = sd.Name
		}
	}
	d.Dir.SetSelfName(selfName)

	targets := make([]peerlink.Target, 0, len(list))
	tsOnlineByDev := make(map[string]bool, len(list))
	for _, sd := range list {
		if sd.DeviceID == "" || sd.DeviceID == d.SelfDeviceID {
			continue
		}
		p, ok := byNode[sd.NodeID]
		tsOnline := ok && sd.NodeID != "" && p.Online && p.HasTag(protocol.TagDevice)
		tsOnlineByDev[sd.DeviceID] = tsOnline
		targets = append(targets, peerlink.Target{
			DeviceID:      sd.DeviceID,
			Pubkey:        sd.Pubkey,
			NodeID:        sd.NodeID,
			TailnetOnline: tsOnline,
			TailnetDirect: tsOnline && p.Direct,
			RelayOnline:   sd.RelayOnline,
		})
	}
	if d.Dialer != nil {
		d.Dialer.SetTargets(targets, serverTailnet, localTailnet, tryDirect)
	}

	keep := map[string]bool{}
	var wg sync.WaitGroup
	for _, sd := range list {
		if sd.DeviceID == "" || sd.DeviceID == d.SelfDeviceID {
			continue
		}
		keep[sd.DeviceID] = true
		tsPeer, _ := byNode[sd.NodeID]
		fallback := protocol.Info{DeviceID: sd.DeviceID, Name: sd.Name, Owner: sd.OwnerName, Platform: sd.Platform}
		meta := devices.Meta{Kind: sd.Kind, OwnerID: sd.OwnerID, OwnerName: sd.OwnerName, Mine: sd.Mine}
		// The list has only the oldest protocol a device speaks. That shows when we are too old for it; whether it is too
		// old for us, only its handshake tells (decision 0256).
		if sd.Protocol > protocol.Version {
			if d.Dialer != nil {
				d.Dialer.ClearPath(sd.DeviceID)
			}
			d.Dir.Offline(fallback, meta, protocol.OwnProtocols().Mismatch(protocol.Protocols{Oldest: sd.Protocol, Latest: sd.Protocol}))
			continue
		}
		tsReachable := serverTailnet && localTailnet && tryDirect && tsOnlineByDev[sd.DeviceID]
		if !tsReachable && !sd.RelayOnline {
			if d.Dialer != nil {
				d.Dialer.ClearPath(sd.DeviceID)
			}
			d.lose(sd.DeviceID, true)
			d.Dir.Offline(fallback, meta, "")
			continue
		}
		if sd.Pubkey == "" {
			d.Dir.Offline(fallback, meta, incompatibleVersionMsg)
			continue
		}
		if d.Dialer != nil {
			if _, err := d.Dialer.CheckPin(sd.DeviceID, sd.Pubkey); err != nil {
				d.Dialer.ClearPath(sd.DeviceID)
				d.Dir.Offline(fallback, meta, err.Error())
				continue
			}
		}
		sd := sd
		wg.Add(1)
		go func() {
			defer wg.Done()
			if d.Dialer != nil && tsReachable && d.Dialer.Path(sd.DeviceID) == protocol.PathServerRelay {
				d.Dialer.ProbeDirect(ctx, sd.DeviceID)
			}
			started := time.Now()
			info, err := d.handshake(ctx, sd.DeviceID)
			if err != nil {
				reason := err.Error()
				switch {
				case errors.Is(err, peerlink.ErrIdentityChanged):
					reason = peerlink.ErrIdentityChanged.Error()
				case peerlink.IsALPNError(err):
					reason = incompatibleVersionMsg
				default:
					d.lose(sd.DeviceID, false)
				}
				d.Dir.Offline(fallback, meta, reason)
				return
			}
			if why := protocol.OwnProtocols().Mismatch(info.Protocols()); why != "" {
				if d.Dialer != nil {
					d.Dialer.ClearPath(sd.DeviceID)
				}
				d.Dir.Offline(fallback, meta, why)
				return
			}
			info.DeviceID = sd.DeviceID
			// rift-server's list is where users rename devices; what a device calls itself is only its default (decision 0109).
			info.Name = sd.Name
			if d.Dialer != nil {
				meta.Path = d.Dialer.Path(sd.DeviceID)
				if meta.Path == protocol.PathDirect {
					meta.DirectAddr = tsPeer.DirectAddr
				}
			}
			d.found(sd.DeviceID)
			meta.RTTMS = max(int(time.Since(started).Milliseconds()), 1)
			d.Dir.Online(info, meta)
		}()
	}
	wg.Wait()
	d.Dir.Retain(keep)
	d.mu.Lock()
	d.refreshed = d.listed
	for id := range d.lost {
		if !keep[id] {
			delete(d.lost, id)
		}
	}
	d.mu.Unlock()
}

func (d *Discoverer) handshake(ctx context.Context, deviceID string) (protocol.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s:%d/v1/info", deviceID, protocol.Port), nil)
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
