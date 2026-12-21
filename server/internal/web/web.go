package web

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/auth"
	"github.com/Himanxu05/changeboard/server/internal/changes"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"golang.org/x/crypto/bcrypt"
)

//go:embed templates/*.html static/*
var assets embed.FS

const cookieName = "cb_token"

var funcs = template.FuncMap{
	"fmtTime": func(t time.Time) string {
		return t.UTC().Format("2006-01-02 15:04 UTC")
	},
}

func parsePage(name string) *template.Template {
	return template.Must(template.New(name).Funcs(funcs).ParseFS(assets, "templates/layout.html", "templates/"+name))
}

var (
	tplLogin    = parsePage("login.html")
	tplRegister = parsePage("register.html")
	tplList     = parsePage("list.html")
	tplNew      = parsePage("new.html")
	tplDetail   = parsePage("detail.html")
)

type pageData struct {
	Title        string
	User         *auth.AuthUser
	Error        string
	Email        string
	Name         string
	Items        []changes.View
	NextCursor   *string
	StatusFilter string
	Statuses     []changes.Status
	Mine         bool
	WindowStart  string
	WindowEnd    string
	Change       *changes.View
}

// RegisterRoutes mounts the server-rendered Go html/template UI.
func RegisterRoutes(mux *http.ServeMux, usersCol *mongo.Collection, svc *changes.Service, tokens *auth.TokenManager) {
	staticFS, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	currentUser := func(r *http.Request) *auth.AuthUser {
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value == "" {
			return nil
		}
		u, err := tokens.Verify(c.Value)
		if err != nil {
			return nil
		}
		return &u
	}

	setAuthCookie := func(w http.ResponseWriter, token string) {
		http.SetCookie(w, &http.Cookie{
			Name:     cookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   3600,
		})
	}

	render := func(w http.ResponseWriter, status int, tpl *template.Template, data pageData) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_ = tpl.ExecuteTemplate(w, "layout", data)
	}

	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		render(w, http.StatusOK, tplLogin, pageData{Title: "Sign in", Email: "dev@example.com"})
	})

	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
		password := r.FormValue("password")
		var u users.User
		err := usersCol.FindOne(r.Context(), bson.D{{Key: "email", Value: email}}).Decode(&u)
		if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
			render(w, http.StatusUnauthorized, tplLogin, pageData{
				Title: "Sign in",
				Email: email,
				Error: "Invalid email or password",
			})
			return
		}
		tok, err := tokens.Sign(auth.AuthUser{ID: u.ID.Hex(), Role: u.Role, Name: u.Name})
		if err != nil {
			render(w, http.StatusInternalServerError, tplLogin, pageData{Title: "Sign in", Error: "Could not sign token"})
			return
		}
		setAuthCookie(w, tok)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	mux.HandleFunc("GET /register", func(w http.ResponseWriter, r *http.Request) {
		render(w, http.StatusOK, tplRegister, pageData{Title: "Register"})
	})

	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		name := strings.TrimSpace(r.FormValue("name"))
		email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
		password := r.FormValue("password")
		if _, err := mail.ParseAddress(email); err != nil || len(name) == 0 || len(password) < 8 {
			render(w, http.StatusBadRequest, tplRegister, pageData{
				Title: "Register", Name: name, Email: email, Error: "Enter a valid name, email, and password (8+ chars).",
			})
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), 10)
		if err != nil {
			render(w, http.StatusInternalServerError, tplRegister, pageData{Title: "Register", Error: "Internal error"})
			return
		}
		now := time.Now().UTC()
		doc := users.User{
			ID: bson.NewObjectID(), Email: email, Name: name,
			PasswordHash: string(hash), Role: users.RoleRequester,
			CreatedAt: now, UpdatedAt: now,
		}
		if _, err := usersCol.InsertOne(r.Context(), doc); err != nil {
			msg := "Could not register user"
			if mongo.IsDuplicateKeyError(err) {
				msg = "Email already registered"
			}
			render(w, http.StatusConflict, tplRegister, pageData{Title: "Register", Name: name, Email: email, Error: msg})
			return
		}
		tok, _ := tokens.Sign(auth.AuthUser{ID: doc.ID.Hex(), Role: doc.Role, Name: doc.Name})
		setAuthCookie(w, tok)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		q := changes.ListQuery{Limit: 20, Cursor: r.URL.Query().Get("cursor")}
		statusFilter := r.URL.Query().Get("status")
		if statusFilter != "" && changes.IsValidStatus(statusFilter) {
			st := changes.Status(statusFilter)
			q.Status = &st
		}
		mine := r.URL.Query().Get("mine") == "true"
		q.Mine = mine
		items, nextCursor, err := svc.List(r.Context(), q, *u)
		data := pageData{
			Title: "Change requests", User: u, Items: items,
			NextCursor: nextCursor, StatusFilter: statusFilter,
			Statuses: changes.Statuses, Mine: mine,
		}
		if err != nil {
			data.Error = err.Error()
		}
		render(w, http.StatusOK, tplList, data)
	})

	mux.HandleFunc("GET /changes/new", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		now := time.Now().UTC()
		render(w, http.StatusOK, tplNew, pageData{
			Title:       "New change",
			User:        u,
			WindowStart: now.Format("2006-01-02T15:04"),
			WindowEnd:   now.Add(2 * time.Hour).Format("2006-01-02T15:04"),
		})
	})

	mux.HandleFunc("POST /changes/new", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		_ = r.ParseForm()
		ws, err1 := time.Parse("2006-01-02T15:04", r.FormValue("windowStart"))
		we, err2 := time.Parse("2006-01-02T15:04", r.FormValue("windowEnd"))
		risk := r.FormValue("risk")
		if err1 != nil || err2 != nil || !we.After(ws) || !changes.IsValidRisk(risk) {
			render(w, http.StatusBadRequest, tplNew, pageData{
				Title: "New change", User: u,
				WindowStart: r.FormValue("windowStart"), WindowEnd: r.FormValue("windowEnd"),
				Error: "Invalid risk or change window (end must be after start).",
			})
			return
		}
		doc, err := svc.Create(r.Context(), changes.CreateInput{
			Title:        strings.TrimSpace(r.FormValue("title")),
			Description:  strings.TrimSpace(r.FormValue("description")),
			System:       strings.TrimSpace(r.FormValue("system")),
			Risk:         changes.Risk(risk),
			RollbackPlan: strings.TrimSpace(r.FormValue("rollbackPlan")),
			WindowStart:  ws,
			WindowEnd:    we,
		}, *u)
		if err != nil {
			render(w, http.StatusBadRequest, tplNew, pageData{Title: "New change", User: u, Error: err.Error()})
			return
		}
		http.Redirect(w, r, "/changes/"+doc.ID.Hex(), http.StatusSeeOther)
	})

	mux.HandleFunc("GET /changes/{id}", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		doc, err := svc.Get(r.Context(), r.PathValue("id"))
		if err != nil {
			render(w, http.StatusNotFound, tplDetail, pageData{Title: "Change", User: u, Error: err.Error()})
			return
		}
		view := changes.ToView(doc, *u, time.Now().UTC())
		render(w, http.StatusOK, tplDetail, pageData{
			Title: view.Title, User: u, Change: &view, Error: r.URL.Query().Get("error"),
		})
	})

	mux.HandleFunc("POST /changes/{id}/actions", func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		_ = r.ParseForm()
		id := r.PathValue("id")
		action := r.FormValue("action")
		if !changes.IsValidAction(action) {
			http.Redirect(w, r, "/changes/"+id+"?error=Invalid+action", http.StatusSeeOther)
			return
		}
		if _, err := svc.ApplyAction(r.Context(), id, changes.Action(action), *u, strings.TrimSpace(r.FormValue("comment"))); err != nil {
			doc, gerr := svc.Get(r.Context(), id)
			if gerr != nil {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			view := changes.ToView(doc, *u, time.Now().UTC())
			render(w, http.StatusConflict, tplDetail, pageData{Title: view.Title, User: u, Change: &view, Error: err.Error()})
			return
		}
		http.Redirect(w, r, "/changes/"+id, http.StatusSeeOther)
	})
}
