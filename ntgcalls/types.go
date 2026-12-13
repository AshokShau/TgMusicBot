package ntgcalls

//#include "ntgcalls.h"
import "C"

type StreamType int
type ConnectionMode int
type ConnectionState int
type StreamStatus int
type StreamDevice int
type MediaSource int
type MediaFormat int
type MediaSegmentQuality int
type MediaSegmentStatus int

type StreamEndCallback func(chatId int64, streamType StreamType, streamDevice StreamDevice)
type UpgradeCallback func(chatId int64, state MediaState)
type ConnectionChangeCallback func(chatId int64, state NetworkInfo)
type BroadcastTimestampCallback func(chatId int64)
type BroadcastPartCallback func(chatId int64, segmentPartRequest SegmentPartRequest)

const (
	MicrophoneStream StreamDevice = iota
	SpeakerStream
	CameraStream
	ScreenStream
)

const (
	AudioStream StreamType = iota
	VideoStream
)

const (
	MediaSourceFile MediaSource = 1 << iota
	MediaSourceShell
)

const (
	MediaFormatPCM MediaFormat = iota
	MediaFormatOgg
	MediaFormatI420
	MediaFormatMatroska
	MediaFormatAuto
)

func (ctx MediaFormat) ParseToC() C.ntg_format {
	switch ctx {
	case MediaFormatOgg:
		return C.NTG_FORMAT_OGG
	case MediaFormatI420:
		return C.NTG_FORMAT_I420
	case MediaFormatMatroska:
		return C.NTG_FORMAT_MATROSKA
	case MediaFormatAuto:
		return C.NTG_FORMAT_AUTO
	default:
		return C.NTG_FORMAT_PCM
	}
}

const (
	ActiveStream StreamStatus = iota
	PausedStream
	IdlingStream
)

const (
	RtcConnection ConnectionMode = iota
	StreamConnection
	RTMPConnection
)

const (
	Connecting ConnectionState = iota
	Connected
	Failed
	Timeout
	Closed
)

const (
	SegmentQualityNone MediaSegmentQuality = iota - 1
	SegmentQualityThumbnail
	SegmentQualityMedium
	SegmentQualityFull
)

const (
	SegmentStatusNotReady MediaSegmentStatus = iota
	SegmentStatusResyncNeeded
	SegmentStatusSuccess
)

func (ctx MediaSource) ParseToC() C.ntg_media_source {
	if ctx == MediaSourceShell {
		return C.NTG_MEDIA_SOURCE_SHELL
	}
	return C.NTG_MEDIA_SOURCE_FILE
}

func (ctx MediaSegmentStatus) ParseToC() C.ntg_media_segment_part_status {
	switch ctx {
	case SegmentStatusResyncNeeded:
		return C.NTG_MEDIA_SEGMENT_PART_STATUS_RESYNC_NEEDED
	case SegmentStatusSuccess:
		return C.NTG_MEDIA_SEGMENT_PART_STATUS_SUCCESS
	default:
		return C.NTG_MEDIA_SEGMENT_PART_STATUS_NOT_READY
	}
}
