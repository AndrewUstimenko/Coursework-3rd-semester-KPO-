package main

func CalculateScholarship(s Student, baseAmount int64) int64 {
	// cтипендия положена только студентам бюджетной формы обучения
	if !s.IsBudget || baseAmount <= 0 {
		return 0
	}

	// проверяем наличие всех 5 зачетов
	if !s.Credit1 || !s.Credit2 || !s.Credit3 || !s.Credit4 || !s.Credit5 {
		return 0
	}

	// cчитаем средний балл
	avg := float64(s.Grade1+s.Grade2+s.Grade3+s.Grade4) / 4.0
	if avg <= 5.0 {
		return 0
	}

	// проверяем, является ли студент отличником (все отметки 9 или 10)
	isExcellent := s.Grade1 >= 9 && s.Grade2 >= 9 && s.Grade3 >= 9 && s.Grade4 >= 9

	var multiplier int64 = 100
	if isExcellent && s.SocialWork {
		multiplier = 150 // Отличник + общественник: +50%
	} else if isExcellent {
		multiplier = 125 // Просто отличник: +25%
	}

	return (baseAmount*multiplier + 50) / 100
}
