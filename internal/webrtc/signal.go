package webrtc

import (
	"encoding/json"

	"github.com/pion/webrtc/v3"
)

// SignalMessage represents a WebRTC signaling message
type SignalMessage struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

// SessionDescription wraps SDP for JSON transmission
type SessionDescription struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// ICECandidateInit wraps ICE candidate init for JSON transmission
type ICECandidateInit struct {
	Candidate     string `json:"candidate"`
	SDPMLineIndex int    `json:"sdpMLineIndex"`
	SDPMid        string `json:"sdpMid"`
}

// MarshalSDP converts a SessionDescription to JSON
func MarshalSDP(sd webrtc.SessionDescription) ([]byte, error) {
	return json.Marshal(SessionDescription{
		Type: sd.Type.String(),
		SDP:  sd.SDP,
	})
}

// UnmarshalSDP converts JSON to a SessionDescription
func UnmarshalSDP(data []byte) (webrtc.SessionDescription, error) {
	var sd SessionDescription
	if err := json.Unmarshal(data, &sd); err != nil {
		return webrtc.SessionDescription{}, err
	}

	var stype webrtc.SDPType
	switch sd.Type {
	case "offer":
		stype = webrtc.SDPTypeOffer
	case "answer":
		stype = webrtc.SDPTypeAnswer
	case "pranswer":
		stype = webrtc.SDPTypePranswer
	case "rollback":
		stype = webrtc.SDPTypeRollback
	default:
		stype = webrtc.SDPTypeOffer
	}

	return webrtc.SessionDescription{
		Type: stype,
		SDP:  sd.SDP,
	}, nil
}

// MarshalICECandidate converts an ICE candidate to JSON
func MarshalICECandidate(candidate *webrtc.ICECandidate) ([]byte, error) {
	if candidate == nil {
		return json.Marshal(nil)
	}

	// Use ToJSON method
	candidateInit := candidate.ToJSON()

	return json.Marshal(candidateInit)
}
