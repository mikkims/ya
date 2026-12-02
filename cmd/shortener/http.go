package main

import (
	"context"
	"errors"
	"net/http"
	"sync"
)

func trackRequests(next http.Handler) (http.Handler, func()) {
	var mu sync.Mutex
	var active sync.WaitGroup
	stopped := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if stopped {
			mu.Unlock()
			http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
			return
		}
		active.Add(1)
		mu.Unlock()
		defer active.Done()
		next.ServeHTTP(w, r)
	})
	wait := func() {
		// Admission and Add share the lock, so Wait cannot race with a new request.
		mu.Lock()
		stopped = true
		mu.Unlock()
		active.Wait()
	}
	return handler, wait
}

func shutdownHTTP(ctx context.Context, server *http.Server, waitRequests func()) error {
	err := server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, server.Close())
	}
	// Close cancels connections but does not wait for handlers to finish publishing.
	waitRequests()
	return err
}
