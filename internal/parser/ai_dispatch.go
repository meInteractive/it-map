package parser

import "context"

// AIStageDispatcher обрабатывает одну уже полученную lease. Владелец задаётся
// сервером; payload задания не является источником полномочий. Этот тип не
// запускает очередь, таймеры или фоновые операции.
type AIStageDispatcher struct {
	Owner              string
	Generator          AIStageGenerator
	Classifier         AIStageClassifier
	DeferUnspentBudget bool
	StopClaims         <-chan struct{} // сигнал остановки допуска новых платных AI-вызовов
}

func (d AIStageDispatcher) executor(kind string) (*AIStageExecutor, error) {
	if d.Owner == "" {
		return nil, ErrAIStageUnavailable
	}
	var store AIStageStore
	switch kind {
	case "classify_title":
		store = TitleStageStore{Owner: d.Owner}
	case "extract_vacancy":
		store = ExtractionStageStore{Owner: d.Owner}
	case "assign_roles":
		store = LeafStageStore{Owner: d.Owner}
	case "score_relevance":
		store = RelevanceStageStore{Owner: d.Owner}
	default:
		return nil, ErrAIStageUnavailable
	}
	executor := &AIStageExecutor{
		Store: store, Generator: d.Generator, Classifier: d.Classifier, DeferUnspentBudget: d.DeferUnspentBudget, StopClaims: d.StopClaims,
		Handoff: &CandidateHandoff{Planner: SQLCandidateHandoffPlanner{Owner: d.Owner}},
	}
	if kind == "score_relevance" {
		executor.Handoff = nil
	}
	return executor, nil
}

// Execute не получает задание из очереди и не повторяет платные запросы.
func (d AIStageDispatcher) Execute(ctx context.Context, lease *JobLease) (AIStageOutput, error) {
	if lease == nil {
		return AIStageOutput{}, ErrAIStageUnavailable
	}
	executor, err := d.executor(lease.Job().Type)
	if err != nil {
		return AIStageOutput{}, err
	}
	if lease.Job().Type == "classify_title" && readManualClassificationPayload(lease.Job()).BatchID != "" {
		// Ручная проверка не запускает следующие платные стадии.
		executor.Handoff = nil
	}
	return executor.Execute(ctx, lease)
}
