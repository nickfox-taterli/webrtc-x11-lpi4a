//go:build cgo
// +build cgo

package encoder

/*
#cgo pkg-config: gstreamer-1.0 gstreamer-app-1.0
#include <gst/gst.h>
#include <gst/app/gstappsrc.h>
#include <gst/app/gstappsink.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	GstElement* pipeline;
	GstElement* appsrc;
	GstElement* appsink;
	guint64 frame_count;
	guint64 duration;
} GstVPUEncoder;

static int gst_vpu_init_once_done = 0;

static void gst_vpu_init_once() {
	if (!gst_vpu_init_once_done) {
		gst_init(NULL, NULL);
		gst_vpu_init_once_done = 1;
	}
}

static GstVPUEncoder* gst_vpu_create(int width, int height, int fps, int bitrate, char** err_out) {
	gst_vpu_init_once();

	char pipeline_desc[2048];
	int key_interval = fps;
	if (key_interval < 1) key_interval = 15;
	snprintf(
		pipeline_desc,
		sizeof(pipeline_desc),
		"appsrc name=src is-live=true format=time do-timestamp=false block=true "
		"caps=video/x-raw,format=I420,width=%d,height=%d,framerate=%d/1 "
		"! omxh264enc target-bitrate=%d control-rate=constant periodicity-idr=%d interval-intraframes=%d b-frames=0 "
		"! h264parse config-interval=-1 "
		"! video/x-h264,stream-format=byte-stream,alignment=au "
		"! appsink name=sink emit-signals=false sync=false max-buffers=8 drop=false",
		width,
		height,
		fps,
		bitrate * 1000,
		key_interval,
		key_interval
	);

	GError* error = NULL;
	GstElement* pipeline = gst_parse_launch(pipeline_desc, &error);
	if (error != NULL) {
		*err_out = strdup(error->message);
		g_error_free(error);
		return NULL;
	}
	if (pipeline == NULL) {
		*err_out = strdup("failed to create GStreamer pipeline");
		return NULL;
	}

	GstElement* appsrc = gst_bin_get_by_name(GST_BIN(pipeline), "src");
	GstElement* appsink = gst_bin_get_by_name(GST_BIN(pipeline), "sink");
	if (appsrc == NULL || appsink == NULL) {
		if (appsrc != NULL) gst_object_unref(appsrc);
		if (appsink != NULL) gst_object_unref(appsink);
		gst_object_unref(pipeline);
		*err_out = strdup("failed to resolve appsrc/appsink");
		return NULL;
	}

	GstStateChangeReturn state_ret = gst_element_set_state(pipeline, GST_STATE_PLAYING);
	if (state_ret == GST_STATE_CHANGE_FAILURE) {
		gst_object_unref(appsrc);
		gst_object_unref(appsink);
		gst_object_unref(pipeline);
		*err_out = strdup("failed to set GStreamer pipeline to PLAYING");
		return NULL;
	}

	GstVPUEncoder* enc = (GstVPUEncoder*)calloc(1, sizeof(GstVPUEncoder));
	enc->pipeline = pipeline;
	enc->appsrc = appsrc;
	enc->appsink = appsink;
	enc->frame_count = 0;
	enc->duration = GST_SECOND / fps;
	return enc;
}

static int gst_vpu_encode(GstVPUEncoder* enc, unsigned char* rgba, int rgba_len, unsigned char* out, int out_cap, int* out_len, char** err_out) {
	if (enc == NULL) {
		*err_out = strdup("encoder is closed");
		return -1;
	}

	GstBuffer* inbuf = gst_buffer_new_allocate(NULL, rgba_len, NULL);
	if (inbuf == NULL) {
		*err_out = strdup("failed to allocate input GstBuffer");
		return -1;
	}

	gst_buffer_fill(inbuf, 0, rgba, rgba_len);
	GST_BUFFER_PTS(inbuf) = enc->frame_count * enc->duration;
	GST_BUFFER_DTS(inbuf) = GST_CLOCK_TIME_NONE;
	GST_BUFFER_DURATION(inbuf) = enc->duration;
	enc->frame_count++;

	GstFlowReturn push_ret = gst_app_src_push_buffer(GST_APP_SRC(enc->appsrc), inbuf);
	if (push_ret != GST_FLOW_OK) {
		*err_out = strdup("failed to push frame into appsrc");
		return -1;
	}

	GstSample* sample = gst_app_sink_try_pull_sample(GST_APP_SINK(enc->appsink), 2 * GST_SECOND);
	if (sample == NULL) {
		*err_out = strdup("timed out waiting for encoded VPU frame");
		return -1;
	}

	GstBuffer* outbuf = gst_sample_get_buffer(sample);
	GstMapInfo map;
	if (!gst_buffer_map(outbuf, &map, GST_MAP_READ)) {
		gst_sample_unref(sample);
		*err_out = strdup("failed to map encoded VPU buffer");
		return -1;
	}

	if ((int)map.size > out_cap) {
		gst_buffer_unmap(outbuf, &map);
		gst_sample_unref(sample);
		*err_out = strdup("encoded VPU frame exceeds output buffer");
		return -1;
	}

	memcpy(out, map.data, map.size);
	*out_len = (int)map.size;
	gst_buffer_unmap(outbuf, &map);
	gst_sample_unref(sample);
	return 0;
}

static void gst_vpu_force_keyframe(GstVPUEncoder* enc) {
	(void)enc;
}

static void gst_vpu_destroy(GstVPUEncoder* enc) {
	if (enc == NULL) return;
	if (enc->appsrc != NULL) {
		gst_app_src_end_of_stream(GST_APP_SRC(enc->appsrc));
	}
	if (enc->pipeline != NULL) {
		gst_element_set_state(enc->pipeline, GST_STATE_NULL);
	}
	if (enc->appsrc != NULL) gst_object_unref(enc->appsrc);
	if (enc->appsink != NULL) gst_object_unref(enc->appsink);
	if (enc->pipeline != NULL) gst_object_unref(enc->pipeline);
	free(enc);
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

type GstVPUEncoder struct {
	encoder   *C.GstVPUEncoder
	yuvBuf    []byte
	outBuf    []byte
	paramSets []byte
	mu        sync.Mutex
}

func NewGstVPUEncoder(config Config) (*GstVPUEncoder, error) {
	var cErr *C.char
	enc := C.gst_vpu_create(
		C.int(config.Width),
		C.int(config.Height),
		C.int(config.FrameRate),
		C.int(config.Bitrate),
		&cErr,
	)
	if cErr != nil {
		defer C.free(unsafe.Pointer(cErr))
	}
	if enc == nil {
		if cErr != nil {
			return nil, fmt.Errorf("%s", C.GoString(cErr))
		}
		return nil, fmt.Errorf("failed to create GStreamer VPU encoder")
	}

	ySize := config.Width * config.Height
	return &GstVPUEncoder{
		encoder: enc,
		yuvBuf:  make([]byte, ySize*3/2),
		outBuf:  make([]byte, ySize*2),
	}, nil
}

func (e *GstVPUEncoder) Encode(rgba []byte, width, height int) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.encoder == nil {
		return nil, fmt.Errorf("encoder is closed")
	}
	if len(rgba) < width*height*4 {
		return nil, fmt.Errorf("invalid RGBA frame size: got %d want at least %d", len(rgba), width*height*4)
	}

	rgbaToI420(rgba, e.yuvBuf, width, height)

	outLen := C.int(0)
	var cErr *C.char
	ret := C.gst_vpu_encode(
		e.encoder,
		(*C.uchar)(unsafe.Pointer(&e.yuvBuf[0])),
		C.int(width*height*3/2),
		(*C.uchar)(unsafe.Pointer(&e.outBuf[0])),
		C.int(len(e.outBuf)),
		&outLen,
		&cErr,
	)
	if cErr != nil {
		defer C.free(unsafe.Pointer(cErr))
	}
	if ret != 0 {
		if cErr != nil {
			return nil, fmt.Errorf("%s", C.GoString(cErr))
		}
		return nil, fmt.Errorf("VPU encode failed")
	}

	result := make([]byte, int(outLen))
	copy(result, e.outBuf[:int(outLen)])
	if containsNALType(result, 7) || containsNALType(result, 8) {
		e.paramSets = cloneAnnexBParamSets(result)
	}
	if !containsVCLNAL(result) {
		return nil, nil
	}
	if containsNALType(result, 5) && !(containsNALType(result, 7) && containsNALType(result, 8)) && len(e.paramSets) > 0 {
		withParams := make([]byte, len(e.paramSets)+len(result))
		copy(withParams, e.paramSets)
		copy(withParams[len(e.paramSets):], result)
		return withParams, nil
	}
	return result, nil
}

func (e *GstVPUEncoder) ForceKeyFrame() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.encoder == nil {
		return fmt.Errorf("encoder is closed")
	}
	C.gst_vpu_force_keyframe(e.encoder)
	return nil
}

func (e *GstVPUEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.encoder != nil {
		C.gst_vpu_destroy(e.encoder)
		e.encoder = nil
	}
	return nil
}

func containsVCLNAL(data []byte) bool {
	for _, nalu := range splitAnnexBNALUs(data) {
		if len(nalu) == 0 {
			continue
		}
		nalType := nalu[0] & 0x1f
		if nalType >= 1 && nalType <= 5 {
			return true
		}
	}
	return false
}

func cloneAnnexBParamSets(data []byte) []byte {
	var result []byte
	start := findStartCode(data, 0)
	for start >= 0 {
		nalStart := startCodeEnd(data, start)
		next := findStartCode(data, nalStart)
		nalEnd := next
		if nalEnd < 0 {
			nalEnd = len(data)
		}
		if nalStart < nalEnd {
			nalType := data[nalStart] & 0x1f
			if nalType == 7 || nalType == 8 {
				result = append(result, data[start:nalEnd]...)
			}
		}
		if next < 0 {
			break
		}
		start = next
	}
	return result
}
