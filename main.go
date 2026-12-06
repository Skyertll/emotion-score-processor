package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	workers := flag.Int("workers", 3, "worker goroutines (>=2)")
	capacity := flag.Int("queue", 5, "bounded queue capacity (>=1)")
	flag.Parse()
	manager := NewTaskManager(EmotionProcessor{})
	if err := manager.StartWorkers(*workers, *capacity); err != nil {
		log.Fatal(err)
	}
	app := NewApplication(manager, *addr)
	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serverErrors := make(chan error, 1)
	go func() {
		err := app.Server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
			return
		}
		serverErrors <- nil
	}()
	log.Printf("Emotion Score Processor listening on %s (workers=%d, queue=%d)", *addr, *workers, *capacity)
	select {
	case <-interrupted.Done():
		log.Print("shutdown signal received")
	case err := <-serverErrors:
		if err != nil {
			log.Printf("HTTP server stopped: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Shutdown(ctx); err != nil {
		log.Printf("shutdown incomplete: %v", err)
		os.Exit(1)
	}
	log.Print("HTTP server and worker pool stopped")
}
