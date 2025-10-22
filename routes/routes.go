package routes

import (
	"naevis/handlers"
	"naevis/middleware"
	"naevis/vlive"

	"github.com/julienschmidt/httprouter"
)

func RegisterLiveRoutes(router *httprouter.Router) {
	router.GET("/live/info/:entityType/:entityId", handlers.GetLivesForEntity)
	router.POST("/live/schedule", middleware.Authenticate(handlers.ScheduleLive))
	router.GET("/live/active", middleware.Authenticate(handlers.GetActiveLive))
	router.POST("/vlive/:entityType/:entityId/webrtc-offer", middleware.Authenticate(vlive.HandleOffer))
	router.POST("/vlive/:entityType/:entityId/candidate", middleware.Authenticate(vlive.HandleCandidate))
	router.GET("/live/watch/:liveid", handlers.GetLiveByID)
	router.GET("/vlive/:entityType/:entityId/viewers", middleware.Authenticate(vlive.GetViewers))
	router.POST("/live/like/:liveid", handlers.LikeLive)
	router.POST("/live/follow/:creatorId", middleware.Authenticate(handlers.FollowCreator))
	router.POST("/vlive/:entityType/:entityId/stop", middleware.Authenticate(vlive.StopLive))
	router.HandlerFunc("GET", "/ws/live", handlers.LiveWebSocket)

}

func RegisterVLiveRoutes(router *httprouter.Router) {
	router.POST("/live/init", middleware.Authenticate(handlers.InitLive))
	router.POST("/live/end/:liveid", middleware.Authenticate(handlers.EndLive))
	router.GET("/vlive/:entityType/:entityId", middleware.Authenticate(vlive.GetLive))
	router.POST("/vlive/:entityType/:entityId/webrtc-answer", middleware.Authenticate(vlive.HandleAnswer))
	router.POST("/vlive/:entityType/:entityId/viewers/add", middleware.Authenticate(vlive.AddViewer))
	router.POST("/vlive/:entityType/:entityId/chat", middleware.Authenticate(vlive.PostChat))
	router.GET("/vlive/:entityType/:entityId/previous", middleware.Authenticate(vlive.GetPrevious))
	router.GET("/me", middleware.Authenticate(vlive.GetMe))
}

// http://localhost:7143/live/info/artist/DuyT07tvXg7f
// http://localhost:7143/live/schedule
// http://localhost:7143/live/active?creator=uR3spRzKsui&entityType=artist&entityId=DuyT07tvXg7f
// http://localhost:7143/vlive/webrtc/turn
// http://localhost:7143/vlive/artist/DuyT07tvXg7f/webrtc-offer
// http://localhost:7143/vlive/artist/DuyT07tvXg7f/candidate
// http://localhost:7143/live/watch/AF23RLV1E2lDf6
// http://localhost:7143/vlive/AF23RLV1E2lDf6/viewers
// http://localhost:7143/live/like/AF23RLV1E2lDf6
// http://localhost:7143/live/follow/uR3spRzKsui
// http://localhost:7143/vlive/artist/DuyT07tvXg7f/stop
