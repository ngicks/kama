// Package consts holds const enums.
package consts

// Color is a color.
//
//kama:enum Red="red", Green="green", Blue
type Color string

//kama:generated kama:enum
const (
	ColorRed   Color = "red"
	ColorGreen Color = "green"
	ColorBlue  Color = "Blue"
)

// IsColor reports whether v is one of the constants of Color.
//
//kama:generated kama:enum
func IsColor(v Color) bool {
	return v == ColorRed ||
		v == ColorGreen ||
		v == ColorBlue
}

// level is a level, exported by its constants.
//
//kama:enum export, Low=1, High=10, Max=maxLevel
type level int

//kama:generated kama:enum
const (
	LevelLow  level = 1
	LevelHigh level = 10
	LevelMax  level = maxLevel
)

// IsLevel reports whether v is one of the constants of level.
//
//kama:generated kama:enum
func IsLevel(v level) bool {
	return v == LevelLow ||
		v == LevelHigh ||
		v == LevelMax
}

const maxLevel = 100

type (
	// Mode is a mode.
	//
	//kama:enum Read,
	//kama:enum Write,
	//kama:enum variant("None", "none")
	Mode string
	// Ratio is a ratio.
	//
	//kama:enum Half=0.5, Whole=1.0
	Ratio float64
)

//kama:generated kama:enum
const (
	ModeRead  Mode = "Read"
	ModeWrite Mode = "Write"
	ModeNone  Mode = "none"
)

// IsMode reports whether v is one of the constants of Mode.
//
//kama:generated kama:enum
func IsMode(v Mode) bool {
	return v == ModeRead ||
		v == ModeWrite ||
		v == ModeNone
}

//kama:generated kama:enum
const (
	RatioHalf  Ratio = 0.5
	RatioWhole Ratio = 1.0
)

// IsRatio reports whether v is one of the constants of Ratio.
//
//kama:generated kama:enum
func IsRatio(v Ratio) bool {
	return v == RatioHalf ||
		v == RatioWhole
}

// Levels returns the levels.
func Levels() []level { return []level{LevelLow, LevelHigh, LevelMax} }
