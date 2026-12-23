package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"webridge/apps/server/api/router"
	"webridge/apps/server/common/config"
	"webridge/apps/server/component"
)

func main() {
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3780"
	}
	var cfg config.Config
	flag.StringVar(&cfg.Runtime, "runtime", config.DefaultRuntime(), "container runtime (wslc or docker)")
	flag.StringVar(&cfg.DBPath, "db", "", "SQLite file (default .webridge/instances-<runtime>.db)")
	flag.Parse()
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("invalid PORT")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return err
	}
	defer listener.Close()
	c, err := component.NewInstanceComponent(&cfg)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Handler: router.New(c, cfg.Runtime), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	shutdown := make(chan struct{})
	go func() {
		defer close(shutdown)
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(timeout)
	}()
	log.Printf("WeBridge (%s) http://%s", cfg.Runtime, listener.Addr())
	err = server.Serve(listener)
	stop()
	<-shutdown
	<-done
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
