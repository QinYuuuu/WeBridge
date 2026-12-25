package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The boot helper runs this subcommand with CAP_SYS_PTRACE in its ambient set
// before dropping to worker. It waits for WeChatAppEx, starts WMPFDebugger as
// a sibling of WeChat, and restarts it when the runtime process is replaced.
func runWMPFSupervisor() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Print("WMPF supervisor started")
	for ctx.Err() == nil {
		root := findAppExRoot()
		if root == 0 {
			if !sleepContext(ctx, 500*time.Millisecond) {
				break
			}
			continue
		}
		log.Printf("WMPF supervisor: WeChatAppEx root pid %d", root)
		if err := runWMPFDebugger(ctx, root); err != nil && ctx.Err() == nil {
			log.Printf("WMPF debugger: %v", err)
		}
		if !sleepContext(ctx, 2*time.Second) {
			break
		}
	}
	return nil
}

func runWMPFDebugger(ctx context.Context, root int) error {
	args := []string{"--cdp-port", "62000", "--debug-port", "9421"}
	if debugMain, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("WMPF_DEBUG_MAIN"))); debugMain {
		args = append(args, "--debug-main")
	}
	cmd := exec.CommandContext(ctx, "/usr/local/bin/wmpfdebugger", args...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return ctx.Err()
		case err := <-done:
			return err
		case <-ticker.C:
			if current := findAppExRoot(); current != root {
				log.Printf("WMPF supervisor: WeChatAppEx root changed %d -> %d", root, current)
				_ = cmd.Process.Kill()
				<-done
				return nil
			}
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// findAppExRoot returns the root WeChatAppEx process (parent is WeChat). The
// renderer and utility children are not usable attach targets.
func findAppExRoot() int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	root := 0
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || comm(pid) != "WeChatAppEx" {
			continue
		}
		parent := parentPID(pid)
		if parent == 0 || comm(parent) == "WeChatAppEx" {
			continue
		}
		if path, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err != nil || path != appExPath {
			continue
		}
		if root == 0 || pid < root {
			root = pid
		}
	}
	return root
}

func findProcess(name string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	found := 0
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || comm(pid) != name {
			continue
		}
		if found == 0 || pid < found {
			found = pid
		}
	}
	return found
}

func comm(pid int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func parentPID(pid int) int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "PPid:"); ok {
			parent, _ := strconv.Atoi(strings.TrimSpace(value))
			return parent
		}
	}
	return 0
}

func tracerPID(pid int) int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "TracerPid:"); ok {
			tracer, _ := strconv.Atoi(strings.TrimSpace(value))
			return tracer
		}
	}
	return 0
}

type wmpfStatus struct {
	Enabled     bool `json:"enabled"`
	AppExPID    int  `json:"appex_pid,omitempty"`
	DebuggerPID int  `json:"debugger_pid,omitempty"`
	Attached    bool `json:"attached"`
	CDPReady    bool `json:"cdp_ready"`
	MCPReady    bool `json:"mcp_ready"`
}

func currentWMPFStatus() wmpfStatus {
	s := wmpfStatus{Enabled: true}
	s.AppExPID = findAppExRoot()
	s.DebuggerPID = findProcess("wmpfdebugger")
	if s.AppExPID > 0 {
		s.Attached = tracerPID(s.AppExPID) > 0
	}
	s.CDPReady = portOpen(62000)
	s.MCPReady = portOpen(43827)
	return s
}

func portOpen(port int) bool {
	conn, err := net.DialTimeout("tcp4", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

type mcpBridge struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// startMCPBridge keeps the loopback MCP server alive. It never affects WeChat
// or the Worker health check: a missing binary or a crash only disables MCP.
func startMCPBridge() *mcpBridge {
	if _, err := os.Stat("/opt/wmpf-mcp/dist/index.js"); err != nil {
		log.Printf("MCP bridge unavailable: %v", err)
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	bridge := &mcpBridge{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(bridge.done)
		for ctx.Err() == nil {
			cmd := exec.CommandContext(ctx, "node", "/opt/wmpf-mcp/dist/index.js")
			cmd.Dir = "/home/worker/wmpf"
			// Only the container bridge should connect before the first MCP client.
			cmd.Env = append(os.Environ(), "WMPF_AUTO_CDP_URL=ws://127.0.0.1:62000")
			cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
			err := cmd.Run()
			if ctx.Err() != nil {
				return
			}
			log.Printf("MCP bridge exited: %v; restarting", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	return bridge
}

func (b *mcpBridge) stop() {
	if b == nil {
		return
	}
	b.cancel()
	<-b.done
}
