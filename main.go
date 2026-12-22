package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := flag.String("port", "8080", "Порт для запуска HTTP-сервера")
	flag.Parse()

	storage, err := InitDB("students.db")
	if err != nil {
		log.Fatalf("Ошибка инициализации БД: %v", err)
	}

	srv, err := NewServer(storage, "templates/*.html")
	if err != nil {
		storage.Close()
		log.Fatalf("Ошибка загрузки шаблонов: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
	mux.HandleFunc("/login", srv.HandleLogin)
	mux.HandleFunc("/logout", srv.HandleLogout)
	mux.HandleFunc("/student", srv.RequireAuth(srv.HandleStudent))
	mux.HandleFunc("/admin", srv.RequireAuth(srv.HandleAdmin))
	mux.HandleFunc("/admin/base", srv.RequireAuth(srv.HandleUpdateBase))
	mux.HandleFunc("/admin/add", srv.RequireAuth(srv.HandleAddStudent))
	mux.HandleFunc("/admin/update", srv.RequireAuth(srv.HandleBulkUpdate))
	mux.HandleFunc("/admin/delete", srv.RequireAuth(srv.HandleDeleteStudent))
	mux.HandleFunc("/admin/users", srv.RequireAuth(srv.HandleAdminUsers))
	httpServer := &http.Server{
		Addr:         ":" + *port,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Фоновая очистка просроченных сессий каждые 10 минут
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				srv.CleanupExpiredSessions()
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		log.Printf("Сервер запущен на http://localhost:%s\n", *port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Ошибка HTTP-сервера: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Получен сигнал завершения, останавливаем сервер...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("Ошибка при остановке HTTP-сервера: %v", err)
	}

	if err := storage.Close(); err != nil {
		log.Printf("Ошибка закрытия БД: %v", err)
	}

	log.Println("Сервер и база данных корректно закрыты.")
}
