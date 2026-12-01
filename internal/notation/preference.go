package notation

import "slices"

// Preference narrows the per-beat grid search for one instrument. The zero
// value (or "auto") keeps the default search.
type Preference struct {
	Grid     string `json:"grid,omitempty"`     // auto, 1/4, 1/8, 1/16, 1/32
	Triplets string `json:"triplets,omitempty"` // auto, prefer, avoid
}

var gridDivisions = map[string]int{"1/4": 4, "1/8": 8, "1/16": 16, "1/32": 32}

func (preference Preference) grids(denominator int) []subdivision {
	options := gridsFor(denominator)
	if division, fixed := gridDivisions[preference.Grid]; fixed {
		// The finest straight subdivision of one beat the grid allows, plus
		// the matching triplet when the beat splits evenly.
		straight := max(1, division/denominator)
		options = []subdivision{{straight, 0}}
		if straight >= 2 {
			options = append(options, subdivision{min(straight*3/2, 6), 0.02})
		}
	}
	switch preference.Triplets {
	case "avoid":
		options = slices.DeleteFunc(slices.Clone(options), func(option subdivision) bool { return option.steps%3 == 0 })
	case "prefer":
		preferred := make([]subdivision, len(options))
		for index, option := range options {
			if option.steps%3 == 0 {
				option.penalty = 0
			} else {
				option.penalty += 0.02
			}
			preferred[index] = option
		}
		options = preferred
	}
	if len(options) == 0 {
		return []subdivision{{DefaultGrid(denominator), 0}}
	}
	return options
}
