package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeFrame(n int) []byte {
	// SOI, a body that holds FF bytes but no EOI, then EOI.
	return append(append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte(fmt.Sprintf("frame-%d\xff\x00", n))...), 0xFF, 0xD9)
}

// mjpegServer streams frames like the Akuvox's /video.cgi.
func mjpegServer(t *testing.T, frames int, gap time.Duration) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/video.cgi" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace;boundary=--myboundary")
		for i := 1; i <= frames; i++ {
			f := fakeFrame(i)
			fmt.Fprintf(w, "--myboundary\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f))
			_, _ = w.Write(f)
			_, _ = w.Write([]byte("\r\n"))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(gap):
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type fakeCameraKashi struct {
	mu     sync.Mutex
	frames [][]byte
	keep   int // answer keep=true for this many frames
	errors []string
}

func (k *fakeCameraKashi) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if r.URL.Path != "/branch/door_camera" || r.Method != http.MethodPut || r.Header.Get("X-Branch-Key") != "key" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	body, _ := io.ReadAll(r.Body)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var e struct{ Error string }
		_ = json.Unmarshal(body, &e)
		k.errors = append(k.errors, e.Error)
		return
	}
	k.frames = append(k.frames, body)
	_ = json.NewEncoder(w).Encode(map[string]bool{"keep": len(k.frames) < k.keep})
}

func TestJPEGScannerCutsWholeFrames(t *testing.T) {
	var stream bytes.Buffer
	stream.WriteString("--b\r\nContent-Type: image/jpeg\r\n\r\n")
	stream.Write(fakeFrame(1))
	stream.WriteString("\r\n--b\r\n\r\n")
	stream.Write(fakeFrame(2))
	s := newJPEGScanner(&stream)
	for i := 1; i <= 2; i++ {
		f, err := s.next()
		if err != nil || !bytes.Equal(f, fakeFrame(i)) {
			t.Fatalf("frame %d = %q, %v", i, f, err)
		}
	}
	if _, err := s.next(); err != io.EOF {
		t.Fatalf("after the last frame: %v", err)
	}
}

// Someone watches the door in kashi: the till relays frames, a few a
// second, until kashi says nobody watches any more.
func TestDoorCameraRelaysUntilKashiSaysStop(t *testing.T) {
	cam := mjpegServer(t, 200, 10*time.Millisecond)
	kashi := &fakeCameraKashi{keep: 4}
	ks := httptest.NewServer(kashi)
	t.Cleanup(ks.Close)
	app := &App{}
	app.doorCam.every = 40 * time.Millisecond
	app.doorCam.silence = 5 * time.Second
	client := newCentralClient(ks.URL, "CT", "key")

	start := time.Now()
	if err := app.relayDoorCamera(context.Background(), client, strings.TrimPrefix(cam.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	kashi.mu.Lock()
	defer kashi.mu.Unlock()
	if len(kashi.frames) != 4 {
		t.Fatalf("sent %d frames, want 4 (stop after keep=false)", len(kashi.frames))
	}
	for _, f := range kashi.frames {
		if !bytes.HasPrefix(f, []byte{0xFF, 0xD8}) || !bytes.HasSuffix(f, []byte{0xFF, 0xD9}) {
			t.Fatalf("not a whole JPEG: %q", f)
		}
	}
	// Throttled: 4 frames at 40 ms apart take at least 120 ms though the
	// machine sends one every 10 ms.
	if time.Since(start) < 120*time.Millisecond {
		t.Fatalf("not throttled: %v", time.Since(start))
	}
	if bytes.Equal(kashi.frames[0], kashi.frames[1]) {
		t.Fatal("the same frame twice")
	}
}

// Without word from kashi the till stops on its own.
func TestDoorCameraStopsWhenKashiIsSilent(t *testing.T) {
	cam := mjpegServer(t, 10000, 5*time.Millisecond)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(down.Close)
	app := &App{}
	app.doorCam.every = 10 * time.Millisecond
	app.doorCam.silence = 200 * time.Millisecond
	done := make(chan error, 1)
	go func() {
		done <- app.relayDoorCamera(context.Background(), newCentralClient(down.URL, "CT", "key"), strings.TrimPrefix(cam.URL, "http://"))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("still relaying with kashi silent")
	}
}

// A camera that can't be reached is an error the till reports to kashi.
func TestDoorCameraUnreachableIsReported(t *testing.T) {
	kashi := &fakeCameraKashi{}
	ks := httptest.NewServer(kashi)
	t.Cleanup(ks.Close)
	app := &App{}
	err := app.relayDoorCamera(context.Background(), newCentralClient(ks.URL, "CT", "key"), "127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("err = %v", err)
	}
	_ = newCentralClient(ks.URL, "CT", "key").putDoorCameraError(context.Background(), err.Error())
	if len(kashi.errors) != 1 || !strings.Contains(kashi.errors[0], "unreachable") {
		t.Fatalf("errors %v", kashi.errors)
	}
}
