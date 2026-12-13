package ntgcalls

/*
#include "ntgcalls.h"
#include <stdlib.h>
extern void handleStreamEnd(ntg_instance* handle, int64_t chatID, ntg_stream_type streamType, ntg_stream_device streamDevice, void* userData);
extern void handleUpgrade(ntg_instance* handle, int64_t chatID, ntg_media_state state, void* userData);
extern void handleConnectionChange(ntg_instance* handle, int64_t chatID, ntg_connection_info info, void* userData);
extern void handleRequestBroadcastTimestamp(ntg_instance* handle, int64_t chatID, void* userData);
extern void handleRequestBroadcastPart(ntg_instance* handle, int64_t chatID, ntg_segment_part_request request, void* userData);
extern void handleLogs(ntg_log_message message, void* userData);
*/
import "C"
import (
	"fmt"
	"unsafe"
)

func init() {
	C.ntg_set_log_callback((C.ntg_log_cb)(unsafe.Pointer(C.handleLogs)), nil)
}

var (
	loggerNTGCalls = NewLogger("ntgcalls", LevelInfo)
	loggerWebRTC   = NewLogger("webrtc", LevelFatal)
)

func NTgCalls() *Client {
	instance := &Client{
		handle: C.ntg_instance_create(),
	}
	registerClient(instance)
	C.ntg_on_stream_end_callback(instance.handle, (C.ntg_stream_end_callback_cb)(unsafe.Pointer(C.handleStreamEnd)), nil)
	C.ntg_on_upgrade_callback(instance.handle, (C.ntg_upgrade_callback_cb)(unsafe.Pointer(C.handleUpgrade)), nil)
	C.ntg_on_connection_change_callback(instance.handle, (C.ntg_connection_change_callback_cb)(unsafe.Pointer(C.handleConnectionChange)), nil)
	C.ntg_on_request_broadcast_timestamp_callback(instance.handle, (C.ntg_request_broadcast_timestamp_callback_cb)(unsafe.Pointer(C.handleRequestBroadcastTimestamp)), nil)
	C.ntg_on_request_broadcast_part_callback(instance.handle, (C.ntg_request_broadcast_part_callback_cb)(unsafe.Pointer(C.handleRequestBroadcastPart)), nil)
	return instance
}

//export handleLogs
func handleLogs(message C.ntg_log_message, _ unsafe.Pointer) {
	text := fmt.Sprintf(
		"(%s:%d) %s",
		C.GoString(message.file),
		uint32(message.line),
		C.GoString(message.message),
	)

	var lg *Logger
	if message.source == C.NTG_LOG_SOURCE_WEBRTC {
		lg = loggerWebRTC
	} else {
		lg = loggerNTGCalls
	}

	loggerInstance := lg

	switch message.level {
	case C.NTG_LOG_DEBUG:
		loggerInstance.Debug(text)
	case C.NTG_LOG_INFO:
		loggerInstance.Info(text)
	case C.NTG_LOG_WARNING:
		loggerInstance.Warn(text)
	case C.NTG_LOG_ERROR:
		loggerInstance.Error(text)
	}
}

//export handleStreamEnd
func handleStreamEnd(handle *C.ntg_instance, chatID C.int64_t, streamType C.ntg_stream_type, streamDevice C.ntg_stream_device, _ unsafe.Pointer) {
	self := lookupClient(handle)
	if self == nil {
		return
	}
	goStreamType := VideoStream
	if streamType == C.NTG_STREAM_TYPE_AUDIO {
		goStreamType = AudioStream
	}
	goDevice := parseStreamDevice(streamDevice)
	for _, callback := range self.copyStreamEndCallbacks() {
		go callback(int64(chatID), goStreamType, goDevice)
	}
}

//export handleUpgrade
func handleUpgrade(handle *C.ntg_instance, chatID C.int64_t, state C.ntg_media_state, _ unsafe.Pointer) {
	self := lookupClient(handle)
	if self == nil {
		return
	}
	goState := parseMediaState(state)
	for _, callback := range self.copyUpgradeCallbacks() {
		go callback(int64(chatID), goState)
	}
}

