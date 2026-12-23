package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const wechatPath = "/opt/wechat/wechat"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	apiKey := strings.TrimSpace(os.Getenv("WEBRIDGE_API_KEY"))
	// Keep the HTTP credential out of the client's environment.
	os.Unsetenv("WEBRIDGE_API_KEY")
	if apiKey == "" {
		log.Print("WEBRIDGE_API_KEY is unset, only /health is available")
	}
	port, err := strconv.ParseUint(os.Getenv("WEBRIDGE_WORKER_PORT"), 10, 16)
	if err != nil || port == 0 {
		return fmt.Errorf("invalid WEBRIDGE_WORKER_PORT")
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()

	// Start the actual client directly. Its lifetime and PID scope this worker.
	client := exec.Command(wechatPath)
	if err := client.Start(); err != nil {
		return fmt.Errorf("launch WeChat: %w", err)
	}
	server := &http.Server{
		Handler:           routes(apiKey, desktop{pid: client.Process.Pid}),
		ReadHeaderTimeout: 3 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8192,
	}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	exited := make(chan error, 1)
	go func() { exited <- client.Wait() }()
	select {
	case err := <-exited:
		return err
	case err := <-done:
		client.Process.Kill()
		<-exited
		return err
	}
}
