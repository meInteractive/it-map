package relevance

import "math"

type Signals struct {
	Base, Preference, Applied, Hidden, Soft  float64
	MissingRequiredSkill, ConfirmedExclusion bool
}

type Rules struct {
	PreferenceBonus, ApplicationBonus, HiddenPenalty, SoftPenalty, MissingSkillCap float64
}

func ProfileA() Rules {
	return Rules{PreferenceBonus: 10, ApplicationBonus: 5, HiddenPenalty: 5, SoftPenalty: 15, MissingSkillCap: 49}
}

type Preview struct {
	Base       float64 `json:"base"`
	Preference float64 `json:"preference"`
	Applied    float64 `json:"applied"`
	Hidden     float64 `json:"hidden"`
	Soft       float64 `json:"soft"`
	SkillCap   float64 `json:"skillCap"`
	Score      *int    `json:"score"`
	Excluded   bool    `json:"excluded"`
}

func Evaluate(s Signals, r Rules) Preview {
	out := Preview{Base: s.Base, Excluded: s.ConfirmedExclusion}
	out.Preference = r.PreferenceBonus * s.Preference
	out.Applied = r.ApplicationBonus * s.Applied
	out.Hidden = -r.HiddenPenalty * s.Hidden
	out.Soft = -r.SoftPenalty * s.Soft
	if out.Excluded {
		return out
	}
	adjusted := out.Base + out.Preference + out.Applied + out.Hidden + out.Soft
	if s.MissingRequiredSkill {
		out.SkillCap = math.Min(0, r.MissingSkillCap-adjusted)
	}
	score := int(math.Round(max(0, min(100, adjusted+out.SkillCap))))
	out.Score = &score
	return out
}
