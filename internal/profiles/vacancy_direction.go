package profiles

import (
	"context"
	"strings"
)

const DefaultVacancyDirection = "root-it-manager"

func ValidVacancyDirection(direction string) bool {
	return direction == DefaultVacancyDirection || direction == "root-journalist"
}

// Отдельный ключ профиля сохраняется в резервной копии вместе с другими
// личными настройками и не пересекается с логинами или ключом резюме.
func vacancyDirectionKey(user string) string { return "vacancy-direction:" + user }

func (r Repository) VacancyDirection(ctx context.Context, user string) (string, error) {
	if strings.TrimSpace(user) == "" {
		return "", ErrUnavailable
	}
	row, err := r.ReadResume(ctx, vacancyDirectionKey(user))
	if err != nil {
		return "", err
	}
	if !ValidVacancyDirection(row.ResumeMD) {
		return DefaultVacancyDirection, nil
	}
	return row.ResumeMD, nil
}

func (r Repository) SaveVacancyDirection(ctx context.Context, user, direction string) error {
	if r.DB == nil || strings.TrimSpace(user) == "" || !ValidVacancyDirection(direction) {
		return ErrUnavailable
	}
	_, err := r.DB.ExecContext(ctx, `INSERT INTO user_profiles(user_name,resume_md,revision,updated_at)
		VALUES(?,?,1,UTC_TIMESTAMP()) ON DUPLICATE KEY UPDATE
		resume_md=VALUES(resume_md),revision=revision+1,updated_at=VALUES(updated_at)`, vacancyDirectionKey(user), direction)
	return err
}
