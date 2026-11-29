package diffreview

import "time"

const (
	// diffChangeTimeout bounds a single diff-load call so a stuck repo
	// cannot freeze the overlay.
	diffChangeTimeout = 5 * time.Second
	// diffTrackTimeout bounds the git ls-files call used to check whether
	// a path is tracked.
	diffTrackTimeout = 2 * time.Second
)
