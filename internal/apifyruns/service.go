package apifyruns

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"itmap/internal/apifysettings"
	"itmap/internal/integrations/apify"
)

// Provider не позволяет вызывающему коду подменять Actor, лимит или адрес API.
type Provider interface {
	Account(context.Context) (apify.BillingAccount, error)
	Start(context.Context, string, apify.HHOptions) (apify.ActorRun, error)
	Run(context.Context, string) (apify.ActorRun, error)
}

type Service struct {
	Repository         Repository
	NewClient          func(string) (Provider, error)
	CheckActive        func(context.Context) error
	BeforeNewOperation func() error
	BeforeReserve      func() error
	AfterReserve       func()
}

// WithCheck возвращает отдельную копию для текущей стадии. Callback выполняется
// только вне денежных транзакций и не меняет identity оплаченной операции.
func (s Service) WithCheck(check func(context.Context) error) Service {
	previous := s.CheckActive
	s.CheckActive = func(ctx context.Context) error {
		if previous != nil {
			if err := previous(ctx); err != nil {
				return err
			}
		}
		if check != nil {
			return check(ctx)
		}
		return nil
	}
	return s
}
func (s Service) checkActive(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.CheckActive != nil {
		return s.CheckActive(ctx)
	}
	return nil
}

func (s Service) client(token string) (Provider, error) {
	if s.NewClient != nil {
		return s.NewClient(token)
	}
	return apify.New(token)
}

// Ключ относится к серверному заданию, текущему источнику и точному input.
// Профиль и revision настроек не создают второй денежный журнал для того же input.
func operationKey(v apifysettings.OperationVersion, key string, options apify.HHOptions) (string, error) {
	if key == "" || len(key) > 1024 {
		return "", apifysettings.ErrInput
	}
	if v.CandidateID != 0 && !options.Detail {
		return "", apifysettings.ErrInput
	}
	input, e := apify.HHInput(operationTarget(v), options)
	if e != nil {
		return "", e
	}
	type detailIdentity struct {
		CandidateID, TitleRevision int64
		VacancyURL                 string
	}
	var detail *detailIdentity
	if v.CandidateID != 0 {
		detail = &detailIdentity{v.CandidateID, v.TitleRevision, v.VacancyURL}
	}
	raw, e := json.Marshal(struct {
		CompanyID      int64
		SourceRevision int64
		SourceURL      string
		Key            string
		Input          apify.StartInput
		Detail         *detailIdentity `json:",omitempty"`
	}{v.CompanyID, v.SourceRevision, v.SourceURL, key, input, detail})
	if e != nil {
		return "", apifysettings.ErrInput
	}
	hash := sha256.Sum256(raw)
	return "go398:" + hex.EncodeToString(hash[:]), nil
}

// HHOperationIdentity возвращает тот же ключ, которым резервируется
// оплаченная операция. Не выполняет сеть, не создаёт резерв и не содержит токен.
func HHOperationIdentity(v apifysettings.OperationVersion, key string, options apify.HHOptions) (string, error) {
	return operationKey(v, key, options)
}

// Execute выполняет один старт либо продолжает известную операцию. Восстановленный
// starting/uncertain без run ID никогда не получает повторный POST.
func (s Service) Execute(ctx context.Context, v apifysettings.OperationVersion, key string, options apify.HHOptions) (Record, error) {
	if err := s.checkActive(ctx); err != nil {
		return Record{}, err
	}
	scoped, e := operationKey(v, key, options)
	if e != nil {
		return Record{}, e
	}
	row, e := s.Repository.readOperation(ctx, v, scoped)
	if e == nil {
		if row.RunID == "" {
			return row, ErrUncertain
		}
		if err := validateStoredIdentity(row); err != nil {
			return row, err
		}
		if (row.State == "succeeded" || row.State == "failed") && row.ChargedUSD != nil {
			return row, nil
		}
		return s.reconcile(ctx, v, scoped)
	}
	if !errors.Is(e, errNoOperation) {
		return Record{}, e
	}
	// Проверяем запрет нового запуска до сетевого запроса к аккаунту.
	// Существующая операция с подтверждённым Run ID обрабатывается выше.
	if s.BeforeNewOperation != nil {
		if err := s.BeforeNewOperation(); err != nil {
			return Record{}, err
		}
	}
	if v.Profile != "free" {
		return s.start(ctx, v, scoped, options)
	}
	pool, err := s.Repository.Settings.Rotation(ctx)
	if err != nil {
		return Record{}, err
	}
	if pool.Revision != v.SettingsRevision {
		return Record{}, apifysettings.ErrChanged
	}
	if len(pool.Keys) == 0 {
		return s.start(ctx, v, scoped, options)
	}
	v.RotationEnabled = true
	if pool.PrimaryConfigured && pool.PrimaryBlockedUntil <= time.Now().UnixMilli() {
		row, err := s.start(ctx, v, scoped, options)
		if !errors.Is(err, errRotateBudget) {
			return row, err
		}
	}
	for _, key := range pool.Keys {
		if key.BlockedUntil > time.Now().UnixMilli() {
			continue
		}
		v.KeyHash = key.Hash()
		row, err := s.start(ctx, v, scoped, options)
		if !errors.Is(err, errRotateBudget) {
			return row, err
		}
	}
	return Record{}, ErrBudget
}

