package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/julienschmidt/httprouter"
	"github.com/rs/cors"

	"naevis/livestream"
	"naevis/routes"
	"naevis/vlive"
)

// --- Allowed origins ---
func parseAllowedOrigins(env string) []string {
	if env == "" {
		return []string{"http://localhost:5173", "https://indium.netlify.app"}
	}
	parts := strings.Split(env, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = []string{"http://localhost:5173"} // fallback for development
	}
	return out
}

// --- Cleanup function ---
func CleanupFFmpeg(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		livestream.StopAll()
		log.Println("🧹 Cleaned up FFmpeg processes")
	}()
	select {
	case <-ctx.Done():
		log.Println("⚠️ FFmpeg cleanup timed out")
	case <-done:
	}
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// --- Start viewer cleanup ---
	vlive.StartViewerCleanup(ctx)

	// --- Router ---
	router := httprouter.New()

	// --- Core Live API ---
	routes.RegisterLiveRoutes(router)
	routes.RegisterVLiveRoutes(router)

	// --- HLS file serving ---
	router.ServeFiles("/hls/*filepath", http.Dir(filepath.Clean("./hls")))
	router.ServeFiles("/streams/*filepath", http.Dir(filepath.Clean("./streams")))

	// --- CORS ---
	allowedOrigins := parseAllowedOrigins(os.Getenv("ALLOWED_ORIGINS"))
	corsHandler := cors.New(cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowedMethods:   []string{"HEAD", "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization", "X-Requested-With", "X-Viewer-ID"},
		AllowCredentials: true,
		MaxAge:           600, // 10 minutes
	}).Handler(router)

	// --- Server configuration ---
	port := os.Getenv("PORT")
	if port == "" {
		port = "7143"
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           corsHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// --- Start server (with optional TLS) ---
	go func() {
		cert, key := os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")
		if cert != "" && key != "" {
			log.Printf("🔒 HTTPS server running on :%s", port)
			if err := srv.ListenAndServeTLS(cert, key); err != nil && err != http.ErrServerClosed {
				log.Fatalf("❌ HTTPS server error: %v", err)
			}
		} else {
			log.Printf("🚀 HTTP server running on :%s", port)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("❌ HTTP server error: %v", err)
			}
		}
	}()

	// --- Graceful shutdown ---
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("🛑 Shutting down server...")

	// Cancel background operations
	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("⚠️ Error shutting down server: %v", err)
	}

	// --- Cleanup FFmpeg processes ---
	CleanupFFmpeg(shutdownCtx)

	log.Println("✅ Server exited cleanly")
}
