package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/changes"
	"github.com/Himanxu05/changeboard/server/internal/config"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/crypto/bcrypt"
)

type testEnv struct {
	handler http.Handler
	db      *mongo.Database
	tokens  map[string]string
}

func setupEnv(t *testing.T) *testEnv {
	t.Helper()
	mongoURL := os.Getenv("MONGO_URL")
	if mongoURL == "" {
		mongoURL = "mongodb://127.0.0.1:27017/changeboard_test"
	}
	client, err := mongo.Connect(options.Client().ApplyURI(mongoURL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db := client.Database("changeboard_go_test")
	_ = db.Drop(ctx)
	if err := users.EnsureIndexes(ctx, db.Collection("users")); err != nil {
		t.Fatal(err)
	}
	if err := changes.EnsureIndexes(ctx, db.Collection("changes")); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Port:          4000,
		MongoURL:      mongoURL,
		JWTSecret:     "test-secret-that-is-well-over-32-characters-long",
		JWTTTLSeconds: 3600,
	}
	env := &testEnv{
		handler: New(client, db, cfg),
		db:      db,
		tokens:  make(map[string]string),
	}
	env.tokens["dev"] = env.makeUser(t, "dev@example.com", "dev", users.RoleRequester)
	env.tokens["other"] = env.makeUser(t, "other@example.com", "other", users.RoleRequester)
	env.tokens["a1"] = env.makeUser(t, "a1@example.com", "a1", users.RoleApprover)
	env.tokens["a2"] = env.makeUser(t, "a2@example.com", "a2", users.RoleApprover)
	env.tokens["admin"] = env.makeUser(t, "admin@example.com", "admin", users.RoleAdmin)

	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	return env
}

func (e *testEnv) resetChanges(t *testing.T) {
	t.Helper()
	if _, err := e.db.Collection("changes").DeleteMany(context.Background(), bson.D{}); err != nil {
		t.Fatal(err)
	}
}

func (e *testEnv) makeUser(t *testing.T, email, name string, role users.Role) string {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), 4)
	now := time.Now().UTC()
	_, err := e.db.Collection("users").InsertOne(context.Background(), users.User{
		ID: bson.NewObjectID(), Email: email, Name: name, PasswordHash: string(hash), Role: role, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodPost, "/api/auth/login", "", map[string]string{"email": email, "password": "password123"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed for %s: %d %s", email, rec.Code, rec.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return resp.Token
}

func (e *testEnv) do(method, path, who string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if who != "" {
		if tok, ok := e.tokens[who]; ok {
			req.Header.Set("Authorization", "Bearer "+tok)
		} else {
			req.Header.Set("Authorization", "Bearer "+who)
		}
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func changeBody(overrides map[string]any) map[string]any {
	now := time.Now().UTC()
	m := map[string]any{
		"title":        "Upgrade payments service to v2.4",
		"description":  "Rolling upgrade of 3 replicas",
		"system":       "payments",
		"risk":         "low",
		"rollbackPlan": "Redeploy v2.3 image",
		"windowStart":  now.Add(-time.Hour).Format(time.RFC3339),
		"windowEnd":    now.Add(time.Hour).Format(time.RFC3339),
	}
	for k, v := range overrides {
		m[k] = v
	}
	return m
}

func (e *testEnv) createSubmitted(t *testing.T, overrides map[string]any) string {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/changes", "dev", changeBody(overrides))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rec.Code, rec.Body.String())
	}
	var v changes.View
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	sub := e.do(http.MethodPost, "/api/changes/"+v.ID+"/actions/submit", "dev", nil)
	if sub.Code != http.StatusOK {
		t.Fatalf("submit failed: %d %s", sub.Code, sub.Body.String())
	}
	return v.ID
}

func TestAPI(t *testing.T) {
	e := setupEnv(t)

	t.Run("rejects requests without a token", func(t *testing.T) {
		if rec := e.do(http.MethodGet, "/api/changes", "", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("rejects a tampered token", func(t *testing.T) {
		if rec := e.do(http.MethodGet, "/api/changes", e.tokens["dev"]+"x", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("same error for unknown email and wrong password", func(t *testing.T) {
		a := e.do(http.MethodPost, "/api/auth/login", "", map[string]string{"email": "nobody@example.com", "password": "password123"})
		b := e.do(http.MethodPost, "/api/auth/login", "", map[string]string{"email": "dev@example.com", "password": "wrongpass1"})
		if a.Code != http.StatusUnauthorized || b.Body.String() != a.Body.String() {
			t.Fatalf("mismatch: %d %s vs %d %s", a.Code, a.Body.String(), b.Code, b.Body.String())
		}
	})

	t.Run("registers new users as requesters and refuses duplicates", func(t *testing.T) {
		body := map[string]string{"email": "new@example.com", "name": "New", "password": "password123"}
		first := e.do(http.MethodPost, "/api/auth/register", "", body)
		if first.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d", first.Code)
		}
		var v users.View
		_ = json.Unmarshal(first.Body.Bytes(), &v)
		if v.Role != users.RoleRequester {
			t.Fatalf("expected requester role, got %s", v.Role)
		}
		if dup := e.do(http.MethodPost, "/api/auth/register", "", body); dup.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d", dup.Code)
		}
	})

	t.Run("only admins manage users", func(t *testing.T) {
		if rec := e.do(http.MethodGet, "/api/users", "dev", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
		if rec := e.do(http.MethodGet, "/api/users", "admin", nil); rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("validates input", func(t *testing.T) {
		e.resetChanges(t)
		rec := e.do(http.MethodPost, "/api/changes", "dev", changeBody(map[string]any{"windowEnd": "2000-01-01T00:00:00Z"}))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("runs low-risk change end to end with audit trail", func(t *testing.T) {
		e.resetChanges(t)
		id := e.createSubmitted(t, nil)
		appRec := e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", "a1", nil)
		if appRec.Code != http.StatusOK {
			t.Fatalf("approve failed: %d", appRec.Code)
		}
		e.do(http.MethodPost, "/api/changes/"+id+"/actions/start", "dev", nil)
		done := e.do(http.MethodPost, "/api/changes/"+id+"/actions/complete", "dev", nil)
		var v changes.View
		_ = json.Unmarshal(done.Body.Bytes(), &v)
		if v.Status != changes.StatusCompleted {
			t.Fatalf("expected completed, got %s", v.Status)
		}
		var actions []string
		for _, h := range v.History {
			actions = append(actions, h.Action)
		}
		want := []string{"create", "submit", "approve", "start", "complete"}
		if !reflect.DeepEqual(actions, want) {
			t.Fatalf("history=%v, want %v", actions, want)
		}
		if len(v.AllowedActions) != 0 {
			t.Fatalf("expected no allowedActions, got %v", v.AllowedActions)
		}
	})

	t.Run("high-risk change needs two distinct approvers", func(t *testing.T) {
		e.resetChanges(t)
		id := e.createSubmitted(t, map[string]any{"risk": "high"})
		first := e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", "a1", nil)
		var v changes.View
		_ = json.Unmarshal(first.Body.Bytes(), &v)
		if v.Status != changes.StatusSubmitted || len(v.Approvals) != 1 {
			t.Fatalf("unexpected after 1st approval: %+v", v)
		}
		if dup := e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", "a1", nil); dup.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d", dup.Code)
		}
		second := e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", "a2", nil)
		_ = json.Unmarshal(second.Body.Bytes(), &v)
		if v.Status != changes.StatusApproved {
			t.Fatalf("expected approved, got %s", v.Status)
		}
	})

	t.Run("stops requester approving own change", func(t *testing.T) {
		e.resetChanges(t)
		id := e.createSubmitted(t, nil)
		if rec := e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", "dev", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("only owner can edit drafts", func(t *testing.T) {
		e.resetChanges(t)
		created := e.do(http.MethodPost, "/api/changes", "dev", changeBody(nil))
		var v changes.View
		_ = json.Unmarshal(created.Body.Bytes(), &v)
		if rec := e.do(http.MethodPatch, "/api/changes/"+v.ID, "other", map[string]string{"title": "Hijack"}); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
		edited := e.do(http.MethodPatch, "/api/changes/"+v.ID, "dev", map[string]string{"title": "New title"})
		_ = json.Unmarshal(edited.Body.Bytes(), &v)
		if v.Title != "New title" {
			t.Fatalf("expected New title, got %s", v.Title)
		}
		e.do(http.MethodPost, "/api/changes/"+v.ID+"/actions/submit", "dev", nil)
		if rec := e.do(http.MethodPatch, "/api/changes/"+v.ID, "dev", map[string]string{"title": "Late"}); rec.Code != http.StatusConflict {
			t.Fatalf("expected 409, got %d", rec.Code)
		}
	})

	t.Run("concurrent approvals allow exactly one winner", func(t *testing.T) {
		e.resetChanges(t)
		id := e.createSubmitted(t, nil)
		var wg sync.WaitGroup
		statuses := make([]int, 2)
		for i, who := range []string{"a1", "a2"} {
			wg.Add(1)
			go func(i int, who string) {
				defer wg.Done()
				statuses[i] = e.do(http.MethodPost, "/api/changes/"+id+"/actions/approve", who, nil).Code
			}(i, who)
		}
		wg.Wait()
		sort.Ints(statuses)
		if !reflect.DeepEqual(statuses, []int{200, 409}) {
			t.Fatalf("expected [200 409], got %v", statuses)
		}
		finalRec := e.do(http.MethodGet, "/api/changes/"+id, "dev", nil)
		var v changes.View
		_ = json.Unmarshal(finalRec.Body.Bytes(), &v)
		if len(v.Approvals) != 1 || v.Version != 2 {
			t.Fatalf("unexpected final state: approvals=%d version=%d", len(v.Approvals), v.Version)
		}
	})

	t.Run("404 for unknown id and 400 for malformed id", func(t *testing.T) {
		if rec := e.do(http.MethodGet, "/api/changes/"+bson.NewObjectID().Hex(), "dev", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
		if rec := e.do(http.MethodGet, "/api/changes/not-an-id", "dev", nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("cursor pagination newest first", func(t *testing.T) {
		e.resetChanges(t)
		for i := range 5 {
			e.do(http.MethodPost, "/api/changes", "dev", changeBody(map[string]any{"title": "Change number " + string(rune('0'+i))}))
		}
		type page struct {
			Items      []changes.View `json:"items"`
			NextCursor *string        `json:"nextCursor"`
		}
		var p1, p2, p3 page
		_ = json.Unmarshal(e.do(http.MethodGet, "/api/changes?limit=2", "dev", nil).Body.Bytes(), &p1)
		if p1.Items[0].Title != "Change number 4" || p1.Items[1].Title != "Change number 3" {
			t.Fatalf("unexpected p1: %+v", p1.Items)
		}
		if len(p1.Items[0].History) != 0 {
			t.Fatal("list view should omit history")
		}
		_ = json.Unmarshal(e.do(http.MethodGet, "/api/changes?limit=2&cursor="+*p1.NextCursor, "dev", nil).Body.Bytes(), &p2)
		_ = json.Unmarshal(e.do(http.MethodGet, "/api/changes?limit=2&cursor="+*p2.NextCursor, "dev", nil).Body.Bytes(), &p3)
		if len(p3.Items) != 1 || p3.NextCursor != nil {
			t.Fatalf("unexpected p3: %+v", p3)
		}
	})

	t.Run("filters by status and owner", func(t *testing.T) {
		e.resetChanges(t)
		e.createSubmitted(t, nil)
		e.do(http.MethodPost, "/api/changes", "other", changeBody(nil))
		type page struct {
			Items []changes.View `json:"items"`
		}
		var sub, mine page
		_ = json.Unmarshal(e.do(http.MethodGet, "/api/changes?status=submitted", "a1", nil).Body.Bytes(), &sub)
		if len(sub.Items) != 1 {
			t.Fatalf("expected 1 submitted, got %d", len(sub.Items))
		}
		_ = json.Unmarshal(e.do(http.MethodGet, "/api/changes?mine=true", "other", nil).Body.Bytes(), &mine)
		if len(mine.Items) != 1 || mine.Items[0].Owner.Name != "other" {
			t.Fatalf("unexpected mine: %+v", mine.Items)
		}
	})

	t.Run("serves Go html/template web UI without npm", func(t *testing.T) {
		loginRec := e.do(http.MethodGet, "/login", "", nil)
		if loginRec.Code != http.StatusOK || !bytes.Contains(loginRec.Body.Bytes(), []byte("Sign in")) {
			t.Fatalf("expected login HTML page, got %d", loginRec.Code)
		}
		cssRec := e.do(http.MethodGet, "/static/styles.css", "", nil)
		if cssRec.Code != http.StatusOK {
			t.Fatalf("expected embedded CSS 200, got %d", cssRec.Code)
		}
		homeRec := e.do(http.MethodGet, "/", "", nil)
		if homeRec.Code != http.StatusSeeOther {
			t.Fatalf("expected unauthenticated redirect to /login, got %d", homeRec.Code)
		}
	})
}
