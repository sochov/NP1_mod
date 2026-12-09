package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/np1-control-center/ncc/internal/config"
)

func TestCameraWebRTCOfferUsesFixedSourceAndClosesBrokerPeer(t *testing.T) {
	s := New(config.Config{NetworkTrust: true, StateDir: t.TempDir()})
	posts, deletes := 0, 0
	s.client.Transport = stockAuditTransport(func(r *http.Request) (*http.Response, error) {
		switch r.Method {
		case http.MethodPost:
			posts++
			if r.URL.Host != "broker" || r.URL.Path != "/camera/webrtc" || r.URL.RawQuery != "source=front" {
				t.Fatalf("unfixed WebRTC target: %s", r.URL)
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "synthetic-offer") {
				t.Fatalf("offer not forwarded: %s", body)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"type":"answer","sdp":"synthetic-answer","peerId":"broker-peer","width":1920,"height":1080,"fps":27,"transport":"webrtc-udp-h264"}`))}, nil
		case http.MethodDelete:
			deletes++
			if r.URL.Path != "/camera/webrtc/broker-peer" {
				t.Fatalf("wrong peer closed: %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			t.Fatalf("unexpected broker method: %s", r.Method)
			return nil, nil
		}
	})
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	r := request(t, client, server, "GET", "/auth/session", "", nil)
	var session struct{ CSRF string }
	_ = json.NewDecoder(r.Body).Decode(&session)
	r.Body.Close()
	r = request(t, client, server, "POST", "/camera/sessions", session.CSRF, map[string]string{"source": "front"})
	var camera struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&camera)
	r.Body.Close()
	r = request(t, client, server, "POST", "/camera/sessions/"+camera.ID+"/webrtc", session.CSRF, map[string]string{"type": "offer", "sdp": "synthetic-offer"})
	var answer cameraWebRTCSignal
	_ = json.NewDecoder(r.Body).Decode(&answer)
	r.Body.Close()
	if r.StatusCode != 200 || answer.SDP != "synthetic-answer" || answer.PeerID != "" || answer.Transport != "webrtc-udp-h264" || posts != 1 {
		t.Fatalf("WebRTC answer = %d %#v posts=%d", r.StatusCode, answer, posts)
	}
	// A new view of the same source replaces an abandoned browser session
	// immediately instead of leaving its peer to consume the two-camera limit.
	r = request(t, client, server, "POST", "/camera/sessions", session.CSRF, map[string]string{"source": "front"})
	var replacement struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&replacement)
	r.Body.Close()
	if r.StatusCode != http.StatusCreated || replacement.ID == "" || deletes != 1 {
		t.Fatalf("replacement session = %d %#v deletes=%d", r.StatusCode, replacement, deletes)
	}
	r = request(t, client, server, "DELETE", "/camera/sessions/"+camera.ID, session.CSRF, nil)
	r.Body.Close()
	if r.StatusCode != 200 || deletes != 1 {
		t.Fatalf("replaced session cleanup = %d deletes=%d", r.StatusCode, deletes)
	}
	r = request(t, client, server, "POST", "/camera/sessions/"+replacement.ID+"/webrtc", session.CSRF, map[string]string{"type": "offer", "sdp": "synthetic-offer"})
	r.Body.Close()
	r = request(t, client, server, "DELETE", "/camera/sessions/"+replacement.ID, session.CSRF, nil)
	r.Body.Close()
	if r.StatusCode != 200 || posts != 2 || deletes != 2 {
		t.Fatalf("replacement peer cleanup = %d posts=%d deletes=%d", r.StatusCode, posts, deletes)
	}
}

func TestAbandonedWebRTCSessionsStopHoldingTheViewerLimit(t *testing.T) {
	s := New(config.Config{NetworkTrust: true, StateDir: t.TempDir()})
	var mu sync.Mutex
	peers, closed := 0, []string{}
	s.client.Transport = stockAuditTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			closed = append(closed, strings.TrimPrefix(r.URL.Path, "/camera/webrtc/"))
			return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		if r.Method == http.MethodGet {
			// Every peer is still connected: only the expiry frees a session.
			return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		peers++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"type":"answer","sdp":"a","peerId":"peer-%d","transport":"webrtc-udp-h264"}`, peers)))}, nil
	})
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	// Four browsers start a view and vanish without their DELETE.
	view := func(source string) (*http.Client, string, int) {
		client := server.Client()
		client.Jar, _ = cookiejar.New(nil)
		r := request(t, client, server, "GET", "/auth/session", "", nil)
		var session struct{ CSRF string }
		_ = json.NewDecoder(r.Body).Decode(&session)
		r.Body.Close()
		r = request(t, client, server, "POST", "/camera/sessions", session.CSRF, map[string]string{"source": source})
		var camera struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&camera)
		r.Body.Close()
		if r.StatusCode != http.StatusCreated {
			return client, "", r.StatusCode
		}
		r = request(t, client, server, "POST", "/camera/sessions/"+camera.ID+"/webrtc", session.CSRF, map[string]string{"type": "offer", "sdp": "o"})
		r.Body.Close()
		return client, camera.ID, r.StatusCode
	}
	ids := []string{}
	for _, source := range []string{"front", "in", "front", "in"} {
		_, id, status := view(source)
		if status != 200 {
			t.Fatalf("view %s = %d", source, status)
		}
		ids = append(ids, id)
	}
	if _, _, status := view("front"); status != http.StatusTooManyRequests {
		t.Fatalf("fifth viewer while four are live = %d", status)
	}
	// Two sessions outlived the broker's 15-minute peer and the reconnect grace;
	// one is just past its expiry, as while its browser reconnects.
	s.mu.Lock()
	now := time.Now()
	for i, id := range ids[:3] {
		c := s.cameras[id]
		c.Expires = now.Add(-cameraActiveGrace - time.Second)
		if i == 2 {
			c.Expires = now.Add(-time.Second)
		}
		s.cameras[id] = c
	}
	s.mu.Unlock()
	if _, _, status := view("front"); status != 200 {
		t.Fatalf("viewer after abandoned sessions expired = %d", status)
	}
	s.mu.Lock()
	_, reconnecting := s.cameras[ids[2]]
	_, live := s.cameras[ids[3]]
	_, abandoned := s.cameras[ids[0]]
	s.mu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	if !reconnecting || !live || abandoned || strings.Join(closed, ",") != "peer-1,peer-2" && strings.Join(closed, ",") != "peer-2,peer-1" {
		t.Fatalf("reconnecting=%t live=%t abandoned=%t closed=%v", reconnecting, live, abandoned, closed)
	}
}

