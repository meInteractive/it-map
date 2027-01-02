// relevance-preview показывает пробный расчёт GO-435-A на вымышленных вакансиях.
package main

import (
	"fmt"
	"itmap/internal/relevance"
)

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
	fmt.Println("| Вакансия | Резюме (до 80) | Пожелания (до +20) | Отклики | Скрытия | Мягкое исключение | Штраф за навык | Итог |")
	fmt.Println("|---|---:|---:|---:|---:|---:|---:|---:|")
	for _, example := range examples {
		out := relevance.Evaluate(example.Signals, relevance.DefaultRules())
		if out.Excluded {
			fmt.Printf("| %s | %.0f | — | — | — | — | — | %d (жёсткое исключение) |\n", example.name, out.Base, *out.Score)
			continue
		}
		fmt.Printf("| %s | %.0f | %.1f | %+d | %+d | %.1f | %.1f | %d |\n",
			example.name, out.Base, out.Preference, out.AppliedPoints, out.HiddenPoints, out.Soft, out.SkillPenalty, *out.Score)
	}
}
