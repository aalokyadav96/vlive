package livestream

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"naevis/rdx"

	"github.com/pion/webrtc/v4"
)

// --- StreamInfo ---
type StreamInfo struct {
	EntityType string    `bson:"entityType" json:"entityType"`
	EntityID   string    `bson:"entityId" json:"entityId"`
	URL        string    `bson:"url" json:"url"`
	Title      string    `bson:"title" json:"title"`
	StartedAt  time.Time `bson:"startedAt" json:"startedAt"`
}

// --- FFmpeg process management ---
type ffmpegProcess struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
}

var (
	ffmpegProcesses = struct {
		sync.RWMutex
		data map[string]*ffmpegProcess
	}{data: make(map[string]*ffmpegProcess)}
)

// --- Helpers ---
func streamKey(entityType, entityID string) string {
	return entityType + "_" + entityID
}

func hlsOutputPath(entityType, entityID string) string {
	return filepath.Join("hls", streamKey(entityType, entityID))
}

func createDir(path string) error {
	return os.MkdirAll(path, 0755)
}

// --- Redis helpers ---
func redisSetJSON(ctx context.Context, key string, v interface{}, ttl time.Duration) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return rdx.Conn.Set(ctx, key, data, ttl).Err()
}

func redisGetJSON(ctx context.Context, key string, out interface{}) error {
	val, err := rdx.Conn.Get(ctx, key).Result()
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(val), out)
}

// --- Start Live Stream ---
func StartLive(entityType, entityID, inputURL, title string) (*StreamInfo, error) {
	key := streamKey(entityType, entityID)
	redisKey := "live:" + key

	// Use short timeout context for Redis ops
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Prevent double-start
	exists, err := rdx.Conn.Exists(ctx, redisKey).Result()
	if err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, fmt.Errorf("stream already active")
	}

	outputDir := hlsOutputPath(entityType, entityID)
	if err := createDir(outputDir); err != nil {
		return nil, err
	}
	outputFile := filepath.Join(outputDir, "index.m3u8")
	hlsURL := "/hls/" + key + "/index.m3u8"

	ffmpegCtx, ffmpegCancel := context.WithCancel(context.Background())

	cmd := exec.CommandContext(ffmpegCtx,
		"ffmpeg",
		"-y", "-nostats", "-loglevel", "warning",
		"-i", inputURL,
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-c:a", "aac",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "5",
		"-hls_flags", "delete_segments+append_list",
		outputFile,
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	// Register FFmpeg process
	ffmpegProcesses.Lock()
	ffmpegProcesses.data[key] = &ffmpegProcess{cmd: cmd, cancel: ffmpegCancel}
	ffmpegProcesses.Unlock()

	stream := &StreamInfo{
		EntityType: entityType,
		EntityID:   entityID,
		URL:        hlsURL,
		Title:      title,
		StartedAt:  time.Now(),
	}

	if err := redisSetJSON(ctx, redisKey, stream, 0); err != nil {
		return nil, err
	}

	// Run FFmpeg with controlled auto-restart
	go func(retries int) {
		const maxRetries = 3
		for {
			err := cmd.Run()
			if err != nil {
				log.Printf("❌ FFmpeg error for %s: %v", key, err)
				retries++
				if retries > maxRetries {
					log.Printf("⚠️ Max FFmpeg retries reached for %s", key)
					StopLive(entityType, entityID)
					return
				}
				time.Sleep(2 * time.Second)
				cmd = exec.CommandContext(ffmpegCtx,
					"ffmpeg",
					"-y", "-nostats", "-loglevel", "warning",
					"-i", inputURL,
					"-c:v", "libx264",
					"-preset", "veryfast",
					"-c:a", "aac",
					"-f", "hls",
					"-hls_time", "4",
					"-hls_list_size", "5",
					"-hls_flags", "delete_segments+append_list",
					outputFile,
				)
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				ffmpegProcesses.Lock()
				ffmpegProcesses.data[key].cmd = cmd
				ffmpegProcesses.Unlock()
				continue
			} else {
				StopLive(entityType, entityID)
				return
			}
		}
	}(0)

	log.Printf("🎥 Started livestream: %s (%s)", key, inputURL)
	return stream, nil
}

