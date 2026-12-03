// relevance-preview сравнивает пробные правила GO-435-A на вымышленных вакансиях.
package main

import (
	"fmt"
	"itmap/internal/relevance"
)

var profiles = []struct {
	name string
	relevance.Rules
}{
	{"A", relevance.ProfileA()},
	{"B", relevance.Rules{PreferenceBonus: 20, ApplicationBonus: 3, HiddenPenalty: 3, SoftPenalty: 15}},
}

var examples = []struct {
	name string
	relevance.Signals
}{
	{"Переход в ИИ-продукты", relevance.Signals{Base: 64, Preference: 1, Applied: 0.6}},
	{"Переход с подтверждённым пробелом в навыке", relevance.Signals{Base: 62, Preference: 1, Applied: 0.6, ConfirmedSkillGap: true}},
	{"Слабое сходство со скрытой hands-on ролью", relevance.Signals{Base: 72, Hidden: 0.4}},
	{"Подтверждённое жёсткое исключение", relevance.Signals{Base: 72, Hidden: 0.4, ConfirmedExclusion: true}},
	{"Мягкое исключение", relevance.Signals{Base: 76, Soft: 1}},
	{"Управленческая роль с пустой историей", relevance.Signals{Base: 80}},
}

func main() {
	fmt.Println("| Вакансия | Правила | База | Пожелания | Отклики | Скрытия | Мягкое исключение | Штраф за навык | Итоговая поправка | Итог |")
	fmt.Println("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, example := range examples {
		for _, profile := range profiles {
			out := relevance.Evaluate(example.Signals, profile.Rules)
			if out.Excluded {
				fmt.Printf("| %s | %s | %.0f | — | — | — | — | — | — | Исключена |\n", example.name, profile.name, out.Base)
				continue
			}
			fmt.Printf("| %s | %s | %.0f | %.1f | %.1f | %.1f | %.1f | %.1f | %+d | %d |\n",
				example.name, profile.name, out.Base, out.Preference, out.Applied, out.Hidden, out.Soft, out.SkillPenalty, *out.Adjustment, *out.Score)
		}
	}
}
