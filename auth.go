package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"
	"strings"
)

type Session struct {
	Username  string
	Role      string // "admin" или "student"
	StudentID int    // заполняется для студента
	Expires   time.Time
}

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (srv *Server) CleanupExpiredSessions() {
	now := time.Now()
	srv.sessMu.Lock()
	defer srv.sessMu.Unlock()
	for token, sess := range srv.sessions {
		if now.After(sess.Expires) {
			delete(srv.sessions, token)
		}
	}
}

func (srv *Server) KickUserSessions(username string) {
	srv.sessMu.Lock()
	defer srv.sessMu.Unlock()
	for token, sess := range srv.sessions {
		if sess.Role == "admin" && sess.Username == username {
			delete(srv.sessions, token)
		}
	}
}

func (srv *Server) KickStudentSessions(studentID int) {
	srv.sessMu.Lock()
	defer srv.sessMu.Unlock()
	for token, sess := range srv.sessions {
		if sess.Role == "student" && sess.StudentID == studentID {
			delete(srv.sessions, token)
		}
	}
}

// getSession достает активную сессию из cookie (если она есть и не истекла).
func (srv *Server) getSession(r *http.Request) (Session, bool) {
	cookie, err := r.Cookie("session_token")
	if err != nil {
		return Session{}, false
	}
	srv.sessMu.RLock()
	sess, exists := srv.sessions[cookie.Value]
	srv.sessMu.RUnlock()

	if !exists || time.Now().After(sess.Expires) {
		return Session{}, false
	}
	return sess, true
}

func (srv *Server) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := srv.getSession(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/admin") && sess.Role != "admin" {
			http.Redirect(w, r, "/student", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (srv *Server) HandleLogin(w http.ResponseWriter, r *http.Request) {
	// Если уже залогинен — сразу кидаем в свой кабинет
	if sess, ok := srv.getSession(r); ok {
		if sess.Role == "admin" {
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/student", http.StatusSeeOther)
		}
		return
	}

	if r.Method == http.MethodGet {
		srv.tmpl.ExecuteTemplate(w, "login.html", nil)
		return
	}

	if r.Method == http.MethodPost {
		username := r.FormValue("username")
		password := r.FormValue("password")

		var sess Session
		var redirectURL string

		if srv.storage.CheckAdmin(username, password) {
			sess = Session{Username: username, Role: "admin", Expires: time.Now().Add(10 * time.Minute)}
			redirectURL = "/admin"
		} else if studentID, ok := srv.storage.CheckStudent(username, password); ok {
			sess = Session{Username: username, Role: "student", StudentID: studentID, Expires: time.Now().Add(10 * time.Minute)}
			redirectURL = "/student"
		} else {
			srv.tmpl.ExecuteTemplate(w, "login.html", "Неверный логин или пароль")
			return
		}

		token, err := generateToken()
		if err != nil {
			http.Error(w, "Ошибка генерации сессии", http.StatusInternalServerError)
			return
		}

		srv.sessMu.Lock()
		srv.sessions[token] = sess
		srv.sessMu.Unlock()

		http.SetCookie(w, &http.Cookie{
			Name:     "session_token",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   600,
		})

		http.Redirect(w, r, redirectURL, http.StatusSeeOther)
	}
}

func (srv *Server) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("session_token"); err == nil {
		srv.sessMu.Lock()
		delete(srv.sessions, cookie.Value)
		srv.sessMu.Unlock()
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})

	http.Redirect(w, r, "/login", http.StatusSeeOther)
}