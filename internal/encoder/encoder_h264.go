//go:build cgo
// +build cgo

package encoder

/*
#cgo pkg-config: openh264
#include <stdlib.h>
#include <string.h>
#include <wels/codec_api.h>

// C wrapper functions for OpenH264 C++ API
static int c_encoder_create(void** ppEncoder) {
    return WelsCreateSVCEncoder((ISVCEncoder**)ppEncoder);
}

static int c_encoder_init(void* pEncoder, int width, int height, int fps, int bitrate) {
    ISVCEncoder* enc = (ISVCEncoder*)pEncoder;
    SEncParamExt param;
    memset(&param, 0, sizeof(param));
    (*enc)->GetDefaultParams(enc, &param);
    param.iUsageType = CAMERA_VIDEO_REAL_TIME;
    param.iPicWidth = width;
    param.iPicHeight = height;
    param.iTargetBitrate = bitrate * 1000;
    param.iRCMode = RC_BITRATE_MODE;
    param.fMaxFrameRate = fps;
    param.iSpatialLayerNum = 1;
    param.sSpatialLayers[0].iVideoWidth = width;
    param.sSpatialLayers[0].iVideoHeight = height;
    param.sSpatialLayers[0].fFrameRate = fps;
    param.sSpatialLayers[0].iSpatialBitrate = bitrate * 1000;
    param.sSpatialLayers[0].uiProfileIdc = PRO_BASELINE;
    param.sSpatialLayers[0].sSliceArgument.uiSliceMode = SM_SINGLE_SLICE;
    param.uiIntraPeriod = fps * 2;
    param.bEnableDenoise = 0;
    param.bEnableBackgroundDetection = 1;
    param.bEnableAdaptiveQuant = 1;
    param.bEnableFrameSkip = 0;
    param.iMaxQp = 42;
    param.iMinQp = 12;
    return (*enc)->InitializeExt(enc, &param);
}

static int c_encoder_get_sps_pps(void* pEncoder, unsigned char* buf, int* len) {
    ISVCEncoder* enc = (ISVCEncoder*)pEncoder;
    SFrameBSInfo info;
    memset(&info, 0, sizeof(info));
    int ret = (*enc)->EncodeParameterSets(enc, &info);
    if (ret != 0) return ret;
    int total = 0;
    for (int i = 0; i < info.iLayerNum; i++) {
        int layerOffset = 0;
        for (int j = 0; j < info.sLayerInfo[i].iNalCount; j++) {
            int nalLen = info.sLayerInfo[i].pNalLengthInByte[j];
            memcpy(buf + total, info.sLayerInfo[i].pBsBuf + layerOffset, nalLen);
            layerOffset += nalLen;
            total += nalLen;
        }
    }
    *len = total;
    return 0;
}

static int c_encoder_encode(void* pEncoder, unsigned char* yuv, int width, int height,
                            unsigned char* outBuf, int* outLen, int* frameType) {
    ISVCEncoder* enc = (ISVCEncoder*)pEncoder;
    SSourcePicture pic;
    memset(&pic, 0, sizeof(pic));
    pic.iPicWidth = width;
    pic.iPicHeight = height;
    pic.iColorFormat = videoFormatI420;
    pic.iStride[0] = width;
    pic.iStride[1] = width / 2;
    pic.iStride[2] = width / 2;
    int ySize = width * height;
    pic.pData[0] = yuv;
    pic.pData[1] = yuv + ySize;
    pic.pData[2] = yuv + ySize + ySize / 4;

    SFrameBSInfo info;
    memset(&info, 0, sizeof(info));
    int ret = (*enc)->EncodeFrame(enc, &pic, &info);
    if (ret != 0) return ret;

    int total = 0;
    for (int i = 0; i < info.iLayerNum; i++) {
        int layerOffset = 0;
        for (int j = 0; j < info.sLayerInfo[i].iNalCount; j++) {
            int nalLen = info.sLayerInfo[i].pNalLengthInByte[j];
            memcpy(outBuf + total, info.sLayerInfo[i].pBsBuf + layerOffset, nalLen);
            layerOffset += nalLen;
            total += nalLen;
        }
    }
    *outLen = total;
    *frameType = info.eFrameType;
    return 0;
}

static int c_encoder_force_idr(void* pEncoder) {
    ISVCEncoder* enc = (ISVCEncoder*)pEncoder;
    return (*enc)->ForceIntraFrame(enc, true);
}

static void c_encoder_destroy(void* pEncoder) {
    if (pEncoder) {
        ISVCEncoder* enc = (ISVCEncoder*)pEncoder;
        (*enc)->Uninitialize(enc);
        WelsDestroySVCEncoder(enc);
    }
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

type H264Encoder struct {
	encoder   unsafe.Pointer
	width     int
	height    int
	fps       int
	bitrate   int
	yuvBuf    []byte
	encBuf    []byte
	paramSets []byte
	mu        sync.Mutex
}

func NewH264Encoder(config Config) (*H264Encoder, error) {
	var pEncoder unsafe.Pointer
	ret := C.c_encoder_create(&pEncoder)
	if ret != 0 {
		return nil, fmt.Errorf("failed to create encoder: %d", ret)
	}

	ret = C.c_encoder_init(pEncoder, C.int(config.Width), C.int(config.Height),
		C.int(config.FrameRate), C.int(config.Bitrate))
	if ret != 0 {
		C.c_encoder_destroy(pEncoder)
		return nil, fmt.Errorf("failed to init encoder: %d", ret)
	}

	ySize := config.Width * config.Height
	encBuf := make([]byte, ySize*2)

	// Get SPS/PPS
	spsLen := C.int(0)
	ret = C.c_encoder_get_sps_pps(pEncoder, (*C.uchar)(unsafe.Pointer(&encBuf[0])), &spsLen)
	if ret != 0 {
		C.c_encoder_destroy(pEncoder)
		return nil, fmt.Errorf("failed to get SPS/PPS: %d", ret)
	}

	paramSets := make([]byte, spsLen)
	copy(paramSets, encBuf[:spsLen])

	return &H264Encoder{
		encoder:   pEncoder,
		width:     config.Width,
		height:    config.Height,
		fps:       config.FrameRate,
		bitrate:   config.Bitrate,
		yuvBuf:    make([]byte, ySize*3/2),
		encBuf:    encBuf,
		paramSets: paramSets,
	}, nil
}

func (e *H264Encoder) Encode(rgba []byte, width, height int) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	// Convert RGBA to I420
	rgbaToI420(rgba, e.yuvBuf, width, height)

	// Encode
	outLen := C.int(0)
	frameType := C.int(0)
	ret := C.c_encoder_encode(e.encoder, (*C.uchar)(unsafe.Pointer(&e.yuvBuf[0])),
		C.int(width), C.int(height),
		(*C.uchar)(unsafe.Pointer(&e.encBuf[0])),
		&outLen, &frameType)
	if ret != 0 {
		return nil, fmt.Errorf("encode failed: %d", ret)
	}

	encoded := e.encBuf[:outLen]
	if containsNALType(encoded, 5) && !(containsNALType(encoded, 7) && containsNALType(encoded, 8)) && len(e.paramSets) > 0 {
		result := make([]byte, len(e.paramSets)+len(encoded))
		copy(result, e.paramSets)
		copy(result[len(e.paramSets):], encoded)
		return result, nil
	}

	result := make([]byte, len(encoded))
	copy(result, encoded)
	return result, nil
}

func (e *H264Encoder) ForceKeyFrame() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.encoder == nil {
		return fmt.Errorf("encoder is closed")
	}

	if ret := C.c_encoder_force_idr(e.encoder); ret != 0 {
		return fmt.Errorf("force IDR failed: %d", ret)
	}
	return nil
}

func (e *H264Encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.encoder != nil {
		C.c_encoder_destroy(e.encoder)
		e.encoder = nil
	}
	return nil
}

func rgbaToI420(rgba []byte, i420 []byte, width, height int) {
	ySize := width * height
	uvSize := ySize / 4

	for i := 0; i < width*height; i++ {
		r := rgba[i*4]
		g := rgba[i*4+1]
		b := rgba[i*4+2]
		i420[i] = byte((299*int(r) + 587*int(g) + 114*int(b) + 500) / 1000)
	}

	for y := 0; y < height; y += 2 {
		for x := 0; x < width; x += 2 {
			idx := (y*width + x) * 4
			r := int(rgba[idx])
			g := int(rgba[idx+1])
			b := int(rgba[idx+2])
			uvIdx := (y/2)*(width/2) + x/2
			i420[ySize+uvIdx] = byte((-169*r - 331*g + 500*b + 128000 + 500) / 1000)
			i420[ySize+uvSize+uvIdx] = byte((500*r - 419*g - 81*b + 128000 + 500) / 1000)
		}
	}
}

func containsNALType(data []byte, nalType byte) bool {
	for _, nalu := range splitAnnexBNALUs(data) {
		if len(nalu) == 0 {
			continue
		}
		if nalu[0]&0x1f == nalType {
			return true
		}
	}
	return false
}

func splitAnnexBNALUs(data []byte) [][]byte {
	var nalus [][]byte
	start := findStartCode(data, 0)
	for start >= 0 {
		nalStart := startCodeEnd(data, start)
		next := findStartCode(data, nalStart)
		if next < 0 {
			nalus = append(nalus, trimTrailingZeros(data[nalStart:]))
			break
		}
		nalus = append(nalus, trimTrailingZeros(data[nalStart:next]))
		start = next
	}
	return nalus
}

func findStartCode(data []byte, from int) int {
	for i := from; i+3 <= len(data); i++ {
		if i+3 <= len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 1 {
			return i
		}
		if i+4 <= len(data) && data[i] == 0 && data[i+1] == 0 && data[i+2] == 0 && data[i+3] == 1 {
			return i
		}
	}
	return -1
}

func startCodeEnd(data []byte, start int) int {
	if start+3 <= len(data) && data[start] == 0 && data[start+1] == 0 && data[start+2] == 1 {
		return start + 3
	}
	return start + 4
}

func trimTrailingZeros(data []byte) []byte {
	end := len(data)
	for end > 0 && data[end-1] == 0 {
		end--
	}
	return data[:end]
}
