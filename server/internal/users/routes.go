package users

import (
	"net/http"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// RegisterRoutes mounts admin-only user management endpoints.
func RegisterRoutes(mux *http.ServeMux, col *mongo.Collection, wrap func(http.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/users", wrap(func(w http.ResponseWriter, r *http.Request) {
		opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}})
		cur, err := col.Find(r.Context(), bson.D{}, opts)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		defer cur.Close(r.Context())
		var docs []User
		if err := cur.All(r.Context(), &docs); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		out := make([]View, 0, len(docs))
		for _, u := range docs {
			out = append(out, u.ToView())
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	}))

	mux.Handle("PATCH /api/users/{id}/role", wrap(func(w http.ResponseWriter, r *http.Request) {
		oid, err := bson.ObjectIDFromHex(r.PathValue("id"))
		if err != nil {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid id"))
			return
		}
		var body struct {
			Role string `json:"role"`
		}
		if err := httpx.DecodeJSON(w, r, &body, 16*1024); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		if !IsValidRole(body.Role) {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid role"))
			return
		}
		opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
		var updated User
		err = col.FindOneAndUpdate(
			r.Context(),
			bson.D{{Key: "_id", Value: oid}},
			bson.D{{Key: "$set", Value: bson.D{{Key: "role", Value: body.Role}, {Key: "updatedAt", Value: time.Now().UTC()}}}},
			opts,
		).Decode(&updated)
		if err == mongo.ErrNoDocuments {
			httpx.WriteErr(w, httpx.NotFound("User"))
			return
		}
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, updated.ToView())
	}))
}
