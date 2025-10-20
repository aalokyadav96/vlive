package routes

import (
	"naevis/handlers"
	"naevis/middleware"
	"naevis/vlive"

	"github.com/julienschmidt/httprouter"
)

func RegisterLiveRoutes(router *httprouter.Router) {
	router.POST("/live/init", middleware.Authenticate(handlers.InitLive))
	router.GET("/live/active", middleware.Authenticate(handlers.GetActiveLive))
	router.POST("/live/schedule", middleware.Authenticate(handlers.ScheduleLive))
	router.GET("/live/watch/:liveid", handlers.GetLiveByID)
	router.POST("/live/like/:liveid", handlers.LikeLive)
	router.POST("/live/end/:liveid", middleware.Authenticate(handlers.EndLive))
	router.POST("/live/follow/:creatorId", middleware.Authenticate(handlers.FollowCreator))
	router.GET("/live/info/:entityType/:entityId", handlers.GetLivesForEntity)
	router.HandlerFunc("GET", "/ws/live", handlers.LiveWebSocket)
}

func RegisterVLiveRoutes(router *httprouter.Router) {
	router.GET("/vlive/:entityType/:entityId", middleware.Authenticate(vlive.GetLive))
	router.POST("/vlive/:entityType/:entityId/webrtc-offer", middleware.Authenticate(vlive.HandleOffer))
	router.POST("/vlive/:entityType/:entityId/webrtc-answer", middleware.Authenticate(vlive.HandleAnswer))
	router.POST("/vlive/:entityType/:entityId/candidate", middleware.Authenticate(vlive.HandleCandidate))
	router.POST("/vlive/:entityType/:entityId/stop", middleware.Authenticate(vlive.StopLive))
	router.POST("/vlive/:entityType/:entityId/viewers/add", middleware.Authenticate(vlive.AddViewer))
	router.GET("/vlive/:entityType/:entityId/viewers", middleware.Authenticate(vlive.GetViewers))
	router.POST("/vlive/:entityType/:entityId/chat", middleware.Authenticate(vlive.PostChat))
	router.GET("/vlive/:entityType/:entityId/previous", middleware.Authenticate(vlive.GetPrevious))
	router.GET("/me", middleware.Authenticate(vlive.GetMe))
}
