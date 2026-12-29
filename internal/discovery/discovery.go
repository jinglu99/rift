// Package discovery finds the devices this riftd may use: devices rift-server lists as accessible,
// reached over tailnet and/or the server relay with mutual TLS 1.3 (decisions 0048, 0051).
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

const incompatibleVersionMsg = "这台设备的 riftd 版本不兼容，请把两边都升级到最新版本"

// refusedRetry is how soon a device that turned this one down is asked again: one that logged in again is refused by
// the others until they have read that it is back (decision 0159).
const refusedRetry = time.Second

var errRefused = errors.New("对方拒绝了请求")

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
	// Refreshed, if set, runs after each refresh, once the directory says which devices are online.
	Refreshed func(ctx context.Context)

	Server Server
	Dialer *peerlink.Dialer
	// Client reaches other riftds over Dialer's TLS 1.3 transport with this device's identity token.
	Client    *http.Client
	Dir       *devices.Directory
	Heartbeat time.Duration

	mu    sync.Mutex
	cache []protocol.AccessibleDevice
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

// Run refreshes on connectivity changes and on each heartbeat until ctx ends, and sooner, less and less often, while a
// device refuses this one.
func (d *Discoverer) Run(ctx context.Context) {
	hb := d.Heartbeat
	if hb == 0 {
		hb = 60 * time.Second
	}
	t := time.NewTicker(hb)
	defer t.Stop()
	retry := refusedRetry
	for {
		refused := d.Refresh(ctx)
		if d.Refreshed != nil {
			d.Refreshed(ctx)
		}
		var netCh <-chan struct{}
		if nw := d.net(); nw != nil {
			netCh = nw.Changes()
		}
		var again <-chan time.Time
		switch {
		case !refused:
			retry = refusedRetry
		case retry < hb:
			again = time.After(retry)
			retry *= 2
		}
		select {
		case <-ctx.Done():
			return
		case <-netCh:
			retry = refusedRetry
		case <-d.Changes:
			retry = refusedRetry
		case <-again:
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

// Refresh brings the directory up to date once, and says whether a device refused this one.
func (d *Discoverer) Refresh(ctx context.Context) bool {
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
	var refused atomic.Bool
	for _, sd := range list {
		if sd.DeviceID == "" || sd.DeviceID == d.SelfDeviceID {
			continue
		}
		keep[sd.DeviceID] = true
		tsPeer, _ := byNode[sd.NodeID]
		fallback := protocol.Info{DeviceID: sd.DeviceID, Name: sd.Name, Owner: sd.OwnerName, Platform: sd.Platform}
		meta := devices.Meta{Kind: sd.Kind, OwnerID: sd.OwnerID, OwnerName: sd.OwnerName, Mine: sd.Mine}
		if sd.Protocol != 0 && sd.Protocol != protocol.Version {
			if d.Dialer != nil {
				d.Dialer.ClearPath(sd.DeviceID)
			}
			d.Dir.Offline(fallback, meta, incompatibleVersionMsg)
			continue
		}
		tsReachable := serverTailnet && localTailnet && tryDirect && tsOnlineByDev[sd.DeviceID]
		if !tsReachable && !sd.RelayOnline {
			if d.Dialer != nil {
				d.Dialer.ClearPath(sd.DeviceID)
			}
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
				if errors.Is(err, errRefused) {
					refused.Store(true)
				}
				reason := err.Error()
				switch {
				case errors.Is(err, peerlink.ErrIdentityChanged):
					reason = peerlink.ErrIdentityChanged.Error()
				case peerlink.IsALPNError(err):
					reason = incompatibleVersionMsg
				}
				d.Dir.Offline(fallback, meta, reason)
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
			meta.RTTMS = max(int(time.Since(started).Milliseconds()), 1)
			d.Dir.Online(info, meta)
		}()
	}
	wg.Wait()
	d.Dir.Retain(keep)
	return refused.Load()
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
		return protocol.Info{}, fmt.Errorf("%w（%d）", errRefused, resp.StatusCode)
	}
	var info protocol.Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return protocol.Info{}, fmt.Errorf("对方返回的信息无法解析：%w", err)
	}
	return info, nil
}
