package vlive

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"naevis/db"
	"naevis/livestream"
	"naevis/rdx"
	"naevis/utils"

	"github.com/julienschmidt/httprouter"
	"github.com/pion/webrtc/v4"
	"go.mongodb.org/mongo-driver/bson"
)

// --- Config constants ---
const (
	viewerTTLSeconds       = 60
	viewerCleanupInterval  = 30 * time.Second
	redisOpTimeout         = 2 * time.Second
	redisPublishTimeout    = 2 * time.Second
	mongoOpTimeout         = 5 * time.Second
	asyncChatInsertTimeout = 3 * time.Second
)

// --- Redis publisher ---
var redisPublish = func(channel, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), redisPublishTimeout)
	defer cancel()
	if err := rdx.Conn.Publish(ctx, channel, message).Err(); err != nil {
		log.Println("⚠️ Redis publish error:", err)
	}
}

// --- WebRTC connections per entity and viewer (thread-safe) ---
type viewerConnection struct {
	pc             *webrtc.PeerConnection
	candidateQueue []webrtc.ICECandidateInit
}

var webrtcStreams = struct {
	sync.RWMutex
	data map[string]map[string]*viewerConnection
}{data: make(map[string]map[string]*viewerConnection)}

// --- Helpers ---
func sanitizeID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "..", "")
	s = strings.ReplaceAll(s, "/", "")
	s = path.Clean("/" + s)
	return strings.TrimPrefix(s, "/")
}

// --- /me endpoint ---
func GetMe(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	user := map[string]interface{}{
		"role":          "viewer",
		"ownedEntities": []string{"artist123"},
	}
	utils.RespondWithJSON(w, http.StatusOK, user)
}

// --- Viewer registration ---
func AddViewer(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	ctx := r.Context()
	streamKey := sanitizeID(ps.ByName("entityType")) + "_" + sanitizeID(ps.ByName("entityId"))
	viewerID := utils.GetUserIDFromRequest(r)
	if viewerID == "" {
		utils.RespondWithError(w, http.StatusBadRequest, "viewer ID missing")
		return
	}

	key := fmt.Sprintf("viewers:%s:%s", streamKey, viewerID)
	redisCtx, cancel := context.WithTimeout(ctx, redisOpTimeout)
	defer cancel()

	if err := rdx.Conn.Set(redisCtx, key, strconv.FormatInt(time.Now().Unix(), 10), time.Duration(viewerTTLSeconds)*time.Second).Err(); err != nil {
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to register viewer")
		return
	}

	w.Header().Set("X-Viewer-ID", viewerID)
	w.WriteHeader(http.StatusOK)
}

// --- Get viewer count ---
func GetViewers(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	ctx := r.Context()
	streamKey := sanitizeID(ps.ByName("entityType")) + "_" + sanitizeID(ps.ByName("entityId"))

	var (
		cursor uint64
		count  int
	)
	pattern := fmt.Sprintf("viewers:%s:*", streamKey)

	for {
		redisCtx, cancel := context.WithTimeout(ctx, redisOpTimeout)
		keys, cur, err := rdx.Conn.Scan(redisCtx, cursor, pattern, 100).Result()
		cancel()
		if err != nil {
			utils.RespondWithError(w, http.StatusInternalServerError, "failed to get viewer keys")
			return
		}
		count += len(keys)
		cursor = cur
		if cursor == 0 {
			break
		}
	}

	utils.RespondWithJSON(w, http.StatusOK, map[string]int{"count": count})
}

