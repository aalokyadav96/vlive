package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/julienschmidt/httprouter"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"naevis/db"
	"naevis/models"
	"naevis/utils"
)

// --- Constants ---
const (
	mongoTimeout = 5 * time.Second
)

// --- Helper: write JSON response ---
func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// --- Get active live stream ---
func GetActiveLive(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	userID := r.URL.Query().Get("creator")
	entityType := r.URL.Query().Get("entityType")
	entityID := r.URL.Query().Get("entityId")

	if userID == "" || entityType == "" || entityID == "" {
		http.Error(w, "missing parameters", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()

	var live models.Live
	err := db.LivesCollection.FindOne(ctx, bson.M{
		"creatorId":  userID,
		"entityType": entityType,
		"entityId":   entityID,
		"status":     "ACTIVE",
	}).Decode(&live)

	if err != nil {
		if err == mongo.ErrNoDocuments {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	scheme := "http"
	wsScheme := "ws"
	if r.TLS != nil {
		scheme = "https"
		wsScheme = "wss"
	}

	live.StreamUrl = fmt.Sprintf("%s://%s/streams/%s.m3u8", scheme, r.Host, live.LiveID)
	live.WsUrl = fmt.Sprintf("%s://%s/ws/live", wsScheme, r.Host)

	writeJSON(w, live)
}

// --- Initialize live stream ---
func InitLive(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	var payload struct {
		CreatorID   string   `json:"creatorId"`
		EntityType  string   `json:"entityType"`
		EntityID    string   `json:"entityId"`
		Visibility  string   `json:"visibility"`
		Title       string   `json:"title,omitempty"`
		BannerURL   string   `json:"bannerUrl,omitempty"`
		Description string   `json:"description,omitempty"`
		Tags        []string `json:"tags,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if payload.CreatorID == "" || payload.EntityType == "" || payload.EntityID == "" {
		http.Error(w, "missing required fields", http.StatusBadRequest)
		return
	}

	visibility := strings.ToUpper(payload.Visibility)
	if visibility == "" {
		visibility = "PUBLIC"
	}

	now := time.Now()
	liveID := utils.GenerateRandomString(14)
	streamKey := utils.GenerateRandomString(24)

	scheme := "http"
	wsScheme := "ws"
	if r.TLS != nil {
		scheme = "https"
		wsScheme = "wss"
	}

	live := models.Live{
		LiveID:      liveID,
		CreatorID:   payload.CreatorID,
		CreatorName: utils.GetUsernameFromRequest(r),
		EntityType:  payload.EntityType,
		EntityID:    payload.EntityID,
		Title:       payload.Title,
		Description: payload.Description,
		Visibility:  visibility,
		Status:      "ACTIVE",
		StartedAt:   now,
		BannerUrl:   payload.BannerURL,
		StreamKey:   streamKey,
		StreamUrl:   fmt.Sprintf("%s://%s/streams/%s.m3u8", scheme, r.Host, liveID),
		WsUrl:       fmt.Sprintf("%s://%s/ws/live", wsScheme, r.Host),
		Likes:       0,
		Views:       0,
		Tags:        payload.Tags,
		Duration:    0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()
	if _, err := db.LivesCollection.InsertOne(ctx, live); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, live)
}

// --- Schedule live ---
func ScheduleLive(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	var payload struct {
		CreatorID   string `json:"creatorId"`
		CreatorName string `json:"creatorName,omitempty"`
		EntityType  string `json:"entityType"`
		EntityID    string `json:"entityId"`
		Title       string `json:"title"`
		Description string `json:"description,omitempty"`
		Visibility  string `json:"visibility"`
		ScheduledAt string `json:"scheduledAt"`
		BannerUrl   string `json:"bannerUrl,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "invalid json payload", http.StatusBadRequest)
		return
	}

	if payload.CreatorID == "" || payload.EntityType == "" || payload.EntityID == "" {
		http.Error(w, "missing required fields", http.StatusBadRequest)
		return
	}

	if payload.Title == "" {
		payload.Title = "Untitled Livestream"
	}
	if payload.Visibility == "" {
		payload.Visibility = "PUBLIC"
	}

	scheduledAt, err := time.Parse(time.RFC3339, payload.ScheduledAt)
	if err != nil {
		http.Error(w, "invalid date format", http.StatusBadRequest)
		return
	}

	live := models.Live{
		LiveID:      utils.GenerateRandomString(14),
		CreatorID:   payload.CreatorID,
		CreatorName: payload.CreatorName,
		EntityType:  payload.EntityType,
		EntityID:    payload.EntityID,
		Title:       payload.Title,
		Description: payload.Description,
		Visibility:  strings.ToUpper(payload.Visibility),
		Status:      "SCHEDULED",
		ScheduledAt: scheduledAt,
		BannerUrl:   payload.BannerUrl,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()
	if _, err := db.LivesCollection.InsertOne(ctx, live); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, map[string]any{
		"success": true,
		"liveid":  live.LiveID,
	})
}

// --- End live ---
func EndLive(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	liveID := ps.ByName("liveid")
	if liveID == "" {
		http.Error(w, "missing liveid", http.StatusBadRequest)
		return
	}

	update := bson.M{
		"$set": bson.M{
			"status":    "ENDED",
			"endedAt":   time.Now(),
			"updatedAt": time.Now(),
		},
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()
	_, err := db.LivesCollection.UpdateOne(ctx, bson.M{"liveid": liveID}, update)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, map[string]any{"success": true, "message": "Live ended"})
}

// --- Get live by ID ---
func GetLiveByID(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	liveID := ps.ByName("liveid")
	if liveID == "" {
		http.Error(w, "missing liveid", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()

	var live models.Live
	err := db.LivesCollection.FindOne(ctx, bson.M{"liveid": liveID}).Decode(&live)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			http.Error(w, "livestream not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	scheme := "http"
	wsScheme := "ws"
	if r.TLS != nil {
		scheme = "https"
		wsScheme = "wss"
	}

	if live.StreamUrl == "" {
		live.StreamUrl = fmt.Sprintf("%s://%s/streams/%s.m3u8", scheme, r.Host, live.LiveID)
	}
	if live.WsUrl == "" {
		live.WsUrl = fmt.Sprintf("%s://%s/ws/live", wsScheme, r.Host)
	}

	writeJSON(w, live)
}

// --- Like live ---
func LikeLive(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	liveID := ps.ByName("liveid")
	if liveID == "" {
		http.Error(w, "missing liveid", http.StatusBadRequest)
		return
	}

	filter := bson.M{"liveid": liveID}
	update := bson.M{"$inc": bson.M{"likes": 1}, "$set": bson.M{"updatedAt": time.Now()}}

	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var updated models.Live

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()

	err := db.LivesCollection.FindOneAndUpdate(ctx, filter, update, opts).Decode(&updated)
	if err != nil {
		if err == mongo.ErrNoDocuments {
			http.Error(w, "livestream not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, map[string]any{
		"success": true,
		"likes":   updated.Likes,
	})
}

// --- Follow / unfollow creator ---
func FollowCreator(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	userID := r.Context().Value("userId")
	if userID == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	followerID := userID.(string)
	creatorID := ps.ByName("creatorId")
	if creatorID == "" {
		http.Error(w, "missing creatorId", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()

	filter := bson.M{"followerId": followerID, "creatorId": creatorID}
	var existing models.Follow
	err := db.FollowingsCollection.FindOne(ctx, filter).Decode(&existing)

	if err == mongo.ErrNoDocuments {
		newFollow := models.Follow{
			FollowerID: followerID,
			CreatorID:  creatorID,
			CreatedAt:  time.Now(),
		}
		if _, err := db.FollowingsCollection.InsertOne(ctx, newFollow); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"following": true})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = db.FollowingsCollection.DeleteOne(ctx, filter)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	writeJSON(w, map[string]any{"following": false})
}

// --- Get scheduled and previous lives for entity ---
func GetLivesForEntity(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	entityType := ps.ByName("entityType")
	entityID := ps.ByName("entityId")
	if entityType == "" || entityID == "" {
		http.Error(w, "missing entityType or entityId", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), mongoTimeout)
	defer cancel()

	// Scheduled live
	var scheduled models.Live
	err := db.LivesCollection.FindOne(
		ctx,
		bson.M{
			"entityType": entityType,
			"entityId":   entityID,
			"status":     "SCHEDULED",
			"scheduledAt": bson.M{
				"$gte": time.Now(),
			},
		},
		options.FindOne().SetSort(bson.D{{Key: "scheduledAt", Value: 1}}),
	).Decode(&scheduled)
	if err != nil && err != mongo.ErrNoDocuments {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Previous lives
	cursor, err := db.LivesCollection.Find(
		ctx,
		bson.M{
			"entityType": entityType,
			"entityId":   entityID,
			"status":     "ENDED",
		},
		options.Find().SetSort(bson.D{{Key: "endedAt", Value: -1}}),
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var previous []models.Live
	if err := cursor.All(ctx, &previous); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	response := map[string]any{
		"scheduled": nil,
		"previous":  []map[string]any{},
	}

	if scheduled.LiveID != "" {
		response["scheduled"] = map[string]any{
			"title":     scheduled.Title,
			"banner":    scheduled.BannerUrl,
			"category":  scheduled.Visibility,
			"date":      scheduled.ScheduledAt.Format("2006-01-02"),
			"time":      scheduled.ScheduledAt.Format("15:04"),
			"creatorId": scheduled.CreatorID,
		}
	}

	for _, live := range previous {
		dateStr := ""
		timeStr := ""
		if !live.EndedAt.IsZero() {
			dateStr = live.EndedAt.Format("2006-01-02")
			timeStr = live.EndedAt.Format("15:04")
		}
		response["previous"] = append(response["previous"].([]map[string]any), map[string]any{
			"title":     live.Title,
			"banner":    live.BannerUrl,
			"category":  live.Visibility,
			"date":      dateStr,
			"time":      timeStr,
			"playCount": live.Views,
			"likeCount": live.Likes,
		})
	}

	writeJSON(w, response)
}
