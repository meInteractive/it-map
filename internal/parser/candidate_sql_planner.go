package parser

import (
	"context"
	"database/sql"
	"log/slog"
)

// SQLCandidateHandoffPlanner вычисляет следующую стадию по проверенному
// серверному снимку в принадлежащей текущему заданию транзакции.
type SQLCandidateHandoffPlanner struct{ Owner string }

func (p SQLCandidateHandoffPlanner) Next(ctx context.Context, tx *sql.Tx, job Job) (*CandidateStagePlan, error) {
	input, err := ReadCandidateLeafInput(ctx, tx, job, p.Owner)
	if err != nil {
		return nil, err
	}
	plan, reason, err := planCandidateStage(CandidateStageInput(input))
	if reason != "" {
		slog.InfoContext(ctx, "candidate pipeline stopped", "candidate_id", input.CandidateID,
			"job_id", job.ID, "stage", job.Type, "source", input.SourceID, "reason", reason)
	}
	return plan, err
}
