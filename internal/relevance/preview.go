package relevance

import "math"

type Signals struct {
	Base, Preference, Applied, Hidden, Soft float64
	ConfirmedSkillGap, ConfirmedExclusion   bool
}

type Preview struct {
	Base              float64 `json:"base"`
	Preference        float64 `json:"preference"`
	AppliedSimilarity float64 `json:"appliedSimilarity"`
	HiddenSimilarity  float64 `json:"hiddenSimilarity"`
	Soft              float64 `json:"soft"`
	SkillPenalty      float64 `json:"skillPenalty"`
	Adjustment        *int    `json:"adjustment"`
	Score             *int    `json:"score"`
	Excluded          bool    `json:"excluded"`
}

func Evaluate(s Signals) Preview {
	const maxAdjustment = 20
	out := Preview{
		Base:              math.Round(0.8 * max(0, min(100, s.Base))),
		Preference:        maxAdjustment * s.Preference,
		AppliedSimilarity: s.Applied,
		HiddenSimilarity:  s.Hidden,
		Soft:              -15 * s.Soft,
		Excluded:          s.ConfirmedExclusion,
	}
	if out.Excluded {
		return out
	}
	if s.ConfirmedSkillGap {
		out.SkillPenalty = -maxAdjustment
	}
	delta := out.Preference + out.Soft + out.SkillPenalty
	bounded := max(-maxAdjustment, min(maxAdjustment, delta))
	score := int(math.Round(max(0, min(100, out.Base+bounded))))
	adjustment := score - int(out.Base)
	out.Score = &score
	out.Adjustment = &adjustment
	return out
}
