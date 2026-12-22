package main

import (
	"database/sql"
	"fmt"
	"sync"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type Storage struct {
	db              *sql.DB
	mu              sync.RWMutex
	baseScholarship int64
}

func (s *Storage) Close() error {
	return s.db.Close()
}

func InitDB(filepath string) (*Storage, error) {
	db, err := sql.Open("sqlite", filepath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	queries := []string{
		`CREATE TABLE IF NOT EXISTS students (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			group_number TEXT,
			full_name TEXT UNIQUE,
			password_hash TEXT,
			is_budget BOOLEAN,
			credit1 BOOLEAN, credit2 BOOLEAN, credit3 BOOLEAN, credit4 BOOLEAN, credit5 BOOLEAN,
			grade1 INTEGER, grade2 INTEGER, grade3 INTEGER, grade4 INTEGER,
			social_work BOOLEAN,
			scholarship_cop INTEGER
		);`,
		`CREATE INDEX IF NOT EXISTS idx_students_name ON students(full_name);`,
		`CREATE INDEX IF NOT EXISTS idx_students_group ON students(group_number);`,
		`CREATE INDEX IF NOT EXISTS idx_students_scholarship ON students(scholarship_cop);`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value INTEGER
		);`,
		`CREATE TABLE IF NOT EXISTS admins (
			username TEXT PRIMARY KEY,
			password_hash TEXT
		);`,
	}

	for _, q := range queries {
		if _, err := db.Exec(q); err != nil {
			db.Close()
			return nil, err
		}
	}

	s := &Storage{db: db}
	if err := s.initDefaults(); err != nil {
		db.Close()
		return nil, err
	}

	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'base_scholarship'`).Scan(&s.baseScholarship); err != nil {
		db.Close()
		return nil, err
	}

	return s, nil
}

func (s *Storage) initDefaults() error {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('base_scholarship', 10000)`); err != nil {
		return err
	}

	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(`INSERT INTO admins (username, password_hash) VALUES (?, ?)`, "admin", string(hash)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Storage) GetBaseScholarship() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseScholarship
}

func (s *Storage) UpdateBaseScholarship(newAmount int64) error {
	s.mu.Lock()
	if _, err := s.db.Exec(`UPDATE settings SET value = ? WHERE key = 'base_scholarship'`, newAmount); err != nil {
		s.mu.Unlock()
		return err
	}
	s.baseScholarship = newAmount
	s.mu.Unlock()

	return s.RecalculateAllScholarships()
}

func (s *Storage) RecalculateAllScholarships() error {
	base := s.GetBaseScholarship()

	rows, err := s.db.Query(`SELECT id, is_budget, credit1, credit2, credit3, credit4, credit5, grade1, grade2, grade3, grade4, social_work FROM students`)
	if err != nil {
		return err
	}

	var list []Student
	for rows.Next() {
		var st Student
		if err := rows.Scan(&st.ID, &st.IsBudget, &st.Credit1, &st.Credit2, &st.Credit3, &st.Credit4, &st.Credit5, &st.Grade1, &st.Grade2, &st.Grade3, &st.Grade4, &st.SocialWork); err != nil {
			rows.Close()
			return err
		}
		list = append(list, st)
	}
	rows.Close()

	if err := rows.Err(); err != nil {
		return err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, st := range list {
		newCop := CalculateScholarship(st, base)
		if _, err := tx.Exec(`UPDATE students SET scholarship_cop = ? WHERE id = ?`, newCop, st.ID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Storage) CheckAdmin(username, password string) bool {
	if len(password) > 72 {
		return false
	}
	var hash string
	err := s.db.QueryRow(`SELECT password_hash FROM admins WHERE username = ?`, username).Scan(&hash)
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (s *Storage) CreateAdmin(username, password string) error {
	if len(password) == 0 || len(password) > 72 {
		return fmt.Errorf("пароль должен быть от 1 до 72 символов")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO admins (username, password_hash) VALUES (?, ?)`, username, string(hash))
	return err
}

