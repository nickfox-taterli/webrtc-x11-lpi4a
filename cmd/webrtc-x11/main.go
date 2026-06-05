package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v3"
	"webrtc-x11/internal/capture"
	"webrtc-x11/internal/encoder"
	webrtcHTTP "webrtc-x11/internal/http"
	"webrtc-x11/internal/input"
	webrtcPkg "webrtc-x11/internal/webrtc"
)

var (
	// 支持多个会话
	peerConns          = make(map[string]*webrtcPkg.PeerConnectionManager)
	peerFirstFrame     = make(map[string]bool)
	peerKeyFrameBudget = make(map[string]int)
	peerConnsMu        sync.RWMutex
	x11Capture         *capture.X11Capture
	httpServer         *webrtcHTTP.Server
	videoEnc           encoder.VideoEncoder
	inputInjector      *input.Injector
	loggedCapture      bool
)

func main() {
	log.Println("X11 WebRTC Desktop Share starting...")

	// Initialize X11 capture
	displayName := ":0"
	capturer, err := capture.NewX11Capture(displayName)
	if err != nil {
		log.Fatalf("Failed to initialize X11 capture: %v", err)
	}
	defer capturer.Close()

	x11Capture = capturer

	width, height := x11Capture.GetSize()
	log.Printf("Connected to display %s: %dx%d", displayName, width, height)

	injector, err := input.NewInjector(displayName)
	if err != nil {
		log.Fatalf("Failed to initialize X11 input injection: %v", err)
	}
	defer injector.Close()
	inputInjector = injector
	log.Println("X11 input injection initialized")

	// Initialize H.264 software encoder.
	encConfig := encoder.Config{
		Width:     width,
		Height:    height,
		FrameRate: 15,
		Bitrate:   500,
	}
	enc, err := newVideoEncoder(encConfig)
	if err != nil {
		log.Fatalf("Failed to create video encoder: %v", err)
	}
	defer enc.Close()
	videoEnc = enc

	// Initialize HTTP server
	httpServer = webrtcHTTP.NewServer("0.0.0.0:8080")
	httpServer.OnMessage(handleSignalMessage)
	httpServer.StartAsync()

	log.Println("HTTP server started on :8080")
	log.Println("Auto-connect enabled - open http://192.168.31.32:8080 in your browser")

	// Start frame capture loop
	go captureLoop()

	// Keep running
	select {}
}

func newVideoEncoder(config encoder.Config) (encoder.VideoEncoder, error) {
	switch os.Getenv("WEBRTC_X11_ENCODER") {
	case "openh264", "software":
		enc, err := encoder.NewH264Encoder(config)
		if err != nil {
			return nil, err
		}
		log.Println("H.264 software encoder initialized")
		return enc, nil
	default:
		enc, err := encoder.NewGstVPUEncoder(config)
		if err == nil {
			log.Println("H.264 hardware VPU encoder initialized")
			return enc, nil
		}
		log.Printf("H.264 hardware VPU encoder unavailable, falling back to software: %v", err)
		swEnc, swErr := encoder.NewH264Encoder(config)
		if swErr != nil {
			return nil, fmt.Errorf("hardware VPU failed: %v; software fallback failed: %w", err, swErr)
		}
		log.Println("H.264 software encoder initialized")
		return swEnc, nil
	}
}

func handleSignalMessage(conn *websocket.Conn, msgType string, data []byte) {
	switch msgType {
	case "request-offer":
		handleRequestOffer(conn, data)
	case "answer":
		handleAnswer(conn, data)
	case "ice":
		handleICECandidate(conn, data)
	case "input":
		handleInput(data)
	default:
		log.Printf("Unknown message type: %s", msgType)
	}
}

