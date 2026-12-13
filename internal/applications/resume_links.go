package applications

import (
	"context"
	"database/sql"
)

// Старые отклики без снимка относятся к первому резюме, существовавшему
// до поддержки нескольких резюме. Смена основного их не перемещает.
func linkedResume(raw, created string) (int, error) {
	ref, err := readResumeReference(raw, created)
	if err != nil {
		return 0, err
	}
	if ref == nil {
		return 1, nil
	}
	return ref.ID, nil
}

// Вызывать после блокировки вакансии. При редактировании берём резюме
// исходного отклика из БД, даже если клиент теперь работает с другим.
func matchingApplications(ctx context.Context, tx *sql.Tx, user string, vacancy, editing int64, resume int) (int, int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.created_at,COALESCE(p.resume_md,'') FROM company_applications a
 LEFT JOIN user_profiles p ON p.user_name=CONCAT('application-resume:',a.id,':',a.user_name)
 WHERE a.user_name=? AND (a.vacancy_id=? OR a.id=?)`, user, vacancy, editing)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var counts [4]int
	var ids [4]int64
	for rows.Next() {
		var id int64
		var created, raw string
		if err := rows.Scan(&id, &created, &raw); err != nil {
			return 0, 0, err
		}
		slot, err := linkedResume(raw, created)
		if err != nil {
			return 0, 0, err
		}
		if id == editing {
			resume = slot
			continue
		}
		if editing == 0 && resume == 0 {
			slot = 0
		}
		counts[slot]++
		ids[slot] = id
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if resume < 0 || (resume == 0 && editing != 0) || resume > 3 {
		return 0, 0, ErrInvalidInput
	}
	return counts[resume], ids[resume], nil
}