//export handleConnectionChange
func handleConnectionChange(handle *C.ntg_instance, chatID C.int64_t, info C.ntg_connection_info, _ unsafe.Pointer) {
	self := lookupClient(handle)
	if self == nil {
		return
	}
	goState := NetworkInfo{
		State: parseConnectionState(info.state),
	}
	for _, callback := range self.copyConnectionChangeCallbacks() {
		go callback(int64(chatID), goState)
	}
}

//export handleRequestBroadcastTimestamp
func handleRequestBroadcastTimestamp(handle *C.ntg_instance, chatID C.int64_t, _ unsafe.Pointer) {
	self := lookupClient(handle)
	if self == nil {
		return
	}
	for _, callback := range self.copyBroadcastTimestampCallbacks() {
		go callback(int64(chatID))
	}
}

//export handleRequestBroadcastPart
func handleRequestBroadcastPart(handle *C.ntg_instance, chatID C.int64_t, request C.ntg_segment_part_request, _ unsafe.Pointer) {
	self := lookupClient(handle)
	if self == nil {
		return
	}
	var goQuality MediaSegmentQuality
	switch request.quality {
	case C.NTG_MEDIA_SEGMENT_QUALITY_NONE:
		goQuality = SegmentQualityNone
	case C.NTG_MEDIA_SEGMENT_QUALITY_THUMBNAIL:
		goQuality = SegmentQualityThumbnail
	case C.NTG_MEDIA_SEGMENT_QUALITY_MEDIUM:
		goQuality = SegmentQualityMedium
	case C.NTG_MEDIA_SEGMENT_QUALITY_FULL:
		goQuality = SegmentQualityFull
	}
	goRequest := SegmentPartRequest{
		SegmentID:     int64(request.segment_id),
		PartID:        int32(request.part_id),
		Limit:         int32(request.limit),
		Timestamp:     int64(request.timestamp),
		QualityUpdate: bool(request.quality_update),
		ChannelID:     int32(request.channel_id),
		Quality:       goQuality,
	}
	for _, callback := range self.copyBroadcastPartCallbacks() {
		go callback(int64(chatID), goRequest)
	}
}

