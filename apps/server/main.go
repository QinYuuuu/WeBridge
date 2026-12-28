package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/api/router"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/config"
)

func main() {
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var gateway netip.Addr
	host := "127.0.0.1"
	if cfg.Network.Mode == config.NetworkInternal {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ip, gw, err := container.InternalIngress(ctx, cfg.Network.WorkerNetwork())
		cancel()
		if err != nil {
			return err
		}
		host, gateway = ip.String(), gw
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", host, cfg.Port))
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := database.InitDB(database.DBConfig{Dialect: database.DialectSQLite, DSN: cfg.DBPath}); err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}
	db := database.GetDB()
	api, err := router.New(cfg)
	if err != nil {
		return errors.Join(err, db.Close())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var requests http.Handler = api
	if gateway.IsValid() {
		requests = handler.DockerIngress(api, gateway)
	}
	server := &http.Server{Handler: requests, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan struct{})
	go func() { defer close(done); api.Run(ctx) }()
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
	apiErr := api.Close()
	dbErr := db.Close()
	if err == http.ErrServerClosed {
		err = nil
	}
	return errors.Join(err, apiErr, dbErr)
}
