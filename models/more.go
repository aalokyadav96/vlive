package models

import "time"

type Follow struct {
	FollowerID string    `bson:"followerId" json:"followerId"`
	CreatorID  string    `bson:"creatorId" json:"creatorId"`
	CreatedAt  time.Time `bson:"createdAt" json:"createdAt"`
}
