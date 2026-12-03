package relevance

import "math"

type Signals struct {
	Base, Preference, Applied, Hidden, Soft float64
	ConfirmedSkillGap, ConfirmedExclusion   bool
}

const MaxPenalty = 20

type Rules struct {
	ResumeWeight int `json:"resumeWeight"`
	SoftPenalty  int `json:"softPenalty"`
	SkillPenalty int `json:"skillPenalty"`
}

func DefaultRules() Rules {
	return Rules{ResumeWeight: 80, SoftPenalty: 15, SkillPenalty: 20}
}

func (r Rules) Valid() bool {
	return r.ResumeWeight >= 0 && r.ResumeWeight <= 100 &&
		r.SoftPenalty >= 0 && r.SoftPenalty <= MaxPenalty &&
		r.SkillPenalty >= 0 && r.SkillPenalty <= MaxPenalty
}

type Preview struct {
	Base              float64 `json:"base"`
	Preference        float64 `json:"preference"`
	AppliedSimilarity float64 `json:"appliedSimilarity"`
	AppliedPoints     int     `json:"appliedPoints"`
	HiddenSimilarity  float64 `json:"hiddenSimilarity"`
	HiddenPoints      int     `json:"hiddenPoints"`
	Soft              float64 `json:"soft"`
	SkillPenalty      float64 `json:"skillPenalty"`
	Adjustment        *int    `json:"adjustment"`
	Score             *int    `json:"score"`
	Excluded          bool    `json:"excluded"`
}

func Evaluate(s Signals, rules Rules) Preview {
	preferenceWeight := 100 - rules.ResumeWeight
	out := Preview{
		Base:              math.Round(float64(rules.ResumeWeight) * max(0, min(100, s.Base)) / 100),
		Preference:        float64(preferenceWeight) * s.Preference,
		AppliedSimilarity: s.Applied,
		AppliedPoints:     int(math.Round(s.Applied * 10)),
		HiddenSimilarity:  s.Hidden,
		HiddenPoints:      -int(math.Round(s.Hidden * 10)),
		Soft:              -float64(rules.SoftPenalty) * s.Soft,
		Excluded:          s.ConfirmedExclusion,
	}
	if out.Excluded {
		return out
	}
	if s.ConfirmedSkillGap {
		out.SkillPenalty = -float64(rules.SkillPenalty)
	}
	delta := out.Preference + float64(out.AppliedPoints+out.HiddenPoints) + out.Soft + out.SkillPenalty
	bounded := max(-MaxPenalty, min(float64(max(MaxPenalty, preferenceWeight)), delta))
	score := int(math.Round(max(0, min(100, out.Base+bounded))))
	adjustment := score - int(out.Base)
	out.Score = &score
	out.Adjustment = &adjustment
	return out
}
