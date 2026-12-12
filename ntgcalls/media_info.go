package ntgcalls

type MediaInfo struct {
	Audio *AudioInfo
	Video *VideoInfo
}

type AudioInfo struct {
	Channels    uint8
	Supported   bool
	Passthrough bool
}

type VideoInfo struct {
	Width     uint16
	Height    uint16
	Supported bool
}