func (s Service) start(ctx context.Context, v apifysettings.OperationVersion, scoped string, options apify.HHOptions) (Record, error) {
	token, e := s.Repository.Settings.ResolveOperation(ctx, v)
	if e != nil {
		return Record{}, e
	}
	client, e := s.client(token)
	if e != nil {
		return Record{}, e
	}
	account, e := client.Account(ctx)
	if e != nil {
		readErr := classifyReadError(e)
		if v.RotationEnabled && errors.Is(readErr, ErrReadBudget) {
			if err := s.Repository.Settings.BlockRotationKey(ctx, v, time.Now(), time.Time{}); err != nil {
				return Record{}, err
			}
			return Record{}, errRotateBudget
		}
		return Record{}, readErr
	}
	if err := s.checkActive(ctx); err != nil {
		return Record{}, err
	}
	if _, e = s.Repository.StoreAccount(ctx, v, account); e != nil {
		return Record{}, e
	}
	if err := s.checkActive(ctx); err != nil {
		return Record{}, err
	}
	if s.BeforeReserve != nil {
		if err := s.BeforeReserve(); err != nil {
			return Record{}, err
		}
	}
	reserved, e := s.Repository.Reserve(ctx, v, scoped)
	if e != nil {
		if v.RotationEnabled && errors.Is(e, errRotateBudget) {
			end, _ := time.Parse(time.RFC3339Nano, account.PeriodEnd)
			if err := s.Repository.Settings.BlockRotationKey(ctx, v, time.Now(), end); err != nil {
				return Record{}, err
			}
		}
		return Record{}, e
	}
	if !reserved.Existing && s.AfterReserve != nil {
		s.AfterReserve()
	}
	if reserved.Existing {
		row, e := s.Repository.readOperation(ctx, v, scoped)
		if e != nil {
			return Record{}, e
		}
		if row.RunID == "" {
			return row, ErrUncertain
		}
		return s.reconcile(ctx, v, scoped)
	}
	if err := s.checkActive(ctx); err != nil {
		return Record{}, err
	}
	row, token, e := s.Repository.claimStart(ctx, v, scoped)
	if e != nil {
		return row, e
	}
	// Последняя проверка версий перед сетью; запись результата также fenced.
	if _, e = s.Repository.Settings.ResolveOperation(ctx, v); e != nil {
		return row, e
	}
	client, e = s.client(token)
	if e != nil {
		return row, e
	}
	if err := s.checkActive(ctx); err != nil {
		return row, err
	}
	run, e := client.Start(ctx, operationTarget(v), options)
	if e != nil {
		return row, ErrUncertain
	}
	return s.Repository.record(ctx, v, scoped, run)
}

// Reconcile делает только GET известного run. Без подтверждённой суммы резерв
// остаётся неизвестным; GET-ошибка не меняет состояние или стоимость в журнале.
func (s Service) Reconcile(ctx context.Context, v apifysettings.OperationVersion, key string, options apify.HHOptions) (Record, error) {
	scoped, e := operationKey(v, key, options)
	if e != nil {
		return Record{}, e
	}
	return s.reconcile(ctx, v, scoped)
}
func (s Service) reconcile(ctx context.Context, v apifysettings.OperationVersion, key string) (Record, error) {
	if err := s.checkActive(ctx); err != nil {
		return Record{}, err
	}
	row, e := s.Repository.readOperation(ctx, v, key)
	if e != nil {
		return Record{}, e
	}
	if row.RunID == "" {
		return row, ErrUncertain
	}
	if err := validateStoredIdentity(row); err != nil {
		return row, err
	}
	v.KeyHash = row.keyHash
	token, e := s.Repository.Settings.ResolveOperation(ctx, v)
	if e != nil {
		return row, e
	}
	client, e := s.client(token)
	if e != nil {
		return row, e
	}
	if err := s.checkActive(ctx); err != nil {
		return row, err
	}
	run, e := client.Run(ctx, row.RunID)
	if e != nil {
		return row, classifyReadError(e)
	}
	return s.Repository.record(ctx, v, key, run)
}

func operationTarget(v apifysettings.OperationVersion) string {
	if v.CandidateID != 0 {
		return v.VacancyURL
	}
	return v.SourceURL
}
