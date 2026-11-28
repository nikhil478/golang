package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nikhil478/nikhil478/internal/metrics"
	"github.com/nikhil478/nikhil478/internal/profiling"
)

func main() {

	profiling.Enable(profiling.Config{
		BlockProfileRate:     1_000_000,
		MutexProfileFraction: 5,
	})

	appMux := http.NewServeMux()
	appMux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("OK"))
	})

	appMux.HandleFunc("GET /runtime", func(w http.ResponseWriter, r *http.Request) {
		stats := metrics.CollectRuntimeStats()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	})

	pprofMux := http.NewServeMux()

	pprofMux.HandleFunc("/debug/pprof", pprof.Index)
	pprofMux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	pprofMux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	pprofMux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	pprofMux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	pprofMux.Handle("/debug/pprof/heap", pprof.Handler("heap"))
	pprofMux.Handle("/debug/pprof/goroutine", pprof.Handler("goroutine"))
	pprofMux.Handle("/debug/pprof/allocs", pprof.Handler("allocs"))
	pprofMux.Handle("/debug/pprof/block", pprof.Handler("block"))
	pprofMux.Handle("/debug/pprof/mutex", pprof.Handler("mutex"))

	appServer := &http.Server{
		Addr:    ":8080",
		Handler: appMux,
	}

	profileServer := &http.Server{
		Addr:    "127.0.0.1:6060",
		Handler: pprofMux,
	}

	go func() {
		log.Println("Application listening on :8080")
		if err := appServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	go func() {
		log.Println("Profiler listening on 127.0.0.1:6060")
		if err := profileServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	<-signals

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	appServer.Shutdown(ctx)
	profileServer.Shutdown(ctx)
}
