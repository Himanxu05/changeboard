package changes

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Person identifies an actor embedded inside change documents.
type Person struct {
	ID   string `bson:"id" json:"id"`
	Name string `bson:"name" json:"name"`
}

// Approval records one approver sign-off.
type Approval struct {
	By Person    `bson:"by" json:"by"`
	At time.Time `bson:"at" json:"at"`
}

// HistoryEntry records one atomic audit-trail event.
type HistoryEntry struct {
	Action  string    `bson:"action" json:"action"`
	From    string    `bson:"from,omitempty" json:"from,omitempty"`
	To      string    `bson:"to" json:"to"`
	By      Person    `bson:"by" json:"by"`
	Comment string    `bson:"comment,omitempty" json:"comment,omitempty"`
	At      time.Time `bson:"at" json:"at"`
}

// Doc is the MongoDB change request document.
type Doc struct {
	ID           bson.ObjectID  `bson:"_id,omitempty"`
	Title        string         `bson:"title"`
	Description  string         `bson:"description"`
	System       string         `bson:"system"`
	Risk         Risk           `bson:"risk"`
	RollbackPlan string         `bson:"rollbackPlan"`
	WindowStart  time.Time      `bson:"windowStart"`
	WindowEnd    time.Time      `bson:"windowEnd"`
	Status       Status         `bson:"status"`
	Owner        Person         `bson:"owner"`
	Approvals    []Approval     `bson:"approvals"`
	History      []HistoryEntry `bson:"history"`
	Version      int            `bson:"version"`
	CreatedAt    time.Time      `bson:"createdAt"`
	UpdatedAt    time.Time      `bson:"updatedAt"`
}

// View is the JSON representation returned by the API.
type View struct {
	ID                string         `json:"id"`
	Title             string         `json:"title"`
	Description       string         `json:"description"`
	System            string         `json:"system"`
	Risk              Risk           `json:"risk"`
	RollbackPlan      string         `json:"rollbackPlan"`
	WindowStart       time.Time      `json:"windowStart"`
	WindowEnd         time.Time      `json:"windowEnd"`
	Status            Status         `json:"status"`
	Owner             Person         `json:"owner"`
	Approvals         []Approval     `json:"approvals"`
	History           []HistoryEntry `json:"history,omitempty"`
	Version           int            `json:"version"`
	CreatedAt         time.Time      `json:"createdAt"`
	UpdatedAt         time.Time      `json:"updatedAt"`
	RequiredApprovals int            `json:"requiredApprovals"`
	AllowedActions    []Action       `json:"allowedActions"`
}

// EnsureIndexes creates compound indexes for cursor-paginated queries.
func EnsureIndexes(ctx context.Context, col *mongo.Collection) error {
	_, err := col.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "owner.id", Value: 1}, {Key: "_id", Value: -1}}},
	})
	return err
}
