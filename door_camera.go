package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Door camera in kashi. The Akuvox's own Live Stream page plays an MJPEG
// stream at http://<machine>:8080/video.cgi, reachable only on the shop's
// network. While someone watches in kashi, kashi sends this till
// "door_camera_start"; the till reads the stream and PUTs the newest frame to
// /branch/door_camera a few times a second. kashi answers each frame with
// keep=false once nobody is watching, and the till stops. Nothing runs
// otherwise.

const (
	doorCameraPort       = "8080"
	doorCameraPath       = "/video.cgi"
	doorCameraFrameEvery = 500 * time.Millisecond
	// The till stops on its own after this long without kashi saying keep.
	doorCameraSilence  = 30 * time.Second
	doorCameraMaxFrame = 2 << 20
)

type doorCamera struct {
	mu      sync.Mutex
	running bool
	// seams for tests
	every   time.Duration
	silence time.Duration
}

// handleDoorCameraStart starts the relay unless it already runs.
func (a *App) handleDoorCameraStart(client *centralClient) {
	ip, _, _, enabled, _, err := a.attendanceConfig()
	if err != nil || !enabled || strings.TrimSpace(ip) == "" || client == nil {
		return
	}
	cam := &a.doorCam
	cam.mu.Lock()
	if cam.running {
		cam.mu.Unlock()
		return
	}
	cam.running = true
	cam.mu.Unlock()
	go func() {
		defer func() {
			cam.mu.Lock()
			cam.running = false
			cam.mu.Unlock()
		}()
		if err := a.relayDoorCamera(context.Background(), client, ip); err != nil {
			log.Printf("door camera: %v", err)
			_ = client.putDoorCameraError(context.Background(), err.Error())
		}
	}()
}

func (a *App) relayDoorCamera(ctx context.Context, client *centralClient, ip string) error {
	every, silence := a.doorCam.every, a.doorCam.silence
	if every <= 0 {
		every = doorCameraFrameEvery
	}
	if silence <= 0 {
		silence = doorCameraSilence
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	host := strings.TrimSpace(ip)
	if !strings.Contains(host, ":") {
		host += ":" + doorCameraPort
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+doorCameraPath, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return fmt.Errorf("the attendance machine's camera is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the attendance machine's camera answered HTTP %d", resp.StatusCode)
	}
	frames := newJPEGScanner(resp.Body)
	var last time.Time
	keptAt := time.Now()
	for {
		frame, err := frames.next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return errors.New("the attendance machine's camera stream ended")
			}
			return fmt.Errorf("the attendance machine's camera stream: %w", err)
		}
		now := time.Now()
		if now.Sub(keptAt) > silence {
			return nil
		}
		if now.Sub(last) < every {
			continue
		}
		last = now
		keep, err := client.putDoorCameraFrame(ctx, frame)
		if err != nil {
			// kashi unreachable for a moment: keep trying until the silence runs out.
			continue
		}
		if !keep {
			return nil
		}
		keptAt = now
	}
}

// jpegScanner cuts whole JPEGs (FFD8 ... FFD9) out of an MJPEG stream, so the
// multipart headers and boundary don't matter.
type jpegScanner struct {
	r *bufio.Reader
}

func newJPEGScanner(r io.Reader) *jpegScanner { return &jpegScanner{r: bufio.NewReaderSize(r, 64<<10)} }

func (s *jpegScanner) next() ([]byte, error) {
	// Find the start marker.
	var prev byte
	for {
		b, err := s.r.ReadByte()
		if err != nil {
			return nil, err
		}
		if prev == 0xFF && b == 0xD8 {
			break
		}
		prev = b
	}
	buf := bytes.NewBuffer(make([]byte, 0, 64<<10))
	buf.Write([]byte{0xFF, 0xD8})
	prev = 0
	for {
		b, err := s.r.ReadByte()
		if err != nil {
			return nil, err
		}
		buf.WriteByte(b)
		if buf.Len() > doorCameraMaxFrame {
			return nil, errors.New("a frame is too large")
		}
		if prev == 0xFF && b == 0xD9 {
			return buf.Bytes(), nil
		}
		prev = b
	}
}

// putDoorCameraFrame sends one frame; kashi answers whether anyone still
// watches.
func (c *centralClient) putDoorCameraFrame(ctx context.Context, frame []byte) (bool, error) {
	req, err := c.newRequest(ctx, http.MethodPut, "/branch/door_camera", bytes.NewReader(frame))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "image/jpeg")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, responseError(http.MethodPut, "/branch/door_camera", resp)
	}
	var out struct {
		Keep bool `json:"keep"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return false, err
	}
	return out.Keep, nil
}

// putDoorCameraError tells kashi why there is no picture, for the viewer.
func (c *centralClient) putDoorCameraError(ctx context.Context, message string) error {
	raw, _ := json.Marshal(map[string]string{"error": message})
	req, err := c.newRequest(ctx, http.MethodPut, "/branch/door_camera", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}
