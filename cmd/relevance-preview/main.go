// relevance-preview сравнивает пробные правила GO-435-A на вымышленных вакансиях.
package main

import (
	"fmt"
	"math"
)

type rules struct {
	preferenceBonus, applicationBonus, hiddenPenalty, softPenalty float64
	missingSkillCap                                               float64
}

type signals struct {
	base, preference, similarApplication, similarHidden, softExclusion float64
	missingRequiredSkill, confirmedHardExclusion                       bool
}

type result struct {
	base, preference, application, hidden, soft, skillCap, score float64
	excluded                                                     bool
}

func evaluate(s signals, r rules) result {
	out := result{base: s.base, excluded: s.confirmedHardExclusion}
	if out.excluded {
		return out
	}
	out.preference = r.preferenceBonus * s.preference
	out.application = r.applicationBonus * s.similarApplication
	out.hidden = -r.hiddenPenalty * s.similarHidden
	out.soft = -r.softPenalty * s.softExclusion
	adjusted := out.base + out.preference + out.application + out.hidden + out.soft
	if s.missingRequiredSkill {
		out.skillCap = math.Min(0, r.missingSkillCap-adjusted)
	}
	out.score = math.Round(max(0, min(100, adjusted+out.skillCap)))
	return out
}

var profiles = []struct {
	name string
	rules
}{
	{"A", rules{preferenceBonus: 10, applicationBonus: 5, hiddenPenalty: 5, softPenalty: 15, missingSkillCap: 49}},
	{"B", rules{preferenceBonus: 20, applicationBonus: 3, hiddenPenalty: 3, softPenalty: 15, missingSkillCap: 49}},
}

var examples = []struct {
	name string
	signals
}{
	{"Переход в ИИ-продукты", signals{base: 64, preference: 1, similarApplication: 0.6}},
	{"Переход без обязательного навыка", signals{base: 62, preference: 1, similarApplication: 0.6, missingRequiredSkill: true}},
	{"Слабое сходство со скрытой hands-on ролью", signals{base: 72, similarHidden: 0.4}},
	{"Подтверждённое жёсткое исключение", signals{base: 72, similarHidden: 0.4, confirmedHardExclusion: true}},
	{"Мягкое исключение", signals{base: 76, softExclusion: 1}},
	{"Управленческая роль с пустой историей", signals{base: 80}},
}

func main() {
	fmt.Println("| Вакансия | Правила | База | Пожелания | Отклики | Скрытия | Мягкое исключение | Потолок | Итог |")
	fmt.Println("|---|---|---:|---:|---:|---:|---:|---:|---:|")
	for _, example := range examples {
		for _, profile := range profiles {
			out := evaluate(example.signals, profile.rules)
			if out.excluded {
				fmt.Printf("| %s | %s | %.0f | — | — | — | — | — | Исключена |\n", example.name, profile.name, out.base)
				continue
			}
			fmt.Printf("| %s | %s | %.0f | %.1f | %.1f | %.1f | %.1f | %.1f | %.0f |\n",
				example.name, profile.name, out.base, out.preference, out.application, out.hidden, out.soft, out.skillCap, out.score)
		}
	}
}
