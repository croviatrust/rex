package prove

import (
	"context"
	"errors"
	"maps"
	"math/bits"
	"sort"
)

type Trial struct {
	Files []string      `json:"files"`
	Runs  []Observation `json:"runs"`
}

func changes(before, after tree) []string {
	var paths []string
	for name, file := range before {
		if after[name] != file {
			paths = append(paths, name)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			paths = append(paths, name)
		}
	}
	sort.Strings(paths)
	return paths
}

// The empty and full sets already ran twice. Don't assume passing is
// monotone: try every smaller set, including independent combinations.
func (r *Report) isolate(ctx context.Context, opt *Options, before, after tree) error {
	n := len(r.Changes)
	for size := 1; size < n; size++ {
		for mask := 1; mask < 1<<n; mask++ {
			if bits.OnesCount(uint(mask)) != size {
				continue
			}
			files := maps.Clone(before)
			var selected []string
			for i, name := range r.Changes {
				if mask&(1<<i) == 0 {
					continue
				}
				selected = append(selected, name)
				if b, ok := after[name]; ok {
					files[name] = b
				} else {
					delete(files, name)
				}
			}
			var sample Report
			for range 2 {
				if err := sample.observe(ctx, opt, "subset", files); err != nil {
					r.Trials = append(r.Trials, Trial{selected, sample.Runs})
					return err
				}
			}
			r.Trials = append(r.Trials, Trial{selected, sample.Runs})
			a, b := sample.Runs[0], sample.Runs[1]
			if a.Signal == "unknown" || b.Signal == "unknown" {
				return errors.New("subset lacked test evidence; cannot establish a minimum")
			}
			if a != b {
				r.Status = "inconsistent"
				return nil
			}
			if a.Signal == "pass" {
				r.Smallest = selected
				return nil
			}
		}
	}
	r.Smallest = r.Changes
	return nil
}
