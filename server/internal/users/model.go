package users

import (
	"context"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Role enumerates the RBAC roles in ChangeBoard.
type Role string

const (
	RoleRequester Role = "requester"
	RoleApprover  Role = "approver"
	RoleAdmin     Role = "admin"
)

// Roles lists all valid roles.
var Roles = []Role{RoleRequester, RoleApprover, RoleAdmin}

// IsValidRole checks whether r is a supported RBAC role.
func IsValidRole(r string) bool {
	return slices.Contains(Roles, Role(r))
}

// User is the MongoDB user document.
type User struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Email        string        `bson:"email" json:"email"`
	Name         string        `bson:"name" json:"name"`
	PasswordHash string        `bson:"passwordHash" json:"-"`
	Role         Role          `bson:"role" json:"role"`
	CreatedAt    time.Time     `bson:"createdAt" json:"-"`
	UpdatedAt    time.Time     `bson:"updatedAt" json:"-"`
}

// View is the public JSON projection of a user.
type View struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  Role   `json:"role"`
}

// ToView converts a User document to its public API view.
func (u User) ToView() View {
	return View{ID: u.ID.Hex(), Email: u.Email, Name: u.Name, Role: u.Role}
}

// EnsureIndexes creates the unique email index on the users collection.
func EnsureIndexes(ctx context.Context, col *mongo.Collection) error {
	_, err := col.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	return err
}
