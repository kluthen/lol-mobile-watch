// Command webrtccheck tests a MediaMTX deployment end to end without OBS:
// it publishes a dummy H264 RTP stream over WHIP, reads it back over WHEP,
// and reports ICE state, packets received, and session (Location) handling.
//
//	MTX_BEARER=agent:<pass> go run . -pub http://100.126.172.117:8889 -base https://lol.upsilon-hub.com/mtx
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

func main() {
	base := flag.String("base", "https://lol.upsilon-hub.com/mtx", "MediaMTX base URL for reading (WHEP)")
	pubBase := flag.String("pub", "http://100.126.172.117:8889", "MediaMTX base URL for publishing (WHIP; tailnet)")
	path := flag.String("path", "webrtccheck", "stream path")
	wait := flag.Duration("wait", 8*time.Second, "how long to read")
	resolve := flag.String("resolve", "", "host=ip: dial ip for that host (like curl --resolve), e.g. lol.upsilon-hub.com=51.210.178.153")
	kbps := flag.Int("kbps", 0, "pad the published video to about this bitrate (load test; 0: tiny dummy stream)")
	flag.Parse()
	extraNALs = *kbps * 1000 / 8 / 30 / 1100
	if host, ip, ok := strings.Cut(*resolve, "="); ok {
		d := &net.Dialer{Timeout: 10 * time.Second}
		http.DefaultTransport.(*http.Transport).DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			h, port, _ := net.SplitHostPort(addr)
			if h == host {
				addr = net.JoinHostPort(ip, port)
			}
			return d.DialContext(ctx, network, addr)
		}
	}
	if err := run(*pubBase, *base, *path, os.Getenv("MTX_BEARER"), *wait); err != nil {
		fmt.Println("ÉCHEC:", err)
		os.Exit(1)
	}
	fmt.Println("OK")
}

// extraNALs is the number of 1100-byte packets added to each frame (-kbps).
var extraNALs int

func negotiate(ctx context.Context, pc *webrtc.PeerConnection, endpoint, bearer string) (string, error) {
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return "", err
	}
	gather := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return "", err
	}
	<-gather
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(pc.LocalDescription().SDP))
	req.Header.Set("Content-Type", "application/sdp")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("%s: HTTP %d %s", endpoint, resp.StatusCode, body)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(body)}); err != nil {
		return "", err
	}
	loc := resp.Header.Get("Location")
	u, _ := url.Parse(endpoint)
	l, _ := url.Parse(loc)
	return u.ResolveReference(l).String(), nil
}

func waitConnected(pc *webrtc.PeerConnection, d time.Duration) error {
	ch := make(chan webrtc.PeerConnectionState, 8)
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) { ch <- s })
	if pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
		return nil
	}
	t := time.After(d)
	for {
		select {
		case s := <-ch:
			if s == webrtc.PeerConnectionStateConnected {
				return nil
			}
			if s == webrtc.PeerConnectionStateFailed {
				return fmt.Errorf("ICE échoué (UDP/TCP 8189 injoignable ?)")
			}
		case <-t:
			return fmt.Errorf("ICE non connecté après %s", d)
		}
	}
}

func del(sessionURL, bearer string) int {
	req, _ := http.NewRequest(http.MethodDelete, sessionURL, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

func run(pubBase, base, path, bearer string, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// --- publisher (WHIP) ---
	pub, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	defer pub.Close()
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
		SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"}, "video", "check")
	if err != nil {
		return err
	}
	if _, err := pub.AddTransceiverFromTrack(track, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}); err != nil {
		return err
	}
	pubSession, err := negotiate(ctx, pub, pubBase+"/"+path+"/whip", bearer)
	if err != nil {
		return fmt.Errorf("WHIP: %w", err)
	}
	fmt.Println("WHIP 201, session:", pubSession)
	if err := waitConnected(pub, 10*time.Second); err != nil {
		return fmt.Errorf("publication: %w", err)
	}
	fmt.Println("publication: ICE connecté")

	stop := make(chan struct{})
	go func() { // dummy H264: SPS/PPS/IDR-looking NALs, 30 pkt/s
		var seq uint16
		ts := uint32(0)
		nals := [][]byte{{0x67, 0x42, 0xe0, 0x1f, 0xda, 0x01}, {0x68, 0xce, 0x3c, 0x80}, append([]byte{0x65, 0x88}, make([]byte, 200)...)}
		tick := time.NewTicker(33 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
			}
			frame := nals
			for range extraNALs {
				frame = append(frame, append([]byte{0x65, 0x08}, make([]byte, 1098)...))
			}
			for i, n := range frame {
				seq++
				_ = track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: seq,
					Timestamp: ts, Marker: i == len(frame)-1}, Payload: n})
			}
			ts += 3000
		}
	}()
	defer close(stop)
	time.Sleep(1500 * time.Millisecond) // let MediaMTX see the stream as ready

	// --- reader (WHEP) ---
	rd, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return err
	}
	defer rd.Close()
	if _, err := rd.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		return err
	}
	var pkts atomic.Int64
	rd.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		fmt.Println("lecture: piste reçue", t.Codec().MimeType)
		for {
			if _, _, err := t.ReadRTP(); err != nil {
				return
			}
			pkts.Add(1)
		}
	})
	rdSession, err := negotiate(ctx, rd, base+"/"+path+"/whep", "")
	if err != nil {
		return fmt.Errorf("WHEP: %w", err)
	}
	fmt.Println("WHEP 201, session:", rdSession)
	if err := waitConnected(rd, 10*time.Second); err != nil {
		return fmt.Errorf("lecture: %w", err)
	}
	fmt.Println("lecture: ICE connecté")
	time.Sleep(wait)
	n := pkts.Load()
	fmt.Printf("lecture: %d paquets RTP reçus en %s\n", n, wait)

	fmt.Println("DELETE session lecture ->", del(rdSession, ""))
	fmt.Println("DELETE session publication ->", del(pubSession, bearer))
	if n == 0 {
		return fmt.Errorf("aucun paquet reçu")
	}
	return nil
}
