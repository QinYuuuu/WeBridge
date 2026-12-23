package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"webridge/apps/server/api/router"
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
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", cfg.Port))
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
	server := &http.Server{Handler: api, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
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