func (s *Storage) DeleteAdmin(username string) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM admins`).Scan(&count); err != nil {
		return err
	}
	if count <= 1 {
		return fmt.Errorf("нельзя удалить последнего администратора")
	}
	_, err := s.db.Exec(`DELETE FROM admins WHERE username = ?`, username)
	return err
}

func (s *Storage) AddStudent(st Student, password string) error {
	if len(password) == 0 || len(password) > 72 {
		return fmt.Errorf("пароль должен быть от 1 до 72 символов")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	base := s.GetBaseScholarship()
	st.ScholarshipCop = CalculateScholarship(st, base)

	_, err = s.db.Exec(`INSERT INTO students (
		group_number, full_name, password_hash, is_budget,
		credit1, credit2, credit3, credit4, credit5,
		grade1, grade2, grade3, grade4, social_work, scholarship_cop
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		st.GroupNumber, st.FullName, string(hash), st.IsBudget,
		st.Credit1, st.Credit2, st.Credit3, st.Credit4, st.Credit5,
		st.Grade1, st.Grade2, st.Grade3, st.Grade4, st.SocialWork, st.ScholarshipCop,
	)
	return err
}

func (s *Storage) DeleteStudent(id int) error {
	_, err := s.db.Exec(`DELETE FROM students WHERE id = ?`, id)
	return err
}

func (s *Storage) GetStudentsPage(page, pageSize int, sortBy, order string) ([]Student, int, error) {
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM students`).Scan(&total); err != nil {
		return nil, 0, err
	}

	dir := "ASC"
	if order == "desc" {
		dir = "DESC"
	}

	orderBy := "id DESC"
	switch sortBy {
	case "name":
		orderBy = "full_name " + dir
	case "group":
		orderBy = "group_number " + dir
	case "scholarship":
		orderBy = "scholarship_cop " + dir
	}

	offset := (page - 1) * pageSize
	query := fmt.Sprintf(`SELECT id, group_number, full_name, is_budget,
		credit1, credit2, credit3, credit4, credit5,
		grade1, grade2, grade3, grade4, social_work, scholarship_cop
		FROM students ORDER BY %s LIMIT ? OFFSET ?`, orderBy)

	rows, err := s.db.Query(query, pageSize, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var list []Student
	for rows.Next() {
		var st Student
		err := rows.Scan(&st.ID, &st.GroupNumber, &st.FullName, &st.IsBudget,
			&st.Credit1, &st.Credit2, &st.Credit3, &st.Credit4, &st.Credit5,
			&st.Grade1, &st.Grade2, &st.Grade3, &st.Grade4, &st.SocialWork, &st.ScholarshipCop)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, st)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (s *Storage) GetStudentByID(id int) (Student, error) {
	var st Student
	err := s.db.QueryRow(`SELECT id, group_number, full_name, is_budget,
		credit1, credit2, credit3, credit4, credit5,
		grade1, grade2, grade3, grade4, social_work, scholarship_cop
		FROM students WHERE id = ?`, id).Scan(
		&st.ID, &st.GroupNumber, &st.FullName, &st.IsBudget,
		&st.Credit1, &st.Credit2, &st.Credit3, &st.Credit4, &st.Credit5,
		&st.Grade1, &st.Grade2, &st.Grade3, &st.Grade4, &st.SocialWork, &st.ScholarshipCop,
	)
	return st, err
}

func (s *Storage) UpdateStudent(st Student) error {
	base := s.GetBaseScholarship()
	st.ScholarshipCop = CalculateScholarship(st, base)

	_, err := s.db.Exec(`UPDATE students SET
		group_number = ?, full_name = ?, is_budget = ?,
		credit1 = ?, credit2 = ?, credit3 = ?, credit4 = ?, credit5 = ?,
		grade1 = ?, grade2 = ?, grade3 = ?, grade4 = ?,
		social_work = ?, scholarship_cop = ?
		WHERE id = ?`,
		st.GroupNumber, st.FullName, st.IsBudget,
		st.Credit1, st.Credit2, st.Credit3, st.Credit4, st.Credit5,
		st.Grade1, st.Grade2, st.Grade3, st.Grade4,
		st.SocialWork, st.ScholarshipCop, st.ID,
	)
	return err
}

func (s *Storage) CheckStudent(fullName, password string) (int, bool) {
	if len(password) > 72 {
		return 0, false
	}
	var id int
	var hash string
	err := s.db.QueryRow(`SELECT id, password_hash FROM students WHERE full_name = ?`, fullName).Scan(&id, &hash)
	if err != nil {
		return 0, false
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return 0, false
	}
	return id, true
}