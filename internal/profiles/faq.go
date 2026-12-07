package profiles

import (
	"context"
	"strings"
	"unicode/utf8"

	"itmap/internal/dbretry"
)

const MaxFAQLength = 40000
const FAQBodyLimit = 512 << 10

// Candidate FAQ is stored in the existing revisioned profile storage. The
// colon is reserved and cannot be part of a login.
func (r Repository) ReadFAQ(ctx context.Context, user string) (Resume, error) {
	if r.DB == nil || user == "" {
		return Resume{}, ErrUnavailable
	}
	return r.ReadResume(ctx, "faq:"+user)
}

func (r Repository) SaveFAQ(ctx context.Context, user string, input TextInput) (Resume, error) {
	if r.DB == nil || user == "" {
		return Resume{}, ErrUnavailable
	}
	if err := validateFAQ(input); err != nil {
		return Resume{}, err
	}
	return dbretry.Run(ctx, func() (Resume, error) {
		return r.saveResumeOnce(ctx, "faq:"+user, input, nil, "")
	})
}

func ParseFAQ(body []byte, declaredLength int64) (TextInput, error) {
	const message = "Передайте текст FAQ и его текущую версию."
	fields, err := decodeObject(body, declaredLength, FAQBodyLimit, []string{"markdown", "revision"}, message)
	if err != nil {
		return TextInput{}, err
	}
	text, hasText := textField(fields, "markdown")
	revision, hasRevision := revisionField(fields)
	if !hasText || !hasRevision {
		return TextInput{}, invalid(400, message)
	}
	input := TextInput{Text: text, Revision: revision}
	if err := validateFAQ(input); err != nil {
		return TextInput{}, err
	}
	return input, nil
}

func validateFAQ(input TextInput) error {
	if !utf8.ValidString(input.Text) || strings.ContainsRune(input.Text, 0) || utf8.RuneCountInString(input.Text) > MaxFAQLength || input.Revision < 0 || input.Revision > MaxSafeRevision {
		return invalid(400, "Проверьте версию FAQ и используйте не более 40 000 символов без нулевого символа.")
	}
	return nil
}
