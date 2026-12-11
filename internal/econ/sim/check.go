package sim

import (
	"bytes"
	"errors"
	"io"
	"math"
)

var errOverflow = errors.New("sim: arithmetic overflow")

func checkedAdd(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, errOverflow
	}
	return a + b, nil
}

func checkedSub(a, b int64) (int64, error) {
	if (b > 0 && a < math.MinInt64+b) || (b < 0 && a > math.MaxInt64+b) {
		return 0, errOverflow
	}
	return a - b, nil
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }
