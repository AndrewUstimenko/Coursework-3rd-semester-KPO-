package main

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const defaultPageSize = 15

type Server struct {
	storage  *Storage
	tmpl     *template.Template
	sessions map[string]Session
	sessMu   sync.RWMutex
}

// NewServer инициализирует веб-слой, парсит шаблоны и регистрирует строковый форматтер денег.
func NewServer(storage *Storage, templatesPattern string) (*Server, error) {
	funcMap := template.FuncMap{
		"formatRub": func(cop int64) string {
			sign := ""
			if cop < 0 {
				sign = "-"
				cop = -cop
			}
			s := strconv.FormatInt(cop, 10)
			for len(s) < 3 {
				s = "0" + s
			}
			idx := len(s) - 2
			return sign + s[:idx] + "." + s[idx:]
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
	}

	tmpl, err := template.New("").Funcs(funcMap).ParseGlob(templatesPattern)
	if err != nil {
		return nil, err
	}

	return &Server{
		storage:  storage,
		tmpl:     tmpl,
		sessions: make(map[string]Session),
	}, nil
}

// parseRubToKop конвертирует ввод вида "150.50", "150,5" или "150" в копейки строго на целых числах.
func parseRubToKop(raw string) (int64, error) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, ",", "."))
	if raw == "" || strings.HasPrefix(raw, "-") {
		return 0, fmt.Errorf("некорректная сумма")
	}

	parts := strings.Split(raw, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("некорректный формат суммы")
	}

	rubPart := parts[0]
	if rubPart == "" {
		rubPart = "0"
	}
	rub, err := strconv.ParseInt(rubPart, 10, 64)
	if err != nil || rub < 0 {
		return 0, fmt.Errorf("некорректные рубли")
	}

	var kop int64
	if len(parts) == 2 {
		kopStr := parts[1]
		if len(kopStr) == 1 {
			kopStr += "0"
		} else if len(kopStr) > 2 {
			return 0, fmt.Errorf("слишком много знаков после точки")
		}
		if kopStr != "" {
			kop, err = strconv.ParseInt(kopStr, 10, 64)
			if err != nil || kop < 0 {
				return 0, fmt.Errorf("некорректные копейки")
			}
		}
	}

	return rub*100 + kop, nil
}

// parseGrade парсит оценку и проверяет диапазон 0..10.
func parseGrade(raw string) (int, error) {
	g, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || g < 0 || g > 10 {
		return 0, fmt.Errorf("оценка должна быть от 0 до 10")
	}
	return g, nil
}

// redirectAdmin возвращает на нужную страницу пагинации по паттерну PRG.
func redirectAdmin(w http.ResponseWriter, r *http.Request, errMsg string) {
	page := r.FormValue("page")
	if page == "" {
		page = "1"
	}
	target := "/admin?page=" + page

	if sortBy := r.FormValue("sort"); sortBy != "" {
		target += "&sort=" + sortBy + "&order=" + r.FormValue("order")
	}
	if errMsg != "" {
		target += "&err=" + strings.ReplaceAll(errMsg, " ", "+")
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (srv *Server) renderStudentsPage(w http.ResponseWriter, r *http.Request, tmplName string) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}

	sortBy := r.URL.Query().Get("sort")
	order := r.URL.Query().Get("order")
	if order != "desc" {
		order = "asc"
	}

	students, total, err := srv.storage.GetStudentsPage(page, defaultPageSize, sortBy, order)
	if err != nil {
		http.Error(w, "Ошибка чтения БД", http.StatusInternalServerError)
		return
	}

	totalPages := (total + defaultPageSize - 1) / defaultPageSize
	if totalPages < 1 {
		totalPages = 1
	}

	data := PageData{
		Students:        students,
		BaseScholarship: srv.storage.GetBaseScholarship(),
		ErrorMessage:    r.URL.Query().Get("err"),
		CurrentPage:     page,
		TotalPages:      totalPages,
		SortBy:          sortBy,
		Order:           order,
	}
	srv.tmpl.ExecuteTemplate(w, tmplName, data)
}

// HandleStudent отдает личный кабинет конкретного студента.
func (srv *Server) HandleStudent(w http.ResponseWriter, r *http.Request) {
	sess, ok := srv.getSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Role != "student" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}

	st, err := srv.storage.GetStudentByID(sess.StudentID)
	if err != nil {
		// Если студента удалили из базы, пока он был залогинен — сбрасываем сессию
		srv.HandleLogout(w, r)
		return
	}

	data := StudentPageData{
		Student:         st,
		BaseScholarship: srv.storage.GetBaseScholarship(),
	}
	srv.tmpl.ExecuteTemplate(w, "student.html", data)
}

// HandleAdmin отдает редактируемую таблицу администратора.
func (srv *Server) HandleAdmin(w http.ResponseWriter, r *http.Request) {
	sess, ok := srv.getSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if sess.Role != "admin" {
		http.Redirect(w, r, "/student", http.StatusSeeOther)
		return
	}
	srv.renderStudentsPage(w, r, "admin.html")
}

