// Package slot limits how many jobs run on an endpoint at once, across every
// qm process of a user. A held slot is an OS file lock, so a process that dies
// frees its slots.
package slot

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
)

// Candidate is an endpoint that could take a job, and its job limit (min 1).
type Candidate struct {
	Name string
	Max  int
}

// Pick takes a slot on one candidate and returns its index and a release func.
// It chooses the first candidate with a free slot, or with leastBusy the one
// running the fewest jobs (ties go to the earlier one). The index is -1 when
// every candidate is full.
func Pick(dir string, cands []Candidate, leastBusy bool) (int, func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return -1, nil, err
	}
	// Count and take under one lock, so two jobs cannot pick from the same view.
	guard, err := open(filepath.Join(dir, "pick.lock"))
	if err != nil {
		return -1, nil, err
	}
	defer guard.Close()
	if err := lock(guard); err != nil {
		return -1, nil, err
	}

	best, bestBusy := -1, 0
	var held *os.File
	for i, c := range cands {
		var free *os.File
		busy := 0
		for n := range max(c.Max, 1) {
			f, err := open(filepath.Join(dir, url.QueryEscape(c.Name)+"."+strconv.Itoa(n)+".lock"))
			if err != nil {
				return -1, nil, err
			}
			ok, err := tryLock(f)
			switch {
			case err != nil:
				f.Close()
				return -1, nil, err
			case !ok:
				busy++
				f.Close()
			case free == nil:
				free = f
			default:
				f.Close()
			}
		}
		if free == nil || (best >= 0 && busy >= bestBusy) {
			if free != nil {
				free.Close()
			}
			continue
		}
		if held != nil {
			held.Close()
		}
		best, bestBusy, held = i, busy, free
		if !leastBusy || busy == 0 {
			break
		}
	}
	if best < 0 {
		return -1, nil, nil
	}
	return best, func() { held.Close() }, nil
}

func open(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}
