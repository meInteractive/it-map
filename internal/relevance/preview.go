package relevance

import "math"

type Signals struct {
	Base, Preference, Applied, Hidden, Soft float64
	ConfirmedSkillGap, ConfirmedExclusion   bool
}

type Rules struct {
	PreferenceBonus, ApplicationBonus, HiddenPenalty, SoftPenalty float64
}

func ProfileA() Rules {
	return Rules{PreferenceBonus: 10, ApplicationBonus: 5, HiddenPenalty: 5, SoftPenalty: 15}
}

type Preview struct {
	Base         float64 `json:"base"`
	Preference   float64 `json:"preference"`
	Applied      float64 `json:"applied"`
	Hidden       float64 `json:"hidden"`
	Soft         float64 `json:"soft"`
	SkillPenalty float64 `json:"skillPenalty"`
	Adjustment   *int    `json:"adjustment"`
	Score        *int    `json:"score"`
	Excluded     bool    `json:"excluded"`
}

func Evaluate(s Signals, r Rules) Preview {
	const maxAdjustment = 20
	out := Preview{Base: math.Round(max(0, min(100, s.Base))), Excluded: s.ConfirmedExclusion}
	out.Preference = r.PreferenceBonus * s.Preference
	out.Applied = r.ApplicationBonus * s.Applied
	out.Hidden = -r.HiddenPenalty * s.Hidden
	out.Soft = -r.SoftPenalty * s.Soft
	if out.Excluded {
		return out
	}
	if s.ConfirmedSkillGap {
		out.SkillPenalty = -maxAdjustment
	}
	delta := out.Preference + out.Applied + out.Hidden + out.Soft + out.SkillPenalty
	bounded := max(-maxAdjustment, min(maxAdjustment, delta))
	score := int(math.Round(max(0, min(100, out.Base+bounded))))
	adjustment := score - int(out.Base)
	out.Score = &score
	out.Adjustment = &adjustment
	return out
}
