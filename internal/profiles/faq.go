package profiles

import "context"

const MaxFAQLength = MaxResumeLength
const FAQBodyLimit = ResumeBodyLimit

// Candidate FAQ is stored in the existing revisioned profile storage. The
// colon is reserved and cannot be part of a login.
func (r Repository) ReadFAQ(ctx context.Context, user string) (Resume, error) {
	if user == "" {
		return Resume{}, ErrUnavailable
	}
	return r.ReadResume(ctx, "faq:"+user)
}

func (r Repository) SaveFAQ(ctx context.Context, user string, input TextInput) (Resume, error) {
	if user == "" {
		return Resume{}, ErrUnavailable
	}
	return r.SaveResume(ctx, "faq:"+user, input)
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
	if ValidateResume(input) != nil {
		return TextInput{}, invalid(400, "Проверьте версию FAQ и используйте не более 20 000 символов без нулевого символа.")
	}
	return input, nil
}