// --- Handle Creator WebRTC Offer ---
func HandleOffer(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))
	entityKey := entityType + "_" + entityID

	var body struct {
		SDP string `json:"sdp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.RespondWithError(w, http.StatusBadRequest, "invalid SDP")
		return
	}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to create PeerConnection")
		return
	}

	pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		go livestream.StreamTrackToHLS(track, entityType, entityID)
	})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			log.Printf("ℹ️ Creator ICE candidate for %s: %s", entityKey, c.ToJSON().Candidate)
		}
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: body.SDP}); err != nil {
		_ = pc.Close()
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to set remote SDP")
		return
	}

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		_ = pc.Close()
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to create answer")
		return
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		_ = pc.Close()
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to set local SDP")
		return
	}

	webrtcStreams.Lock()
	if webrtcStreams.data[entityKey] == nil {
		webrtcStreams.data[entityKey] = make(map[string]*viewerConnection)
	}
	webrtcStreams.data[entityKey]["creator"] = &viewerConnection{pc: pc, candidateQueue: []webrtc.ICECandidateInit{}}
	webrtcStreams.Unlock()

	redisPublish("live_events", fmt.Sprintf(`{"event":"start","stream":"%s"}`, entityKey))
	utils.RespondWithJSON(w, http.StatusOK, map[string]string{"answer": answer.SDP})
}

// --- Handle Viewer WebRTC Answer ---
func HandleAnswer(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))
	entityKey := entityType + "_" + entityID
	viewerID := utils.GetUserIDFromRequest(r)
	if viewerID == "" {
		utils.RespondWithError(w, http.StatusBadRequest, "viewer ID missing")
		return
	}

	var body struct {
		SDP string `json:"sdp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.RespondWithError(w, http.StatusBadRequest, "invalid SDP")
		return
	}

	webrtcStreams.RLock()
	creatorConn, ok := webrtcStreams.data[entityKey]["creator"]
	webrtcStreams.RUnlock()
	if !ok || creatorConn == nil || creatorConn.pc == nil {
		utils.RespondWithError(w, http.StatusNotFound, "stream not active")
		return
	}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to create PeerConnection")
		return
	}
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			log.Printf("ℹ️ Viewer %s ICE candidate for %s: %s", viewerID, entityKey, c.ToJSON().Candidate)
		}
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: body.SDP}); err != nil {
		_ = pc.Close()
		utils.RespondWithError(w, http.StatusInternalServerError, "failed to set remote SDP")
		return
	}

	webrtcStreams.Lock()
	if webrtcStreams.data[entityKey] == nil {
		webrtcStreams.data[entityKey] = make(map[string]*viewerConnection)
	}
	viewConn := &viewerConnection{pc: pc, candidateQueue: []webrtc.ICECandidateInit{}}
	webrtcStreams.data[entityKey][viewerID] = viewConn
	webrtcStreams.Unlock()

	for _, c := range viewConn.candidateQueue {
		if err := viewConn.pc.AddICECandidate(c); err != nil {
			log.Printf("⚠️ Failed to add queued ICE candidate for viewer %s: %v", viewerID, err)
		}
	}
	viewConn.candidateQueue = nil

	log.Printf("ℹ️ Viewer %s connected to %s", viewerID, entityKey)
	utils.RespondWithJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Handle ICE Candidate ---
