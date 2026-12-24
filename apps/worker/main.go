package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"
)

const wechatPath = "/opt/wechat/wechat"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "wmpf-supervisor" {
		if err := runWMPFSupervisor(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := loadWorkerConfig(workerConfigPath)
	if err != nil {
		return err
	}
	// Keep credentials out of the client's environment.
	os.Unsetenv("WEBRIDGE_API_KEY")
	if cfg.APIKey == "" {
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
	bridge := startMCPBridge(cfg.WMPFEnabled)
	defer bridge.stop()
	server := &http.Server{
		Handler:           routes(cfg, desktop{pid: client.Process.Pid}),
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
