package webrtc

import (
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/pion/ice/v2"
	"github.com/pion/webrtc/v3"
	"github.com/pion/webrtc/v3/pkg/media"
)

// PeerConnectionManager manages WebRTC peer connections
type PeerConnectionManager struct {
	peerConnection *webrtc.PeerConnection
	videoTrack     *webrtc.TrackLocalStaticSample
	config         webrtc.Configuration

	mu sync.RWMutex
}

// NewPeerConnectionManager creates a new peer connection manager
func NewPeerConnectionManager() (*PeerConnectionManager, error) {
	// Create configuration (LAN only, no STUN/TURN needed)
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{},
	}

	// Configure ICE settings to use real IP addresses instead of mDNS
	s := webrtc.SettingEngine{}

	// Get the server's network interfaces to find the right IP
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip == nil || ip.IsLoopback() {
					continue
				}
				if ipv4 := ip.To4(); ipv4 != nil {
					s.SetNAT1To1IPs([]string{ipv4.String()}, webrtc.ICECandidateTypeHost)
					log.Printf("ICE NAT1To1 set to: %s", ipv4.String())
				}
			}
		}
	}

	// Disable mDNS candidates - use real IPs only
	s.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)

	mediaEngine := &webrtc.MediaEngine{}
	if err := mediaEngine.RegisterDefaultCodecs(); err != nil {
		return nil, fmt.Errorf("failed to register default codecs: %w", err)
	}

	api := webrtc.NewAPI(
		webrtc.WithSettingEngine(s),
		webrtc.WithMediaEngine(mediaEngine),
	)

	// Create peer connection
	pc, err := api.NewPeerConnection(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create peer connection: %w", err)
	}

	return &PeerConnectionManager{
		peerConnection: pc,
		config:         config,
	}, nil
}

// CreateOffer creates an SDP offer
func (m *PeerConnectionManager) CreateOffer() (webrtc.SessionDescription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Create video track (H.264 baseline, packetization-mode=1 for browser compatibility)
	track, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{
			MimeType:     webrtc.MimeTypeH264,
			ClockRate:    90000,
			SDPFmtpLine:  "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "goog-remb"}},
		},
		"video",
		"x11-screen",
	)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to create track: %w", err)
	}
	m.videoTrack = track

	// Add track to peer connection
	rtpSender, err := m.peerConnection.AddTrack(m.videoTrack)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to add track: %w", err)
	}

	// Handle RTCP reports
	go func() {
		rtcpBuf := make([]byte, 1500)
		for {
			_, _, rtcpErr := rtpSender.Read(rtcpBuf)
			if rtcpErr != nil {
				log.Printf("RTCP read error: %v", rtcpErr)
				return
			}
		}
	}()

	// Create offer
	offer, err := m.peerConnection.CreateOffer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to create offer: %w", err)
	}

	// Set local description
	if err := m.peerConnection.SetLocalDescription(offer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to set local description: %w", err)
	}

	return offer, nil
}

// SetRemoteDescription sets the remote SDP description
func (m *PeerConnectionManager) SetRemoteDescription(sd webrtc.SessionDescription) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.peerConnection.SetRemoteDescription(sd)
}

// CreateAnswer creates an SDP answer
func (m *PeerConnectionManager) CreateAnswer() (webrtc.SessionDescription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	answer, err := m.peerConnection.CreateAnswer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to create answer: %w", err)
	}

	if err := m.peerConnection.SetLocalDescription(answer); err != nil {
		return webrtc.SessionDescription{}, fmt.Errorf("failed to set local description: %w", err)
	}

	return answer, nil
}

// OnICECandidate sets a callback for ICE candidates
func (m *PeerConnectionManager) OnICECandidate(f func(candidate *webrtc.ICECandidate)) {
	m.peerConnection.OnICECandidate(func(c *webrtc.ICECandidate) {
		f(c)
	})
}

// OnConnectionStateChange sets a callback for connection state changes
func (m *PeerConnectionManager) OnConnectionStateChange(f func(state webrtc.PeerConnectionState)) {
	m.peerConnection.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		f(s)
	})
}

// WriteFrame writes a video frame to the WebRTC track
func (m *PeerConnectionManager) WriteFrame(frame []byte, width, height int) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.videoTrack == nil {
		return fmt.Errorf("video track not initialized")
	}

	// Write sample directly to track
	if err := m.videoTrack.WriteSample(media.Sample{
		Data:      frame,
		Timestamp: time.Now(),
		Duration:  time.Second / 15, // 15 FPS
	}); err != nil {
		return fmt.Errorf("failed to write frame: %w", err)
	}

	return nil
}

// Close closes the peer connection
func (m *PeerConnectionManager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.peerConnection != nil {
		return m.peerConnection.Close()
	}
	return nil
}

// GetPeerConnection returns the underlying peer connection
func (m *PeerConnectionManager) GetPeerConnection() *webrtc.PeerConnection {
	return m.peerConnection
}