// HandleUpdateBase обновляет базовую стипендию и пересчитывает всю базу.
func (srv *Server) HandleUpdateBase(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	kop, err := parseRubToKop(r.FormValue("base_amount"))
	if err != nil {
		redirectAdmin(w, r, "Неверная сумма базовой стипендии")
		return
	}

	if err := srv.storage.UpdateBaseScholarship(kop); err != nil {
		redirectAdmin(w, r, "Ошибка обновления ставки")
		return
	}
	redirectAdmin(w, r, "")
}

// HandleAddStudent добавляет нового студента.
func (srv *Server) HandleAddStudent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	g1, e1 := parseGrade(r.FormValue("grade1"))
	g2, e2 := parseGrade(r.FormValue("grade2"))
	g3, e3 := parseGrade(r.FormValue("grade3"))
	g4, e4 := parseGrade(r.FormValue("grade4"))
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		redirectAdmin(w, r, "Оценки должны быть числами от 0 до 10")
		return
	}

	st := Student{
		GroupNumber: strings.TrimSpace(r.FormValue("group_number")),
		FullName:    strings.TrimSpace(r.FormValue("full_name")),
		IsBudget:    r.FormValue("is_budget") == "on",
		Credit1:     r.FormValue("credit1") == "on",
		Credit2:     r.FormValue("credit2") == "on",
		Credit3:     r.FormValue("credit3") == "on",
		Credit4:     r.FormValue("credit4") == "on",
		Credit5:     r.FormValue("credit5") == "on",
		Grade1:      g1,
		Grade2:      g2,
		Grade3:      g3,
		Grade4:      g4,
		SocialWork:  r.FormValue("social_work") == "on",
	}

	password := r.FormValue("password")
	if st.FullName == "" || st.GroupNumber == "" || password == "" {
		redirectAdmin(w, r, "Заполните группу, ФИО и пароль")
		return
	}

	if err := srv.storage.AddStudent(st, password); err != nil {
		redirectAdmin(w, r, "Ошибка сохранения студента (возможно, ФИО уже занято)")
		return
	}
	redirectAdmin(w, r, "")
}

// HandleBulkUpdate обновляет все строки текущей страницы по нажатию одной кнопки.
func (srv *Server) HandleBulkUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		redirectAdmin(w, r, "Ошибка чтения формы")
		return
	}

	for _, idStr := range r.Form["ids"] {
		id, err := strconv.Atoi(idStr)
		if err != nil {
			continue
		}

		g1, e1 := parseGrade(r.FormValue("grade1_" + idStr))
		g2, e2 := parseGrade(r.FormValue("grade2_" + idStr))
		g3, e3 := parseGrade(r.FormValue("grade3_" + idStr))
		g4, e4 := parseGrade(r.FormValue("grade4_" + idStr))
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			redirectAdmin(w, r, "Ошибка в оценках (допустимо 0..10)")
			return
		}

		st := Student{
			ID:          id,
			GroupNumber: strings.TrimSpace(r.FormValue("group_number_" + idStr)),
			FullName:    strings.TrimSpace(r.FormValue("full_name_" + idStr)),
			IsBudget:    r.FormValue("is_budget_"+idStr) == "on",
			Credit1:     r.FormValue("credit1_"+idStr) == "on",
			Credit2:     r.FormValue("credit2_"+idStr) == "on",
			Credit3:     r.FormValue("credit3_"+idStr) == "on",
			Credit4:     r.FormValue("credit4_"+idStr) == "on",
			Credit5:     r.FormValue("credit5_"+idStr) == "on",
			Grade1:      g1,
			Grade2:      g2,
			Grade3:      g3,
			Grade4:      g4,
			SocialWork:  r.FormValue("social_work_"+idStr) == "on",
		}

		if err := srv.storage.UpdateStudent(st); err != nil {
			redirectAdmin(w, r, "Ошибка при обновлении данных")
			return
		}
	}

	redirectAdmin(w, r, "")
}

// HandleDeleteStudent удаляет конкретного студента по ID.
func (srv *Server) HandleDeleteStudent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	id, err := strconv.Atoi(r.FormValue("id"))
	if err != nil {
		redirectAdmin(w, r, "Некорректный ID")
		return
	}

	if err := srv.storage.DeleteStudent(id); err != nil {
		redirectAdmin(w, r, "Ошибка удаления")
		return
	}
	srv.KickStudentSessions(id)
	redirectAdmin(w, r, "")
}

// HandleAdminUsers создает или удаляет учетные записи администраторов в таблице admins.
func (srv *Server) HandleAdminUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	action := r.FormValue("action")
	username := strings.TrimSpace(r.FormValue("username"))

	switch action {
	case "create":
		password := r.FormValue("password")
		if username == "" || password == "" {
			redirectAdmin(w, r, "Укажите логин и пароль нового админа")
			return
		}
		if err := srv.storage.CreateAdmin(username, password); err != nil {
			redirectAdmin(w, r, "Не удалось создать админа (возможно, логин занят)")
			return
		}
	case "delete":
		if username == "" {
			redirectAdmin(w, r, "Укажите логин для удаления")
			return
		}
		if err := srv.storage.DeleteAdmin(username); err != nil {
			redirectAdmin(w, r, err.Error())
			return
		}
		srv.KickUserSessions(username)
	}

	redirectAdmin(w, r, "")
}
