package main

//Запись об одном студенте в бд
type Student struct {
	ID             int
	GroupNumber    string // группа
	FullName       string // ФИО студента
	IsBudget       bool   // форма обучения true - бюджет, false - платная
	Credit1        bool   // зачет 1 (true - зачет, false - незачет)
	Credit2        bool   // зачет 2
	Credit3        bool   // зачет 3
	Credit4        bool   // зачет 4
	Credit5        bool   // зачет 5
	Grade1         int    // оценка по предмету 1
	Grade2         int    // оценка по предмету 2
	Grade3         int    // оценка по предмету 3
	Grade4         int    // оценка по предмету 4
	SocialWork     bool   // участие в общественной работе: 1 - активное, 0 - неучастие
	ScholarshipCop int64  // стипендия в копейках
}

// PageData используется для передачи данных в HTML-шаблон админ панели
type PageData struct {
	Students        []Student
	BaseScholarship int64
	ErrorMessage    string
	CurrentPage     int
	TotalPages      int
	SortBy          string
	Order           string
}

type StudentPageData struct {
	Student         Student
	BaseScholarship int64
}
