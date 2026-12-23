package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// One connection owns one X0tigervnc process. Only the authenticated Worker
// can reach its private socket from outside this container.
func startVNC(ctx context.Context) (net.Conn, func(), error) {
	dir, err := os.MkdirTemp("", "webridge-vnc-")
	if err != nil {
		return nil, nil, err
	}
	socket := filepath.Join(dir, "rfb")
	cmd := exec.CommandContext(ctx, "/usr/bin/X0tigervnc",
		"-rfbport", "-1", "-rfbunixpath", socket, "-rfbunixmode", "384", // 0600
		"-SecurityTypes", "None", "-AcceptSetDesktopSize=0", "-FrameRate", "20")
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	stop := func() {
		cmd.Process.Kill()
		<-done
		os.RemoveAll(dir)
	}
	ready, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ready.Done():
			stop()
			return nil, nil, ready.Err()
		case <-done:
			stop()
			return nil, nil, net.ErrClosed
		case <-tick.C:
			conn, err := new(net.Dialer).DialContext(ready, "unix", socket)
			if err == nil {
				focus, err := clickToFocus()
				if err != nil {
					conn.Close()
					stop()
					return nil, nil, err
				}
				return conn, func() {
					focus.Close()
					stop()
				}, nil
			}
		}
	}
}

// The existing bearer-authenticated HTTP listener carries the RFB stream.
// Never expose a second container port or accept a client-selected display.
func controlHandler(start func(context.Context) (net.Conn, func(), error)) http.HandlerFunc {
	var active atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Origin") != "" ||
			!strings.EqualFold(r.Header.Get("Connection"), "Upgrade") || r.Header.Get("Upgrade") != "webridge-rfb" {
			http.Error(w, "INVALID_UPGRADE", http.StatusBadRequest)
			return
		}
		if !active.CompareAndSwap(false, true) {
			http.Error(w, "CONTROL_BUSY", http.StatusConflict)
			return
		}
		defer active.Store(false)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		vnc, stop, err := start(ctx)
		if err != nil {
			http.Error(w, "CONTROL_UNAVAILABLE", http.StatusServiceUnavailable)
			return
		}
		defer stop()
		defer vnc.Close()
		peer, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer peer.Close()
		peer.SetDeadline(time.Time{})
		buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: webridge-rfb\r\n\r\n")
		if buf.Flush() != nil {
			return
		}
		end := make(chan struct{}, 2)
		go func() { io.Copy(vnc, buf.Reader); end <- struct{}{} }()
		go func() { io.Copy(peer, vnc); end <- struct{}{} }()
		select {
		case <-end:
		case <-ctx.Done():
		}
	}
}
