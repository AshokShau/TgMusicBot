package ntgcalls

//#include "ntgcalls.h"
//#include <stdlib.h>
import "C"
import (
	"fmt"
	"unsafe"
)

func parseResult(result C.ntg_result) error {
	if result == C.NTG_OK {
		return nil
	}
	if message := C.GoString(C.ntg_last_error()); len(message) > 0 {
		return fmt.Errorf("%s", message)
	}
	return fmt.Errorf("error code: %d", int32(result))
}

func parseConnectionState(state C.ntg_connection_state) ConnectionState {
	switch state {
	case C.NTG_CONNECTION_STATE_CONNECTING:
		return Connecting
	case C.NTG_CONNECTION_STATE_CONNECTED:
		return Connected
	case C.NTG_CONNECTION_STATE_FAILED:
		return Failed
	case C.NTG_CONNECTION_STATE_TIMEOUT:
		return Timeout
	case C.NTG_CONNECTION_STATE_CLOSED:
		return Closed
	}
	return Connecting
}

func parseStreamDevice(device C.ntg_stream_device) StreamDevice {
	var goDevice StreamDevice
	switch device {
	case C.NTG_STREAM_DEVICE_MICROPHONE:
		goDevice = MicrophoneStream
	case C.NTG_STREAM_DEVICE_SPEAKER:
		goDevice = SpeakerStream
	case C.NTG_STREAM_DEVICE_CAMERA:
		goDevice = CameraStream
	case C.NTG_STREAM_DEVICE_SCREEN:
		goDevice = ScreenStream
	}
	return goDevice
}

func parseStreamStatus(status C.ntg_stream_status) StreamStatus {
	switch status {
	case C.NTG_STREAM_STATUS_ACTIVE:
		return ActiveStream
	case C.NTG_STREAM_STATUS_PAUSED:
		return PausedStream
	case C.NTG_STREAM_STATUS_IDLING:
		return IdlingStream
	}
	return ActiveStream
}

func parseMediaState(state C.ntg_media_state) MediaState {
	return MediaState{
		Muted:               bool(state.muted),
		VideoPaused:         bool(state.video_paused),
		VideoStopped:        bool(state.video_stopped),
		PresentationPaused:  bool(state.presentation_paused),
		PresentationStopped: bool(state.presentation_stopped),
	}
}

func parseBytes(data []byte) (*C.uint8_t, C.size_t) {
	if len(data) > 0 {
		return (*C.uint8_t)(C.CBytes(data)), C.size_t(len(data))
	}
	return nil, 0
}

func freeBytes(data *C.uint8_t) {
	if data != nil {
		C.free(unsafe.Pointer(data))
	}
}
