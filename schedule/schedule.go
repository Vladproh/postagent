package schedule

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Slot struct{ Hour, Min int }

// Parse разбирает строку вида "10:00,19:00".
func Parse(spec string) ([]Slot, error) {
	var slots []Slot
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		t, err := time.Parse("15:04", part)
		if err != nil {
			return nil, fmt.Errorf("неверное время %q (нужно ЧЧ:ММ)", part)
		}
		slots = append(slots, Slot{t.Hour(), t.Minute()})
	}
	if len(slots) == 0 {
		return nil, fmt.Errorf("пустое расписание")
	}
	sort.Slice(slots, func(i, j int) bool {
		return slots[i].Hour*60+slots[i].Min < slots[j].Hour*60+slots[j].Min
	})
	return slots, nil
}

func next(now time.Time, slots []Slot) time.Time {
	for _, s := range slots {
		t := time.Date(now.Year(), now.Month(), now.Day(), s.Hour, s.Min, 0, 0, now.Location())
		if t.After(now) {
			return t
		}
	}
	s := slots[0]
	return time.Date(now.Year(), now.Month(), now.Day()+1, s.Hour, s.Min, 0, 0, now.Location())
}

// Run вызывает job в заданное время каждый день, пока не отменён ctx.
func Run(ctx context.Context, loc *time.Location, slots []Slot, job func(context.Context)) {
	for {
		t := next(time.Now().In(loc), slots)
		timer := time.NewTimer(time.Until(t))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			job(ctx)
		}
	}
}
