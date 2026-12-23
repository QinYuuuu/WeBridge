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
	goruntime "runtime"
	"strconv"
	"syscall"
	"time"

	"webridge/apps/server/api/router"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/component"
)

func main() {
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func defaultRuntime() string {
	if goruntime.GOOS == "windows" {
		return "wslc"
	}
	return "docker"
}

func serve() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3780"
	}
	mode := flag.String("runtime", defaultRuntime(), "container runtime (wslc or docker)")
	path := flag.String("db", "", "SQLite file (default .webridge/instances-<runtime>.db)")
	flag.Parse()
	var runtime container.Runtime
	switch *mode {
	case "docker":
		runtime = container.Docker{}
	case "wslc":
		runtime = container.WSLC{}
	default:
		return fmt.Errorf("invalid runtime %q", *mode)
	}
	if *path == "" {
		*path = ".webridge/instances-" + *mode + ".db"
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("invalid PORT")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return err
	}
	defer listener.Close()
	config := database.DBConfig{Dialect: database.DialectSQLite, DSN: *path}
	if err := database.InitDB(config); err != nil {
		return err
	}
	defer database.GetDB().Close()
	c := component.NewInstanceComponent(database.NewInstanceStore(), database.NewOperationStore(), runtime)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Handler: router.New(c, *mode), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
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
	log.Printf("WeBridge (%s) http://%s", *mode, listener.Addr())
	err = server.Serve(listener)
	stop()
	<-shutdown
	<-done
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
