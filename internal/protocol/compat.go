package protocol

// Protocols is the range of protocol versions a build speaks, both ends included (decision 0256).
type Protocols struct{ Oldest, Latest int }

// OwnProtocols is what this build speaks.
func OwnProtocols() Protocols { return Protocols{Oldest: MinVersion, Latest: Version} }

// Protocols is what the device that sent i speaks.
func (i Info) Protocols() Protocols {
	return Protocols{Oldest: i.Protocol, Latest: max(i.Protocol, i.ProtocolLatest)}
}

// Mismatch says for the user why p cannot work with a device that speaks theirs; empty when they share a version.
func (p Protocols) Mismatch(theirs Protocols) string {
	switch {
	case theirs.Latest < p.Oldest:
		return "版本不兼容：那台设备上的 Rift 太旧，更新它之后就能连接"
	case theirs.Oldest > p.Latest:
		return "版本不兼容：这边的 Rift 太旧，更新之后就能连接那台设备"
	}
	return ""
}