// --- Stop Live Stream ---
func StopLive(entityType, entityID string) {
	key := streamKey(entityType, entityID)
	redisKey := "live:" + key

	ffmpegProcesses.Lock()
	if proc, ok := ffmpegProcesses.data[key]; ok {
		proc.cancel()
		if proc.cmd.Process != nil {
			_ = proc.cmd.Process.Kill()
		}
		delete(ffmpegProcesses.data, key)
	}
	ffmpegProcesses.Unlock()

	// Delete Redis live info
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = rdx.Conn.Del(ctx, redisKey).Err()

	// Cleanup HLS folder
	go func() {
		time.Sleep(5 * time.Second)
		os.RemoveAll(hlsOutputPath(entityType, entityID))
	}()

	log.Printf("🛑 Stopped livestream: %s", key)
}

// --- Get Live Stream ---
func GetLive(entityType, entityID string) *StreamInfo {
	key := streamKey(entityType, entityID)
	redisKey := "live:" + key
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var stream StreamInfo
	if err := redisGetJSON(ctx, redisKey, &stream); err != nil {
		return nil
	}
	return &stream
}

// --- List Live Streams ---
func ListLiveStreams() []*StreamInfo {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	keys, _ := rdx.Conn.Keys(ctx, "live:*").Result()
	streams := make([]*StreamInfo, 0, len(keys))
	for _, k := range keys {
		var s StreamInfo
		if err := redisGetJSON(ctx, k, &s); err == nil {
			streams = append(streams, &s)
		}
	}
	return streams
}

// --- Stop All Live Streams ---
func StopAll() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	keys, _ := rdx.Conn.Keys(ctx, "live:*").Result()
	for _, k := range keys {
		parts := strings.Split(k, ":") // "live:entityType_entityID"
		if len(parts) != 2 {
			continue
		}
		ids := strings.Split(parts[1], "_")
		if len(ids) != 2 {
			continue
		}
		StopLive(ids[0], ids[1])
	}
	log.Println("🧹 All FFmpeg processes stopped and streams cleared")
}

// --- WebRTC Track to HLS ---
func StreamTrackToHLS(track *webrtc.TrackRemote, entityType, entityID string) {
	key := streamKey(entityType, entityID)
	outputDir := hlsOutputPath(entityType, entityID)
	if err := createDir(outputDir); err != nil {
		log.Printf("❌ Failed to create directory %s: %v", outputDir, err)
		return
	}
	outputFile := filepath.Join(outputDir, "index.m3u8")

	ffmpegCtx, ffmpegCancel := context.WithCancel(context.Background())
	ffmpegCmd := exec.CommandContext(ffmpegCtx,
		"ffmpeg",
		"-y", "-nostats", "-loglevel", "warning",
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-c:a", "aac",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "5",
		"-hls_flags", "delete_segments+append_list",
		outputFile,
	)
	stdin, err := ffmpegCmd.StdinPipe()
	if err != nil {
		log.Printf("❌ Failed to open FFmpeg stdin: %v", err)
		// return
	}
	ffmpegCmd.Stdout = os.Stdout
	ffmpegCmd.Stderr = os.Stderr

	// Register FFmpeg process safely
	ffmpegProcesses.Lock()
	ffmpegProcesses.data[key] = &ffmpegProcess{cmd: ffmpegCmd, cancel: ffmpegCancel}
	ffmpegProcesses.Unlock()

	if err := ffmpegCmd.Start(); err != nil {
		log.Printf("❌ FFmpeg start error for %s: %v", key, err)
		ffmpegCancel()
		ffmpegProcesses.Lock()
		delete(ffmpegProcesses.data, key)
		ffmpegProcesses.Unlock()
		return
	}

	// Goroutine to wait for FFmpeg completion
	go func() {
		err := ffmpegCmd.Wait()
		stdin.Close()
		ffmpegCancel()

		// Cleanup process map
		ffmpegProcesses.Lock()
		delete(ffmpegProcesses.data, key)
		ffmpegProcesses.Unlock()

		if err != nil {
			log.Printf("❌ FFmpeg exited with error for %s: %v", key, err)
			StopLive(entityType, entityID) // stop stream on error
		} else {
			log.Printf("✅ FFmpeg finished for %s", key)
			StopLive(entityType, entityID)
		}
	}()

	// Write track to FFmpeg stdin
	go func() {
		buf := make([]byte, 1400)
		for {
			n, _, err := track.Read(buf)
			if err != nil {
				break
			}
			if _, err := stdin.Write(buf[:n]); err != nil {
				log.Printf("❌ FFmpeg stdin write error: %v", err)
				break
			}
		}
		stdin.Close()
	}()
}