func handleRequestOffer(conn *websocket.Conn, data []byte) {
	// Parse session info
	var req struct {
		SessionID string `json:"sessionId,omitempty"`
	}
	json.Unmarshal(data, &req)

	// Generate session ID if not provided
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = uuid.New().String()[:8]
	}

	log.Printf("Creating offer for session: %s", sessionID)

	// Clean up old connection if exists
	peerConnsMu.Lock()
	if oldPC, exists := peerConns[sessionID]; exists {
		oldPC.Close()
	}
	delete(peerConns, sessionID)
	delete(peerFirstFrame, sessionID)
	delete(peerKeyFrameBudget, sessionID)
	peerConnsMu.Unlock()

	// Create peer connection manager
	peerConnMgr, err := webrtcPkg.NewPeerConnectionManager()
	if err != nil {
		log.Printf("Failed to create peer connection: %v", err)
		return
	}

	peerConnsMu.Lock()
	peerConns[sessionID] = peerConnMgr
	peerFirstFrame[sessionID] = false
	peerKeyFrameBudget[sessionID] = 45
	peerConnsMu.Unlock()

	peerConnMgr.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("Peer connection state for session %s: %s", sessionID, state.String())
		if state == webrtc.PeerConnectionStateFailed ||
			state == webrtc.PeerConnectionStateClosed ||
			state == webrtc.PeerConnectionStateDisconnected {
			peerConnsMu.Lock()
			if current := peerConns[sessionID]; current == peerConnMgr {
				delete(peerConns, sessionID)
				delete(peerFirstFrame, sessionID)
				delete(peerKeyFrameBudget, sessionID)
			}
			peerConnsMu.Unlock()
		}
	})

	// Set up ICE candidate handler
	peerConnMgr.OnICECandidate(func(candidate *webrtc.ICECandidate) {
		if candidate == nil {
			// ICE gathering complete, send null candidate
			msg := map[string]interface{}{
				"type":      "ice",
				"sessionId": sessionID,
				"data":      nil,
			}
			msgBytes, _ := json.Marshal(msg)
			httpServer.Send(conn, msgBytes)
			log.Printf("ICE gathering complete for session %s", sessionID)
			return
		}

		// Convert candidate to JSON object directly
		candidateInit := candidate.ToJSON()
		msg := map[string]interface{}{
			"type":      "ice",
			"sessionId": sessionID,
			"data":      candidateInit,
		}
		msgBytes, _ := json.Marshal(msg)
		httpServer.Send(conn, msgBytes)
	})

	// Create offer
	offer, err := peerConnMgr.CreateOffer()
	if err != nil {
		log.Printf("Failed to create offer: %v", err)
		return
	}

	// Send offer with session ID
	offerData, _ := webrtcPkg.MarshalSDP(offer)
	msg := map[string]interface{}{
		"type":      "offer",
		"sessionId": sessionID,
		"data":      json.RawMessage(offerData),
	}
	msgBytes, _ := json.Marshal(msg)
	httpServer.Send(conn, msgBytes)

	log.Printf("Sent offer for session %s", sessionID)
}

