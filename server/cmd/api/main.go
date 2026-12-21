package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/app"
	"github.com/Himanxu05/changeboard/server/internal/changes"
	"github.com/Himanxu05/changeboard/server/internal/config"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/connstring"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}
	cs, err := connstring.ParseAndValidate(cfg.MongoURL)
	if err != nil {
		log.Fatalf("invalid MONGO_URL: %v", err)
	}
	dbName := cs.Database
	if dbName == "" {
		dbName = "changeboard"
	}

	client, err := mongo.Connect(options.Client().ApplyURI(cfg.MongoURL))
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	db := client.Database(dbName)
	if err := users.EnsureIndexes(ctx, db.Collection("users")); err != nil {
		log.Fatal(err)
	}
	if err := changes.EnsureIndexes(ctx, db.Collection("changes")); err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: app.New(client, db, cfg),
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		sig := <-stop
		log.Printf("%s received, shutting down", sig)
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		_ = client.Disconnect(sctx)
	}()

	log.Printf("changeboard api listening on :%d", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
