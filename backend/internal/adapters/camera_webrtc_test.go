package adapters

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/np1-control-center/ncc/internal/h264tail"
	"github.com/pion/webrtc/v4"
)

func TestCameraAVCCToAnnexBPreservesCompleteNALUnits(t *testing.T) {
	avcc := []byte{0, 0, 0, 3, 0x65, 1, 2, 0, 0, 0, 2, 0x41, 3}
	want := []byte{0, 0, 0, 1, 0x65, 1, 2, 0, 0, 0, 1, 0x41, 3}
	got, err := cameraAVCCToAnnexB(avcc)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Annex B conversion = %x, %v", got, err)
	}
	for _, invalid := range [][]byte{{0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 4, 0x65}} {
		if _, err := cameraAVCCToAnnexB(invalid); err == nil {
			t.Fatalf("invalid AVCC accepted: %x", invalid)
		}
	}
}

func TestCameraEncoderHubReturnsCurrentGOPAndDetectsLag(t *testing.T) {
	hub := &cameraEncoderHub{notify: make(chan struct{}), config: h264tail.Config{AVC: []byte{1}}}
	hub.frames = []cameraEncoderHubFrame{{id: 10, sample: h264tail.Sample{Keyframe: true}}, {id: 11}}
	_, frames, _, gap := hub.after(0)
	if gap || len(frames) != 2 || !frames[0].sample.Keyframe {
		t.Fatal("new viewer did not receive cached GOP", gap, len(frames))
	}
	_, frames, _, gap = hub.after(10)
	if gap || len(frames) != 1 || frames[0].id != 11 {
		t.Fatal("current subscriber did not advance exactly", gap, frames)
	}
	_, _, _, gap = hub.after(8)
	if !gap {
		t.Fatal("subscriber that missed a GOP was allowed to consume dependent frames")
	}
}

func TestCameraWebRTCDeleteReleasesThePeerBeforeItsSlowClose(t *testing.T) {
	connection, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	streamContext, cancel := context.WithCancel(context.Background())
	cameraWebRTCPeers.Lock()
	cameraWebRTCPeers.items["delete-test"] = &cameraWebRTCPeer{connection: connection, cancel: cancel, source: "front"}
	cameraWebRTCPeers.Unlock()
	request := httptest.NewRequest(http.MethodDelete, "/camera/webrtc/delete-test", nil)
	request.SetPathValue("id", "delete-test")
	response := httptest.NewRecorder()
	HandleCameraWebRTC(response, request)
	cameraWebRTCPeers.Lock()
	_, kept := cameraWebRTCPeers.items["delete-test"]
	cameraWebRTCPeers.Unlock()
	if response.Code != http.StatusNoContent || kept {
		t.Fatalf("DELETE = %d, peer kept = %t", response.Code, kept)
	}
	select {
	case <-streamContext.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the released peer's stream was never stopped")
	}
	deadline := time.Now().Add(10 * time.Second)
	for connection.ConnectionState() != webrtc.PeerConnectionStateClosed {
		if time.Now().After(deadline) {
			t.Fatalf("the released peer was never closed: %s", connection.ConnectionState())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCameraWebRTCReportsWhetherAPeerStillExists(t *testing.T) {
	cameraWebRTCPeers.Lock()
	cameraWebRTCPeers.items["exists-test"] = &cameraWebRTCPeer{source: "in"}
	cameraWebRTCPeers.Unlock()
	defer func() {
		cameraWebRTCPeers.Lock()
		delete(cameraWebRTCPeers.items, "exists-test")
		cameraWebRTCPeers.Unlock()
	}()
	for id, want := range map[string]int{"exists-test": http.StatusNoContent, "missing-test": http.StatusNotFound} {
		request := httptest.NewRequest(http.MethodGet, "/camera/webrtc/"+id, nil)
		request.SetPathValue("id", id)
		response := httptest.NewRecorder()
		HandleCameraWebRTC(response, request)
		if response.Code != want {
			t.Fatalf("GET %s = %d, want %d", id, response.Code, want)
		}
	}
}
