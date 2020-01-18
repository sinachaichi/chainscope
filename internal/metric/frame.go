package metric

import (
	"fmt"
	"time"
)

// Frame is the resolution of a series.
type Frame string

// Frames of the public API. FrameBlock has one point per block.
const (
	FrameBlock    Frame = "10min"
	FrameHour     Frame = "hour"
	FrameFourHour Frame = "4hour"
	FrameDay      Frame = "day"
)

// Rolled lists the frames that are stored, shortest first.
var Rolled = []Frame{FrameHour, FrameFourHour, FrameDay}

// ParseFrame reads a frame name. Empty means day.
func ParseFrame(s string) (Frame, error) {
	switch f := Frame(s); f {
	case "":
		return FrameDay, nil
	case FrameBlock, FrameHour, FrameFourHour, FrameDay:
		return f, nil
	}
	return "", fmt.Errorf("unknown time frame %q, use 10min, hour, 4hour or day", s)
}

// Length is the bucket size, or zero for FrameBlock.
func (f Frame) Length() time.Duration {
	switch f {
	case FrameHour:
		return time.Hour
	case FrameFourHour:
		return 4 * time.Hour
	case FrameDay:
		return 24 * time.Hour
	}
	return 0
}

// Start is the beginning of the UTC bucket that holds t.
func (f Frame) Start(t time.Time) time.Time { return t.UTC().Truncate(f.Length()) }