func (ctx *Client) GetState(chatId int64) (MediaState, error) {
	var buffer C.ntg_media_state
	if err := parseResult(C.ntg_get_state(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return MediaState{}, err
	}
	defer C.ntg_media_state_free(&buffer)
	return parseMediaState(buffer), nil
}

func (ctx *Client) GetConnectionMode(chatId int64) (ConnectionMode, error) {
	var buffer C.ntg_connection_mode
	if err := parseResult(C.ntg_get_connection_mode(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return ConnectionMode(0), err
	}
	switch buffer {
	case C.NTG_CONNECTION_MODE_RTC:
		return RtcConnection, nil
	case C.NTG_CONNECTION_MODE_STREAM:
		return StreamConnection, nil
	case C.NTG_CONNECTION_MODE_RTMP:
		return RTMPConnection, nil
	default:
		return ConnectionMode(0), fmt.Errorf("unknown connection mode")
	}
}

func (ctx *Client) CreateCall(chatId int64) (string, error) {
	var buffer *C.char
	if err := parseResult(C.ntg_create_call(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return "", err
	}
	defer C.ntg_string_free(buffer)
	return C.GoString(buffer), nil
}

func (ctx *Client) InitPresentation(chatId int64) (string, error) {
	var buffer *C.char
	if err := parseResult(C.ntg_init_presentation(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return "", err
	}
	defer C.ntg_string_free(buffer)
	return C.GoString(buffer), nil
}

func (ctx *Client) StopPresentation(chatId int64) error {
	return parseResult(C.ntg_stop_presentation(ctx.handle, C.int64_t(chatId)))
}

func GetMediaInfo(path string) (MediaInfo, error) {
	pathC := C.CString(path)
	defer C.free(unsafe.Pointer(pathC))
	var buffer C.ntg_media_info
	if err := parseResult(C.ntg_get_media_info(pathC, C.NTG_STREAM_MODE_CAPTURE, &buffer)); err != nil {
		return MediaInfo{}, err
	}
	defer C.ntg_media_info_free(&buffer)
	info := MediaInfo{}
	if buffer.audio != nil {
		info.Audio = &AudioInfo{
			Channels:    uint8(buffer.audio.channels),
			Supported:   bool(buffer.audio.supported),
			Passthrough: bool(buffer.audio.passthrough),
		}
	}
	if buffer.video != nil {
		info.Video = &VideoInfo{
			Width:     uint16(buffer.video.width),
			Height:    uint16(buffer.video.height),
			Supported: bool(buffer.video.supported),
		}
	}
	return info, nil
}

func (ctx *Client) Connect(chatId int64, params string, isPresentation bool) error {
	paramsC := C.CString(params)
	defer C.free(unsafe.Pointer(paramsC))
	return parseResult(C.ntg_connect(ctx.handle, C.int64_t(chatId), paramsC, C.bool(isPresentation)))
}

func (ctx *Client) SetStreamSources(chatId int64, desc MediaDescription) error {
	descC, freeDesc := desc.ParseToC()
	defer freeDesc()
	return parseResult(C.ntg_set_stream_sources(ctx.handle, C.int64_t(chatId), C.NTG_STREAM_MODE_CAPTURE, descC))
}

func (ctx *Client) SendBroadcastTimestamp(chatId int64, timestamp int64) error {
	return parseResult(C.ntg_send_broadcast_timestamp(ctx.handle, C.int64_t(chatId), C.int64_t(timestamp)))
}

func (ctx *Client) SendBroadcastPart(chatId int64, segmentID int64, partID int32, status MediaSegmentStatus, qualityUpdate bool, data []byte) error {
	dataC, dataSize := parseBytes(data)
	defer freeBytes(dataC)
	return parseResult(C.ntg_send_broadcast_part(ctx.handle, C.int64_t(chatId), C.int64_t(segmentID), C.int32_t(partID), status.ParseToC(), C.bool(qualityUpdate), dataC, dataSize))
}

func (ctx *Client) Pause(chatId int64) (bool, error) {
	var buffer C.bool
	if err := parseResult(C.ntg_pause(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return false, err
	}
	return bool(buffer), nil
}

func (ctx *Client) Resume(chatId int64) (bool, error) {
	var buffer C.bool
	if err := parseResult(C.ntg_resume(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return false, err
	}
	return bool(buffer), nil
}

func (ctx *Client) Mute(chatId int64) (bool, error) {
	var buffer C.bool
	if err := parseResult(C.ntg_mute(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return false, err
	}
	return bool(buffer), nil
}

func (ctx *Client) UnMute(chatId int64) (bool, error) {
	var buffer C.bool
	if err := parseResult(C.ntg_unmute(ctx.handle, C.int64_t(chatId), &buffer)); err != nil {
		return false, err
	}
	return bool(buffer), nil
}

func (ctx *Client) Stop(chatId int64) error {
	return parseResult(C.ntg_stop(ctx.handle, C.int64_t(chatId)))
}

func (ctx *Client) Time(chatId int64) (uint64, error) {
	var buffer C.uint64_t
	if err := parseResult(C.ntg_time(ctx.handle, C.int64_t(chatId), C.NTG_STREAM_MODE_CAPTURE, &buffer)); err != nil {
		return 0, err
	}
	return uint64(buffer), nil
}

func (ctx *Client) Calls() (map[int64]CallInfo, error) {
	var buffer *C.ntg_call_info_entry
	var size C.size_t
	if err := parseResult(C.ntg_calls(ctx.handle, &buffer, &size)); err != nil {
		return nil, err
	}
	defer C.ntg_call_info_entry_free(buffer, size)
	result := make(map[int64]CallInfo, int(size))
	for i := 0; i < int(size); i++ {
		entry := *(*C.ntg_call_info_entry)(unsafe.Pointer(uintptr(unsafe.Pointer(buffer)) + uintptr(i)*unsafe.Sizeof(*buffer)))
		result[int64(entry.key)] = CallInfo{
			Playback: parseStreamStatus(entry.value.playback),
			Capture:  parseStreamStatus(entry.value.capture),
		}
	}
	return result, nil
}

//goland:noinspection GoUnusedExportedFunction
func Version() string {
	return C.GoString(C.ntg_get_version())
}

func (ctx *Client) Free() {
	unregisterClient(ctx)
	C.ntg_instance_destroy(ctx.handle)
	ctx.handle = nil
}
