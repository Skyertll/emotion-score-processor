package main

import (
	"context"
	"errors"
	"net/http"
)

// Application coordinates admission shutdown, HTTP shutdown, and worker drain.
type Application struct {
	Manager *TaskManager
	Server  *http.Server
}

func NewApplication(manager *TaskManager, addr string) *Application {
	api := &HTTPAPI{Manager: manager}
	return &Application{Manager: manager, Server: &http.Server{Addr: addr, Handler: api.Handler()}}
}

// Shutdown handles repeated calls safely. Deadline is shared across HTTP and
// worker draining; a timeout is reported, not falsely called graceful success.
func (a *Application) Shutdown(ctx context.Context) error {
	a.Manager.BeginShutdown()                // atomically refuse submissions first
	httpErr := a.Server.Shutdown(ctx)        // finish in-flight HTTP requests
	workerErr := a.Manager.WaitShutdown(ctx) // drain previously accepted tasks
	return errors.Join(httpErr, workerErr)
}