func HandleCandidate(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))
	entityKey := entityType + "_" + entityID
	viewerID := utils.GetUserIDFromRequest(r)
	if viewerID == "" {
		utils.RespondWithError(w, http.StatusBadRequest, "viewer ID missing")
		return
	}

	var body struct {
		Candidate webrtc.ICECandidateInit `json:"candidate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.RespondWithError(w, http.StatusBadRequest, "invalid candidate")
		return
	}

	webrtcStreams.Lock()
	connMap := webrtcStreams.data[entityKey]
	if connMap == nil {
		connMap = make(map[string]*viewerConnection)
		webrtcStreams.data[entityKey] = connMap
	}
	viewerConn := connMap[viewerID]
	if viewerConn == nil {
		viewerConn = &viewerConnection{candidateQueue: []webrtc.ICECandidateInit{}}
		connMap[viewerID] = viewerConn
	}

	if viewerConn.pc != nil && viewerConn.pc.RemoteDescription() != nil {
		if err := viewerConn.pc.AddICECandidate(body.Candidate); err != nil {
			log.Printf("⚠️ Failed to add ICE candidate for %s:%s - %v", entityKey, viewerID, err)
		}
	} else {
		viewerConn.candidateQueue = append(viewerConn.candidateQueue, body.Candidate)
	}
	webrtcStreams.Unlock()

	w.WriteHeader(http.StatusOK)
}

// --- Stop Live ---
func StopLive(w http.ResponseWriter, _ *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))
	entityKey := entityType + "_" + entityID

	log.Printf("ℹ️ Stopping live for %s", entityKey)
	livestream.StopLive(entityType, entityID)

	webrtcStreams.Lock()
	if connMap, ok := webrtcStreams.data[entityKey]; ok {
		for id, v := range connMap {
			if v != nil && v.pc != nil {
				if err := v.pc.Close(); err != nil {
					log.Printf("⚠️ Error closing PC for %s:%s - %v", entityKey, id, err)
				}
				v.candidateQueue = nil
			}
		}
		delete(webrtcStreams.data, entityKey)
	}
	webrtcStreams.Unlock()

	redisPublish("live_events", fmt.Sprintf(`{"event":"stop","stream":"%s"}`, entityKey))
	utils.RespondWithJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

// --- Get Live ---
func GetLive(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))

	stream := livestream.GetLive(entityType, entityID)
	if stream == nil {
		utils.RespondWithJSON(w, http.StatusOK, map[string]interface{}{})
		return
	}
	utils.RespondWithJSON(w, http.StatusOK, stream)
}

// --- Previous streams ---
func GetPrevious(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))

	ctx, cancel := context.WithTimeout(context.Background(), mongoOpTimeout)
	defer cancel()

	cursor, err := db.StreamsCollection.Find(ctx, bson.M{"entityType": entityType, "entityId": entityID})
	if err != nil {
		utils.RespondWithError(w, http.StatusInternalServerError, "db error")
		return
	}
	defer cursor.Close(ctx)

	var streams []interface{}
	for cursor.Next(ctx) {
		var s interface{}
		if err := cursor.Decode(&s); err == nil {
			streams = append(streams, s)
		}
	}
	utils.RespondWithJSON(w, http.StatusOK, map[string]interface{}{"streams": streams})
}

// --- Post Chat ---
func PostChat(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := sanitizeID(ps.ByName("entityType"))
	entityID := sanitizeID(ps.ByName("entityId"))

	var body struct {
		User    string `json:"user"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.RespondWithError(w, http.StatusBadRequest, "invalid body")
		return
	}

	doc := bson.M{
		"entityType": entityType,
		"entityId":   entityID,
		"user":       body.User,
		"message":    body.Message,
		"timestamp":  time.Now().Truncate(time.Second),
	}

	go func(d bson.M) {
		ctx, cancel := context.WithTimeout(context.Background(), asyncChatInsertTimeout)
		defer cancel()
		if _, err := db.LivechatCollection.InsertOne(ctx, d); err != nil {
			log.Println("❌ Mongo insert error:", err)
		}
	}(doc)

	w.WriteHeader(http.StatusAccepted)
}

// --- Viewer cleanup ---
func StartViewerCleanup(ctx context.Context) {
	ticker := time.NewTicker(viewerCleanupInterval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				log.Println("🧹 Viewer cleanup stopped")
				return
			case <-ticker.C:
				redisCtx, cancel := context.WithTimeout(ctx, redisOpTimeout)
				iter := rdx.Conn.Scan(redisCtx, 0, "viewers:*", 100).Iterator()
				now := time.Now().Unix()
				for iter.Next(redisCtx) {
					key := iter.Val()
					tsStr, err := rdx.Conn.Get(redisCtx, key).Result()
					if err != nil {
						_ = rdx.Conn.Del(redisCtx, key).Err()
						continue
					}
					ts, err := strconv.ParseInt(tsStr, 10, 64)
					if err != nil {
						_ = rdx.Conn.Del(redisCtx, key).Err()
						continue
					}
					if now-ts > viewerTTLSeconds {
						_ = rdx.Conn.Del(redisCtx, key).Err()
					}
				}
				if err := iter.Err(); err != nil {
					log.Println("⚠️ Viewer cleanup scan error:", err)
				}
				cancel()
			}
		}
	}()
}
