package aiproviders

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"sort"
)

// Expected описывает список, который администратор видел до редактирования.
// Пустой Order возвращает автоматическую сортировку.
type RouterOrder struct {
	Expected []string `json:"expected"`
	Manual   bool     `json:"manual"`
	Order    []string `json:"order"`
}

func modelIDs(models []map[string]any) []string {
	ids := make([]string, len(models))
	for i, m := range models {
		ids[i] = text(m["id"])
	}
	return ids
}

// Сохраняем порядок по ID, даже если модель временно исчезла.
// Новые модели остаются в порядке рейтинга после выбранных вручную.
func prioritize(models []map[string]any, order []string) {
	if len(order) == 0 {
		return
	}
	positions := map[string]int{}
	for i, id := range order {
		positions[id] = i + 1
	}
	position := func(m map[string]any) int {
		if p := positions[text(m["id"])]; p != 0 {
			return p
		}
		return len(order) + 1
	}
	sort.SliceStable(models, func(i, j int) bool { return position(models[i]) < position(models[j]) })
	for i, m := range models {
		if m != nil {
			m["rank"] = i + 1
		}
	}
}

// Обычный кэш остаётся массивом. В ручном режиме храним исходный
// рейтинг и список ID отдельно, чтобы сброс не требовал запроса к провайдеру.
type routerCache struct {
	Ranked []map[string]any `json:"ranked"`
	Order  []string         `json:"order"`
}

func parseRouterCache(raw string) routerCache {
	var c routerCache
	if json.Unmarshal([]byte(raw), &c.Ranked) != nil {
		if json.Unmarshal([]byte(raw), &c) != nil {
			return routerCache{}
		}
	}
	if len(c.Ranked) > 0 {
		first := c.Ranked[0]
		if meta, ok := first["_priority"]; ok {
			var saved struct{ Order, Automatic []string }
			raw, _ := json.Marshal(meta)
			if json.Unmarshal(raw, &saved) == nil {
				c.Order = saved.Order
				prioritize(c.Ranked, saved.Automatic)
			}
			delete(first, "_priority")
		}
	}
	return c
}

func (c routerCache) encode() (string, any, error) {
	// Старый воркер читает массив в порядке вызова. Сохраняем этот
	// формат, пока есть хотя бы одна модель.
	models := c.Ranked
	var content any = models
	if len(c.Order) > 0 {
		if len(models) == 0 {
			content = c
		} else {
			models = slices.Clone(models)
			for i, m := range models {
				if m == nil {
					return "", nil, ErrStorage
				}
				models[i] = maps.Clone(m)
			}
			prioritize(models, c.Order)
			models[0]["_priority"] = map[string]any{"order": c.Order, "automatic": modelIDs(c.Ranked)}
			content = models
		}
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return "", nil, ErrStorage
	}
	var primary any
	if len(models) > 0 {
		primary = models[0]["id"]
	}
	return string(raw), primary, nil
}

func (c *routerCache) change(input RouterOrder) error {
	current := slices.Clone(c.Ranked)
	for i, m := range current {
		if m == nil {
			return ErrStorage
		}
		current[i] = maps.Clone(m)
	}
	prioritize(current, c.Order)
	if input.Manual != (len(c.Order) > 0) || !slices.Equal(input.Expected, modelIDs(current)) {
		return ErrChanged
	}
	if len(input.Order) > 0 {
		want, got := slices.Clone(input.Expected), slices.Clone(input.Order)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) || got[0] == "" || len(slices.Compact(got)) != len(want) {
			return &InputError{400, "Каждая доступная модель должна быть указана один раз."}
		}
	}
	c.Order = input.Order
	for i, m := range c.Ranked {
		if m != nil {
			m["rank"] = i + 1
		}
	}
	return nil
}

func (s *RouterService) Priorities(ctx context.Context, input RouterOrder) error {
	g, e := s.Generation(ctx)
	if e != nil {
		return e
	}
	return s.Store.SetRouterOrder(ctx, g, input)
}

func (r Repository) SetRouterOrder(ctx context.Context, g string, input RouterOrder) error {
	return r.routerUpdate(ctx, g, nil, func(tx *sql.Tx, cache routerCache) error {
		if err := cache.change(input); err != nil {
			return err
		}
		raw, primary, err := cache.encode()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE openrouter_settings SET cache_json=?,primary_model_id=?,revision=revision+1 WHERE id=1", raw, primary)
		if err != nil {
			return ErrStorage
		}
		return nil
	})
}
