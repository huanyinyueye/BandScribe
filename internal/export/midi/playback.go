package midi

import (
	"fmt"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type playedBar struct {
	index   int
	start   rat.Q
	cutTick int
}

func playbackBars(bars []score.Bar) ([]playedBar, error) {
	bars, err := score.NormalizeSinglePassRepeat(bars)
	if err != nil {
		return nil, err
	}
	order, err := repeatOrder(bars)
	if err != nil {
		return nil, err
	}
	if order == nil {
		played := make([]playedBar, len(bars))
		for index, bar := range bars {
			played[index] = playedBar{index: index, start: bar.StartQ}
		}
		return played, nil
	}
	played := make([]playedBar, len(order))
	for offset, index := range order {
		start := bars[0].StartQ
		if offset > 0 {
			previous := played[offset-1]
			length := bars[previous.index].LengthQ()
			if index == previous.index+1 {
				length = bars[index].StartQ.Sub(bars[previous.index].StartQ)
			}
			start = previous.start.Add(length)
		}
		played[offset] = playedBar{index: index, start: start}
	}
	cutTick := 0
	for offset := len(played) - 1; offset >= 0; offset-- {
		bar := &played[offset]
		if offset+1 < len(played) {
			if next := played[offset+1]; next.index != bar.index+1 {
				cutTick = ticks(next.start)
			}
		} else if bar.index+1 < len(bars) {
			cutTick = ticks(bar.start.Add(bars[bar.index].LengthQ()))
		}
		bar.cutTick = cutTick
	}
	return played, nil
}

type repeatGroup struct {
	opening    int
	closings   int
	hasEndings bool
}

type repeatBar struct {
	group   *repeatGroup
	closing int
}

func repeatGroups(bars []score.Bar) []repeatBar {
	membership := make([]repeatBar, len(bars))
	var open []*repeatGroup
	repeatNesting := 0
	for index, bar := range bars {
		if bar.RepeatStart {
			if len(open) > 0 && open[len(open)-1].closings > 0 {
				open = open[:len(open)-1]
				repeatNesting--
			}
			open = append(open, &repeatGroup{opening: index})
			repeatNesting++
		} else if len(open) == 0 {
			open = append(open, &repeatGroup{opening: index})
		}
		group := open[len(open)-1]
		group.hasEndings = group.hasEndings || bar.Endings != 0
		membership[index] = repeatBar{group: group, closing: group.closings}
		if bar.RepeatCount > 0 {
			group.closings++
			if repeatNesting > 1 {
				open = open[:len(open)-1]
				repeatNesting--
			}
		}
	}
	return membership
}

type repeatPlayback struct {
	group      *repeatGroup
	pass       int
	endings    score.EndingMask
	iterations []int
}

func (repeat *repeatPlayback) play(endings score.EndingMask) bool {
	if endings != 0 {
		repeat.endings = endings
	}
	return repeat.endings == 0 || repeat.endings&(1<<repeat.pass) != 0
}

func (repeat *repeatPlayback) jumpBack(closing, count int, played bool) bool {
	if repeat.group.hasEndings {
		lastClosing := closing == repeat.group.closings-1
		if (!played && !lastClosing) || repeat.pass >= count-1 {
			return false
		}
		repeat.pass++
	} else {
		if repeat.iterations[closing] >= count-1 {
			return false
		}
		repeat.iterations[closing]++
		clear(repeat.iterations[:closing])
	}
	repeat.endings = 0
	return true
}

func repeatOrder(bars []score.Bar) ([]int, error) {
	var membership []repeatBar
	for _, bar := range bars {
		if bar.RepeatCount > 0 {
			membership = repeatGroups(bars)
			break
		}
	}
	if membership == nil {
		return nil, nil
	}

	limit := max(100_000, len(bars))
	order := make([]int, 0, len(bars))
	var active []repeatPlayback
	for index, visits := 0, 0; index < len(bars); visits++ {
		if visits == limit {
			return nil, fmt.Errorf("midi: repeat playback exceeds %d bar visits", limit)
		}
		bar, info := bars[index], membership[index]
		group := info.group
		if index == group.opening && group.closings > 0 &&
			(len(active) == 0 || active[len(active)-1].group != group) {
			repeat := repeatPlayback{group: group}
			if !group.hasEndings {
				repeat.iterations = make([]int, group.closings)
			}
			active = append(active, repeat)
		}
		if len(active) == 0 {
			order = append(order, index)
			index++
			continue
		}
		repeat := &active[len(active)-1]
		played := repeat.play(bar.Endings)
		if played {
			order = append(order, index)
		}
		if bar.RepeatCount > 0 && repeat.group == group {
			if repeat.jumpBack(info.closing, bar.RepeatCount, played) {
				index = group.opening
				continue
			}
			if info.closing == group.closings-1 {
				active = active[:len(active)-1]
			}
		}
		index++
	}
	return order, nil
}