func TestVanishedViewerFreesItsSlotWhenTheLimitIsReached(t *testing.T) {
	s := New(config.Config{NetworkTrust: true, StateDir: t.TempDir()})
	var mu sync.Mutex
	peers, checked := 0, 0
	gone := map[string]bool{"peer-1": true, "peer-3": true}
	s.client.Transport = stockAuditTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			checked++
			if gone[strings.TrimPrefix(r.URL.Path, "/camera/webrtc/")] {
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader(""))}, nil
		case http.MethodDelete:
			return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		peers++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"type":"answer","sdp":"a","peerId":"peer-%d","transport":"webrtc-udp-h264"}`, peers)))}, nil
	})
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	start := func(source string, webrtc bool) (string, int) {
		client := server.Client()
		client.Jar, _ = cookiejar.New(nil)
		r := request(t, client, server, "GET", "/auth/session", "", nil)
		var session struct{ CSRF string }
		_ = json.NewDecoder(r.Body).Decode(&session)
		r.Body.Close()
		r = request(t, client, server, "POST", "/camera/sessions", session.CSRF, map[string]string{"source": source})
		var camera struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&camera)
		r.Body.Close()
		if r.StatusCode != http.StatusCreated || !webrtc {
			return camera.ID, r.StatusCode
		}
		r = request(t, client, server, "POST", "/camera/sessions/"+camera.ID+"/webrtc", session.CSRF, map[string]string{"type": "offer", "sdp": "o"})
		r.Body.Close()
		return camera.ID, r.StatusCode
	}
	ids := []string{}
	for _, source := range []string{"front", "in", "front", "in"} {
		id, status := start(source, true)
		if status != 200 {
			t.Fatalf("view %s = %d", source, status)
		}
		ids = append(ids, id)
	}
	mu.Lock()
	if checked != 0 {
		t.Fatalf("broker asked about peers below the limit: %d", checked)
	}
	mu.Unlock()
	// Two of the four browsers vanished; the broker has dropped their peers.
	if _, status := start("front", false); status != http.StatusCreated {
		t.Fatalf("viewer after two browsers vanished = %d", status)
	}
	s.mu.Lock()
	_, first := s.cameras[ids[0]]
	_, second := s.cameras[ids[1]]
	_, third := s.cameras[ids[2]]
	_, fourth := s.cameras[ids[3]]
	s.mu.Unlock()
	if first || !second || third || !fourth {
		t.Fatalf("sessions kept: %t %t %t %t", first, second, third, fourth)
	}
	// With every remaining peer connected the limit still holds.
	gone = map[string]bool{}
	if _, status := start("in", false); status != http.StatusCreated {
		t.Fatalf("fourth session = %d", status)
	}
	if _, status := start("front", false); status != http.StatusTooManyRequests {
		t.Fatalf("fifth live session = %d", status)
	}
}