func handleAnswer(conn *websocket.Conn, data []byte) {
	// Parse with lowercase field names to match client format
	var msg struct {
		SessionID string `json:"sessionId"`
		Data      struct {
			Type string `json:"type"`
			SDP  string `json:"sdp"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("Failed to parse answer: %v", err)
		return
	}

	log.Printf("Received answer for session: %s", msg.SessionID)

	peerConnsMu.RLock()
	peerConnMgr, exists := peerConns[msg.SessionID]
	peerConnsMu.RUnlock()
	if !exists {
		log.Printf("Session not found: %s", msg.SessionID)
		return
	}

	// Convert to webrtc.SessionDescription
	var sdpType webrtc.SDPType
	switch msg.Data.Type {
	case "offer":
		sdpType = webrtc.SDPTypeOffer
	case "answer":
		sdpType = webrtc.SDPTypeAnswer
	case "pranswer":
		sdpType = webrtc.SDPTypePranswer
	case "rollback":
		sdpType = webrtc.SDPTypeRollback
	default:
		log.Printf("Unknown SDP type: %s", msg.Data.Type)
		return
	}

	sd := webrtc.SessionDescription{
		Type: sdpType,
		SDP:  msg.Data.SDP,
	}

	if err := peerConnMgr.SetRemoteDescription(sd); err != nil {
		log.Printf("Failed to set remote description: %v", err)
	}
}

func handleICECandidate(conn *websocket.Conn, data []byte) {
	// Parse with nested data object
	var msg struct {
		SessionID string                   `json:"sessionId"`
		Data      *webrtc.ICECandidateInit `json:"data"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("Failed to parse ICE candidate: %v", err)
		return
	}

	// Handle null candidate (ICE gathering complete)
	if msg.Data == nil {
		return
	}

	peerConnsMu.RLock()
	peerConnMgr, exists := peerConns[msg.SessionID]
	peerConnsMu.RUnlock()
	if !exists {
		return
	}

	pc := peerConnMgr.GetPeerConnection()
	if err := pc.AddICECandidate(*msg.Data); err != nil {
		log.Printf("Failed to add ICE candidate: %v", err)
	}
}

func handleInput(data []byte) {
	var msg struct {
		SessionID string      `json:"sessionId"`
		Data      input.Event `json:"data"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("Failed to parse input event: %v", err)
		return
	}
	if msg.SessionID == "" {
		return
	}

	peerConnsMu.RLock()
	_, exists := peerConns[msg.SessionID]
	peerConnsMu.RUnlock()
	if !exists {
		return
	}
	if inputInjector == nil {
		return
	}
	if err := inputInjector.Handle(msg.Data); err != nil {
		log.Printf("Input injection error for session %s: %v", msg.SessionID, err)
	}
}

func captureLoop() {
	ticker := time.NewTicker(time.Second / 15)
	defer ticker.Stop()

	type peerSnapshot struct {
		sessionID      string
		peerConnMgr    *webrtcPkg.PeerConnectionManager
		firstFrame     bool
		keyFrameBudget int
	}

	for range ticker.C {
		peerConnsMu.RLock()
		if len(peerConns) == 0 {
			peerConnsMu.RUnlock()
			continue
		}

		peers := make([]peerSnapshot, 0, len(peerConns))
		needsKeyFrame := false
		for sessionID, peerConnMgr := range peerConns {
			firstFrame := peerFirstFrame[sessionID]
			keyFrameBudget := peerKeyFrameBudget[sessionID]
			if !firstFrame || keyFrameBudget > 0 {
				needsKeyFrame = true
			}
			peers = append(peers, peerSnapshot{
				sessionID:      sessionID,
				peerConnMgr:    peerConnMgr,
				firstFrame:     firstFrame,
				keyFrameBudget: keyFrameBudget,
			})
		}
		peerConnsMu.RUnlock()

		// Capture frame from X11
		frame, err := x11Capture.Capture()
		if err != nil {
			log.Printf("Capture error: %v", err)
			continue
		}

		width, height := x11Capture.GetSize()
		if !loggedCapture {
			logCaptureStats(frame, width, height)
			loggedCapture = true
		}

		if needsKeyFrame {
			if keyFrameEnc, ok := videoEnc.(interface{ ForceKeyFrame() error }); ok {
				if err := keyFrameEnc.ForceKeyFrame(); err != nil {
					log.Printf("Force key frame error: %v", err)
				}
			}
		}

		// Encode to H.264 Annex-B
		encoded, err := videoEnc.Encode(frame, width, height)
		if err != nil {
			log.Printf("Encode error: %v", err)
			continue
		}
		if len(encoded) == 0 {
			continue
		}

		// Broadcast encoded frame to all active peer connections
		for _, peer := range peers {
			sessionID := peer.sessionID
			peerConnMgr := peer.peerConnMgr
			if !peer.firstFrame && !containsH264NALType(encoded, 5) {
				continue
			}
			if err := peerConnMgr.WriteFrame(encoded, width, height); err != nil {
				log.Printf("Failed to write frame to session %s: %v", sessionID, err)
				peerConnMgr.Close()
				peerConnsMu.Lock()
				delete(peerConns, sessionID)
				delete(peerFirstFrame, sessionID)
				delete(peerKeyFrameBudget, sessionID)
				peerConnsMu.Unlock()
				continue
			}

			if !peer.firstFrame {
				log.Printf("Wrote first H.264 sample to session %s: %d bytes, %dx%d", sessionID, len(encoded), width, height)
				peerConnsMu.Lock()
				peerFirstFrame[sessionID] = true
				peerConnsMu.Unlock()
			}
			if peer.keyFrameBudget > 0 {
				peerConnsMu.Lock()
				if peerKeyFrameBudget[sessionID] > 0 {
					peerKeyFrameBudget[sessionID]--
				}
				peerConnsMu.Unlock()
			}
		}
	}
}

func logCaptureStats(rgba []byte, width, height int) {
	if len(rgba) < width*height*4 || width == 0 || height == 0 {
		log.Printf("Capture stats unavailable: buffer=%d size=%dx%d", len(rgba), width, height)
		return
	}

	pixels := width * height
	step := pixels / 4096
	if step < 1 {
		step = 1
	}

	var sum int
	minY := 255
	maxY := 0
	samples := 0
	for i := 0; i < pixels; i += step {
		idx := i * 4
		y := (299*int(rgba[idx]) + 587*int(rgba[idx+1]) + 114*int(rgba[idx+2])) / 1000
		sum += y
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
		samples++
	}

	avg := 0
	if samples > 0 {
		avg = sum / samples
	}
	log.Printf("Capture stats: size=%dx%d samples=%d luma_avg=%d luma_min=%d luma_max=%d", width, height, samples, avg, minY, maxY)
}

func containsH264NALType(data []byte, nalType byte) bool {
	start := findH264StartCode(data, 0)
	for start >= 0 {
		nalStart := h264StartCodeEnd(data, start)
		next := findH264StartCode(data, nalStart)
		nalEnd := next
		if nalEnd < 0 {
			nalEnd = len(data)
		}
		if nalStart < nalEnd && data[nalStart]&0x1f == nalType {
			return true
		}
		if next < 0 {
			break
		}
		start = next
	}
	return false
}

func findH264StartCode(data []byte, from int) int {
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

func h264StartCodeEnd(data []byte, start int) int {
	if start+3 <= len(data) && data[start] == 0 && data[start+1] == 0 && data[start+2] == 1 {
		return start + 3
	}
	return start + 4
}
