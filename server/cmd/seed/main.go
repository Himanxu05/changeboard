package main

import (
	"context"
	"log"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/config"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/connstring"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	cs, err := connstring.ParseAndValidate(cfg.MongoURL)
	if err != nil {
		log.Fatal(err)
	}
	dbName := cs.Database
	if dbName == "" {
		dbName = "changeboard"
	}

	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURL))
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	col := client.Database(dbName).Collection("users")
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), 10)
	if err != nil {
		log.Fatal(err)
	}
	seedUsers := []struct {
		Email string
		Name  string
		Role  users.Role
	}{
		{"admin@example.com", "Asha Admin", users.RoleAdmin},
		{"approver1@example.com", "Arjun Approver", users.RoleApprover},
		{"approver2@example.com", "Priya Approver", users.RoleApprover},
		{"dev@example.com", "Dev Requester", users.RoleRequester},
	}
	now := time.Now().UTC()
	for _, u := range seedUsers {
		_, err := col.UpdateOne(
			context.Background(),
			bson.D{{Key: "email", Value: u.Email}},
			bson.D{
				{Key: "$set", Value: bson.D{
					{Key: "email", Value: u.Email},
					{Key: "name", Value: u.Name},
					{Key: "role", Value: u.Role},
					{Key: "passwordHash", Value: string(hash)},
					{Key: "updatedAt", Value: now},
				}},
				{Key: "$setOnInsert", Value: bson.D{{Key: "createdAt", Value: now}}},
			},
			options.UpdateOne().SetUpsert(true),
		)
		if err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("seeded %d users (password: password123)", len(seedUsers))
}
