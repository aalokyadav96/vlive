package models

import "time"

type Live struct {
	LiveID      string    `bson:"liveid" json:"liveid"`
	CreatorID   string    `bson:"creatorId" json:"creatorId"`
	CreatorName string    `bson:"creatorName,omitempty" json:"creatorName,omitempty"`
	EntityType  string    `bson:"entityType" json:"entityType"`
	EntityID    string    `bson:"entityId" json:"entityId"`
	Title       string    `bson:"title,omitempty" json:"title,omitempty"`
	Description string    `bson:"description,omitempty" json:"description,omitempty"`
	Visibility  string    `bson:"visibility" json:"visibility"`
	Status      string    `bson:"status" json:"status"` // ACTIVE, SCHEDULED, ENDED
	ScheduledAt time.Time `bson:"scheduledAt,omitempty" json:"scheduledAt,omitempty"`
	StartedAt   time.Time `bson:"startedAt,omitempty" json:"startedAt,omitempty"`
	EndedAt     time.Time `bson:"endedAt,omitempty" json:"endedAt,omitempty"`
	BannerUrl   string    `bson:"bannerUrl,omitempty" json:"bannerUrl,omitempty"`
	StreamKey   string    `bson:"streamKey,omitempty" json:"streamKey,omitempty"`
	StreamUrl   string    `bson:"streamUrl,omitempty" json:"streamUrl,omitempty"`
	WsUrl       string    `bson:"wsUrl,omitempty" json:"wsUrl,omitempty"`
	Likes       int       `bson:"likes" json:"likes"`
	Views       int       `bson:"views" json:"views"`
	Tags        []string  `bson:"tags,omitempty" json:"tags,omitempty"`
	Duration    int64     `bson:"duration,omitempty" json:"duration,omitempty"` // in seconds
	CreatedAt   time.Time `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time `bson:"updatedAt" json:"updatedAt"`
}
