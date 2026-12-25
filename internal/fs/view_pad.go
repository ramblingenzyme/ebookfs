package fs

import (
	"fmt"
	"strconv"
)

// padWidth is the zero-padding that makes a lexical 9P listing sort
// numerically. Zero pads nothing.
type padWidth int

// padFor is the digit count of the largest value listed, and zero below ten, so
// a small listing carries no leading zeros. A width fixed at two breaks as soon
// as a listing passes 99: "100" sorts ahead of "99".
func padFor(largest int64) padWidth {
	if largest < 10 {
		return 0
	}

	return padWidth(len(strconv.FormatInt(largest, 10)))
}

func (p padWidth) format(n int64) string { return fmt.Sprintf("%0*d", int(p), n) }
